package lead

import (
	"context"
	"errors"
	"fmt"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/settings"
	"github.com/fapost-reel/reel/domain/workspace"
)

// StartManual starts a run of a task in the project's main checkout, once everything that can be
// known to stop it has been asked: nothing is spent on a run that could not send its work. The
// run is then led as any other. A refusal is nodes.ErrRefused or workspace.ErrBusy and says what
// to do.
func (l *Leader) StartManual(ctx context.Context, project, task string) (nodes.Run, error) {
	mayStart := func(root string) error { return l.Engine.Tasks.MayStart(root, task) }
	var begun nodes.Begun
	head, err := l.ready(ctx, project, task, &begun, mayStart, func(root string) process.Class {
		// Files that cannot be read give no class; the start says why.
		files, err := l.Engine.Tasks.Read(root, task)
		if err != nil {
			return ""
		}
		return files.Class
	})
	if err != nil {
		return nodes.Run{}, err
	}
	return l.Engine.StartManual(ctx, project, task, head, begun)
}

// StartNew creates a task and starts a manual run of it. The task's folder cannot be taken back, so
// whatever can refuse the start is asked before it is made; a refusal leaves nothing behind. While
// another manual run works in the checkout it is nodes.ErrCheckoutTaken. What fails once the task
// is made is nodes.ErrTaskSaved. The task is not queued: Jig would advise it to its own sessions,
// which do not see the run.
func (l *Leader) StartNew(ctx context.Context, project string, task nodes.NewTask) (nodes.Run, error) {
	var none nodes.Run
	if err := l.Engine.CheckTask(ctx, project, task); err != nil {
		return none, err
	}
	mayStart := func(root string) error { return l.Engine.Tasks.MayStartNew(root, task) }
	var begun nodes.Begun
	head, err := l.ready(ctx, project, task.ID, &begun, mayStart, func(string) process.Class { return task.Class })
	if err != nil {
		return none, err
	}
	proc, err := l.Engine.Process(ctx, project, head)
	if errors.Is(err, process.ErrInvalid) {
		return none, fmt.Errorf("%w: %w", nodes.ErrRefused, err)
	}
	if err != nil {
		return none, err
	}
	route, ok := proc.Route(task.Class, task.Depth)
	if !ok {
		return none, fmt.Errorf("%w: there is no route for the class %s at the checkout's commit: add the task to the queue, where it waits for one, or choose another class", nodes.ErrRefused, task.Class)
	}
	if err := route.Startable(); err != nil {
		return none, fmt.Errorf("%w: %w", nodes.ErrRefused, err)
	}
	if err := l.Engine.CreateTask(ctx, project, task); err != nil {
		return none, err
	}
	run, err := l.Engine.StartManual(ctx, project, task.ID, head, begun)
	if err != nil {
		return none, fmt.Errorf("%w: %w", nodes.ErrTaskSaved, err)
	}
	return run, nil
}

// Stands refuses to take a manual run further while its checkout stands on another commit.
func (l *Leader) Stands(ctx context.Context, run string) error {
	var r nodes.Run
	var p nodes.Project
	if err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		if r, err = tx.Run(run); err != nil {
			return err
		}
		p, err = tx.Project(r.Project)
		return err
	}); err != nil || !r.InCheckout() {
		return err
	}
	head, err := l.Head(ctx, p.Path)
	if err != nil {
		return fmt.Errorf("%w: the commit of the project folder cannot be read (%w)", nodes.ErrRefused, err)
	}
	if head != r.BaseCommit {
		short := func(hash string) string { return hash[:min(len(hash), 7)] }
		return fmt.Errorf("%w: the project folder stands on %s, and this run began from %s: check out %s, then try again, or cancel the run",
			nodes.ErrRefused, short(head), short(r.BaseCommit), short(r.BaseCommit))
	}
	return nil
}

