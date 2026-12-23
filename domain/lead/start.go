package lead

import (
	"context"
	"errors"
	"fmt"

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
	var none nodes.Run
	var p nodes.Project
	var unfinished []nodes.Run
	err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		if p, err = tx.Project(project); err != nil {
			return err
		}
		runs, err := tx.Runs(nodes.RunFilter{Project: project})
		for _, r := range runs {
			if !r.Status.Finished() && (r.Task == task || r.Mode == nodes.Manual) {
				unfinished = append(unfinished, r)
			}
		}
		return err
	})
	if err != nil {
		return none, err
	}
	for _, r := range unfinished {
		if r.Task == task {
			return none, fmt.Errorf("%w: %s has a run that is not finished: answer it or cancel it first", nodes.ErrRefused, task)
		}
		return none, fmt.Errorf("%w: the manual run of %s works in the checkout: finish or cancel it, then run again", nodes.ErrRefused, r.Task)
	}
	head, err := l.Head(ctx, p.Path)
	if err != nil {
		return none, fmt.Errorf("%w: %s has no commit to start from (%w): commit, then run again", nodes.ErrRefused, p.Path, err)
	}
	// The id names nothing here: the run has none yet and Main makes no tree.
	if _, err := l.Trees.Main(ctx, "manual", p.Path, head); errors.Is(err, workspace.ErrBusy) {
		return none, fmt.Errorf("the checkout %s is not clean: %w: commit or stash the changes, then run again", p.Path, err)
	} else if err != nil {
		return none, fmt.Errorf("the checkout %s cannot be used: %w", p.Path, err)
	}
	team, err := l.Engine.Team(ctx, project, head)
	if errors.Is(err, settings.ErrInvalid) {
		return none, fmt.Errorf("%w: %w", nodes.ErrRefused, err)
	} else if err != nil {
		return none, err
	}
	// A run that sends nothing is held only by what stops every run.
	ships, level := l.ships(ctx, p, task, head), reach.Commit
	if ships {
		level = p.Reach
	}
	if err := team.Permits(level, ""); err != nil {
		return none, fmt.Errorf("%w: %w", nodes.ErrRefused, err)
	}
	if ships {
		// The run would begin under the project's level, so that is what has to be possible.
		to, _ := reach.Effective(p.Reach, p.Reach)
		if err := l.Outbox.Ready(ctx, p.Path, p.Account, head, to); err != nil {
			return none, fmt.Errorf("%w: the work could not be sent: %w", nodes.ErrRefused, err)
		}
		if err := l.baseAllows(ctx, p, team, level); err != nil {
			return none, fmt.Errorf("%w: %w", nodes.ErrRefused, err)
		}
	}
	return l.Engine.StartManual(ctx, project, task, head)
}

// ships reports whether the task's route sends its work. A project's own route may not, and then
// nothing is asked of the forge. When the route cannot be told, StartManual says why.
func (l *Leader) ships(ctx context.Context, p nodes.Project, task, commit string) bool {
	files, err := l.Engine.Tasks.Read(p.Path, task)
	if err != nil {
		return false
	}
	proc, err := l.Engine.Process(ctx, p.ID, commit)
	if err != nil {
		return false
	}
	_, at := proc.Routes[files.Class].Stage(process.Ship)
	return at >= 0
}
