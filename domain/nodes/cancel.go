package nodes

import (
	"context"
	"fmt"
	"slices"

	"github.com/fapost-reel/reel/domain/journal"
)

// A cancel is a request and not an outcome: a person's decision on the run. The run is closed by
// it at once when no attempt is active, and otherwise when the attempt has ended, so that nothing
// the attempt brings is lost and nothing of it counts as a failure.
const cancelDecision = "cancel"

// cancelRequest reports whether a person asked to cancel a run, and why.
func (c *change) cancelRequest(run string) (reason string, requested bool, err error) {
	list, err := c.Decisions(run)
	i := slices.IndexFunc(list, func(d Decision) bool { return d.Kind == cancelDecision })
	if i < 0 {
		return "", false, err
	}
	return list[i].Reason, true, err
}

// CancelAsked is the request to cancel a run, with the reason a person named for it.
func CancelAsked(tx Tx, run string) (asked Decision, requested bool, err error) {
	list, err := tx.Decisions(run)
	i := slices.IndexFunc(list, func(d Decision) bool { return d.Kind == cancelDecision })
	if i < 0 {
		return asked, false, err
	}
	if asked = list[i]; asked.Reason == cancelledOnThePage {
		asked.Reason = ""
	}
	return asked, true, err
}

// notCancelled refuses what would move a run on that a person asked to cancel.
func (c *change) notCancelled(run string) error {
	_, requested, err := c.cancelRequest(run)
	if err == nil && requested {
		err = fmt.Errorf("%w: the run is being cancelled", ErrRefused)
	}
	return err
}

// close ends a cancelled run. A node that has finished stays as it is.
func (c *change) close(r *Run, n *Node, reason string) error {
	if !n.Status.Finished() {
		if err := c.moveNode(r, n, NodeCancelled, reason); err != nil {
			return err
		}
	}
	return c.moveRun(r, RunCancelled, reason)
}

// Abandon closes a ready run that cannot go on, with the reason. It is no decision of a person's, and
// a run that is not ready is left as it is.
func (e *Engine) Abandon(ctx context.Context, run, reason string) error {
	return e.write(ctx, journal.Reel, func(c *change) error {
		r, err := c.Run(run)
		if err != nil || r.Status != RunReady {
			return err
		}
		n, err := c.lastNode(run)
		if err != nil {
			return err
		}
		return c.close(&r, &n, reason)
	})
}

// Cancel asks for an unfinished run to be closed. With an attempt active the run stays as it is
// until the attempt ends; the daemon sees the request and stops the process. Asked again while it
// waits for that, it does nothing; asked again after the attempt was lost, it closes the run.
func (e *Engine) Cancel(ctx context.Context, run, reason string) error {
	return e.write(ctx, journal.Person, func(c *change) error {
		r, err := c.Run(run)
		if err != nil || r.Status == RunCancelled {
			return err
		}
		if r.Status.Finished() {
			return fmt.Errorf("%w: the run is %s", ErrRefused, r.Status)
		}
		return c.askCancel(&r, reason)
	})
}

// askCancel asks for the cancel of an unfinished run, and closes it at once where no attempt of it is
// active.
func (c *change) askCancel(r *Run, reason string) error {
	n, err := c.lastNode(r.ID)
	if err != nil {
		return err
	}
	list, err := c.Attempts(n.ID)
	if err != nil {
		return err
	}
	active := slices.ContainsFunc(list, func(a Attempt) bool { return !a.Status.Finished() })
	_, requested, err := c.cancelRequest(r.ID)
	if err != nil || requested && active {
		return err
	}
	if err := c.decide(Decision{Scope: nodeScope(r, &n), Kind: cancelDecision, Question: "Cancel the run?", Options: []string{cancelDecision, "keep"}, Choice: cancelDecision, Reason: reason}); err != nil {
		return err
	}
	if active {
		return nil
	}
	return c.close(r, &n, reason)
}
