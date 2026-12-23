package lead

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/settings"
)

// Taking is what a project's autopilot does on its own: while it is on, the next task of the queue
// gets a tree and a run when a place is free. The queue is a file of Jig's, so a change of it
// leaves no event and is found by looking; the file is never written here.
//
// A mistake here repeats itself and spends tokens with nobody watching. So what only a person can
// mend suspends the autopilot, a start that is refused leaves its task alone for a while, and
// anything else waits a pause.

// taker is what the looks at the queues remember. None of it outlives the daemon.
type taker struct {
	// later is when a project that failed is looked at again, aside when a task whose start was
	// refused is, by project and task.
	later, aside map[string]time.Time
	// read is the process of each project at the base it was last read at.
	read map[string]atBase
	// held is what was last said of a queue nothing can be taken from, by project.
	held map[string]string
}

type atBase struct {
	base string
	proc process.Process
}

// taking looks at the queue of every project, at once and then every QueuePoll, until ctx ends.
func (l *Leader) taking(ctx context.Context) {
	ticker := time.NewTicker(orElse(l.QueuePoll, 5*time.Second))
	defer ticker.Stop()
	t := &taker{later: map[string]time.Time{}, aside: map[string]time.Time{}, read: map[string]atBase{}, held: map[string]string{}}
	for ctx.Err() == nil {
		projects, err := l.inTurn(ctx)
		if err != nil && ctx.Err() == nil {
			l.log().Error("the projects cannot be read", "error", err)
		}
		for _, p := range projects {
			if ctx.Err() != nil {
				return
			}
			if time.Now().Before(t.later[p.ID]) {
				continue
			}
			if err := l.take(ctx, t, p); err != nil && ctx.Err() == nil {
				l.log().Error("the next task cannot be taken", "project", p.Path, "error", err)
				t.later[p.ID] = time.Now().Add(orElse(l.Pause, 30*time.Second))
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// wants reports whether a project's autopilot would take a task now: it is on, nothing suspends it
// and no run that was answered waits for a place, which goes first.
func (l *Leader) wants(ctx context.Context, project string) (p nodes.Project, wants bool, err error) {
	err = l.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		if p, err = tx.Project(project); err != nil {
			return err
		}
		ready, err := tx.Runs(nodes.RunFilter{Project: project, Status: nodes.RunReady})
		wants = p.Autopilot != nodes.Off && p.Suspended == "" && len(ready) == 0
		return err
	})
	return p, wants, err
}

// take starts at most one task of a project. It asks the cheapest first: the database, the queue
// file, git, GitHub, and then makes the tree. An error is one that may pass by itself.
func (l *Leader) take(ctx context.Context, t *taker, project nodes.Project) error {
	p, wants, err := l.wants(ctx, project.ID)
	if err != nil || !wants {
		return err
	}
	queue, err := l.Engine.Tasks.Queue(p.Path)
	if errors.Is(err, nodes.ErrUnreadable) {
		return l.suspend(ctx, p, "The queue of this project cannot be read", err, "Update Reel")
	}
	if err != nil {
		return fmt.Errorf("the queue cannot be read: %w", err)
	}
	var open, held []string
	for _, q := range queue {
		switch {
		case q.Why != "":
			held = append(held, q.ID+": "+q.Why)
		case !time.Now().Before(t.aside[p.ID+"/"+q.ID]):
			open = append(open, q.ID)
		}
	}
	if len(open) > 0 {
		if open, err = l.Engine.Untaken(ctx, p.ID, open); err != nil {
			return err
		}
	}
	if len(open) == 0 {
		l.sayHeld(t, p, held)
		return nil
	}

	if free, err := l.Engine.Room(ctx, p.ID); err != nil || !free {
		return err
	}
	base, err := l.Base(ctx, p.Path)
	if ctx.Err() != nil {
		return nil
	}
	if errors.Is(err, nodes.ErrNotFound) {
		return l.suspend(ctx, p, "There is no commit to start from in "+p.Path, nil, "Commit")
	}
	if err != nil {
		return fmt.Errorf("the commit to start from cannot be had: %w", err)
	}
	proc, err := l.processAt(ctx, t, p, base)
	if errors.Is(err, process.ErrInvalid) {
		return l.suspend(ctx, p, "The process of this project cannot be used", err, mendProcess)
	}
	if err != nil {
		return fmt.Errorf("the process cannot be read: %w", err)
	}
	team, err := l.Engine.Team(ctx, p.ID, base)
	if errors.Is(err, settings.ErrInvalid) {
		return l.suspend(ctx, p, "The team's settings of this project cannot be used", err, mendProcess)
	}
	if err != nil {
		return fmt.Errorf("the team's settings cannot be read: %w", err)
	}
	// What stops every run, whatever its level.
	if err := team.Permits(reach.Commit, ""); err != nil {
		return l.suspend(ctx, p, "The team's settings allow no run", err, mendProcess)
	}

	// The first with a route: the others wait for a process that has one for their class.
	var task string
	var route process.Route
	for _, id := range open {
		at := slices.IndexFunc(queue, func(q nodes.Queued) bool { return q.ID == id })
		if r, ok := proc.Routes[queue[at].Class]; ok {
			task, route = id, r
			break
		}
		held = append(held, id+": there is no route for its class "+string(queue[at].Class))
	}
	if task == "" {
		l.sayHeld(t, p, held)
		return nil
	}
	delete(t.held, p.ID)
	if _, err := team.Branch(task); err != nil {
		return l.suspend(ctx, p, "A run cannot be given a branch", err, mendProcess)
	}
	// Before the first token: whether the work could be sent as far as it is to go.
	if _, at := route.Stage(process.Ship); at >= 0 {
		level := p.Reach
		if err := team.Permits(level, ""); err != nil {
			return l.suspend(ctx, p, "The work could not be sent", err, "Put that right")
		}
		to, _ := reach.Effective(level, level)
		err := l.Outbox.Ready(ctx, p.Path, p.Account, base, to)
		if err == nil {
			err = l.baseAllows(ctx, p, team, level)
		}
		if ctx.Err() != nil {
			return nil
		}
		switch {
		case err == nil:
		case passes(executors.FailureOf(err).Kind):
			return fmt.Errorf("whether the work could be sent is not known: %w", err)
		default:
			return l.suspend(ctx, p, "The work could not be sent", err, "Put that right")
		}
	}
	return l.start(ctx, t, p, task, base, team.Carry)
}

// start makes a tree and the run in it. Making the tree takes a while, so Jig's files are read
// once more, and StartAutopilot asks what the database knows once more in one transaction: whatever
// changed since is refused, and the tree goes.
func (l *Leader) start(ctx context.Context, t *taker, p nodes.Project, task, base string, carry []string) error {
	tree, err := l.Trees.Create(ctx, uuid.NewV7().String(), p.Path, base, carry)
	// A daemon that stops meets no failure: suspend writes nothing then.
	if err != nil {
		return l.suspend(ctx, p, "A tree for "+task+" could not be made", err, "Put that right")
	}
	// On a context of its own: a daemon that stops leaves no tree without a run either.
	remove := func() {
		removing, done := context.WithTimeout(context.WithoutCancel(ctx), finishing)
		defer done()
		if failed := l.Trees.Remove(removing, tree); failed != nil {
			l.log().Error("a tree could not be removed", "tree", tree.Path, "error", failed)
		}
	}
	queue, err := l.Engine.Tasks.Queue(p.Path)
	if err != nil {
		remove()
		return fmt.Errorf("the queue cannot be read: %w", err)
	}
	// Taken up or paused meanwhile: the task is left, and is taken at once when it is free again.
	if !slices.ContainsFunc(queue, func(q nodes.Queued) bool { return q.ID == task && q.Why == "" }) {
		remove()
		return nil
	}
	_, err = l.Engine.StartAutopilot(ctx, p.ID, task, base, tree.Path)
	if err == nil {
		return nil
	}
	remove()
	switch {
	case ctx.Err() != nil, errors.Is(err, nodes.ErrNoSlot):
		return nil
	case errors.Is(err, process.ErrInvalid):
		return l.suspend(ctx, p, "The process of this project cannot be used", err, mendProcess)
	case errors.Is(err, settings.ErrInvalid):
		return l.suspend(ctx, p, "A run cannot be given a branch", err, mendProcess)
	}
	// A switch moved or a run answered in the meantime refuses any task, and says nothing of this one.
	if _, wants, failed := l.wants(ctx, p.ID); failed == nil && !wants {
		return nil
	}
	t.aside[p.ID+"/"+task] = time.Now().Add(orElse(l.Aside, 10*time.Minute))
	if errors.Is(err, nodes.ErrRefused) {
		l.log().Warn("a task cannot be started and is left alone for a while", "project", p.Path, "task", task, "error", err)
		return nil
	}
	return fmt.Errorf("%s cannot be started: %w", task, err)
}

func (l *Leader) processAt(ctx context.Context, t *taker, p nodes.Project, base string) (process.Process, error) {
	if known := t.read[p.ID]; known.base == base {
		return known.proc, nil
	}
	proc, err := l.Engine.Process(ctx, p.ID, base)
	if err == nil {
		t.read[p.ID] = atBase{base, proc}
	}
	return proc, err
}

// suspend suspends a project's autopilot with a reason that says what happened and what to do.
func (l *Leader) suspend(ctx context.Context, p nodes.Project, happened string, cause error, todo string) error {
	if ctx.Err() != nil {
		return nil
	}
	if cause != nil {
		why := cause.Error()
		for _, prefix := range []error{nodes.ErrRefused, nodes.ErrUnreadable, process.ErrInvalid, settings.ErrInvalid} {
			why = strings.ReplaceAll(why, prefix.Error()+": ", "")
		}
		happened += ": " + strings.ReplaceAll(why, "ship: ", "")
	}
	reason := string(artifacts.Redact([]byte(happened + ". " + todo + ", then resume the autopilot.")))
	l.log().Warn("the autopilot is suspended", "project", p.Path, "reason", reason)
	return l.Engine.SuspendAutopilot(ctx, p.ID, reason)
}

// sayHeld logs why nothing of a queue can be taken, once until that changes.
func (l *Leader) sayHeld(t *taker, p nodes.Project, held []string) {
	said := strings.Join(held, "; ")
	if said != t.held[p.ID] && said != "" {
		l.log().Info("nothing of the queue can be taken", "project", p.Path, "held", said)
	}
	t.held[p.ID] = said
}

// mendProcess says where the fix of a process has to be: a run starts from what was last fetched,
// not from what a person has checked out.
const mendProcess = "Put the fix in the default branch of origin and fetch it into this clone (commit it here when there is no origin)"

// passes reports a failure that goes by itself, so that the next try may succeed. Whatever else the
// forge or the setup answers, a kind added later or none at all included, a repeat would meet
// again, all night and with nobody looking.
func passes(kind executors.ErrorKind) bool {
	switch kind {
	case executors.Network, executors.ProviderLimit, executors.Timeout, executors.Cancelled:
		return true
	}
	return false
}
