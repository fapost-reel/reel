package nodes

import (
	"context"
	"fmt"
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
// asked once, and not about a run whose wait has ended.
func (e *Engine) AskMerge(ctx context.Context, run, commit string) error {
	return e.once(ctx, run, PullReady, commit, PullReady, PullMerged, PullLeft)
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
	// Ended says that the run has said how the wait ended.
	Ended bool
}

// Waits reports whether it is a person that is waited for.
func (p PullStanding) Waits() bool { return p.Commit != "" && p.Yes.IsZero() && !p.Ended }

// PullOf reads how the pull request of a run stands.
func PullOf(tx Tx, run string) (p PullStanding, err error) {
	events, err := tx.RunEvents(EventFilter{Run: run, Types: []string{PullReady, PullMerged, PullLeft}})
	if err != nil {
		return p, err
	}
	for _, e := range events {
		if e.Type == PullReady {
			p.Commit = e.Reason
		} else {
			p.Ended = true
		}
	}
	if p.Commit == "" {
		return p, nil
	}
	decisions, err := tx.Decisions(run)
	for _, d := range decisions {
		if d.Kind == mergeDecision && d.Choice == mergeDecision {
			p.Yes = d.At
		}
	}
	return p, err
}
