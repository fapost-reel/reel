package nodes

import (
	"context"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
)

// Proof is what the daemon could check about an attempt it lost.
type Proof struct{ ProcessStopped, CleanTree bool }

// Recover is run when the daemon starts, before anything else claims an attempt. Every attempt
// still active was lost, a scheduled one included: its process may have started before anybody
// wrote that down. probe says what is known about each; nil means nothing is.
func (e *Engine) Recover(ctx context.Context, probe func(Run, Attempt) Proof) error {
	var lost []Attempt
	runs := map[string]Run{}
	if err := e.Store.Read(ctx, func(tx Tx) (err error) {
		if lost, err = tx.ActiveAttempts(); err != nil {
			return err
		}
		for _, a := range lost {
			c := &change{Tx: tx}
			r, _, _, err := c.held(a.ID)
			if err != nil {
				return err
			}
			runs[a.ID] = r
		}
		return nil
	}); err != nil {
		return err
	}
	proofs := map[string]Proof{}
	for _, a := range lost {
		if probe != nil {
			proofs[a.ID] = probe(runs[a.ID], a)
		}
	}
	return e.write(ctx, journal.Reel, func(c *change) error {
		for _, was := range lost {
			c.by = journal.Reel
			r, n, a, err := c.held(was.ID)
			if err != nil {
				return err
			}
			if a.Status.Finished() {
				continue
			}
			a.Failure.Kind = executors.Unknown
			if err := c.moveAttempt(&r, &n, &a, AttemptUnknown, "the daemon stopped"); err != nil {
				return err
			}
			p := proofs[a.ID]
			if err := e.lost(c, &r, &n, Situation{ProcessStopped: p.ProcessStopped, CleanTree: p.CleanTree}); err != nil {
				return err
			}
		}
		return nil
	})
}
