package nodes

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
)

// A yes is a decision of the run, kept with the digest of what was shown.
const sendDecision = "send"

// sendAndMerge is the choice of a send whose yes is to the merge too.
const sendAndMerge = "send_and_merge"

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
// machine, but for the resolution of a conflict at the level Merge; "" when nothing has to be, or no yes was given.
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

// Shipping is Sending for the stage that is about to push: it also asks whether the project is still
// trusted, since a no can come after the stage was claimed.
func (e *Engine) Shipping(ctx context.Context, run string) (to reach.Level, show bool, yes string, err error) {
	var r Run
	err = e.Store.Read(ctx, func(tx Tx) (err error) {
		if r, err = tx.Run(run); err != nil {
			return err
		}
		return trusted(tx, r.Project, "")
	})
	if err != nil {
		return "", false, "", err
	}
	return e.Sending(ctx, run)
}

func (c *change) sending(r Run) (to reach.Level, show bool, yes string, err error) {
	p, err := c.Project(r.Project)
	if err != nil {
		return "", false, "", err
	}
	to, show = reach.Effective(r.Reach, p.Reach)
	// A run a person started is theirs to send: it is shown before anything leaves the machine.
	// An autopilot run goes to the level by itself, so only the level asks for it.
	// A resolution is of work they sent already, into the request that is open, and its merge is asked
	// about all the same. Below the level Merge nothing asks there, so it is shown again.
	byHand := !r.Mode.Autopilot() && to != reach.Commit
	if byHand && to == reach.Merge {
		resolves, err := Resolves(c, r)
		if err != nil {
			return "", false, "", err
		}
		byHand = !resolves
	}
	show = show || byHand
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
		if held, err = c.holdUnproven(&r, &n, to); held || err != nil {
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

// levelLowered begins the reason of such a run.
const levelLowered = "the level is "

// holdUnproven stops a run whose level was lowered, after its verification, below the pull request whose
// check a criterion waits for, or whose conflict it resolves. So it does one with a criterion that goes on
// unproven only without stops, when it opens no pull request or its mode was changed. No yes sends it: the
// run waits at its verification again, the node of ship is over and no attempt of it is spent.
func (c *change) holdUnproven(r *Run, n *Node, to reach.Level) (bool, error) {
	open, err := OpenOf(c, r.ID)
	if err != nil {
		return false, err
	}
	var left []string
	for _, row := range open {
		left = append(left, row.What+" could not be proven here")
	}
	if len(open) > 0 && r.Mode != AutopilotFree {
		why := unprovenHere + strings.Join(left, ", ") + `, and the run is no longer on the autopilot without stops: press "Verify again" to judge it anew`
		return c.holdShip(r, n, "the mode was changed", why)
	}
	if to == reach.PullRequest || to == reach.Merge {
		return false, nil
	}
	named, err := NamedOf(c, r.ID)
	if err != nil {
		return false, err
	}
	resolves, err := Resolves(c, *r)
	if err != nil || len(named) == 0 && len(open) == 0 && !resolves {
		return false, err
	}
	var what []string
	for _, row := range named {
		what = append(what, row.What+" is proven only by the check `"+row.Check+"` of a pull request")
	}
	what = append(what, left...)
	why := fmt.Sprintf(levelLowered+"%s now, so no pull request is opened, and %s: raise the level and press \"Verify again\"", to, strings.Join(what, ", "))
	// A resolution goes into the request that is there, or nowhere.
	if resolves {
		why = fmt.Sprintf(levelLowered+"%s now, so the resolution of the conflict is not sent to its pull request: raise the level and press \"Verify again\"", to)
	}
	return c.holdShip(r, n, "the level was lowered", why)
}

func (c *change) holdShip(r *Run, n *Node, over, why string) (bool, error) {
	if err := c.moveNode(r, n, NodeCancelled, over); err != nil {
		return false, err
	}
	return true, c.wait(r, n, NeedVerification, why)
}

// LoweredAt is the verification a run waits at although the node of ship came after it: its level or its
// mode was changed (holdUnproven).
func LoweredAt(r Run, made []Node) (Node, bool) {
	if r.Status != RunWaiting || r.Need != NeedVerification || len(made) == 0 || made[len(made)-1].Stage != process.Ship {
		return Node{}, false
	}
	for _, n := range slices.Backward(made) {
		if stage, _ := r.Route.Stage(n.Stage); stage.Output == artifacts.Verification && n.Output != "" {
			return n, true
		}
	}
	return Node{}, false
}

// Send is a person's yes to what a run that waits to be seen would send, named by its digest. merge
// is whether what was shown said that the yes is to the merge too: when that is no longer so, or is
// so now and was not shown, the yes is refused. The run goes on; a ship that would send anything else
// refuses.
func (e *Engine) Send(ctx context.Context, run, digest string, merge bool) error {
	if !artifacts.IsDigest(digest) {
		return fmt.Errorf("%w: %q names nothing that was shown", ErrRefused, digest)
	}
	if err := e.stillNoted(ctx, run); err != nil {
		return err
	}
	return e.write(ctx, journal.Person, func(c *change) error {
		r, n, err := c.waiting(run, NeedSend)
		if err != nil {
			return err
		}
		merges, err := c.mergesOnYes(r)
		if err != nil {
			return err
		}
		if merge != merges {
			return fmt.Errorf("%w: what would happen has changed since it was shown: look again", ErrRefused)
		}
		question, choice := "Send the work as it was shown?", sendDecision
		if merge {
			question, choice = "Send the work as it was shown, and merge it once its checks pass?", sendAndMerge
		}
		if err := c.decide(Decision{Scope: nodeScope(&r, &n), Kind: sendDecision, Question: question, Options: []string{choice, "close"}, Choice: choice, Reason: digest}); err != nil {
			return err
		}
		return c.goOn(&r)
	})
}

// askWithin is how long a press waits for the forge's word on the branch.
const askWithin = time.Minute

// stillNoted refuses the yes to a release's notes unless the forge says, in this very call, that the
// default branch holds nothing after what they tell. It is asked here, so that every press takes it:
// the run's own page, the release's and a proposal's. Ship and the merge ask again.
func (e *Engine) stillNoted(ctx context.Context, run string) error {
	var r Run
	var p Project
	if err := e.Store.Read(ctx, func(tx Tx) (err error) {
		if r, err = tx.Run(run); err != nil {
			return err
		}
		p, err = tx.Project(r.Project)
		return err
	}); err != nil || !r.Release {
		return err
	}
	unknown := func(why error) error {
		return fmt.Errorf("%w: it is not known whether anything was merged after the notes, so nothing is sent: %w: press again", ErrRefused, why)
	}
	if e.Branch == nil {
		return unknown(errors.New("this Reel cannot ask the forge"))
	}
	// A press holds off every other one on a run meanwhile, so a silent forge is not waited for long.
	asking, done := context.WithTimeout(ctx, askWithin)
	defer done()
	switch tip, err := e.Branch(asking, p.Path, p.Account); {
	case err != nil:
		return unknown(err)
	case tip != r.BaseCommit:
		return fmt.Errorf("%w: more was merged into the default branch after the notes were written, so nothing is sent: Add them to the notes", ErrRefused)
	}
	return nil
}

// MergesOnYes reports whether a yes to sending the run's work names its merge too: a release, or a
// small fix of class T0, at the level merge, whose checks Reel ran itself and left none to CI. What the
// merge asks a person about for another reason it asks all the same, such as a raised version of a
// fix.
func (e *Engine) MergesOnYes(ctx context.Context, run string) (merges bool, err error) {
	err = e.Store.Read(ctx, func(tx Tx) error {
		r, err := tx.Run(run)
		if err != nil {
			return err
		}
		merges, err = (&change{Tx: tx}).mergesOnYes(r)
		return err
	})
	return merges, err
}

func (c *change) mergesOnYes(r Run) (bool, error) {
	if !r.Release && (!r.Fix || r.Class != process.T0) {
		return false, nil
	}
	// The merge of a resolution is asked about, by a question that names the conflict.
	if resolves, err := Resolves(c, r); err != nil || resolves {
		return false, err
	}
	p, err := c.Project(r.Project)
	if err != nil {
		return false, err
	}
	if to, _ := reach.Effective(r.Reach, p.Reach); to != reach.Merge {
		return false, nil
	}
	left, err := LeftOf(c, r.ID)
	if err != nil || len(left) > 0 {
		return false, err
	}
	// A criterion not proven here is not told of with the yes to sending.
	open, err := OpenOf(c, r.ID)
	if err != nil || len(open) > 0 {
		return false, err
	}
	own, err := OwnChecksOf(c, r.ID)
	return own.All(), err
}

// OneYes reports whether the person's yes to sending the run's work was to its merge too and still
// holds: their last yes says so, and nothing has joined the branch since.
func OneYes(tx Tx, run string, standing PullStanding) (bool, error) {
	list, err := tx.Decisions(run)
	if err != nil || len(standing.Updates) > 0 {
		return false, err
	}
	choice := ""
	for _, d := range list {
		if d.Kind == sendDecision {
			choice = d.Choice
		}
	}
	return choice == sendAndMerge, nil
}
