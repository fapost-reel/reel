package lead

// A project may name the version of a program it needs. Whether a stage would find it is asked before a
// run starts, after where the checks run: what the change cannot mend is told before it costs anything.

import (
	"context"
	"fmt"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/settings"
	"github.com/fapost-reel/reel/domain/verify"
)

// programs is what a run from the commit is to say of a program of another version than the project asks
// for, "" for nothing. An error, which wraps nodes.ErrRefused, says why no run can pass its checks. What
// cannot be learnt holds no run. The sandbox is asked only where the project names a version.
func (l *Leader) programs(ctx context.Context, p nodes.Project, commit string, team settings.Team, where executors.Place) (string, error) {
	if l.Programs == nil {
		return "", nil
	}
	asked, err := l.Engine.Source.Programs(ctx, p.Path, commit, team.Profiles)
	if err != nil {
		l.log().Warn("what versions of programs a project asks for cannot be read", "project", p.Path, "error", err)
		return "", nil
	}
	if len(asked) == 0 {
		return "", nil
	}
	said, found, err := l.Programs.ProgramVersion(ctx, asked[0].Program)
	if err != nil {
		l.log().Warn("the version of a program is not known", "project", p.Path, "program", asked[0].Program, "error", err)
		return "", nil
	}
	line, held := verify.Unmet(asked, said, found, team.FullRun == "ci")
	// In a container the checks have programs of its own; the agents alone use this Mac's.
	if held && where.Kind != verify.InContainer {
		return "", fmt.Errorf("%w: %s: %s", nodes.ErrRefused, line, verify.HowToInstall)
	}
	return line, nil
}
