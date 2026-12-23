package lead

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/nodes"
)

// Each project looks at its queue in a goroutine of its own, so nothing follows from the order they
// are in. Where the machine has fewer free places than projects want one, the turn says who gets
// them: the project that has gone longest without starting an autopilot run. It is decided before
// any look begins, so that it does not depend on how far another project's look has got. A project
// wants a place only while it has a task it could take and room of its own, and not while it waits
// after a failure: one that cannot start holds no other up.

// inTurn are the projects, the one that has waited longest first.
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

// grants gives the machine's free places to the projects that want one, in turn, and returns those
// whose last look is over. A look under way keeps the place it was given.
func (l *Leader) grants(ctx context.Context, projects []nodes.Project, takers map[string]*taker) (idle []nodes.Project, err error) {
	for _, p := range projects {
		if takers[p.ID] == nil {
			takers[p.ID] = &taker{aside: map[string]time.Time{}, gone: map[string]time.Time{}}
		}
	}
	var free int
	own := map[string]bool{}
	err = l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		if free, err = l.Engine.MachineRoom(tx); err != nil {
			return err
		}
		for _, p := range projects {
			if own[p.ID], err = nodes.ProjectRoom(tx, p.ID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, p := range projects {
		if t := takers[p.ID]; !t.busy.Load() {
			t.granted, idle = false, append(idle, p)
		} else if t.granted {
			free--
		}
	}
	for _, p := range idle {
		if t := takers[p.ID]; free > 0 && own[p.ID] && l.wishes(ctx, t, p.ID) {
			t.granted = true
			free--
		}
	}
	return idle, nil
}

// wishes reports whether a project would claim a place of the machine now.
func (l *Leader) wishes(ctx context.Context, t *taker, project string) bool {
	if time.Now().Before(t.later) {
		return false
	}
	p, wants, err := l.wants(ctx, project)
	if err != nil || !wants {
		return false
	}
	// A queue that cannot be read is told by the look itself.
	_, open, _, err := l.open(ctx, t, p)
	if err != nil || len(open) == 0 {
		return false
	}
	// None of these had a route a moment ago.
	return strings.Join(open, " ") != t.unrouted || !time.Now().Before(t.again)
}
