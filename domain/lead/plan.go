package lead

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

const (
	// releaseWaits is why a release waits for a task, releaseDropped why its own task is given up.
	releaseWaits   = "the notes describe it"
	releaseDropped = "the release plan was dropped"
)

// done reports whether nothing is left to be done with a queued task.
func done(i nodes.Queued) bool {
	return i.Finished || i.Hold == nodes.HoldClosed || i.Hold == nodes.HoldGone
}

// isRelease tells a release's task: by the name Jig's planning gives it, or by what the queue says.
func isRelease(i nodes.Queued) bool {
	return strings.HasPrefix(i.ID, releaseTask) || i.Hold == nodes.HoldVersion
}

// choosable reports whether a release may wait for a queued task.
func choosable(i nodes.Queued) bool { return !done(i) && !isRelease(i) }

// releaseTasks are the release tasks of a project that are not over: those in the queue, the first of
// which is the plan; else one a planning made that is outside it, which either left the queue and
// was not given up, or never reached it.
type releaseTasks struct {
	queued     []nodes.Queued
	left, made string
}

func (l *Leader) releaseTasks(ctx context.Context, p nodes.Project, q nodes.Queue) (out releaseTasks, err error) {
	// A release that was merged is over, whatever Jig's files still say of its task: it is no plan,
	// and no drop gives it up.
	shipped := map[string]bool{}
	if err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		runs, err := tx.Runs(nodes.RunFilter{Project: p.ID})
		if err != nil {
			return err
		}
		for _, r := range runs {
			if !r.Release {
				continue
			}
			merged, err := tx.RunEvents(nodes.EventFilter{Run: r.ID, Types: []string{nodes.PullMerged}, Limit: 1})
			if err != nil {
				return err
			}
			shipped[r.Task] = shipped[r.Task] || len(merged) > 0
		}
		return nil
	}); err != nil {
		return out, err
	}
	queued := map[string]bool{}
	for _, i := range q.Items {
		queued[i.ID] = true
		if !done(i) && isRelease(i) && !shipped[i.ID] {
			out.queued = append(out.queued, i)
		}
	}
	if len(out.queued) > 0 {
		return out, nil
	}
	tasks, err := l.Engine.Tasks.List(p.Path)
	if err != nil {
		return out, err
	}
	for _, t := range tasks {
		if !strings.HasPrefix(t.ID, releaseTask) || t.Status != "active" || queued[t.ID] || shipped[t.ID] {
			continue
		}
		planned, was, err := l.Engine.PlannedRelease(ctx, p.ID, t.ID)
		if err != nil {
			return out, err
		}
		// One that is under way or paused is Jig's to finish.
		if !planned || l.Engine.Tasks.Unstarted(p.Path, t.ID) != nil {
			continue
		}
		if was {
			out.left = t.ID
		} else {
			out.made = t.ID
		}
	}
	return out, nil
}

// releaseName is the first name a release planned today may have.
func (l *Leader) releaseName(ctx context.Context, project string) (string, error) {
	day := releaseTask + l.Engine.Now().Format(time.DateOnly)
	for n, id := 2, day; n < 100; n, id = n+1, day+"-"+strconv.Itoa(n) {
		// Whatever else is wrong with it, the filing says.
		err := l.Engine.CheckTask(ctx, project, nodes.NewTask{ID: id, Title: id, Class: process.T2})
		if !errors.Is(err, nodes.ErrTaskExists) {
			return id, nil
		}
	}
	return "", fmt.Errorf("%w: every name of a release of today is taken", nodes.ErrRefused)
}

// planned is the project, its queue and its release tasks as they stand now.
func (l *Leader) planned(ctx context.Context, project string) (p nodes.Project, q nodes.Queue, found releaseTasks, err error) {
	if err = l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		p, err = tx.Project(project)
		return err
	}); err != nil {
		return
	}
	if q, err = l.Engine.Queue(ctx, project); err != nil {
		return
	}
	found, err = l.releaseTasks(ctx, p, q)
	return
}

// chooses refuses a task that a release may not wait for.
func chooses(q nodes.Queue, task string) error {
	if !slices.ContainsFunc(q.Items, func(i nodes.Queued) bool { return i.ID == task && choosable(i) }) {
		return fmt.Errorf("%w: %s is not a task in the queue that a release can wait for, so nothing was changed: reload the page", nodes.ErrRefused, task)
	}
	return nil
}

