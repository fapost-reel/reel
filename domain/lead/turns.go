package lead

import (
	"context"
	"slices"

	"github.com/fapost-reel/reel/domain/nodes"
)

// The queues are looked at one project after another, and each takes at most one task at a look.
// Where the machine has fewer free places than projects want, the order says who gets them: the
// project that has gone longest without starting an autopilot run first, or the first in the list
// would keep the place for as long as its queue lasts.

// inTurn are the projects in the order their queues are looked at.
func (l *Leader) inTurn(ctx context.Context) (projects []nodes.Project, err error) {
	last := map[string]int64{}
	err = l.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		if projects, err = tx.Projects(); err != nil {
			return err
		}
		for _, p := range projects {
			if last[p.ID], err = tx.LastStarted(p.ID); err != nil {
				return err
			}
		}
		return nil
	})
	slices.SortStableFunc(projects, func(a, b nodes.Project) int { return int(last[a.ID] - last[b.ID]) })
	return projects, err
}
