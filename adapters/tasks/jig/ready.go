package jig

import (
	"fmt"

	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/nodes"
)

// Ready marks an active task ready, as Jig does for work that is proven. It refuses what Close would:
// a task Reel does not close is not said to be on its way there.
func (a Tasks) Ready(root, id string) error {
	return a.restate(root, id, "ready", func(dir string, state *jigformat.Flat) error {
		if err := closable(dir, state); err != nil {
			return err
		}
		return only(state, "active")
	})
}

// Reopen takes a ready task back to active, for work that was not merged after all.
func (a Tasks) Reopen(root, id string) error {
	return a.restate(root, id, "active", func(_ string, state *jigformat.Flat) error { return only(state, "ready") })
}

// only refuses a task whose status somebody else has set.
func only(state *jigformat.Flat, status string) error {
	if now := value(state, "status"); now != status {
		return fmt.Errorf("%w: the task is %s and not %s", nodes.ErrRefused, now, status)
	}
	return nil
}
