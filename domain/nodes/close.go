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

// The two ways the closing of a task whose run was merged ends, and before them, of a run a person
// started, that Reel is to close it.
const (
	TaskToClose  = "task.to_close"
	TaskClosed   = "task.closed"
	TaskLeftOpen = "task.left_open"
)

// unclosed reports whether the task of a run may still be closed: a run which was merged and has not
// said how its task ended, of the autopilot when Reel ran its verification. A run a person started
// counts only when its merge said that its task is to be closed: one merged before this version did
// not, and is never touched, for the person may have closed its task in Jig.
func unclosed(tx Tx, r Run) (bool, error) {
	mark := TaskToClose
	if r.Mode.Autopilot() {
		if !checked(r) {
			return false, nil
		}
		mark = PullMerged
	}
	said, err := tx.RunEvents(EventFilter{Run: r.ID, Types: []string{mark, TaskClosed, TaskLeftOpen}})
	return len(said) == 1 && said[0].Type == mark, err
}

// checked reports whether the route of a run has a stage whose checks Reel runs.
func checked(r Run) bool {
	return slices.ContainsFunc(r.Route.Stages, func(s process.Stage) bool { return s.Checks })
}

// Unclosed are the runs whose task may still be closed.
func (e *Engine) Unclosed(ctx context.Context) (out []string, err error) {
	err = e.Store.Read(ctx, func(tx Tx) error {
		runs, err := connectedRuns(tx, RunFilter{Status: RunCompleted})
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
	// later says that the task has had a run since, returned that the person gave it back for one.
	later, returned bool

	report artifacts.Envelope
	// files is the run's last event of the writing of its review files.
	files journal.Event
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
		// A no to the project holds what waits, and so do its files changed by a check: nothing is
		// written, and it is asked again at the next turn.
		if p.Tampered != "" || p.Trust.Allows() != nil {
			f.open = false
			return nil
		}
		f.root = p.Path
		runs, err := tx.Runs(RunFilter{Project: f.run.Project, Task: f.run.Task})
		if err != nil {
			return err
		}
		last, err := LastCounted(tx, runs)
		if err != nil {
			return err
		}
		f.later = last.ID != run
		// A resolution that is still under way may end having sent nothing: this is asked again then.
		if f.later && !last.Status.Finished() {
			resolves, err := Resolves(tx, last)
			f.open = !resolves
			if err != nil || resolves {
				return err
			}
		}
		if f.returned, err = (&change{Tx: tx}).returned(runs); err != nil {
			return err
		}
		if f.files, err = saidLast(tx, run); err != nil {
			return err
		}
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
	case f.returned:
		left = "the task was given back to the autopilot"
	case !checked(f.run):
		left = "Reel did not run the checks of this run"
	case f.report.ID == "" && !f.run.Route.NoKnowledge:
		left = "the run wrote no knowledge report"
	}
	if left == "" {
		if left, err = e.unsigned(ctx, f); err != nil {
			return err
		}
	}
	decision := ""
	if left == "" {
		decision = "the notes of a release were written again, with no knowledge to decide on"
		if f.report.ID != "" {
			if decision, err = e.knowledgeDecision(ctx, f.report); err != nil {
				return err
			}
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

// unsigned says why the merged run's task stays open for want of a review, "" when nothing does. A
// receipt in the folder may be of an earlier review, so a run that read its change closes its task
// only on the receipt of its own reading, written once more if need be. A hotfix has no review in
// Jig's route; any other T2, T3 or T4 whose run had no reader is a person's.
func (e *Engine) unsigned(ctx context.Context, f closeFacts) (string, error) {
	files, err := e.Tasks.Read(f.root, f.run.Task)
	switch {
	// Also a task whose brief alone is gone: without it nobody knows what its route asks.
	case errors.Is(err, ErrNotFound):
		return "the task is not there", nil
	case err != nil:
		return "", err
	case files.Depth == process.Hotfix && files.Class != process.T3 && files.Class != process.T4:
		return "", nil
	}
	if !slices.ContainsFunc(f.run.Route.Stages, func(s process.Stage) bool { return s.Output == artifacts.Review }) {
		if files.Class == process.T2 || files.Class == process.T3 || files.Class == process.T4 {
			return "the run read the change with no reviewer, which Jig asks of a " + string(files.Class), nil
		}
		return "", nil
	}
	facts, err := e.reviewFacts(ctx, f.run.ID)
	if err != nil || facts.signedOwn() {
		return "", err
	}
	e.writeReview(ctx, f.run.ID, true)
	switch facts, err = e.reviewFacts(ctx, f.run.ID); {
	case err != nil || facts.signedOwn():
		return "", err
	case facts.said.Type == ReviewNotWritten:
		return facts.said.Reason, nil
	}
	return "the receipt of this run's review is not in the task's folder", nil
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
	var pruned Pruned
	working, err := e.working(ctx, f.run.Project)
	if err == nil {
		pruned, err = e.Tasks.Prune(f.root, false, nil, working)
	}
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
