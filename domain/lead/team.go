package lead

import (
	"context"
	"fmt"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/settings"
)

// The team's rules are asked before anything is spent on a run, at the commit it starts from: what
// the commit says first, then the forge.

// baseAllows compares the team's git.base_branch with the default branch of the forge, which is
// where a pull request goes. The forge is asked only when both could matter.
func (l *Leader) baseAllows(ctx context.Context, p nodes.Project, team settings.Team, level reach.Level) error {
	if team.BaseBranch == "" || level == reach.Commit || level == reach.Branch {
		return nil
	}
	base, err := l.Outbox.DefaultBranch(ctx, p.Path, p.Account)
	if err != nil {
		return fmt.Errorf("the default branch on GitHub is not known, so git.base_branch cannot be compared with it: %w", err)
	}
	return team.Permits(level, base)
}
