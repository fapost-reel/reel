package nodes

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/process"
)

// The events of a batch and of an edit: a task made for a batch, filed in the queue, its brief
// changed.
const (
	taskFiled  = "tasks.filed"
	taskQueued = "task.queued"
	taskEdited = "task.edited"
	queueSaid  = "queue.changed"
)

// Filed is one task of a batch that FileTasks files.
type Filed struct {
	Task     NewTask
	Priority int
	After    []After
	// Existing files a task that an earlier batch of a tool made and did not queue. Of Task only the
	// id is read.
	Existing bool
	// FromRoadmap files an existing task for an item of a roadmap: whoever made it, as long as it
	// never stood in the queue and never ran.
	FromRoadmap bool
	// Release says that the task is a release's, which a planning files: left outside the queue, a
	// planning files it again, and no tool does.
	Release bool
}

// releaseFiled is what the journal keeps with the filing of a release's task.
const releaseFiled = "release"

// FileTasks creates the tasks of a batch and files all of them in the queue in one write, with what
// each waits for. Anything wrong writes nothing and all of it is said. A failure after folders were
// made is ErrTaskSaved and names them: filed again as existing, they join the queue.
func (e *Engine) FileTasks(ctx context.Context, project string, batch []Filed) error {
	p, err := e.project(ctx, project)
	if err != nil {
		return err
	}
	if len(batch) == 0 {
		return fmt.Errorf("%w: a batch has at least one task", ErrRefused)
	}
	queue, err := e.Tasks.Queue(p.Path)
	if err != nil {
		return fmt.Errorf("the queue cannot be read: %w", err)
	}
	queuedNow := map[string]bool{}
	for _, item := range queue.Items {
		queuedNow[item.ID] = true
	}
	inBatch := map[string]bool{}
	var refused []error
	for _, f := range batch {
		if inBatch[f.Task.ID] {
			refused = append(refused, fmt.Errorf("%w: %s is in the batch twice", ErrRefused, f.Task.ID))
		}
		inBatch[f.Task.ID] = true
	}
	entries := make([]Queueing, len(batch))
	for i, f := range batch {
		priority := f.Priority
		// As Jig files it: an urgent fix goes first.
		if f.Task.Depth == process.Hotfix {
			priority = 0
		}
		if priority < NoPriority || priority > 5 {
			refused = append(refused, fmt.Errorf("%w: a priority is 0 to 5, not %d", ErrRefused, priority))
		}
		entries[i] = Queueing{ID: f.Task.ID, Priority: priority, After: f.After}
		if f.Existing {
			// A release takes only what a planning of one made.
			if f.Release {
				if planned, _, err := e.PlannedRelease(ctx, project, f.Task.ID); err != nil {
					return err
				} else if !planned {
					refused = append(refused, fmt.Errorf("%w: %s was not made by a planning of a release", ErrRefused, f.Task.ID))
				}
			}
			if err := e.leftOut(ctx, project, p.Path, f.Task.ID, queuedNow, f.FromRoadmap || f.Release); err != nil {
				refused = append(refused, err)
			}
		} else {
			entries[i].New = &batch[i].Task
			if err := e.CheckTask(ctx, project, f.Task); err != nil {
				refused = append(refused, err)
			}
		}
		for _, w := range f.After {
			if !inBatch[w.Task] && !queuedNow[w.Task] {
				refused = append(refused, fmt.Errorf("%w: %s waits for %s, which is neither in this batch nor in the queue", ErrRefused, f.Task.ID, w.Task))
			}
			if strings.TrimSpace(w.Reason) == "" {
				refused = append(refused, fmt.Errorf("%w: %s waits for %s: say why", ErrRefused, f.Task.ID, w.Task))
			}
			if kinds := artifacts.FindSecrets([]byte(w.Reason)); len(kinds) > 0 {
				refused = append(refused, fmt.Errorf("%w: the reason holds what looks like a secret (%s)", ErrRefused, strings.Join(kinds, ", ")))
			}
		}
	}
	if len(refused) == 0 {
		refused = append(refused, e.Tasks.CheckAll(p.Path, entries))
	}
	if err := errors.Join(refused...); err != nil {
		return err
	}

	var made []string
	for _, f := range batch {
		if f.Existing {
			made = append(made, f.Task.ID)
			continue
		}
		err := e.CreateTask(ctx, project, f.Task)
		if err == nil || errors.Is(err, ErrTaskSaved) {
			made = append(made, f.Task.ID)
			// Said at once: it is what lets a task that does not reach the queue be filed again.
			err = errors.Join(err, e.write(ctx, journal.Person, func(c *change) error {
				mark := ""
				if f.Release {
					mark = releaseFiled
				}
				return c.event(journal.Scope{Project: project, Task: f.Task.ID}, taskFiled, mark)
			}))
		}
		if err != nil {
			return unqueued(made, err)
		}
	}
	// What is said of each task's brief is recorded before the line that lets it be taken.
	for _, f := range batch {
		if _, _, err := e.SyncTask(ctx, project, f.Task.ID); err != nil {
			return unqueued(made, err)
		}
	}
	// One write: a task is taken from the queue with what it waits for, or not at all.
	if err := e.Tasks.EnqueueAll(p.Path, entries); err != nil {
		return unqueued(made, err)
	}
	return e.write(ctx, journal.Person, func(c *change) error {
		for _, q := range entries {
			if err := c.event(journal.Scope{Project: project, Task: q.ID}, taskQueued, fmt.Sprint(q.Priority)); err != nil {
				return err
			}
		}
		return c.event(journal.Scope{Project: project}, queueSaid, "file "+strings.Join(made, ", "))
	})
}

