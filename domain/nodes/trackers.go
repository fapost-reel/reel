package nodes

import (
	"context"
	"slices"

	"github.com/fapost-reel/reel/domain/journal"
)

// machineTrackers is the event of a token for a tracker that was saved or taken out of the Keychain.
const machineTrackers = "machine.trackers"

// KeepTracker records that a token for the tracker at the address is kept, and whose it is. With "" for the name it is
// written before the token is, so that none is kept that nobody knows of or under the name of another; that is no event
// yet.
func (e *Engine) KeepTracker(ctx context.Context, address, as string) error {
	return e.write(ctx, journal.Person, func(c *change) error {
		m, err := c.Machine()
		if err != nil {
			return err
		}
		at := slices.IndexFunc(m.Trackers, func(t TrackerToken) bool { return t.Address == address })
		if at < 0 {
			m.Trackers = append(m.Trackers, TrackerToken{Address: address, As: as})
		} else {
			m.Trackers[at].As = as
		}
		if err := c.UpdateMachine(m); err != nil || as == "" {
			return err
		}
		return c.event(journal.Scope{}, machineTrackers, "token saved for "+address)
	})
}

// DropTracker records that the token for the address is gone.
func (e *Engine) DropTracker(ctx context.Context, address string) error {
	return e.write(ctx, journal.Person, func(c *change) error {
		m, err := c.Machine()
		if err != nil {
			return err
		}
		left := slices.DeleteFunc(slices.Clone(m.Trackers), func(t TrackerToken) bool { return t.Address == address })
		if len(left) == len(m.Trackers) {
			return nil
		}
		m.Trackers = left
		if err := c.UpdateMachine(m); err != nil {
			return err
		}
		return c.event(journal.Scope{}, machineTrackers, "token removed for "+address)
	})
}

// TrackerUsers are the projects whose person lets Reel move cards on the tracker at the address with the token they
// saved for it, in their order.
func TrackerUsers(tx Tx, address string) ([]Project, error) {
	all, err := tx.Projects()
	if err != nil {
		return nil, err
	}
	var out []Project
	for _, p := range all {
		// One whose record cannot be read is left out: its section of the board says the fault.
		if board, err := BoardOf(p); p.BoardDigest != "" && err == nil && board.Address == address && board.From == "" {
			out = append(out, p)
		}
	}
	return out, nil
}
