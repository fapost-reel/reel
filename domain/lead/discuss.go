package lead

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/workspace"
)

// A conversation about a step of a run: an agent in a copy of the code as it stood at that step,
// given the step's records as files. The run waits while it is alive; nodes writes what that means
// (nodes/discuss.go), and here it is carried out: the start, the end, the memory and the merge.

// liveTalk is a conversation about a step under way in this process.
type liveTalk struct {
	run, node, name string
	// live says that the run is held for it: its start is journalled and its end is not begun.
	live bool
	// quiet says that its end is being written.
	quiet bool
	// ending says that the person ended it.
	ending bool
	// stop breaks off a start that is under way.
	stop context.CancelFunc
	talk *stepTalk
	// held says that this conversation held the merge, unfinished that the run had not ended when it
	// began, so that its end may have held it.
	held, unfinished bool
	// settled is closed once its end is written and what it held is let go of: until then no other
	// conversation about the run begins, or the two ends would settle each other's hold.
	settled chan struct{}
	// over says that it began over the hold of an earlier conversation.
	over bool
}

const (
	// journalShown is how many events of a step its conversation is given, the newest.
	journalShown = 2000
	// settlesWithin is how long the next conversation waits for the end of the last one.
	settlesWithin = 15 * time.Second
	// agreementFile is what the agent writes; a conversation about a stage that cannot be run again has
	// none.
	agreementFile = "agreement.json"
)

var (
	errStarting = errors.New("Reel is still starting. Try again in a moment.")
	errSettling = fmt.Errorf("%w: the end of the last conversation is still being written: try again in a moment", nodes.ErrRefused)
	errTalking  = fmt.Errorf("%w: a conversation about this run is open already, here or in another window: end it there", nodes.ErrRefused)
)

// Talking says whether a conversation about the run is alive in this process. The engine asks it
// inside its transactions, so it reads no store.
func (l *Leader) Talking(run string) bool {
	l.talkMu.Lock()
	defer l.talkMu.Unlock()
	t := l.talks[run]
	return t != nil && t.live
}

// TalkNote is what the person is to be told about the last conversation of a run, "" for nothing. It
// is kept by this process alone.
func (l *Leader) TalkNote(run string) string {
	l.talkMu.Lock()
	defer l.talkMu.Unlock()
	return l.notes[run]
}

func (l *Leader) tell(run, why string) {
	l.talkMu.Lock()
	defer l.talkMu.Unlock()
	if why == "" {
		delete(l.notes, run)
		return
	}
	if l.notes == nil {
		l.notes = map[string]string{}
	}
	if said := l.notes[run]; said != "" && said != why {
		why = said + " " + why
	}
	l.notes[run] = why
}

// subject is the step a conversation is about.
type subject struct {
	run      nodes.Run
	node     nodes.Node
	nodes    []nodes.Node
	project  nodes.Project
	executor executors.Executor
	talker   executors.Talker
}

func (l *Leader) subject(ctx context.Context, run, node string) (s subject, err error) {
	silent := map[string]bool{}
	err = l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		if s.run, err = tx.Run(run); err != nil {
			return err
		}
		if s.nodes, err = tx.Nodes(run); err != nil {
			return err
		}
		i := slices.IndexFunc(s.nodes, func(n nodes.Node) bool { return n.ID == node })
		if i < 0 {
			return fmt.Errorf("%w: the run has no such step", nodes.ErrNotFound)
		}
		s.node, s.nodes = s.nodes[i], s.nodes[:i+1]
		for _, n := range s.nodes {
			attempts, err := tx.Attempts(n.ID)
			if err != nil {
				return err
			}
			// One that runs, or whose end nobody knows, may have been answered. What is done was: the
			// node of a carried change has no attempt, and a model answered in the run it came from.
			silent[n.ID] = n.Status != nodes.NodeCompleted && !slices.ContainsFunc(attempts, func(a nodes.Attempt) bool {
				return a.Model != "" || (a.Status != nodes.AttemptFailed && a.Status != nodes.AttemptCancelled)
			})
		}
		s.project, err = tx.Project(s.run.Project)
		return err
	})
	if err != nil {
		return s, err
	}
	models, err := nodes.ModelsOf(s.project.Models)
	if err != nil {
		return s, err
	}
	s.executor = speaker(s, models, silent)
	talker, ok := l.Runtimes[s.executor.Runtime].(executors.Talker)
	if !ok {
		return s, fmt.Errorf("The runtime %s of this stage cannot hold a conversation: choose another model for the stage on the page Flow.", s.executor.Runtime)
	}
	s.talker = talker
	return s, nil
}

