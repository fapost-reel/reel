package nodes

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/process"
)

// A small fix is a manual run, so a person decides for it, that works in a tree of Reel's own and
// not in the checkout. It takes no slot. So is the run of a breakage and one that is started in a copy.
// "Run now" starts in such a tree too, and is a run of the autopilot.

// preparedKind is what a run is for which something was prepared.
type preparedKind int

const (
	kindFix preparedKind = iota
	// kindBreakage mends what holds another run, kindCopy is any run by hand begun in a copy: each is in
	// a tree of its own and no small fix.
	kindBreakage
	kindCopy
	// kindNow is a run of the autopilot that a press began, past its places.
	kindNow
	kindRelease
)

// Prepared is what the run of a fix is started with that is chosen before anything is made for it,
// so that the forge is not asked once the task's folder is there.
type Prepared struct {
	id, task, base string
	names          names
	// release is what the run of a release is told, nil for a fix.
	release []byte
	// previous is the run of a release this one takes the place of, "" for none.
	previous string
	// asked are the questions previous waits with, where its rules are corrected before any notes are
	// written, "" where its notes are written again.
	asked string
	kind  preparedKind
}

// PrepareFix chooses the id and the branch names of the run of a fix of the task, which may not be
// made yet. It runs git and may ask the forge.
func (e *Engine) PrepareFix(ctx context.Context, project, task, base string) (Prepared, error) {
	return e.prepare(ctx, project, task, base, process.T0)
}

// PrepareBreakage is PrepareFix for the run of a task that mends what holds another run: it has no
// class yet, which the run judges.
func (e *Engine) PrepareBreakage(ctx context.Context, project, task, base string) (Prepared, error) {
	chosen, err := e.prepare(ctx, project, task, base, "")
	chosen.kind = kindBreakage
	return chosen, err
}

// PrepareAside is PrepareFix for a run of any task in a copy: one by hand or, with now, one of the
// autopilot.
func (e *Engine) PrepareAside(ctx context.Context, project, base string, task NewTask, now bool) (Prepared, error) {
	chosen, err := e.prepare(ctx, project, task.ID, base, task.Class)
	chosen.kind = kindCopy
	if now {
		chosen.kind = kindNow
	}
	return chosen, err
}

// prepare chooses the names of a run in a tree of Reel's own along the route of a class.
func (e *Engine) prepare(ctx context.Context, project, task, base string, class process.Class) (Prepared, error) {
	p, err := e.project(ctx, project)
	if err != nil {
		return Prepared{}, err
	}
	proc, err := e.Source.Process(ctx, p.Path, base)
	if errors.Is(err, process.ErrInvalid) {
		return Prepared{}, fmt.Errorf("%w: %w", ErrRefused, err)
	} else if err != nil {
		return Prepared{}, err
	}
	id, branches, err := e.naming(ctx, p, proc, class, task, base)
	if err != nil {
		return Prepared{}, err
	}
	return Prepared{id: id, task: task, base: base, names: branches}, nil
}

// StartFix starts the run that was prepared, of a fix or any other kind, in the tree made for it. begun.Level
// is the level of the project the base was chosen for: under another one the start is refused.
func (e *Engine) StartFix(ctx context.Context, project, task string, chosen Prepared, tree string, begun Begun) (Run, error) {
	if task != chosen.task {
		return Run{}, fmt.Errorf("%w: what was prepared is of another task", ErrRefused)
	}
	p, err := e.project(ctx, project)
	if err != nil {
		return Run{}, err
	}
	if err := e.Drivable(ctx, p.Path); err != nil {
		return Run{}, err
	}
	return e.start(ctx, project, task, chosen.base, tree, []Begun{begun}, &chosen, func(c *change, p Project) (Mode, error) {
		what, again := "a small fix", "the fix was being prepared: start it again as existing"
		switch chosen.kind {
		case kindBreakage:
			what, again = "the task of a breakage", "it was being prepared: add the task to the queue"
		case kindCopy, kindNow:
			what, again = "a run in a copy", "the copy was being made: start it again"
		}
		// It says itself what has changed since it was shown.
		if chosen.kind == kindNow {
			if err := mayGoNow(c, p, task, begun.Seen); err != nil {
				return "", err
			}
		}
		switch {
		case !filepath.IsAbs(tree) || filepath.Clean(tree) == p.Path:
			return "", fmt.Errorf("%w: %s needs a tree of its own", ErrRefused, what)
		case p.Reach != begun.Level:
			return "", fmt.Errorf("%w: %w while %s", ErrRefused, ErrLevelMoved, again)
		case chosen.kind == kindNow:
			return Mode(p.Autopilot), nil
		case chosen.kind == kindCopy:
			return Manual, noRunOf(c, project, task)
		}
		return Manual, nil
	})
}

// CreateFix creates the task of a fix and notes that a tool made it, so that one whose run did not
// start can be started as existing. It is never queued.
func (e *Engine) CreateFix(ctx context.Context, project string, task NewTask) error {
	err := e.CreateTask(ctx, project, task)
	if err != nil && !errors.Is(err, ErrTaskSaved) {
		return err
	}
	noted := e.write(ctx, journal.Person, func(c *change) error {
		return c.event(journal.Scope{Project: project, Task: task.ID}, taskFiled, "")
	})
	// The folder is made by now: whatever fails after it leaves a saved task, as FileTasks says.
	if noted != nil && err == nil {
		return fmt.Errorf("%w: %w", ErrTaskSaved, noted)
	}
	return errors.Join(err, noted)
}

// Unqueued says why a task is not one a tool made and did not queue: only such a one is taken up
// again as existing, a fix's too.
func (e *Engine) Unqueued(ctx context.Context, project, task string) error {
	p, err := e.project(ctx, project)
	if err != nil {
		return err
	}
	queue, err := e.Tasks.Queue(p.Path)
	if err != nil {
		return fmt.Errorf("the queue cannot be read: %w", err)
	}
	queued := map[string]bool{}
	for _, item := range queue.Items {
		queued[item.ID] = true
	}
	return e.leftOut(ctx, project, p.Path, task, queued, false)
}

// Replaces is p for a run that writes the notes of the run previous again, or with asked, the questions
// previous waits with (RulesCorrectable), for one that goes the whole route with corrected rules.
func (p Prepared) Replaces(previous, asked string) Prepared {
	p.previous, p.asked = previous, asked
	return p
}
