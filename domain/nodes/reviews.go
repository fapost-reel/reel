package nodes

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/journal"
)

// PullReviews is written when a reading of the reviews of a run's pull request differs from the one
// before, or follows one that failed. Its reason is the digest of the reading, with " over" for one of a
// pull request that is merged or closed: it is the last.
const PullReviews = "pull.reviews"

// PullReviewsUnread is written when the reviews cannot be read and a repeat did not help. Its reason
// says why, after "over: " when the pull request has ended and no repeat will.
const PullReviewsUnread = "pull.reviews_unread"

const (
	readOver   = " over"
	unreadOver = "over: "
)

// ReviewsStanding is what the records say of the reviews of a run's pull request.
type ReviewsStanding struct {
	// Digest is of the last reading, "" before any. Over says that no other follows, and At is when it
	// was written.
	Digest string
	Over   bool
	At     time.Time
	// Unread is why the reviews are not read since UnreadAt, "" when they are. Closed says that they will
	// not be.
	Unread   string
	UnreadAt time.Time
	Closed   bool
}

// LastMove is the last event of a run, none for one without any. A reading of the reviews and what happens
// to the card of its issue are passed over: neither says that the run moved.
func LastMove(tx Tx, run string) ([]journal.Event, error) {
	f := EventFilter{Run: run, Limit: 1}
	for {
		last, err := tx.RunEvents(f)
		if err != nil || len(last) == 0 || last[0].Type != PullReviews && last[0].Type != PullReviewsUnread && !strings.HasPrefix(last[0].Type, external.CardEvents) {
			return last, err
		}
		f.Before = last[0].Seq
	}
}

// ReviewsOf reads that standing.
func ReviewsOf(tx Tx, run string) (s ReviewsStanding, err error) {
	events, err := tx.RunEvents(EventFilter{Run: run, Types: []string{PullReviews, PullReviewsUnread}})
	for _, e := range events {
		switch e.Type {
		case PullReviews:
			digest, over := strings.CutSuffix(e.Reason, readOver)
			s = ReviewsStanding{Digest: digest, Over: over, At: e.RecordedAt}
		case PullReviewsUnread:
			if s.Unread == "" {
				s.UnreadAt = e.RecordedAt
			}
			s.Unread, s.Closed = strings.CutPrefix(e.Reason, unreadOver)
		}
	}
	return s, err
}

// RecordReviews records a reading of the reviews of a run's pull request when it says something new. An
// approval in it ends the external stage that waits for one, at the time it was given; a reading that
// says nothing new does so too, for a stage that began since.
func (e *Engine) RecordReviews(ctx context.Context, run string, read forge.Reviews) error {
	content, err := json.Marshal(read)
	if err != nil {
		return err
	}
	reason, err := e.Content.Put(ctx, content)
	if err != nil {
		return err
	}
	if !read.Ended.IsZero() {
		reason += readOver
	}
	return e.write(ctx, journal.Reel, func(c *change) error {
		r, err := c.Run(run)
		if err != nil {
			return err
		}
		last, err := c.RunEvents(EventFilter{Run: run, Types: []string{PullReviews, PullReviewsUnread}, Limit: 1})
		if err != nil {
			return err
		}
		if len(last) == 0 || last[0].Type != PullReviews || last[0].Reason != reason {
			if err := c.event(runScope(&r), PullReviews, reason); err != nil {
				return err
			}
		}
		return c.endApproved(&r, read.Approved)
	})
}

// endApproved ends the stage of a run that waits for an approval, if one does, by the one given at since,
// zero for none. The end is no earlier than the stage began and no later than now.
func (c *change) endApproved(r *Run, since time.Time) error {
	if since.IsZero() {
		return nil
	}
	waits, err := WaitsOf(c, *r)
	if err != nil {
		return err
	}
	at := slices.IndexFunc(waits, func(w external.Wait) bool { return w.Open() && w.Signal == external.Approved })
	if at < 0 {
		return nil
	}
	then := since.UTC()
	if then.Before(waits[at].Began) {
		then = waits[at].Began
	}
	if then.After(c.now) {
		then = c.now
	}
	return c.endWait(r, waits, at, then)
}

// ReviewsUnread records that the reviews of a run's pull request cannot be read, once until they are.
// lasting says that a repeat would meet the same: after the pull request has ended that is the last word,
// and it is written although a failure stands already.
func (e *Engine) ReviewsUnread(ctx context.Context, run, reason string, lasting bool) error {
	return e.write(ctx, journal.Reel, func(c *change) error {
		r, err := c.Run(run)
		if err != nil {
			return err
		}
		s, err := ReviewsOf(c, run)
		if err != nil {
			return err
		}
		ended, err := c.RunEvents(EventFilter{Run: run, Types: []string{PullMerged, PullUnwatched}, Limit: 1})
		if err != nil {
			return err
		}
		last := lasting && len(ended) > 0
		if s.Closed || s.Unread != "" && !last {
			return nil
		}
		if last {
			reason = unreadOver + reason
		}
		return c.event(runScope(&r), PullReviewsUnread, reason)
	})
}

// Reviews is a reading by its digest.
func (e *Engine) Reviews(ctx context.Context, digest string) (read forge.Reviews, err error) {
	content, err := e.Content.Get(ctx, digest)
	if err == nil {
		err = json.Unmarshal(content, &read)
	}
	return read, err
}

// lastReading reports an event after which no approval is read by itself.
func lastReading(e journal.Event) bool {
	return e.Type == PullReviewsUnread || e.Type == PullReviews && strings.HasSuffix(e.Reason, readOver)
}

// mayBeApproved reports whether, by the event of that number, an approval could still be read.
func mayBeApproved(tx Tx, run string, by int64) (bool, error) {
	last, err := tx.RunEvents(EventFilter{Run: run, Types: []string{PullReviews, PullReviewsUnread}, Before: by, Limit: 1})
	return len(last) == 0 || !lastReading(last[0]), err
}
