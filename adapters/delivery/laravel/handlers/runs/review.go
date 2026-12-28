package runs

import (
	"context"
	"log/slog"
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

// OutsideOf are the stages of a run outside Reel, and what the records say of the review of its pull request, nil for a
// run that opened none.
func OutsideOf(tx nodes.Tx, run nodes.Run, now time.Time) ([]Outside, *Review, error) {
	waits, err := nodes.WaitsOf(tx, run)
	if err != nil {
		return nil, nil, err
	}
	outside := []Outside{}
	for _, w := range waits {
		out := Outside{Name: w.Name, Signal: string(w.Signal), Wait: w.Seq}
		if w.Seq != 0 {
			out.Span = &Span{From: w.Began, To: w.Began.Add(w.Lasted(now)), Open: w.Open()}
		}
		outside = append(outside, out)
	}
	opened, err := tx.RunEvents(nodes.EventFilter{Run: run.ID, Types: []string{nodes.PullOpened}, Limit: 1})
	if err != nil || len(opened) == 0 {
		return outside, nil, err
	}
	standing, err := nodes.ReviewsOf(tx, run.ID)
	if err != nil {
		return nil, nil, err
	}
	pull, err := nodes.PullOf(tx, run.ID)
	if err != nil {
		return nil, nil, err
	}
	review := &Review{Read: standing.Digest != "", Over: standing.Over, Unread: Unread(standing.Unread), Reviewers: []Reviewer{}, digest: standing.Digest}
	if standing.Unread != "" {
		review.UnreadAt = &standing.UnreadAt
	}
	for _, u := range pull.Updates {
		review.updates = append(review.updates, u.Commit)
	}
	for i, o := range outside {
		switch {
		case o.Signal != string(external.Approved):
		case standing.Unread != "":
			outside[i].Stuck = "unread"
		case standing.Over:
			outside[i].Stuck = "over"
		}
	}
	return outside, review, nil
}

// Unread is why something is not read, for a person: the names of the adapters, which begin their errors, tell them
// nothing.
func Unread(why string) string {
	for _, name := range []string{"ship: ", "github: ", "gitlab: "} {
		why = strings.TrimPrefix(why, name)
	}
	return why
}

// WithRounds counts the rounds of what was read. A reading that cannot be opened says so in their place.
func WithRounds(ctx context.Context, engine *nodes.Engine, log *slog.Logger, run string, review *Review) {
	if review == nil || review.digest == "" {
		return
	}
	read, err := engine.Reviews(ctx, review.digest)
	if err != nil {
		log.Warn("the reviews of a run cannot be read", "run", run, "digest", review.digest, "error", err)
		review.Error = "What was read of the reviews cannot be opened: its file was changed or removed outside Reel."
		return
	}
	rounds := external.RoundsOf(read, review.updates)
	review.Rounds = rounds.Pull.Count
	for _, r := range rounds.Reviewers {
		one := Reviewer{Name: r.Who.Name, Kind: string(r.Who.Kind), State: string(r.State), Rounds: []ReviewRound{}}
		for _, round := range r.Rounds {
			one.Rounds = append(one.Rounds, ReviewRound{Verdict: string(round.Verdict), Reviewed: !round.First.IsZero(),
				Review: waited(round.Review), Fixes: waited(round.Fixes)})
		}
		review.Reviewers = append(review.Reviewers, one)
	}
}

func (h *Handler) withReview(ctx context.Context, run *Run) *Run {
	if run != nil {
		WithRounds(ctx, h.Engine, h.Log, run.ID, run.Review)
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