// speaker is who answers for a step: its own executor, and for what Reel does itself that of the
// stage that wrote the change. A node no model ever answered on, as with a wrong name or before it
// began, gives way to what the person has chosen now.
func speaker(s subject, models nodes.Models, silent map[string]bool) executors.Executor {
	own := func(n nodes.Node) executors.Executor {
		stage, at := s.run.Route.Stage(n.Stage)
		if !silent[n.ID] || at < 0 {
			return n.Executor
		}
		return models.Executor(s.run.Kind(), n.Stage, stage.Executor)
	}
	if s.node.Executor.Runtime != executors.Reel {
		return own(s.node)
	}
	for _, n := range slices.Backward(s.nodes) {
		if stage, _ := s.run.Route.Stage(n.Stage); stage.Output == artifacts.Change && n.Executor.Runtime != executors.Reel {
			return own(n)
		}
	}
	for _, stage := range s.run.Route.Stages {
		if stage.Output == artifacts.Change {
			return models.Executor(s.run.Kind(), stage.Name, stage.Executor)
		}
	}
	return s.node.Executor
}

// CanDiscuss says why no terminal can be opened about the step, "" when one can.
func (l *Leader) CanDiscuss(ctx context.Context, run, node string) string {
	if !l.swept.Load() {
		return errStarting.Error()
	}
	l.talkMu.Lock()
	// One whose end is being written is no obstacle: the next waits for it.
	open := l.talks[run] != nil && !l.talks[run].quiet
	l.talkMu.Unlock()
	if open {
		return "A conversation about this run is open already, here or in another window. End it there, then try again."
	}
	if _, err := l.subject(ctx, run, node); errors.Is(err, nodes.ErrNotFound) {
		return "The run has no such step. Load the page again."
	} else if err != nil {
		return err.Error()
	}
	return ""
}