// PlanRelease files the task of the project's next release, which waits for the chosen ones: a
// person does. There is one plan at a time. A task that an earlier planning made and did not queue
// is queued.
func (l *Leader) PlanRelease(ctx context.Context, project string, chosen []string) error {
	l.planning.Lock()
	defer l.planning.Unlock()
	_, q, found, err := l.planned(ctx, project)
	if err != nil {
		return err
	}
	if already := found.left; already != "" || len(found.queued) > 0 {
		if already == "" {
			already = found.queued[0].ID
		}
		return fmt.Errorf("%w: a release is planned already, as %s: reload the page", nodes.ErrRefused, already)
	}
	entry := nodes.Filed{Priority: nodes.NoPriority, Release: true}
	for n, task := range chosen {
		if slices.Contains(chosen[:n], task) {
			continue
		}
		if err := chooses(q, task); err != nil {
			return err
		}
		entry.After = append(entry.After, nodes.After{Task: task, Reason: releaseWaits})
	}
	if found.made != "" {
		entry.Task, entry.Existing = nodes.NewTask{ID: found.made}, true
	} else {
		id, err := l.releaseName(ctx, project)
		if err != nil {
			return err
		}
		day := strings.TrimPrefix(id, releaseTask)
		entry.Task = nodes.NewTask{ID: id, Title: "Release notes " + day, Class: process.T2,
			Goal: "Write the notes of the release planned on " + l.Engine.Now().Format(time.DateOnly) +
				" from what the default branch holds since the last release, raise the version and release it."}
	}
	return l.Engine.FileTasks(ctx, project, []nodes.Filed{entry})
}

// ChangeRelease has the planned release wait for a queued task, or no longer. The task stays in the
// queue. revision is the queue's as it was read.
func (l *Leader) ChangeRelease(ctx context.Context, project, task string, wait bool, revision int64) error {
	l.planning.Lock()
	defer l.planning.Unlock()
	_, q, found, err := l.planned(ctx, project)
	if err != nil {
		return err
	}
	if len(found.queued) == 0 {
		return fmt.Errorf("%w: no release is planned any more, so nothing was changed: reload the page", nodes.ErrRefused)
	}
	plan := found.queued[0]
	if plan.Run != "" {
		return fmt.Errorf("%w: Reel prepares %s: cancel its run first", nodes.ErrRefused, plan.ID)
	}
	if plan.Started {
		return fmt.Errorf("%w: %s was started in Jig: finish it there", nodes.ErrRefused, plan.ID)
	}
	edit := nodes.QueueChange{Op: "undepend", Ref: plan.ID, On: task, Revision: &revision}
	if wait {
		if err := chooses(q, task); err != nil {
			return err
		}
		edit.Op, edit.Reason = "depend", releaseWaits
	}
	return l.Engine.ChangeQueue(ctx, project, edit)
}

// DropRelease takes the release's task out of the queue and gives it up in Jig. Its folder stays.
// Where an earlier drop only took it out, this one finishes it.
func (l *Leader) DropRelease(ctx context.Context, project, task string, revision int64) error {
	l.planning.Lock()
	defer l.planning.Unlock()
	p, _, found, err := l.planned(ctx, project)
	if err != nil {
		return err
	}
	queued := len(found.queued) > 0 && found.queued[0].ID == task
	if !queued && found.left != task {
		return fmt.Errorf("%w: %s is not the planned release any more, so nothing was dropped: reload the page", nodes.ErrRefused, task)
	}
	var runs []nodes.Run
	if err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		runs, err = tx.Runs(nodes.RunFilter{Project: project, Task: task})
		return err
	}); err != nil {
		return err
	}
	if slices.ContainsFunc(runs, func(r nodes.Run) bool { return !r.Status.Finished() }) {
		return fmt.Errorf("%w: a run of %s is not finished: cancel it first", nodes.ErrRefused, task)
	}
	// Asked before the queue is written: what Jig would not let be given up stays where it is.
	if err := l.Engine.Tasks.MayAbandon(p.Path, task); err != nil {
		return err
	}
	if queued {
		switch item := found.queued[0]; {
		case item.Started:
			return fmt.Errorf("%w: %s was started in Jig: finish it there", nodes.ErrRefused, task)
		case item.Taken != nil:
			return fmt.Errorf("%w: a session of Jig works on %s: wait until it has finished, then try again", nodes.ErrRefused, task)
		}
		if err := l.Engine.ChangeQueue(ctx, project, nodes.QueueChange{Op: "remove", Ref: task, Revision: &revision}); err != nil {
			return err
		}
	}
	if err := l.Engine.Tasks.Abandon(p.Path, task, releaseDropped); err != nil {
		return fmt.Errorf("%s is out of the queue and not given up in Jig; press Drop the plan again: %w", task, err)
	}
	return nil
}
