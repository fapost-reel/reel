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

// MayNameBreakage is the verification of a run of the project that waits at a red check, for which a
// task of the breakage may be filed, and the stop it is: the node that gave it and the number of the
// wait. Only a person files one.
func (e *Engine) MayNameBreakage(ctx context.Context, project, run string) (node string, stop int64, content []byte, err error) {
	if byAgent(ctx) {
		return "", 0, nil, fmt.Errorf("%w: only a person files the task of a breakage, on Reel's page", ErrRefused)
	}
	err = e.Store.Read(ctx, func(tx Tx) error {
		c := &change{Tx: tx, ctx: ctx, content: e.Content}
		r, n, err := e.stuckAt(c, run)
		if err != nil {
			return err
		}
		if r.Project != project {
			return fmt.Errorf("%w: the run %s is of another project", ErrNotFound, run)
		}
		a, err := c.Artifact(n.Output)
		if err != nil {
			return err
		}
		if node, stop, err = StoppedAt(tx, r); err != nil {
			return err
		}
		content, err = c.content.Get(ctx, a.Digest)
		return err
	})
	return node, stop, content, err
}

// NameBreakage writes down that task mends what holds the run at the stop the person saw, and refuses
// where the run stands at another one.
func (e *Engine) NameBreakage(ctx context.Context, run, node string, stop int64, task string) error {
	if byAgent(ctx) {
		return fmt.Errorf("%w: only a person says which task mends a breakage", ErrRefused)
	}
	return e.write(ctx, journal.Person, func(c *change) error {
		r, n, err := e.stuckAt(c, run)
		if err != nil {
			return err
		}
		if at, now, err := StoppedAt(c, r); err != nil {
			return err
		} else if at != node || now != stop {
			return fmt.Errorf("%w: the run has moved on since the task was filled in", ErrRefused)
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
