package lead

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

// lookWithin bounds one look into a run's tree, at an unknown outcome or at a pause: the sandbox, git and
// the forge together.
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
	// FilesUnkept: how they were when a pause began was not noted, so no later look can tell either.
	FilesUnkept Files = "unkept"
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

// lookKind is what a look is for.
type lookKind int

const (
	lookOutcome lookKind = iota
	// lookNote takes down the files of a run as its pause begins, lookChanges answers the page about
	// a pause.
	lookNote
	lookChanges
)

// treeLook is one look into the tree of a run that waits. There is one at a time in a tree: naming a
// tree runs git in a state directory and ends by stopping what runs under its mark, so a second one
// would break the first.
type treeLook struct {
	kind lookKind
	run  string
	stop int64
	cut  context.CancelFunc
	// done is closed once out is written and nothing of the look runs.
	done chan struct{}
	out  any
	// err is why the look could not begin. again says that it was cut off, so that whoever waited for
	// it asks anew.
	err   error
	again bool
}

// standing is a run that waits, as the store has it: stop is the number of the event by which it began
// to, node and last are of its last stage.
type standing struct {
	run  nodes.Run
	stop int64
	node nodes.Node
	// last is the newest attempt of the node, zero when there is none.
	last nodes.Attempt
}

func (l *Leader) unknownAt(ctx context.Context, id string) (at standing, err error) {
	return l.waitingAt(ctx, id, nodes.NeedUnknown)
}

// waitingAt is a run that waits for one of the needs, as a look takes it.
func (l *Leader) waitingAt(ctx context.Context, id string, needs ...nodes.Need) (at standing, err error) {
	err = l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		if at.run, err = tx.Run(id); err != nil {
			return err
		}
		if at.run.Status != nodes.RunWaiting || !slices.Contains(needs, at.run.Need) {
			return fmt.Errorf("%w: the run does not wait for its sending or an unknown outcome", nodes.ErrRefused)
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
	out, err := l.inTree(ctx, lookOutcome, run, l.unknownAt, l.lookAtOutcome)
	if err != nil {
		return Outcome{}, err
	}
	seen, _ := out.(Outcome)
	return seen, nil
}

// inTree reads something of a run that stands at a stop, as at has it, and gives what read returned.
// Whoever asks the same while it is under way is given the same answer. A look of another stop is
// ended, and one that takes down the files of a pause is waited for.
func (l *Leader) inTree(ctx context.Context, kind lookKind, run string, at func(context.Context, string) (standing, error),
	read func(context.Context, standing) any) (any, error) {
	for {
		was, err := at(ctx, run)
		if err != nil {
			return nil, err
		}
		tree := was.run.Tree
		l.mu.Lock()
		under, shared := l.looks[tree]
		switch {
		case !shared:
			if l.looksClosed {
				l.mu.Unlock()
				return nil, fmt.Errorf("%w: Reel is stopping", nodes.ErrRefused)
			}
			// It goes on when whoever asked has gone: another may wait for it.
			own, cut := context.WithTimeout(context.WithoutCancel(ctx), lookWithin)
			under = &treeLook{kind: kind, run: run, stop: was.stop, cut: cut, done: make(chan struct{})}
			l.looks[tree] = under
			go l.lookInto(own, tree, under, at, read)
		// One of another stop answers nothing here, and nor does a page's look when the files of its
		// pause are to be taken down: it is ended, and the next round asks anew.
		case under.run != run || under.stop != was.stop || kind == lookNote && under.kind != lookNote:
			under.again = true
			under.cut()
		}
		l.mu.Unlock()
		select {
		case <-under.done:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		// Written under the lock before done was closed.
		if under.again || under.kind != kind || under.run != run || under.stop != was.stop {
			continue
		}
		now, err := at(ctx, run)
		if err == nil && now.stop != under.stop {
			err = fmt.Errorf("%w: the run has moved on", nodes.ErrRefused)
		}
		if err == nil {
			err = under.err
		}
		if err != nil {
			return nil, err
		}
		return under.out, nil
	}
}

func (l *Leader) lookInto(ctx context.Context, tree string, under *treeLook, at func(context.Context, string) (standing, error),
	read func(context.Context, standing) any) {
	defer func() {
		under.cut()
		l.mu.Lock()
		delete(l.looks, tree)
		l.mu.Unlock()
		close(under.done)
	}()
	// Asked once the look is on the list: whoever begins work in the tree from here on finds it
	// there, and whatever had begun before shows in the run.
	now, err := at(ctx, under.run)
	if err != nil {
		under.err = err
		return
	}
	// Whoever waits is told that the run has moved on.
	if now.stop != under.stop {
		return
	}
	under.out = read(ctx, now)
}

func (l *Leader) lookAtOutcome(ctx context.Context, at standing) any {
	out := Outcome{Stop: at.stop}
	if at.node.Executor.Runtime == executors.Reel {
		sent := l.lookSent(ctx, at)
		out.Sent = &sent
		return out
	}
	out.Process = l.lookProcess(ctx, at.run.ID)
	out.Files = FilesUnknown
	if out.Process != ProcessEnded {
		if out.Process == ProcessMayRun {
			out.Files = FilesBusy
		}
		return out
	}
	if at.last.Status != nodes.AttemptUnknown {
		return out
	}
	same, known := l.asFound(ctx, at.run, at.node, at.last)
	switch {
	case !known || ctx.Err() != nil:
	case same:
		out.Files = FilesSame
	default:
		out.Files = FilesDifferent
	}
	return out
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
	// A person's words are in the commit only where a pull request was opened then and would be now.
	worded := req.Run.Wording != nil && !(opensPull(now) && opensPull(req.Run.Reach))
	if commit == "" && (now == reach.Commit) == (req.Run.Reach == reach.Commit) && !worded {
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
	var under []*treeLook
	for of, one := range l.looks {
		// Where the tree cannot be read, every look is ended.
		if err != nil || of == tree {
			under = append(under, one)
			one.again = true
			one.cut()
		}
	}
	l.mu.Unlock()
	for _, one := range under {
		<-one.done
	}
}

// closeLooks ends every look and lets no other begin: the daemon stops.
func (l *Leader) closeLooks() {
	l.mu.Lock()
	l.looksClosed = true
	var under []*treeLook
	for _, one := range l.looks {
		under = append(under, one)
		one.again = true
		one.cut()
	}
	l.mu.Unlock()
	for _, one := range under {
		<-one.done
	}
}
