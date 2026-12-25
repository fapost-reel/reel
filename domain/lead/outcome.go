package lead

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

// lookWithin bounds one look at an unknown outcome: the sandbox, git and the forge together.
const lookWithin = time.Minute

// Process is whether the processes of a lost attempt have ended.
type Process string

const (
	ProcessEnded   Process = "ended"
	ProcessMayRun  Process = "may_run"
	ProcessUnknown Process = "unknown"
)

// Files is how the run's files stand beside how the lost attempt found them.
type Files string

const (
	FilesSame      Files = "same"
	FilesDifferent Files = "different"
	// FilesBusy: not compared, since a process may still write them.
	FilesBusy    Files = "busy"
	FilesUnknown Files = "unknown"
)

// Outcome is what can be told now of the attempt nobody knows the end of.
type Outcome struct {
	// Stop is the number of the event by which the run began to wait.
	Stop int64
	// Process and Files are empty for the stage that sends, Sent is nil for every other.
	Process Process
	Files   Files
	Sent    *forge.Sent
}

// outcomeLook is one look at a lost attempt. There is one at a time in a tree: naming a tree runs git in a
// state directory of the attempt and ends by stopping what runs under its mark, so a second one would
// break the first.
type outcomeLook struct {
	run  string
	stop int64
	cut  context.CancelFunc
	// done is closed once out is written and nothing of the look runs.
	done chan struct{}
	out  Outcome
	// err is why the look could not begin.
	err error
}

// standing is a run that waits with an unknown outcome, as the store has it.
type standing struct {
	run  nodes.Run
	stop int64
	node nodes.Node
	// last is the newest attempt of the node, zero when there is none.
	last nodes.Attempt
}

func (l *Leader) unknownAt(ctx context.Context, id string) (at standing, err error) {
	err = l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		if at.run, err = tx.Run(id); err != nil {
			return err
		}
		if at.run.Status != nodes.RunWaiting || at.run.Need != nodes.NeedUnknown {
			return fmt.Errorf("%w: the run does not wait for an unknown outcome", nodes.ErrRefused)
		}
		events, err := tx.RunEvents(nodes.EventFilter{Run: id, Types: []string{"run." + string(nodes.RunWaiting)}, Limit: 1})
		if err != nil {
			return err
		}
		for _, e := range events {
			at.stop = e.Seq
		}
		list, err := tx.Nodes(id)
		if err != nil || len(list) == 0 {
			return err
		}
		at.node = list[len(list)-1]
		attempts, err := tx.Attempts(at.node.ID)
		if len(attempts) > 0 {
			at.last = attempts[len(attempts)-1]
		}
		return err
	})
	return at, err
}

// Outcome looks at what is known of a run that waits with an unknown outcome. It stops no process
// that could be the work, and writes nothing. What cannot be learned is unknown. Whoever asks while a
// look is under way is given its answer, and a run that has moved on meanwhile is given none.
func (l *Leader) Outcome(ctx context.Context, run string) (Outcome, error) {
	// The recovery of a start asks about the same processes and removes what a look keeps.
	if !l.swept.Load() {
		return Outcome{}, fmt.Errorf("%w: Reel is still starting: ask again in a moment", nodes.ErrRefused)
	}
	for {
		at, err := l.unknownAt(ctx, run)
		if err != nil {
			return Outcome{}, err
		}
		tree := at.run.Tree
		l.mu.Lock()
		under, shared := l.outcomes[tree]
		if !shared {
			if l.looksClosed {
				l.mu.Unlock()
				return Outcome{}, fmt.Errorf("%w: Reel is stopping", nodes.ErrRefused)
			}
			// It goes on when whoever asked has gone: another may wait for it.
			own, cut := context.WithTimeout(context.WithoutCancel(ctx), lookWithin)
			under = &outcomeLook{run: run, stop: at.stop, cut: cut, done: make(chan struct{})}
			l.outcomes[tree] = under
			go l.lookAt(own, tree, under)
		}
		l.mu.Unlock()
		// One of another stop answers nothing here: it is ended, and the next round asks anew.
		if under.run != run || under.stop != at.stop {
			under.cut()
		}
		select {
		case <-under.done:
		case <-ctx.Done():
			return Outcome{}, ctx.Err()
		}
		if under.run != run || under.stop != at.stop {
			continue
		}
		now, err := l.unknownAt(ctx, run)
		if err == nil && now.stop != under.stop {
			err = fmt.Errorf("%w: the run has moved on", nodes.ErrRefused)
		}
		if err == nil {
			err = under.err
		}
		if err != nil {
			return Outcome{}, err
		}
		return under.out, nil
	}
}

