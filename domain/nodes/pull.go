package nodes

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/journal"
)

// The two ways a run that was to be merged ends.
const (
	PullMerged = "pull.merged"
	PullLeft   = "pull.left"
)

// PullReady is written when the checks passed and a person is asked whether to merge. Its reason
// is the commit they are asked about.
const PullReady = "pull.ready"

// PullUpdated is written before the branch of a pull request is brought up to date. Its reason is
// "<commit> <base>", with " held" when a person has to say yes to merging the commit.
const PullUpdated = "pull.update"

// MaxPullUpdates is how often the branch of one run's pull request is brought up to date: a default
// branch that never rests must not keep a run updating for ever.
const MaxPullUpdates = 3

// PullUpdate is a commit that was made to bring the branch of a pull request up to date.
type PullUpdate struct {
	// Commit joins the one before with Base, a commit of the default branch.
	Commit, Base string
	// Held says that it raises the version, or that this is not known.
	Held bool
	At   time.Time
}

// UpdatePull records that the branch of a run's pull request, which holds from, is to hold commit.
// It comes before the push, so that whatever the push came to is known for Reel's own. The same
// record again writes nothing.
func (e *Engine) UpdatePull(ctx context.Context, run, from, commit, base string, held bool) error {
	refused := func(why string) error { return fmt.Errorf("%w: %s", ErrRefused, why) }
	for _, word := range []string{commit, base} {
		if len(strings.Fields(word)) != 1 || strings.Fields(word)[0] != word {
			return refused("the update names no commit")
		}
	}
	return e.write(ctx, journal.Reel, func(c *change) error {
		r, err := c.Run(run)
		if err != nil {
			return err
		}
		p, err := PullOf(c, run)
		if err != nil {
			return err
		}
		n := len(p.Updates)
		switch {
		case p.Ended:
			return refused("the wait for the merge has ended")
		case n > 0 && p.Updates[n-1].Commit == commit && p.Updates[n-1].Base == base:
			return nil
		case n > 0 && p.Updates[n-1].Commit != from:
			return refused("the branch was brought up to date since")
		case n >= MaxPullUpdates:
			return refused("the branch was brought up to date as often as it may be")
		}
		reason := commit + " " + base
		if held {
			reason += " held"
		}
		return c.event(runScope(&r), PullUpdated, reason)
	})
}

// Pull records how the pull request of a run that was to be merged ended: merged, or left open
// with the reason. The first word stands.
func (e *Engine) Pull(ctx context.Context, run string, merged bool, reason string) error {
	kind := PullLeft
	if merged {
		kind = PullMerged
	}
	return e.once(ctx, run, kind, reason, PullMerged, PullLeft)
}

// AskMerge records that the checks passed and a person is asked whether to merge commit. It is
// asked once for a commit, only about the last one of the branch, and not about a run whose wait has
// ended.
func (e *Engine) AskMerge(ctx context.Context, run, commit string) error {
	return e.write(ctx, journal.Reel, func(c *change) error {
		r, err := c.Run(run)
		if err != nil {
			return err
		}
		p, err := PullOf(c, run)
		if err != nil {
			return err
		}
		if n := len(p.Updates); p.Ended || p.Commit != "" || n > 0 && p.Updates[n-1].Commit != commit {
			return nil
		}
		return c.event(runScope(&r), PullReady, commit)
	})
}

// The answer to that question is a decision of the run.
const (
	mergeDecision = "merge"
	leaveOpen     = "leave"
)

// AllowMerge is a person's yes to merging the commit they were shown.
func (e *Engine) AllowMerge(ctx context.Context, run, commit string) error {
	return e.answerMerge(ctx, run, commit, mergeDecision)
}

// LeaveOpen is a person's no: the pull request stays as it is.
func (e *Engine) LeaveOpen(ctx context.Context, run, commit string) error {
	return e.answerMerge(ctx, run, commit, leaveOpen)
}

func (e *Engine) answerMerge(ctx context.Context, run, commit, choice string) error {
	return e.write(ctx, journal.Person, func(c *change) error {
		r, err := c.Run(run)
		if err != nil {
			return err
		}
		asked, err := PullOf(c, run)
		if err != nil {
			return err
		}
		if !asked.Waits() || asked.Commit != commit {
			return fmt.Errorf("%w: no question about merging that commit waits for an answer", ErrRefused)
		}
		if err := c.decide(Decision{Scope: runScope(&r), Kind: mergeDecision, Question: "Merge the pull request?", Options: []string{mergeDecision, leaveOpen}, Choice: choice, Reason: commit}); err != nil {
			return err
		}
		if choice == mergeDecision {
			return nil
		}
		return c.event(runScope(&r), PullLeft, "it was left open, as you chose")
	})
}

// PullStanding is what the records say of the pull request of a run that is to be merged.
type PullStanding struct {
	// Commit is the one a person was asked about, "" until then.
	Commit string
	// Yes is when they said to merge it, zero before.
	Yes time.Time
	// Updates are the commits made since the run sent its pull request, the oldest first, and
	// Answered when a person last said yes about whichever commit.
	Updates  []PullUpdate
	Answered time.Time
	// Ended says that the run has said how the wait ended.
	Ended bool
}

// Waits reports whether it is a person that is waited for.
func (p PullStanding) Waits() bool { return p.Commit != "" && p.Yes.IsZero() && !p.Ended }

// PullOf reads how the pull request of a run stands. An update takes back the question and the yes:
// they were about the commit before.
func PullOf(tx Tx, run string) (p PullStanding, err error) {
	events, err := tx.RunEvents(EventFilter{Run: run, Types: []string{PullReady, PullUpdated, PullMerged, PullLeft}})
	if err != nil {
		return p, err
	}
	asked := false
	for _, e := range events {
		switch e.Type {
		case PullReady:
			p.Commit, asked = e.Reason, true
		case PullUpdated:
			words := strings.Fields(e.Reason)
			if len(words) < 2 {
				return p, fmt.Errorf("an update of a pull request cannot be read: %q", e.Reason)
			}
			p.Updates = append(p.Updates, PullUpdate{Commit: words[0], Base: words[1], Held: len(words) > 2, At: e.RecordedAt})
			p.Commit = ""
		default:
			p.Ended = true
		}
	}
	if !asked {
		return p, nil
	}
	decisions, err := tx.Decisions(run)
	for _, d := range decisions {
		if d.Kind != mergeDecision || d.Choice != mergeDecision {
			continue
		}
		p.Answered = d.At
		if p.Commit != "" && d.Reason == p.Commit {
			p.Yes = d.At
		}
	}
	return p, err
}