// Discuss starts a conversation about a step of a run, under the name its ticket gave it. The run
// is held before anything else is done, which takes a while. ctx bounds the start; the conversation
// lasts until it is closed.
func (l *Leader) Discuss(ctx context.Context, run, node, name string, short bool) (executors.Conversation, error) {
	if !l.swept.Load() {
		return nil, errStarting
	}
	s, err := l.subject(ctx, run, node)
	if err != nil {
		return nil, err
	}
	starting, stop := context.WithCancel(ctx)
	defer stop()
	t := &liveTalk{run: run, node: node, name: name, stop: stop, settled: make(chan struct{})}
	if err := l.afterTheLast(ctx, run); err != nil {
		return nil, err
	}
	// In the way of a stop from before the run is held until the end of the conversation is written.
	onNo := &nodes.Ending{}
	leave, err := l.Engine.Enter(ctx, nodes.Work{Kind: nodes.WorkDialog, Run: run, Ending: onNo})
	if err != nil {
		return nil, err
	}
	talking := false
	defer func() {
		if !talking {
			leave()
		}
	}()
	l.letting.Lock()
	l.talkMu.Lock()
	if l.talks[run] != nil {
		l.talkMu.Unlock()
		l.letting.Unlock()
		return nil, errTalking
	}
	if l.talks == nil {
		l.talks = map[string]*liveTalk{}
	}
	l.talks[run] = t
	// A no ends it as the person would, whether the agent has started or not.
	onNo.With(func() { _ = l.EndTalk(context.Background(), run, name) })
	delete(l.notes, run)
	// A merge that was about to be let go of waits for the end of this conversation instead.
	due := l.releases[run]
	delete(l.releases, run)
	l.talkMu.Unlock()
	l.letting.Unlock()

	// What is written stays true whatever becomes of the page.
	live := context.WithoutCancel(ctx)
	err = l.Engine.Store.Read(live, func(tx nodes.Tx) error {
		r, err := tx.Run(run)
		if err != nil {
			return err
		}
		before, err := nodes.TalkOf(tx, run)
		t.unfinished, t.over = !r.Status.Finished(), before.Holds
		return err
	})
	if err == nil {
		err = l.Engine.TalkStarted(live, run, node, name)
	}
	if err != nil {
		// As in over: room for the next only once what this one took over is handed back.
		defer l.letGo(t)
		if due {
			l.releaseMerge(live, run)
		}
		return nil, err
	}
	l.talkMu.Lock()
	t.live = true
	l.talkMu.Unlock()
	held, err := l.holdMerge(live, run)
	t.held = held || due
	var started *stepTalk
	if err == nil {
		started, err = l.openStep(starting, s, name, short)
	}
	if err != nil {
		l.talkMu.Lock()
		ending := t.ending
		l.talkMu.Unlock()
		how := nodes.TalkFailed
		switch {
		case ending:
			how, err = nodes.TalkDone, errors.New("The conversation was ended before the agent started.")
		case ctx.Err() != nil:
			how = nodes.TalkBroke
		}
		l.forgetOpen(s.project.ID, name)
		l.over(live, t, how, nil)
		return nil, err
	}
	started.t, started.leave, talking = t, leave, true
	l.talkMu.Lock()
	t.talk = started
	ending := t.ending
	l.talkMu.Unlock()
	if ending {
		_ = started.Close(live)
		return nil, errors.New("The conversation was ended before the agent started.")
	}
	return started, nil
}

// afterTheLast waits while the end of the conversation before is being written, for a moment only.
func (l *Leader) afterTheLast(ctx context.Context, run string) error {
	l.talkMu.Lock()
	t := l.talks[run]
	ending := t != nil && t.quiet
	l.talkMu.Unlock()
	if !ending {
		return nil
	}
	select {
	case <-t.settled:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(settlesWithin):
		return errSettling
	}
}

// quiet says that nobody talks any more: the run is free to go where the end lets it.
func (l *Leader) quiet(t *liveTalk) {
	l.talkMu.Lock()
	defer l.talkMu.Unlock()
	t.live, t.quiet = false, true
}

// letGo makes room for the next conversation about the run.
func (l *Leader) letGo(t *liveTalk) {
	l.talkMu.Lock()
	defer l.talkMu.Unlock()
	t.live = false
	if l.talks[t.run] == t {
		delete(l.talks, t.run)
		close(t.settled)
	}
}

// EndTalk is the person's "End the conversation". That it was meant is recorded before the agent is
// stopped, so that it is told apart from a connection that broke. It fails when the run has to stay
// held, and says why.
func (l *Leader) EndTalk(ctx context.Context, run, name string) error {
	l.talkMu.Lock()
	t := l.talks[run]
	if t == nil || t.name != name {
		l.talkMu.Unlock()
		return nil
	}
	t.ending = true
	talk, stop := t.talk, t.stop
	l.talkMu.Unlock()
	if talk == nil {
		stop()
		return nil
	}
	if err := talk.Close(ctx); err != nil {
		return err
	}
	return talk.kept
}

// converse starts a conversation in a copy of the project at the commit, from the repository that
// has it, and removes the copy when nothing was started in it.
func (l *Leader) converse(ctx context.Context, talker executors.Talker, talk executors.Talk, repo, project, commit string) (executors.Conversation, workspace.Tree, error) {
	tree, err := l.Trees.Create(ctx, talk.Attempt, repo, project, commit, nil)
	if err != nil {
		return nil, tree, err
	}
	// Where the project stands is for the person's eyes beside the terminal: nothing waits for it.
	talk.Project = project
	if l.Branch != nil {
		if branch, err := l.Branch(ctx, project); err != nil {
			l.log().Warn("the branch of a project could not be read", "project", project, "error", err)
		} else {
			talk.Branch = branch
		}
	}
	talk.Tree = tree.Path
	started, err := talker.Talk(ctx, talk)
	if err != nil {
		// The tree stays where a process may still work in it: the next start deals with it.
		if !errors.Is(err, workspace.ErrAlive) {
			l.removeDialogTree(context.WithoutCancel(ctx), tree)
		}
		return nil, tree, err
	}
	return started, tree, nil
}

