package nodes

import (
	"context"
	"fmt"
	"strings"

	"github.com/fapost-reel/reel/domain/journal"
)

// What an attempt that ended with no result left in its tree is kept as an event of the attempt,
// and is no artifact: a reader would take one for a finished change.
const LeftKept = "change.kept"

// Kept is the tree an attempt left and the digest of its change from the base commit, "" where the
// tree does not differ from that commit.
type Kept struct{ Tree, Digest string }

// ParseKept reads the reason of a LeftKept event.
func ParseKept(reason string) (Kept, bool) {
	switch f := strings.Fields(reason); {
	case len(f) == 2 && f[0] == "tree":
		return Kept{Tree: f[1]}, true
	case len(f) == 4 && f[0] == "tree" && f[2] == "change":
		return Kept{Tree: f[1], Digest: f[3]}, true
	}
	return Kept{}, false
}

// KeptChange is what was kept of an attempt of a run, found false where nothing was.
func KeptChange(tx Tx, run, attempt string) (digest, tree string, found bool, err error) {
	events, err := tx.RunEvents(EventFilter{Run: run, Types: []string{LeftKept}})
	for _, e := range events {
		if k, ok := ParseKept(e.Reason); ok && e.Attempt == attempt {
			digest, tree, found = k.Digest, k.Tree, true
		}
	}
	return digest, tree, found, err
}

// KeepChange records the unfinished change of a lost attempt before its files are put back to
// where it began. It refuses (ErrRefused) where the attempt is over or no repeat is due any more, as
// after a person's stop: the files are then left as they are.
func (e *Engine) KeepChange(ctx context.Context, attempt, digest, tree string) error {
	return e.write(ctx, journal.Reel, func(c *change) error {
		r, n, a, err := c.held(attempt)
		if err != nil {
			return err
		}
		does, err := c.wouldDo(&r, &n, &a)
		if err != nil {
			return err
		}
		if does != Retry {
			return fmt.Errorf("%w: attempt %s is not one to repeat", ErrRefused, a.ID)
		}
		return c.keepChange(&r, &n, &a, digest, tree)
	})
}

// keepChange writes what an attempt left, once: a tree that is half put back is not the change any
// more. Whether it may be written is the caller's to say.
func (c *change) keepChange(r *Run, n *Node, a *Attempt, digest, tree string) error {
	if _, _, kept, err := KeptChange(c, r.ID, a.ID); err != nil || kept {
		return err
	}
	said := "tree " + tree
	if digest != "" {
		said += " change " + digest
	}
	return c.event(attemptScope(r, n, a), LeftKept, said)
}