// unqueued says which tasks of a batch are there and outside the queue.
func unqueued(made []string, err error) error {
	if len(made) == 0 {
		return err
	}
	return fmt.Errorf("%w, and not in the queue: %s. File them again with existing: %w", ErrTaskSaved, strings.Join(made, ", "), err)
}

// leftOut says why a task is not one a tool made and did not queue: only such a task is filed as
// existing. So nothing that runs, that Jig works on or that was once queued and taken out comes back
// this way. One a person's press filed may be anybody's: a roadmap's, when the set that was to name it
// was not recorded, and a release's, which FileTasks knows by the journal's mark before it asks.
func (e *Engine) leftOut(ctx context.Context, project, root, task string, queued map[string]bool, byPress bool) error {
	if queued[task] {
		return fmt.Errorf("%w: %s is in the queue already", ErrRefused, task)
	}
	if _, err := e.Tasks.Read(root, task); err != nil {
		return err
	}
	filed, err := e.filing(ctx, project, task)
	switch {
	case err != nil:
		return err
	case !byPress && !filed.byTool:
		return fmt.Errorf("%w: %s was not made by a tool: it is the person's to queue", ErrRefused, task)
	case filed.queued:
		return fmt.Errorf("%w: %s was in the queue and was taken out: it is the person's to queue again", ErrRefused, task)
	case filed.ran:
		return fmt.Errorf("%w: %s has had a run", ErrRefused, task)
	}
	return e.Tasks.Unstarted(root, task)
}

// filing is what Reel's records say of how a task was filed.
type filing struct{ byTool, byPlanning, queued, ran bool }

func (e *Engine) filing(ctx context.Context, project, task string) (out filing, err error) {
	err = e.Store.Read(ctx, func(tx Tx) error {
		events, err := tx.TaskEvents(project, task)
		if err != nil {
			return err
		}
		for _, ev := range events {
			out.byTool = out.byTool || ev.Type == taskFiled && ev.Actor == journal.Agent
			out.byPlanning = out.byPlanning || ev.Type == taskFiled && ev.Reason == releaseFiled
			out.queued = out.queued || ev.Type == taskQueued || ev.Type == queueSaid
		}
		runs, err := tx.Runs(RunFilter{Project: project, Task: task})
		out.ran = len(runs) > 0
		return err
	})
	return out, err
}

// PlannedRelease reports whether a planning of a release made the task, and whether it ever reached
// the queue.
func (e *Engine) PlannedRelease(ctx context.Context, project, task string) (planned, queued bool, err error) {
	filed, err := e.filing(ctx, project, task)
	return filed.byPlanning, filed.queued, err
}

// Queueable reports whether FileTasks takes a task that is there for a roadmap: one that is not in
// the queue, never stood in it, has no run and was not started in Jig.
func (e *Engine) Queueable(ctx context.Context, project, task string) (bool, error) {
	p, err := e.project(ctx, project)
	if err != nil {
		return false, err
	}
	queue, err := e.Tasks.Queue(p.Path)
	if err != nil {
		return false, fmt.Errorf("the queue cannot be read: %w", err)
	}
	queued := map[string]bool{}
	for _, item := range queue.Items {
		queued[item.ID] = true
	}
	err = e.leftOut(ctx, project, p.Path, task, queued, true)
	if errors.Is(err, ErrRefused) {
		return false, nil
	}
	return err == nil, err
}