// openStep lays out what the agent of a step is given and starts it.
func (l *Leader) openStep(ctx context.Context, s subject, name string, short bool) (*stepTalk, error) {
	redo, err := l.Engine.Redo(ctx, s.run.ID, s.node.ID)
	if err != nil {
		return nil, err
	}
	given, err := l.briefing(ctx, s, name, redo)
	if err != nil {
		return nil, err
	}
	tools, err := l.homeTools(s.project)
	if err != nil {
		return nil, err
	}
	instruction, err := l.inLanguage(ctx, process.Discuss())
	if err != nil {
		return nil, err
	}
	talk := executors.Talk{
		Attempt: name, Executor: s.executor, Instruction: instruction, Files: given.files, Patch: given.patch,
		Keep: l.keeps(s.project), Tools: tools, Short: short,
	}
	if redo.Why == "" {
		talk.Result = agreementFile
		talk.Check = func(_ context.Context, content []byte) error {
			_, err := nodes.ParseAgreement(content)
			return err
		}
	}
	key := memoryOfTask(s.project.ID, s.run.Task)
	if talk.Keep {
		memory, why := l.recall(key)
		talk.Memory = memory
		l.tell(s.run.ID, why)
		l.noteOpen(s.project.ID, name, key)
	}
	repo := s.project.Path
	if l.Bases != nil {
		if repo, err = l.Bases.Holding(ctx, s.project.Path, s.run.BaseCommit); err != nil {
			return nil, err
		}
	}
	started, tree, err := l.converse(ctx, s.talker, talk, repo, s.project.Path, s.run.BaseCommit)
	if err != nil {
		return nil, err
	}
	return &stepTalk{Conversation: started, leader: l, project: s.project.ID, key: key, keep: talk.Keep, tree: tree, opening: given.says}, nil
}

// stepTalk is a runtime's conversation about a step, with what its end settles.
type stepTalk struct {
	executors.Conversation
	leader  *Leader
	t       *liveTalk
	project string
	key     memorySlot
	keep    bool
	tree    workspace.Tree
	opening []string
	// leave counts the conversation out of the way of a stop.
	leave func()

	mu           sync.Mutex
	closed, told bool
	// kept is why the run stays held after an end the person meant.
	kept error
}

// Opening is what the person is told as the terminal opens.
func (c *stepTalk) Opening() []string { return c.opening }

// Close ends the conversation: the agent is stopped, the end is written and only then, with its
// processes proved gone, the copy removed. None of it ends with ctx.
func (c *stepTalk) Close(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil
	}
	// Also when a process could not be stopped, as with a dialog.
	defer c.leave()
	ctx = context.WithoutCancel(ctx)
	err := c.Conversation.Close(ctx)
	if !c.told {
		c.told = true
		c.end(ctx, err == nil)
	}
	if err != nil {
		// The next start of the daemon cleans up.
		return err
	}
	c.closed = true
	c.leader.removeDialogTree(ctx, c.tree)
	return nil
}

func (c *stepTalk) end(ctx context.Context, stopped bool) {
	l, t := c.leader, c.t
	l.talkMu.Lock()
	ending := t.ending
	l.talkMu.Unlock()
	how, draft := nodes.TalkBroke, []byte(nil)
	var usd float64
	var priced bool
	if stopped {
		result, err := c.Result()
		switch {
		case err == nil && result != nil:
			if text, err := nodes.ParseAgreement(result); err == nil {
				how, draft = nodes.TalkDrafted, []byte(text)
			}
		case ending:
			how = nodes.TalkDone
		}
		usd, priced = c.Cost()
		// Before the run is let go of, so that the next conversation goes on from this one.
		if c.keep {
			memory, err := c.Memory()
			l.tell(t.run, l.store(ctx, c.project, c.key, memory, err))
			l.forgetOpen(c.project, t.name)
		}
	}
	c.kept = l.over(ctx, t, how, draft)
	if stopped {
		l.written(ctx, "what a conversation cost", func(ctx context.Context) error {
			return l.Engine.TalkCost(ctx, t.run, t.node, t.name, usd, priced)
		})
	}
}

