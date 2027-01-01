package nodes

import (
	"context"
	"errors"
	"fmt"

	"github.com/fapost-reel/reel/domain/settings"
)

// The branch a run's work is sent under is chosen once, when the run starts, so that a repeat of
// the sending finds what the first try left whatever the team's template says by then.

// names are what a new run of a task could be given.
type names struct {
	// plain is the template with the task's id, numbered with the run's number beside it.
	plain, numbered string
	// taken says that the repository or the forge has a branch under the plain name.
	taken bool
}

// namesFor reads the team's template at the base commit and asks the repository about the plain
// name, and for a run of onForge, when it is given, the forge. It runs git, so it comes before the
// transaction that starts the run.
func (e *Engine) namesFor(ctx context.Context, root, base, task, run string, onForge *Project) (n names, err error) {
	team, err := e.Source.Team(ctx, root, base)
	if err != nil {
		return n, err
	}
	return e.namesOf(ctx, team, root, task, run, onForge)
}

// namesOf is namesFor with the team already read.
func (e *Engine) namesOf(ctx context.Context, team settings.Team, root, task, run string, onForge *Project) (n names, err error) {
	if n.plain, err = team.Branch(task); err != nil {
		return n, err
	}
	if n.numbered, err = team.Branch(task + "-" + run[len(run)-8:]); err != nil {
		return n, err
	}
	n.taken, err = e.Source.BranchTaken(ctx, root, n.plain)
	if err != nil || n.taken || onForge == nil || e.Forge == nil {
		return n, err
	}
	if n.taken, err = e.Forge.BranchOnForge(ctx, root, onForge.Account, n.plain); err != nil {
		err = fmt.Errorf("%w: whether the forge has a branch %s is not known: %w", ErrRefused, n.plain, err)
	}
	return n, err
}

// CheckBranch says what would keep a new run of the task at the commit from being given a branch,
// so that it can be asked before anything is made for the run.
func (e *Engine) CheckBranch(ctx context.Context, project, task string, team settings.Team) error {
	p, err := e.project(ctx, project)
	if err != nil {
		return err
	}
	_, err = e.namesOf(ctx, team, p.Path, task, newID(), nil)
	return err
}

// branch is the plain name, unless the repository has it or an earlier run of the task was here,
// which may still send under it.
func (c *change) branch(n names, project, task string) (string, error) {
	runs, err := c.Runs(RunFilter{Project: project, Task: task})
	if err != nil {
		return "", err
	}
	if n.taken || len(runs) > 0 {
		return n.numbered, nil
	}
	return n.plain, nil
}

// refusedSettings marks team settings no run may start on as a refusal.
func refusedSettings(err error) error {
	if errors.Is(err, settings.ErrInvalid) {
		return fmt.Errorf("%w: %w", ErrRefused, err)
	}
	return err
}
