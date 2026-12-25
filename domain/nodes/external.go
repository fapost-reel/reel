package nodes

import (
	"context"
	"fmt"
	"slices"

	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/journal"
)

// WaitsOf gives the external stages of a run, each with its wait.
func WaitsOf(tx Tx, r Run) ([]external.Wait, error) {
	if len(r.Route.External) == 0 {
		return nil, nil
	}
	events, err := tx.RunEvents(EventFilter{Run: r.ID, Types: []string{external.Waiting, external.Ended}})
	return external.Waits(r.Route.External, events), err
}

// beginExternal has the first external stage of a run that completed wait, when there is a pull
// request for the people outside to look at.
func (c *change) beginExternal(r *Run) error {
	if len(r.Route.External) == 0 {
		return nil
	}
	opened, err := pullOpened(c, r.ID)
	if err != nil || opened == "" {
		return err
	}
	return c.event(runScope(r), external.Waiting, r.Route.External[0].Name)
}

// EndExternal is a person's word that what a run waited for outside is over, and has the next external
// stage wait. seq numbers the event the wait began with, so that an old page ends no later one.
func (e *Engine) EndExternal(ctx context.Context, run string, seq int64) error {
	return e.write(ctx, journal.Person, func(c *change) error {
		r, err := c.Run(run)
		if err != nil {
			return err
		}
		waits, err := WaitsOf(c, r)
		if err != nil {
			return err
		}
		at := slices.IndexFunc(waits, func(w external.Wait) bool { return w.Open() && w.Seq == seq })
		if at < 0 {
			return fmt.Errorf("%w: that wait has ended already", ErrRefused)
		}
		if err := c.event(runScope(&r), external.Ended, waits[at].Name); err != nil || at+1 == len(waits) {
			return err
		}
		return c.event(runScope(&r), external.Waiting, waits[at+1].Name)
	})
}
