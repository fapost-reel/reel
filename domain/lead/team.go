package lead

import (
	"context"
	"fmt"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/settings"
)

// The team's rules are asked before anything is spent on a run, at the commit it starts from: what
// the commit says first, then the forge.

// service is the name of the project's forge for the one refusal of the team's rules that names it,
// that of another base branch, and "" where there is no such refusal to make.
func (l *Leader) service(ctx context.Context, team settings.Team, base, root string) string {
	if team.BaseBranch == "" || base == "" || base == team.BaseBranch {
		return ""
	}
	return l.Outbox.Words(ctx, root).Service
}

// baseAllows compares the team's git.base_branch with the default branch of the forge, which is
// where a pull request goes. The forge is asked only when both could matter.
func (l *Leader) baseAllows(ctx context.Context, p nodes.Project, team settings.Team, level reach.Level) error {
	if team.BaseBranch == "" || level == reach.Commit || level == reach.Branch {
		return nil
	}
	base, err := l.Outbox.DefaultBranch(ctx, p.Path, p.Account)
	if err != nil {
		return fmt.Errorf("the default branch on %s is not known, so git.base_branch cannot be compared with it: %w", l.Outbox.Words(ctx, p.Path).Service, err)
	}
	return team.Permits(level, base, l.service(ctx, team, base, p.Path))
}

// sendable asks the team's rules again for the work of a run that is about to be sent as far as to,
// at the run's own base: the run may have started before Reel read them, or on a route that sent
// nothing then.
func (l *Leader) sendable(ctx context.Context, run nodes.Run, to reach.Level) error {
	team, err := l.Engine.Team(ctx, run.Project, run.BaseCommit)
	if err != nil {
		return err
	}
	if err := team.Permits(to, "", ""); err != nil {
		return err
	}
	// A run begun before Reel ran the scripts would send its work past them.
	if ship, at := run.Route.Stage(process.Ship); at >= 0 && !ship.Hooks {
		if err := team.Ungated(to); err != nil {
			return err
		}
	}
	var p nodes.Project
	if err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		p, err = tx.Project(run.Project)
		return err
	}); err != nil {
		return err
	}
	return l.baseAllows(ctx, p, team, to)
}
