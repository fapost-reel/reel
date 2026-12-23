package nodes

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/process"
)

// The two ways the closing of a task whose run was merged ends.
const (
	TaskClosed   = "task.closed"
	TaskLeftOpen = "task.left_open"
)

// unclosed reports whether the task of a run may still be closed: an autopilot run whose
// verification Reel ran, which was merged and has not said how its task ended.
func unclosed(tx Tx, r Run) (bool, error) {
	if !r.Mode.Autopilot() || !slices.ContainsFunc(r.Route.Stages, func(s process.Stage) bool { return s.Checks }) {
		return false, nil
	}
	said, err := tx.RunEvents(EventFilter{Run: r.ID, Types: []string{PullMerged, TaskClosed, TaskLeftOpen}})
	return len(said) == 1 && said[0].Type == PullMerged, err
}

// Unclosed are the runs whose task may still be closed.
func (e *Engine) Unclosed(ctx context.Context) (out []string, err error) {
	err = e.Store.Read(ctx, func(tx Tx) error {
		runs, err := tx.Runs(RunFilter{Status: RunCompleted})
		if err != nil {
			return err
		}
		for _, r := range runs {
			open, err := unclosed(tx, r)
			if err != nil {
				return err
			}
			if open {
				out = append(out, r.ID)
			}
		}
		return nil
	})
	return out, err
}

// closeFacts is what the records say before a task is closed.
type closeFacts struct {
	run  Run
	root string
	open bool
	// later says that the task has had a run since.
	later  bool
	report artifacts.Envelope
}

func (e *Engine) closeFacts(ctx context.Context, run string) (f closeFacts, err error) {
	err = e.Store.Read(ctx, func(tx Tx) error {
		if f.run, err = tx.Run(run); err != nil || f.run.Status != RunCompleted {
			return err
		}
		if f.open, err = unclosed(tx, f.run); err != nil || !f.open {
			return err
		}
		p, err := tx.Project(f.run.Project)
		if err != nil {
			return err
		}
		f.root = p.Path
		runs, err := tx.Runs(RunFilter{Project: f.run.Project, Task: f.run.Task})
		if err != nil {
			return err
		}
		f.later = runs[len(runs)-1].ID != run
		made, err := tx.Nodes(run)
		if err != nil {
			return err
		}
		for _, n := range made {
			if n.Output == "" {
				continue
			}
			a, err := tx.Artifact(n.Output)
			if err != nil {
				return err
			}
			if a.Kind == artifacts.Knowledge {
				f.report = a
			}
		}
		return nil
	})
	return f, err
}

// CloseTask closes the task of a run that was merged and takes it out of the queue, or says why it
// stays open. It does so once; an error says that it is to be tried again, and nothing was written.
func (e *Engine) CloseTask(ctx context.Context, run string) error {
	f, err := e.closeFacts(ctx, run)
	if err != nil || !f.open {
		return err
	}
	left := ""
	switch {
	case f.later:
		left = "the task has a later run"
	case f.report.ID == "":
		left = "the run wrote no knowledge report"
	}
	decision := ""
	if left == "" {
		if decision, err = e.knowledgeDecision(ctx, f.report); err != nil {
			return err
		}
		switch err := e.Tasks.Close(f.root, f.run.Task); {
		// A task that is gone stays gone. The error names a path, which the journal does not keep.
		case errors.Is(err, ErrNotFound):
			left = "the task is not there"
		case errors.Is(err, ErrRefused):
			left = err.Error()
		case err != nil:
			return err
		}
	}
	if left != "" {
		return e.once(ctx, run, TaskLeftOpen, left, TaskClosed, TaskLeftOpen)
	}
	if err := e.once(ctx, run, TaskClosed, decision, TaskClosed, TaskLeftOpen); err != nil {
		return err
	}
	return e.pruneClosed(ctx, f)
}

// knowledgeDecision says what consolidation decided, as its report has it.
func (e *Engine) knowledgeDecision(ctx context.Context, report artifacts.Envelope) (string, error) {
	content, err := e.Content.Get(ctx, report.Digest)
	if err != nil {
		return "", err
	}
	made, err := artifacts.ParseChange(content)
	if err != nil {
		return "", err
	}
	what := "unchanged"
	if made.Patch != "" {
		what = "changed"
	}
	return fmt.Sprintf("knowledge %s, report %s", what, report.ID), nil
}

// pruneClosed takes the closed task out of the queue. A prune that fails undoes no close: the
// journal warns, and the next prune takes the line.
func (e *Engine) pruneClosed(ctx context.Context, f closeFacts) error {
	pruned, err := e.Tasks.Prune(f.root, false, nil)
	kind, reason := "queue.pruned", fmt.Sprintf("%d tasks, %d waits", len(pruned.Removed), len(pruned.Met))
	switch {
	case err != nil:
		// The error may name a path of the person's, which the journal does not keep.
		kind, reason = "queue.prune_failed", "the queue could not be written; the next prune takes the task out"
	case len(pruned.Removed)+len(pruned.Met) == 0:
		return nil
	}
	return e.write(ctx, journal.Reel, func(c *change) error {
		return c.event(journal.Scope{Project: f.run.Project, Task: f.run.Task}, kind, reason)
	})
}
