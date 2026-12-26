package nodes

import (
	"context"
	"errors"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
)

// Proof is what the daemon could check about an attempt it lost.
type Proof struct{ ProcessStopped, CleanTree bool }

// Recover is run when the daemon starts, before anything else claims an attempt. Every attempt
// still active was lost, a scheduled one included: its process may have started before anybody
// wrote that down. probe says what is known about each; nil means nothing is. Then a raised class
// and a gate that a crash kept from the task's files are written, the review files that are behind, and
// a task that was to be marked ready.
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
	err := e.write(ctx, journal.Reel, func(c *change) error {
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
			if p.ProcessStopped {
				if err := c.gone(&r, &n, &a); err != nil {
					return err
				}
			}
			if err := e.lost(c, &r, &n, Situation{ProcessStopped: p.ProcessStopped, CleanTree: p.CleanTree}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if err := e.writeClasses(ctx); err != nil {
		return err
	}
	// A gate that cannot be written holds nothing else back. Ready comes last: it asks for the receipt.
	return errors.Join(e.writeGates(ctx), e.writeReviews(ctx), e.signUnfinished(ctx))
}

// writeClasses finishes the writing of the class for every unfinished run that replaced another, or
// that waits with the class it judged, and has no event that says how it went.
func (e *Engine) writeClasses(ctx context.Context) error {
	var replaced, waiting []string
	if err := e.Store.Read(ctx, func(tx Tx) error {
		for _, status := range []RunStatus{RunRunning, RunWaiting, RunReady} {
			runs, err := tx.Runs(RunFilter{Status: status})
			if err != nil {
				return err
			}
			for _, r := range runs {
				// Notes written again replace a run of the same class: there is none to write.
				if r.Previous != "" && !r.Release {
					replaced = append(replaced, r.Previous)
				}
				if r.Class == "" && r.Status == RunWaiting && r.Need == NeedClass {
					waiting = append(waiting, r.ID)
				}
			}
		}
		return nil
	}); err != nil {
		return err
	}
	for _, run := range waiting {
		if err := e.keepClass(ctx, run); err != nil {
			return err
		}
	}
	for _, previous := range replaced {
		if err := e.writeClass(ctx, previous); err != nil {
			return err
		}
	}
	return nil
}