// over writes the end of a conversation and lets go of what it held. An end that would let a manual
// run go on in a checkout that has moved is written as held, which keeps the run where it is, and why
// is returned.
func (l *Leader) over(ctx context.Context, t *liveTalk, how nodes.TalkEnd, draft []byte) (kept error) {
	meant := how == nodes.TalkDone || how == nodes.TalkFailed
	if meant {
		if err := l.standsToGoOn(ctx, t.run); err != nil {
			why := strings.TrimPrefix(err.Error(), nodes.ErrRefused.Error()+": ")
			kept = fmt.Errorf("%w: the run stays held: %s", nodes.ErrRefused, why)
			l.tell(t.run, "The run stays held: "+why)
			how, meant = nodes.TalkHeld, false
		}
	}
	// Nobody talks from here on, so an end that cannot be written locks nothing.
	l.quiet(t)
	defer l.letGo(t)
	l.written(ctx, "the end of a conversation", func(ctx context.Context) error {
		return l.Engine.TalkEnded(ctx, t.run, t.name, how, draft)
	})
	// One that never began ends no hold but its own.
	if how == nodes.TalkFailed && t.over {
		return kept
	}
	if meant && (t.held || t.unfinished && l.heldByTalk(ctx, t.run)) {
		l.releaseMerge(ctx, t.run)
	}
	return kept
}

// standsToGoOn fails when ending the talk's hold would start the run's next stage in a checkout that
// is no longer where the run began.
func (l *Leader) standsToGoOn(ctx context.Context, run string) error {
	var r nodes.Run
	if err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		r, err = tx.Run(run)
		return err
	}); err != nil {
		return err
	}
	if r.Status != nodes.RunWaiting || r.Need != nodes.NeedDiscussed {
		return nil
	}
	return l.Stands(ctx, run)
}

// written makes a write until it is made or the daemon stops.
func (l *Leader) written(ctx context.Context, what string, write func(context.Context) error) {
	l.mu.Lock()
	life := l.life
	l.mu.Unlock()
	for {
		err := write(ctx)
		if err == nil {
			return
		}
		l.log().Error(what+" could not be written", "error", err)
		if errors.Is(err, nodes.ErrRefused) || errors.Is(err, nodes.ErrNotFound) || life == nil {
			return
		}
		select {
		case <-life.Done():
			return
		case <-time.After(orElse(l.Pause, 5*time.Second)):
		}
	}
}

// holdMerge holds the merge of a finished run that waits for one, and says whether it did: what a
// person held, and what is asked about or over, is left as it is. With an error nobody knows, and the
// conversation must not begin: once it broke off, nothing would keep the merge.
func (l *Leader) holdMerge(ctx context.Context, run string) (bool, error) {
	var due bool
	if err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		r, err := tx.Run(run)
		if err != nil || r.Status != nodes.RunCompleted || r.Reach != reach.Merge {
			return err
		}
		p, err := nodes.PullOf(tx, run)
		due = !p.Held && !p.Ended && !p.Waits()
		return err
	}); err != nil || !due {
		return false, err
	}
	switch err := l.Engine.HoldMerge(ctx, run, nodes.TalkHold); {
	case errors.Is(err, nodes.ErrRefused):
		// A run that sent nothing has no merge to hold.
		l.log().Info("no merge is held for a conversation", "run", run, "error", err)
		return false, nil
	case err != nil:
		return false, err
	}
	return true, nil
}

func (l *Leader) heldByTalk(ctx context.Context, run string) (held bool) {
	if err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		held, err = nodes.HeldByTalk(tx, run)
		return err
	}); err != nil {
		l.log().Error("the merge of a run cannot be read", "run", run, "error", err)
	}
	return held
}