func (l *Leader) lookAt(ctx context.Context, tree string, under *outcomeLook) {
	defer func() {
		under.cut()
		l.mu.Lock()
		delete(l.outcomes, tree)
		l.mu.Unlock()
		close(under.done)
	}()
	// Asked once the look is on the list: whoever begins work in the tree from here on finds it
	// there, and whatever had begun before shows in the run.
	at, err := l.unknownAt(ctx, under.run)
	if err != nil {
		under.err = err
		return
	}
	// Whoever waits is told that the run has moved on.
	if at.stop != under.stop {
		return
	}
	under.out = Outcome{Stop: at.stop}
	if at.node.Executor.Runtime == executors.Reel {
		sent := l.lookSent(ctx, at)
		under.out.Sent = &sent
		return
	}
	under.out.Process = l.lookProcess(ctx, at.run.ID)
	under.out.Files = FilesUnknown
	if under.out.Process != ProcessEnded {
		if under.out.Process == ProcessMayRun {
			under.out.Files = FilesBusy
		}
		return
	}
	if at.last.Status != nodes.AttemptUnknown {
		return
	}
	same, known := l.asFound(ctx, at.run, at.node, at.last)
	switch {
	case !known || ctx.Err() != nil:
	case same:
		under.out.Files = FilesSame
	default:
		under.out.Files = FilesDifferent
	}
}

// lookProcess asks about every lost process of the run's tree and stops none. Not knowing is that
// it may run.
func (l *Leader) lookProcess(ctx context.Context, run string) (said Process) {
	// What was cut off says nothing, neither way.
	defer func() {
		if ctx.Err() != nil {
			said = ProcessUnknown
		}
	}()
	lost, err := l.Engine.Lost(ctx, run)
	if err != nil {
		return ProcessUnknown
	}
	if len(lost) == 0 {
		return ProcessEnded
	}
	// A sandbox that cannot show what it finds proves nothing about what is gone.
	if err := l.Sandbox.Check(ctx); err != nil {
		return ProcessMayRun
	}
	for _, a := range lost {
		if alive, err := l.Sandbox.Alive(ctx, a.ID); err != nil || alive {
			return ProcessMayRun
		}
	}
	return ProcessEnded
}

// lookSent asks what is out there of a sending, by the commit the run made.
func (l *Leader) lookSent(ctx context.Context, at standing) forge.Sent {
	silent := forge.Sent{Local: forge.HeldUnknown, Remote: forge.HeldUnknown, Pull: forge.PullUnknown}
	stage, _ := at.run.Route.Stage(at.node.Stage)
	req, _, err := l.request(ctx, at.run, at.node, stage, at.node.ID)
	if err != nil {
		l.log().Warn("what a run sent cannot be asked about", "run", at.run.ID, "error", err)
		silent.Remote, silent.Pull = forge.HeldUnasked, forge.PullUnasked
		return silent
	}
	// The level may be lower by now. The commit is that of the level the run began with: a forge's
	// texts, and with them the hash, depend on whether the work goes to one.
	now := req.Run.Reach
	if req.Run.Reach = at.run.Reach; !req.Run.Reach.Valid() || req.Run.Reach == reach.Ask {
		req.Run.Reach = reach.PullRequest
	}
	commit, err := l.sentCommit(ctx, at.node)
	if err != nil {
		silent.Remote, silent.Pull = forge.HeldUnasked, forge.PullUnasked
		return silent
	}
	// With no record of one, the same inputs make the same commit. One that cannot be made leaves
	// whose a branch is unknown, and so does a level that came to the machine or left it meanwhile:
	// nobody recorded at which of the two the text was made.
	if commit == "" && (now == reach.Commit) == (req.Run.Reach == reach.Commit) {
		if preview, err := l.Outbox.Preview(ctx, req); err == nil {
			commit = preview.Commit
		}
	}
	sent := l.Outbox.Sent(ctx, req, commit)
	// An answer that was cut off may have taken a silence for an absence.
	if ctx.Err() != nil {
		silent.Branch = sent.Branch
		return silent
	}
	return sent
}

// sentCommit is the commit the newest record of the node says was pushed or branched, "" when none. An
// earlier node of the run sent other work: the change was sent back since.
func (l *Leader) sentCommit(ctx context.Context, node nodes.Node) (commit string, err error) {
	err = l.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		events, err := tx.RunEvents(nodes.EventFilter{Run: node.Run, Types: []string{"executor.pushed", "executor.branched"}})
		for _, e := range events {
			if words := strings.Fields(e.Reason); e.Node == node.ID && len(words) == 2 {
				commit = words[1]
			}
		}
		return err
	})
	return commit, err
}

// endLooks cuts off the look into the tree of a run and waits until nothing of it runs. Whatever
// begins work in the tree, or takes it away, comes through here first.
func (l *Leader) endLooks(ctx context.Context, run string) {
	var tree string
	err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		r, err := tx.Run(run)
		tree = r.Tree
		return err
	})
	l.mu.Lock()
	var under []*outcomeLook
	for of, one := range l.outcomes {
		// Where the tree cannot be read, every look is ended.
		if err != nil || of == tree {
			under = append(under, one)
		}
	}
	l.mu.Unlock()
	for _, one := range under {
		one.cut()
		<-one.done
	}
}

// closeLooks ends every look and lets no other begin: the daemon stops.
func (l *Leader) closeLooks() {
	l.mu.Lock()
	l.looksClosed = true
	var under []*outcomeLook
	for _, one := range l.outcomes {
		under = append(under, one)
	}
	l.mu.Unlock()
	for _, one := range under {
		one.cut()
		<-one.done
	}
}
