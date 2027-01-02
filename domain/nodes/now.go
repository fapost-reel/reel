package nodes

import (
	"context"
	"fmt"
	"strings"

	"github.com/fapost-reel/reel/domain/reach"
)

// "Run now" is a run of the autopilot that a press begins. It passes over three of the autopilot's own
// rules: the places of the project and the machine, that an answered run goes first, and that a task is
// taken once. What else holds the autopilot off holds the press, which is told so: it suspends nothing,
// lifts nothing and is no try of a suspension.

// Goes is how the autopilot of a project goes: its mode, then the level. A press names what it was shown,
// since together they say whether the work is merged with nobody asked.
func (p Project) Goes() string {
	level := p.Reach
	if !level.Valid() {
		level = reach.Fallback
	}
	return string(p.Autopilot) + " " + string(level)
}

// MayStartNow says of each task, in their order, why "Run now" would be refused, nil where nothing is known to
// hold it; "" is one that is not made yet. seen is the Goes that was shown. It asks the database and the queue alone.
func (e *Engine) MayStartNow(ctx context.Context, project, seen string, tasks ...string) ([]error, error) {
	out := make([]error, len(tasks))
	if err := e.Store.Read(ctx, func(tx Tx) error {
		p, err := tx.Project(project)
		if err != nil {
			return err
		}
		for i, task := range tasks {
			out[i] = mayGoNow(tx, p, task, seen)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	q, err := e.Queue(ctx, project)
	if err != nil {
		return nil, fmt.Errorf("the queue cannot be read: %w", err)
	}
	for i, task := range tasks {
		if out[i] == nil {
			out[i] = q.heldNow(task)
		}
	}
	return out, nil
}

// MayCopy says why no run by hand of the task may be started beside what Reel has of it.
func (e *Engine) MayCopy(ctx context.Context, project, task string) error {
	return e.Store.Read(ctx, func(tx Tx) error { return noRunOf(tx, project, task) })
}

// mayGoNow is what the database holds against "Run now".
func mayGoNow(tx Tx, p Project, task, seen string) error {
	switch {
	case p.Autopilot == Off:
		return fmt.Errorf("%w: the autopilot of the project is off", ErrRefused)
	case p.Suspended != "":
		return fmt.Errorf("%w: the autopilot is suspended: %s", ErrRefused, p.Suspended)
	case p.Goes() != seen:
		return fmt.Errorf("%w: the autopilot was changed since this was shown: look again, then press", ErrRefused)
	}
	// One that is not made yet has nothing, and no name in a filter would be that of every task.
	if task == "" {
		return nil
	}
	if err := noRunOf(tx, p.ID, task); err != nil {
		return err
	}
	return noPullLed(tx, p.ID, task)
}

// heldNow is what the queue holds against "Run now". A task that is not queued waits for nothing.
func (q Queue) heldNow(task string) error {
	for _, alone := range q.Alone {
		if alone != task {
			return fmt.Errorf("%w: %s is a hotfix and runs alone", ErrRefused, alone)
		}
	}
	for _, i := range q.Items {
		if i.ID != task {
			continue
		}
		hold, why := i.Hold, i.Why
		// That it had a run stands over what it waits for, and is nothing to a press.
		if hold == HoldHadRun {
			hold, why = Waiting(i.Waits)
		}
		if hold != "" {
			return fmt.Errorf("%w: %s", ErrRefused, strings.Replace(why, "task:", "", 1))
		}
	}
	return nil
}

// noRunOf refuses a task with an unfinished run.
func noRunOf(tx Tx, project, task string) error {
	runs, err := tx.Runs(RunFilter{Project: project, Task: task})
	if err != nil {
		return err
	}
	for _, r := range runs {
		if !r.Status.Finished() {
			return fmt.Errorf("%w: %s has a run that is not finished: answer it or cancel it first", ErrRefused, task)
		}
	}
	return nil
}

// noPullLed refuses a task while Reel leads the pull request of an earlier run to its merge, or means to look at it
// again: another run of the autopilot would be merged beside it. One that a person left open holds nothing.
func noPullLed(tx Tx, project, task string) error {
	runs, err := tx.Runs(RunFilter{Project: project, Task: task, Status: RunCompleted, Reach: reach.Merge})
	if err != nil {
		return err
	}
	for _, r := range runs {
		p, err := PullOf(tx, r.ID)
		if err != nil {
			return err
		}
		left, _, err := LeftPullOf(tx, r, p)
		if err != nil {
			return err
		}
		if !p.Sent || p.Ended && left.Looks.IsZero() {
			continue
		}
		at, err := pullOpened(tx, r.ID)
		if err != nil {
			return err
		}
		if at != "" {
			at = ": " + at
		}
		return fmt.Errorf("%w: an earlier run of %s still has a pull request to merge%s", ErrRefused, task, at)
	}
	return nil
}

// QueueAgain puts a task that is there into the queue, and gives it back to the autopilot where it had a run.
// Only a person does. One that is queued keeps its place, so a second press finishes what a first one began.
func (e *Engine) QueueAgain(ctx context.Context, project, task string) error {
	if byAgent(ctx) {
		return fmt.Errorf("%w: only a person queues a task again, on Reel's page", ErrRefused)
	}
	p, err := e.project(ctx, project)
	if err != nil {
		return err
	}
	if err := e.Tasks.MayStartAside(p.Path, task); err != nil {
		return err
	}
	queue, err := e.Tasks.Queue(p.Path)
	if err != nil {
		return fmt.Errorf("the queue cannot be read: %w", err)
	}
	if _, _, err := e.SyncTask(ctx, project, task); err != nil {
		return err
	}
	if err := e.ReturnToAutopilot(ctx, project, task, ""); err != nil {
		return err
	}
	for _, i := range queue.Items {
		if i.ID == task {
			return nil
		}
	}
	return e.Enqueue(ctx, project, task, NoPriority)
}