// releaseMerge lets go of a merge a conversation held, once the wait it cut short is written as
// ended: then it begins anew, as after "Check again".
func (l *Leader) releaseMerge(ctx context.Context, run string) {
	l.talkMu.Lock()
	if l.releases == nil {
		l.releases = map[string]bool{}
	}
	l.releases[run] = true
	l.talkMu.Unlock()
	l.release(ctx)
}

// release looks at the holds that are to be let go. The loop of merges calls it at each turn: it is
// that loop that ends a wait that was held.
func (l *Leader) release(ctx context.Context) {
	l.talkMu.Lock()
	var runs []string
	for run := range l.releases {
		runs = append(runs, run)
	}
	l.talkMu.Unlock()
	for _, run := range runs {
		l.releaseOne(ctx, run)
	}
}

// releaseOne holds letting, so that no conversation begins between the look and the word.
func (l *Leader) releaseOne(ctx context.Context, run string) {
	l.letting.Lock()
	defer l.letting.Unlock()
	l.talkMu.Lock()
	due := l.releases[run]
	l.talkMu.Unlock()
	if !due {
		return
	}
	var p nodes.PullStanding
	var ours bool
	if err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		if p, err = nodes.PullOf(tx, run); err != nil {
			return err
		}
		ours, err = nodes.HeldByTalk(tx, run)
		return err
	}); err != nil {
		l.log().Error("the merge of a run cannot be read", "run", run, "error", err)
		return
	}
	if p.Held && !p.Ended {
		return
	}
	if p.Ended && p.Left && ours {
		if err := l.Engine.LetGo(context.WithoutCancel(ctx), run, p.End); err != nil {
			if !errors.Is(err, nodes.ErrRefused) {
				// The next turn of the merges tries again.
				l.log().Error("a merge held for a conversation cannot be let go of", "run", run, "error", err)
				return
			}
			l.log().Info("a pull request held for a conversation is left open", "run", run, "error", err)
			l.tell(run, "The pull request stays open: "+strings.TrimPrefix(err.Error(), nodes.ErrRefused.Error()+": "))
		}
	}
	l.talkMu.Lock()
	delete(l.releases, run)
	l.talkMu.Unlock()
}

// given is what the agent of a step is handed.
type given struct {
	files []executors.File
	// patch is the change to lay on the copy, nil for none.
	patch []byte
	// says is what the person is told as the terminal opens.
	says []string
	// out names what was left out for holding a key.
	out []string
}

func (g *given) add(name, what string, content []byte) {
	switch {
	case len(content) == 0:
	case len(artifacts.FindSecrets(content)) > 0:
		g.out = append(g.out, what)
	default:
		g.files = append(g.files, executors.File{Name: name, Content: content})
	}
}