// ready asks what would stop a manual run of the task in the project's checkout, and gives the
// commit it would start from. may says what Jig's files hold against the start, and is asked before
// git and the forge. class is the task's, read once the checkout has passed. begun gets what the run is
// to say of its start.
func (l *Leader) ready(ctx context.Context, project, task string, begun *nodes.Begun, may func(root string) error, class func(root string) process.Class) (string, error) {
	// Asked before anything is made or fetched, and again where the run is written.
	if err := l.Engine.MayBegin(nodes.WorkRun); err != nil {
		return "", err
	}
	var p nodes.Project
	var unfinished []nodes.Run
	err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		if p, err = tx.Project(project); err != nil {
			return err
		}
		runs, err := tx.Runs(nodes.RunFilter{Project: project})
		for _, r := range runs {
			if !r.Status.Finished() && (r.Task == task || r.InCheckout()) {
				unfinished = append(unfinished, r)
			}
		}
		return err
	})
	if err != nil {
		return "", err
	}
	if p.Tampered != "" {
		return "", fmt.Errorf("%w: %w", nodes.ErrRefused, workspace.ErrGitHeld)
	}
	for _, r := range unfinished {
		if r.Task == task {
			return "", fmt.Errorf("%w: %s has a run that is not finished: answer it or cancel it first", nodes.ErrRefused, task)
		}
		return "", fmt.Errorf("%w: the manual run of %s works in the checkout: finish or cancel it, then run again", nodes.ErrCheckoutTaken, r.Task)
	}
	if err := may(p.Path); err != nil {
		return "", err
	}
	head, err := l.Head(ctx, p.Path)
	if err != nil {
		return "", fmt.Errorf("%w: %s has no commit to start from (%w): commit, then run again", nodes.ErrRefused, p.Path, err)
	}
	// The id names nothing here: the run has none yet and Main makes no tree.
	if _, err := l.Trees.Main(ctx, "manual", p.Path, head); errors.Is(err, workspace.ErrBusy) {
		return "", fmt.Errorf("the checkout %s is not clean: %w: commit or stash the changes, then run again", p.Path, err)
	} else if err != nil {
		return "", fmt.Errorf("the checkout %s cannot be used: %w", p.Path, err)
	}
	team, err := l.Engine.Team(ctx, project, head)
	if errors.Is(err, settings.ErrInvalid) {
		return "", fmt.Errorf("%w: %w", nodes.ErrRefused, err)
	} else if err != nil {
		return "", err
	}
	if _, err := l.homeTools(p); err != nil {
		return "", err
	}
	var where executors.Place
	if checkable(team) {
		if where, err = l.place(ctx, p, head); err != nil {
			return "", err
		}
	}
	if begun.Programs, err = l.programs(ctx, p, head, team, where); err != nil {
		return "", err
	}
	// Asked here and not only at the start: a new task's folder is made in between, and stays.
	if err := l.Engine.CheckBranch(ctx, project, task, head); errors.Is(err, settings.ErrInvalid) {
		return "", fmt.Errorf("%w: %w", nodes.ErrRefused, err)
	} else if err != nil {
		return "", err
	}
	// A run that sends nothing is held only by what stops every run.
	ships, level := l.ships(ctx, p, class(p.Path), head), reach.Commit
	if ships {
		level = p.Reach
	}
	if err := team.Permits(level, "", ""); err != nil {
		return "", fmt.Errorf("%w: %w", nodes.ErrRefused, err)
	}
	if ships {
		// The run would begin under the project's level, so that is what has to be possible.
		to, _ := reach.Effective(p.Reach, p.Reach)
		if err := l.Outbox.Ready(ctx, p.Path, p.Account, head, to); err != nil {
			return "", fmt.Errorf("%w: the work could not be sent: %w", nodes.ErrRefused, err)
		}
		if err := l.baseAllows(ctx, p, team, level); err != nil {
			return "", fmt.Errorf("%w: %w", nodes.ErrRefused, err)
		}
	}
	return head, nil
}

// ships reports whether the route of the class sends its work, and without a class whether any
// route does. A project's own route may not, and then nothing is asked of the forge. When the route
// cannot be told, the start says why.
func (l *Leader) ships(ctx context.Context, p nodes.Project, class process.Class, commit string) bool {
	proc, err := l.Engine.Process(ctx, p.ID, commit)
	if err != nil {
		return false
	}
	// No depth takes the sending out of a route.
	return proc.Ships(class)
}
