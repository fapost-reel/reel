package nodes

import (
	"context"
	"fmt"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/reach"
)

// A yes is a decision of the run, kept with the digest of what was shown.
const sendDecision = "send"

// yes is the digest of the last thing the person said yes to sending in a run, or "".
func (c *change) yes(run string) (digest string, err error) {
	list, err := c.Decisions(run)
	for _, d := range list {
		if d.Kind == sendDecision {
			digest = d.Reason
		}
	}
	return digest, err
}

// Sending says how far a run may be taken now, never reach.Ask, and the digest of the person's last
// yes when what is sent has to be shown first, as for a manual run it has whenever anything leaves the
// machine; "" when nothing has to be, or no yes was given.
func (e *Engine) Sending(ctx context.Context, run string) (to reach.Level, show bool, yes string, err error) {
	err = e.Store.Read(ctx, func(tx Tx) error {
		r, err := tx.Run(run)
		if err != nil {
			return err
		}
		to, show, yes, err = (&change{Tx: tx}).sending(r)
		return err
	})
	return to, show, yes, err
}

func (c *change) sending(r Run) (to reach.Level, show bool, yes string, err error) {
	p, err := c.Project(r.Project)
	if err != nil {
		return "", false, "", err
	}
	to, show = reach.Effective(r.Reach, p.Reach)
	// A run a person started is theirs to send: it is shown before anything leaves the machine.
	// An autopilot run goes to the level by itself, so only the level asks for it.
	show = show || !r.Mode.Autopilot() && to != reach.Commit
	// CI runs on a pull request. Work with a check left to it goes no other way without the person.
	if to == reach.Commit || to == reach.Branch {
		left, err := LeftOf(c, r.ID)
		if err != nil {
			return "", false, "", err
		}
		show = show || len(left) > 0
	}
	if show {
		yes, err = c.yes(r.ID)
	}
	return to, show, yes, err
}

// Previewed is what was found out about a ship before it is claimed: how far it was to go, what
// the person had said yes to, and the digest of what would be sent now, "" when that is not known.
type Previewed struct {
	To          reach.Level
	Yes, Digest string
}

// Sent is under what a ship was claimed: the request says no more than this.
type Sent struct {
	To    reach.Level
	Shown string
}

// ClaimShip is Claim for the stage that sends. It decides in the one transaction how far the run
// goes now. When that has to be shown and there is no yes for it, the run waits for one, in every
// mode, no attempt is spent and held is true. A yes is used up when what would be sent is not what
// was shown.
func (e *Engine) ClaimShip(ctx context.Context, node string, seen Previewed) (a Attempt, sent Sent, held bool, err error) {
	err = e.write(ctx, journal.Reel, func(c *change) error {
		r, n, before, err := c.claimable(node)
		if err != nil {
			return err
		}
		// A pause comes before the question whether to send.
		if held, err = e.holdIfAsked(c, &r, &n); held || err != nil {
			return err
		}
		to, show, yes, err := c.sending(r)
		if err != nil {
			return err
		}
		// What was previewed says something only of the level and the yes it was made under.
		stale := seen.Digest != "" && seen.To == to && seen.Yes == yes && seen.Digest != yes
		if show && (yes == "" || stale) {
			held = true
			_, err := e.settle(c, &r, &n, Situation{Need: NeedSend}, pending{})
			return err
		}
		sent = Sent{To: to, Shown: yes}
		if a, err = c.claim(&r, &n, before); err != nil {
			return err
		}
		// What is sent under a nearer level is not merged when the level is raised later: that is no
		// yes to this one.
		if r.Reach == reach.Merge && to != reach.Merge {
			return c.once(&r, PullLeft, sentNearer, PullMerged, PullLeft)
		}
		return nil
	})
	return a, sent, held, err
}

// Send is a person's yes to what a run that waits to be seen would send, named by its digest. The
// run goes on; a ship that would send anything else refuses.
func (e *Engine) Send(ctx context.Context, run, digest string) error {
	if !artifacts.IsDigest(digest) {
		return fmt.Errorf("%w: %q names nothing that was shown", ErrRefused, digest)
	}
	return e.write(ctx, journal.Person, func(c *change) error {
		r, n, err := c.waiting(run, NeedSend)
		if err != nil {
			return err
		}
		if err := c.decide(Decision{Scope: nodeScope(&r, &n), Kind: sendDecision, Question: "Send the work as it was shown?", Options: []string{sendDecision, "close"}, Choice: sendDecision, Reason: digest}); err != nil {
			return err
		}
		return c.goOn(&r)
	})
}