// briefing gathers the records of a step: files, never a retelling. A file with a key is left out and
// that is said; the journal is given with its keys blotted out.
func (l *Leader) briefing(ctx context.Context, s subject, name string, redo nodes.Redo) (g given, err error) {
	var inputs, made, agreements []artifacts.Envelope
	var events []journal.Event
	var draft, draftStage string
	var started bool
	err = l.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		for _, id := range s.node.Inputs {
			a, err := tx.Artifact(id)
			if err != nil {
				return err
			}
			inputs = append(inputs, a)
		}
		// The change as of the step is the last one written up to it.
		for _, n := range s.nodes {
			if n.Output == "" {
				continue
			}
			a, err := tx.Artifact(n.Output)
			if err != nil {
				return err
			}
			if a.Kind == artifacts.Change || a.Kind == artifacts.Knowledge {
				made = append(made, a)
			}
		}
		attempts, err := tx.Attempts(s.node.ID)
		if err != nil {
			return err
		}
		started = len(attempts) > 0
		all, err := tx.RunEvents(nodes.EventFilter{Run: s.run.ID})
		if err != nil {
			return err
		}
		events = slices.DeleteFunc(all, func(e journal.Event) bool { return e.Node != s.node.ID })
		events = events[max(0, len(events)-journalShown):]
		agreed, err := nodes.AgreementsOf(tx, s.run.ID)
		if err != nil {
			return err
		}
		for _, one := range agreed {
			if one.Stage != s.node.Stage {
				continue
			}
			a, err := tx.Artifact(one.Artifact)
			if err != nil {
				return err
			}
			agreements = append(agreements, a)
		}
		// What was accepted on the page is an agreement of the person about the verification too.
		if stage, _ := s.run.Route.Stage(s.node.Stage); stage.Output == artifacts.Verification {
			pressed, err := nodes.AcceptedOf(tx, s.run)
			if err != nil {
				return err
			}
			for _, p := range pressed {
				a, err := tx.Artifact(p.Artifact)
				if err != nil {
					return err
				}
				agreements = append(agreements, a)
			}
		}
		t, err := nodes.TalkOf(tx, s.run.ID)
		if err != nil || t.Draft == "" {
			return err
		}
		n, err := tx.Node(t.DraftNode)
		draft, draftStage = t.Draft, n.Stage
		return err
	})
	if err != nil {
		return g, err
	}
	content := func(digest string) ([]byte, error) { return l.Engine.Content.Get(ctx, digest) }

	var read []executors.Input
	for i, a := range inputs {
		b, err := content(a.Digest)
		if err != nil {
			return g, err
		}
		read = append(read, executors.Input{Kind: a.Kind, Content: b})
		g.add(fmt.Sprintf("%02d-given-%s.md", i+1, a.Kind), "the "+string(a.Kind)+" the stage was given", b)
	}
	if s.node.Output != "" {
		var a artifacts.Envelope
		if err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
			a, err = tx.Artifact(s.node.Output)
			return err
		}); err != nil {
			return g, err
		}
		b, err := content(a.Digest)
		if err != nil {
			return g, err
		}
		g.add(fmt.Sprintf("40-wrote-%s.md", a.Kind), "the "+string(a.Kind)+" the stage wrote", b)
	}
	var without []string
	// What Reel does itself has no instruction and is told nothing.
	if s.node.Executor.Runtime != executors.Reel {
		if told, err := l.Engine.Instruction(ctx, s.node.ID); err == nil {
			g.add("50-instruction.md", "the instruction of the stage", told)
		} else {
			without = append(without, "the instruction of the stage")
			l.log().Warn("a conversation goes without an instruction", "node", s.node.ID, "error", err)
		}
		if told, err := l.Engine.Knowledge(ctx, s.run.ID, s.node.Stage, read); err == nil {
			g.add("60-knowledge.md", "the project's knowledge", told.Text)
		} else {
			without = append(without, "the project's knowledge")
			l.log().Warn("a conversation goes without the knowledge", "node", s.node.ID, "error", err)
		}
	}
	var journalled strings.Builder
	for _, e := range events {
		fmt.Fprintf(&journalled, "%s %s by %s %s\n", e.OccurredAt.UTC().Format(time.RFC3339), e.Type, e.Actor, e.Reason)
	}
	g.add("70-journal.md", "the journal of the stage", artifacts.Redact([]byte(journalled.String())))
	for i, a := range agreements {
		b, err := content(a.Digest)
		if err != nil {
			return g, err
		}
		g.add(fmt.Sprintf("80-agreed-%d.md", i+1), "an earlier agreement", b)
	}
	if draft != "" {
		b, err := content(draft)
		if err != nil {
			return g, err
		}
		g.add("81-waiting-agreement.md", "the agreement that waits", b)
	}

	code, err := l.code(ctx, s, name, started, made, read, &g)
	if err != nil {
		return g, err
	}
	var about strings.Builder
	fmt.Fprintf(&about, "This conversation is about the stage %q of the run of task %s.\nThe stage is %s. The run is %s", s.node.Stage, s.run.Task, s.node.Status, s.run.Status)
	if s.run.Need != nodes.NeedNothing {
		fmt.Fprintf(&about, ", waiting: %s", s.run.Need)
	}
	about.WriteString(".\n\n")
	if redo.Why == "" {
		about.WriteString("The stage can be run again with what the two of you agree on.")
		if redo.Stops {
			about.WriteString(" It is at work, and is stopped first.")
		}
		if len(redo.Then) > 0 {
			fmt.Fprintf(&about, " These stages then run again: %s.", strings.Join(redo.Then, ", "))
		}
	} else {
		fmt.Fprintf(&about, "The stage cannot be run again from here: %s. Answer the questions.", redo.Why)
	}
	if draft != "" {
		fmt.Fprintf(&about, "\nAn agreement about the stage %q waits for the person's yes.", draftStage)
	}
	fmt.Fprintf(&about, "\n\n%s\n", code)
	if len(without) > 0 {
		fmt.Fprintf(&about, "\nReel could not give you %s.\n", strings.Join(without, " and "))
	}
	if len(g.out) > 0 {
		fmt.Fprintf(&about, "\nLeft out, since it holds what looks like a secret: %s.\n", strings.Join(g.out, ", "))
	}
	g.files = slices.Insert(g.files, 0, executors.File{Name: "00-about.md", Content: []byte(about.String())})
	return g, nil
}

