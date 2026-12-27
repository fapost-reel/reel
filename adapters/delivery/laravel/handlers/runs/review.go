package runs

import (
	"context"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/nodes"
)

// Review is the review of the pull request a run opened, as it was last read from the forge.
type Review struct {
	// Read says that it was read, Over that it was read for the last time. Error says why what was read
	// cannot be shown.
	Read  bool   `json:"read"`
	Over  bool   `json:"over"`
	Error string `json:"error"`
	// Unread is why it is not read since UnreadAt, "" when it is.
	Unread   string     `json:"unread"`
	UnreadAt *time.Time `json:"unreadAt"`
	// Rounds counts those of the people together.
	Rounds    int        `json:"rounds"`
	Reviewers []Reviewer `json:"reviewers"`

	digest  string
	updates []string
}

// Reviewer is who was asked for a review or gave one, "" for one the forge does not name.
type Reviewer struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	// State is whose turn it is, "" when that is not known.
	State  string        `json:"state"`
	Rounds []ReviewRound `json:"rounds"`
}

// ReviewRound is a round of one reviewer. The last may only be waited for: then Reviewed is false.
type ReviewRound struct {
	Verdict  string `json:"verdict"`
	Reviewed bool   `json:"reviewed"`
	// Review and Fixes are the waits for them, null where nobody waited.
	Review *ReviewWait `json:"review"`
	Fixes  *ReviewWait `json:"fixes"`
}

// ReviewWait is a wait by the times of the forge. To is null while it goes on; with Why neither is known.
type ReviewWait struct {
	From *time.Time `json:"from"`
	To   *time.Time `json:"to"`
	Why  string     `json:"why"`
}

// loadReview fills in what the records say of the review, null for a run that opened no pull request.
func (l *loaded) loadReview(tx nodes.Tx, run nodes.Run) error {
	opened, err := tx.RunEvents(nodes.EventFilter{Run: run.ID, Types: []string{nodes.PullOpened}, Limit: 1})
	if err != nil || len(opened) == 0 {
		return err
	}
	standing, err := nodes.ReviewsOf(tx, run.ID)
	if err != nil {
		return err
	}
	pull, err := nodes.PullOf(tx, run.ID)
	if err != nil {
		return err
	}
	l.Review = &Review{Read: standing.Digest != "", Over: standing.Over, Unread: standing.Unread, Reviewers: []Reviewer{}, digest: standing.Digest}
	// The names of the adapters, which begin their errors, tell a person nothing.
	for _, name := range []string{"ship: ", "github: ", "gitlab: "} {
		l.Review.Unread = strings.TrimPrefix(l.Review.Unread, name)
	}
	if standing.Unread != "" {
		l.Review.UnreadAt = &standing.UnreadAt
	}
	for _, u := range pull.Updates {
		l.Review.updates = append(l.Review.updates, u.Commit)
	}
	for i, o := range l.Outside {
		switch {
		case o.Signal != string(external.Approved):
		case standing.Unread != "":
			l.Outside[i].Stuck = "unread"
		case standing.Over:
			l.Outside[i].Stuck = "over"
		}
	}
	return nil
}

// withReview counts the rounds of what was read. A reading that cannot be opened says so in their place.
func (h *Handler) withReview(ctx context.Context, run *Run) *Run {
	if run == nil || run.Review == nil || run.Review.digest == "" {
		return run
	}
	read, err := h.Engine.Reviews(ctx, run.Review.digest)
	if err != nil {
		h.Log.Warn("the reviews of a run cannot be read", "run", run.ID, "digest", run.Review.digest, "error", err)
		run.Review.Error = "What was read of the reviews cannot be opened: its file was changed or removed outside Reel."
		return run
	}
	rounds := external.RoundsOf(read, run.Review.updates)
	run.Review.Rounds = rounds.Pull.Count
	for _, r := range rounds.Reviewers {
		one := Reviewer{Name: r.Who.Name, Kind: string(r.Who.Kind), State: string(r.State), Rounds: []ReviewRound{}}
		for _, round := range r.Rounds {
			one.Rounds = append(one.Rounds, ReviewRound{Verdict: string(round.Verdict), Reviewed: !round.First.IsZero(),
				Review: waited(round.Review), Fixes: waited(round.Fixes)})
		}
		run.Review.Reviewers = append(run.Review.Reviewers, one)
	}
	return run
}

func waited(s external.Span) *ReviewWait {
	if s == (external.Span{}) {
		return nil
	}
	out := &ReviewWait{Why: string(s.Why)}
	if !s.From.IsZero() {
		out.From = &s.From
	}
	if !s.To.IsZero() {
		out.To = &s.To
	}
	return out
}
