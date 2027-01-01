package nodes

import (
	"context"
	"fmt"
	"slices"

	"github.com/fapost-reel/reel/domain/journal"
)

// A run that waits at a red check of what its change does not touch is mended by a task of its own,
// which a person files from the run's page. The run remembers which task, so that its page can say
// what it waits for. The link gates nothing: the run may be continued whatever became of the task,
// since the fault may have been mended another way.

// breakageDecision is a person's word of which task mends what holds a run. Its choice is the
// task's id, and the newest one holds.
const breakageDecision = "breakage"

// BreakageAt is what the form of a breakage's task was filled in for: the stop of a run, and what the
// run said of a task then.
type BreakageAt struct {
	Run, Node string
	// Stop is the number of the wait.
	Stop int64
	// Mending is the task named for the run then, "" for none, and Merged says that it was merged already.
	Mending string
	Merged  bool
}

// MayNameBreakage is the verification of a run of the project that waits at a red check, for which a
// task of the breakage may be filed, and what a form filled in now is for. None is while a task named
// at this verification is under way. Only a person files one.
func (e *Engine) MayNameBreakage(ctx context.Context, project, run string) (at BreakageAt, content []byte, err error) {
	if byAgent(ctx) {
		return at, nil, fmt.Errorf("%w: only a person files the task of a breakage, on Reel's page", ErrRefused)
	}
	err = e.Store.Read(ctx, func(tx Tx) error {
		c := &change{Tx: tx, ctx: ctx, content: e.Content}
		r, n, now, named, err := e.breakageOfStop(c, run)
		if err != nil {
			return err
		}
		if r.Project != project {
			return fmt.Errorf("%w: the run %s is of another project", ErrNotFound, run)
		}
		if err := beingMended(named); err != nil {
			return err
		}
		a, err := c.Artifact(n.Output)
		if err != nil {
			return err
		}
		at = BreakageAt{Run: run, Node: n.ID, Stop: now}
		if named != nil {
			at.Mending, at.Merged = named.Task, named.Merged
		}
		content, err = c.content.Get(ctx, a.Digest)
		return err
	})
	return at, content, err
}

// breakageOfStop is the run that waits at a red check, its verification, the number of the wait and the
// task named for it, nil where none was.
func (e *Engine) breakageOfStop(c *change, run string) (r Run, n Node, stop int64, named *Breakage, err error) {
	if r, n, err = e.stuckAt(c, run); err != nil {
		return
	}
	if _, stop, err = StoppedAt(c, r); err != nil {
		return
	}
	named, err = BreakageOf(c, r, n.ID)
	return
}

// MayFileBreakage refuses the task of a breakage whose form no longer fits what the run says: one that
// waits at another stop, or for a task the form did not see. It writes nothing.
func (e *Engine) MayFileBreakage(ctx context.Context, project string, at BreakageAt) error {
	if byAgent(ctx) {
		return fmt.Errorf("%w: only a person files the task of a breakage, on Reel's page", ErrRefused)
	}
	return e.Store.Read(ctx, func(tx Tx) error {
		r, _, err := e.filedFor(&change{Tx: tx, ctx: ctx, content: e.Content}, at)
		if err == nil && r.Project != project {
			err = fmt.Errorf("%w: the run %s is of another project", ErrNotFound, at.Run)
		}
		return err
	})
}

// filedFor is the run and the verification that a form filled in for at still fits.
func (e *Engine) filedFor(c *change, at BreakageAt) (Run, Node, error) {
	r, n, stop, named, err := e.breakageOfStop(c, at.Run)
	if err != nil {
		return r, n, err
	}
	var task string
	if named != nil {
		task = named.Task
	}
	switch {
	case n.ID != at.Node || stop != at.Stop:
		err = fmt.Errorf("%w: the run has moved on since this form was filled in: open the run and file the task from there", ErrRefused)
	case beingMended(named) != nil:
		err = beingMended(named)
	case task != at.Mending:
		err = fmt.Errorf("%w: the task %s was filed for this red check since this form was filled in: open the run to see how it stands", ErrRefused, task)
	// One that was merged when the form was filled in is known to whoever sends it.
	case named != nil && !named.Earlier && named.Merged && !at.Merged:
		err = fmt.Errorf("%w: the task %s mends this red check and was merged since this form was filled in: open the run that waits and continue it on fresh main", ErrRefused, task)
	}
	return r, n, err
}

// beingMended refuses a second task beside one named at this verification whose run is not finished. The
// task of an earlier one holds nothing: what is red now may be something else.
func beingMended(named *Breakage) error {
	if named == nil || named.Earlier || !named.Open {
		return nil
	}
	return fmt.Errorf("%w: the task %s mends this red check and is under way: follow it from the page of the run that waits", ErrRefused, named.Task)
}

// NameBreakage writes down that task mends what holds the run the form was filled in for, and refuses
// what MayFileBreakage refuses, so that no task takes another's place unseen.
func (e *Engine) NameBreakage(ctx context.Context, at BreakageAt, task string) error {
	if byAgent(ctx) {
		return fmt.Errorf("%w: only a person says which task mends a breakage", ErrRefused)
	}
	return e.write(ctx, journal.Person, func(c *change) error {
		r, n, err := e.filedFor(c, at)
		if err != nil {
			return err
		}
		return c.decide(Decision{Scope: nodeScope(&r, &n), Kind: breakageDecision, Question: "Which task mends the red check?",
			Options: []string{task}, Choice: task})
	})
}

// Breakage is the task a run was said to wait for, as it stands.
type Breakage struct {
	Task string
	// Run is the newest run of the task, "" while it has none.
	Run string
	// Merged says that the pull request of a run of the task is merged, Open that its newest run is not
	// finished.
	Merged, Open bool
	// Earlier says that it was named at an earlier verification of the run: what is red now may be
	// something else.
	Earlier bool
}

// BreakageOf is what a run that waits at the verification node waits for, nil where nobody said.
func BreakageOf(tx Tx, run Run, node string) (*Breakage, error) {
	said, err := tx.Decisions(run.ID)
	if err != nil {
		return nil, err
	}
	var b *Breakage
	for _, d := range slices.Backward(said) {
		if d.Kind == breakageDecision {
			b = &Breakage{Task: d.Choice, Earlier: d.Node != node}
			break
		}
	}
	if b == nil {
		return nil, nil
	}
	b.Run, b.Open, b.Merged, err = standingOf(tx, run.Project, b.Task)
	return b, err
}

// standingOf is how a task filed from a run stands: its newest run, "" while it has none, whether that
// one is not finished, and whether the pull request of any run of the task is merged.
func standingOf(tx Tx, project, task string) (newest string, open, merged bool, err error) {
	runs, err := tx.Runs(RunFilter{Project: project, Task: task})
	if err != nil {
		return "", false, false, err
	}
	for _, r := range runs {
		newest, open = r.ID, !r.Status.Finished()
		_, did, err := eventOf(tx, r.ID, PullMerged)
		if err != nil {
			return "", false, false, err
		}
		merged = merged || did
	}
	return newest, open, merged, nil
}