// code sets the change that the copy is to hold and says which code that is. A stage at work or
// stopped has its files as they are now; any other step the change as of it.
func (l *Leader) code(ctx context.Context, s subject, name string, started bool, made []artifacts.Envelope, inputs []executors.Input, g *given) (string, error) {
	var last nodes.Node
	if err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		all, err := tx.Nodes(s.run.ID)
		if err == nil {
			last = all[len(all)-1]
		}
		return err
	}); err != nil {
		return "", err
	}
	if started && s.node.Output == "" && s.node.ID == last.ID && !s.run.Status.Finished() {
		// Under the conversation's name: taking the snapshot stops every process under the name.
		patch, err := s.talker.Unfinished(ctx, executors.Request{Attempt: name, Tree: s.run.Tree, BaseCommit: s.run.BaseCommit})
		at := l.Engine.Now().Format("15:04 on 2 January")
		switch {
		case err != nil:
			l.log().Warn("the unfinished files of a stage cannot be taken", "run", s.run.ID, "error", err)
			why := "The code is without the unfinished change of the stage, which could not be taken: " + string(artifacts.Redact([]byte(short(err))))
			g.says = append(g.says, why)
			return why, nil
		case len(artifacts.FindSecrets(patch)) > 0:
			why := "The code is without the unfinished change of the stage: it holds what looks like a secret."
			g.says = append(g.says, why)
			return why, nil
		case len(patch) == 0:
			why := "The stage had changed no file at " + at + ". The code does not follow what happens after."
			g.says = append(g.says, why)
			return why, nil
		}
		g.patch = patch
		says := "The code holds the unfinished change as it stood at " + at + ". It does not follow what happens after."
		g.says = append(g.says, says)
		return says, nil
	}
	var patch []byte
	if len(made) > 0 {
		b, err := l.Engine.Content.Get(ctx, made[len(made)-1].Digest)
		if err != nil {
			return "", err
		}
		change, err := artifacts.ParseChange(b)
		if err != nil {
			return "", err
		}
		patch = []byte(change.Patch)
	} else {
		// A run that replaced another reads its change from what it was given.
		for _, in := range inputs {
			if in.Kind != artifacts.Change {
				continue
			}
			change, err := artifacts.ParseChange(in.Content)
			if err != nil {
				return "", err
			}
			patch = []byte(change.Patch)
		}
	}
	switch {
	case len(patch) == 0:
		return "The code is that of the run's base commit: nothing was changed up to this stage.", nil
	case len(artifacts.FindSecrets(patch)) > 0:
		return "The code is without the change: it holds what looks like a secret.", nil
	}
	g.patch = patch
	return "The code holds the change as of this stage.", nil
}

// short is the first line of an error, of a length a person reads.
func short(err error) string {
	first, _, _ := strings.Cut(err.Error(), "\n")
	if len(first) > 300 {
		first = strings.ToValidUTF8(first[:300], "") + "…"
	}
	return first
}