// LinkSpec writes the line "Spec: <value>" into the brief of a task that names no specification, and
// keeps the new version of the brief. A task that names the specification of the value already is
// left as it is; one a run has read the brief of takes no line.
func (e *Engine) LinkSpec(ctx context.Context, project, task, value string) error {
	p, err := e.project(ctx, project)
	if err != nil {
		return err
	}
	files, err := e.Tasks.Read(p.Path, task)
	if err != nil {
		return err
	}
	spec, _ := jigformat.SpecLink([]byte("Spec: " + value))
	switch linked, conflict := jigformat.SpecLink(files.Brief); {
	case !conflict && spec != "" && linked == spec:
		return nil
	case conflict || linked != "":
		return fmt.Errorf("%w: %s names another specification", ErrRefused, task)
	}
	ran := fmt.Errorf("%w: a run has read the brief of %s: it takes no Spec: line", ErrRefused, task)
	if runs, err := e.runsOf(ctx, project, task); err != nil {
		return err
	} else if len(runs) > 0 {
		return ran
	}
	// The brief that was read is recorded before it is changed.
	if files, _, err = e.SyncTask(ctx, project, task); err != nil {
		return err
	}
	if err := e.Tasks.LinkSpec(p.Path, task, value, artifacts.Digest(files.Brief)); err != nil {
		return err
	}
	now, err := e.Tasks.Read(p.Path, task)
	if err != nil {
		return err
	}
	if err := e.keepBrief(ctx, project, task, now.Brief, ran); err != nil {
		return errors.Join(err, e.Tasks.ReplaceBrief(p.Path, task, files.Brief, artifacts.Digest(now.Brief)))
	}
	return nil
}

// EditBrief changes the brief of a task no run has read. expected is the digest of the brief as it
// was read. A run that started in between and read the old text keeps it: the edit is taken back.
func (e *Engine) EditBrief(ctx context.Context, project, task string, edit BriefEdit, expected string) error {
	p, err := e.project(ctx, project)
	if err != nil {
		return err
	}
	for _, text := range []*string{edit.Title, edit.Goal, edit.Scope, edit.Acceptance, edit.Notes} {
		if text == nil {
			continue
		}
		if kinds := artifacts.FindSecrets([]byte(*text)); len(kinds) > 0 {
			return fmt.Errorf("%w: the text holds what looks like a secret (%s)", ErrRefused, strings.Join(kinds, ", "))
		}
	}
	ran := fmt.Errorf("%w: a run has read the brief of %s: a change of it is a new task", ErrRefused, task)
	if runs, err := e.runsOf(ctx, project, task); err != nil {
		return err
	} else if len(runs) > 0 {
		return ran
	}
	// The brief that was read is recorded before it is changed.
	files, _, err := e.SyncTask(ctx, project, task)
	if err != nil {
		return err
	}
	// The digest of a brief can be computed from its file, so keeping it from an agent keeps nobody
	// out: the brief as it is decides.
	if kinds := artifacts.FindSecrets(files.Brief); byAgent(ctx) && len(kinds) > 0 {
		return fmt.Errorf("%w: the brief of %s holds what looks like a secret (%s): it is the person's to change", ErrRefused, task, strings.Join(kinds, ", "))
	}
	before, after, err := e.Tasks.EditBrief(p.Path, task, edit, expected)
	if err != nil {
		return err
	}
	if err := e.keepBrief(ctx, project, task, after, ran); err != nil {
		return errors.Join(err, e.Tasks.ReplaceBrief(p.Path, task, before, artifacts.Digest(after)))
	}
	return nil
}

// keepBrief records a brief as it was just written as the next version of the task's. It is ran where
// a run has read another in the meantime.
func (e *Engine) keepBrief(ctx context.Context, project, task string, after []byte, ran error) error {
	digest, err := e.Content.Put(ctx, after)
	if err != nil {
		return err
	}
	return e.write(ctx, journal.Person, func(c *change) error {
		runs, err := c.Runs(RunFilter{Project: project, Task: task})
		if err != nil {
			return err
		}
		list, err := c.Artifacts(project, task)
		if err != nil {
			return err
		}
		for _, r := range runs {
			i := slices.IndexFunc(list, func(a artifacts.Envelope) bool { return a.ID == r.Brief })
			if i < 0 || list[i].Digest != digest {
				return ran
			}
		}
		var inputs []string
		was := ""
		if last, ok := outputOf(list, artifacts.Brief); ok {
			inputs, was = []string{last.ID}, last.Digest
		}
		scope := journal.Scope{Project: project, Task: task}
		// Published here, so that the next reading takes it for no change from outside.
		if _, err := c.publish(scope, artifacts.Brief, artifacts.Producer{Actor: c.by}, inputs, digest, len(after)); err != nil {
			return err
		}
		return c.event(scope, taskEdited, was+" -> "+digest)
	})
}

func (e *Engine) runsOf(ctx context.Context, project, task string) (runs []Run, err error) {
	err = e.Store.Read(ctx, func(tx Tx) error {
		runs, err = tx.Runs(RunFilter{Project: project, Task: task})
		return err
	})
	return runs, err
}
