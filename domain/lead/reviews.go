package lead

import (
	"context"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
)

// The reviews of every pull request that a run sent are read until it is merged or closed, and once more
// then: what was said right before the end counts too. They have a loop of their own beside the watch of
// watch.go, with its times: neither a merge nor a run waits for a reading.

// readPatience is how long a failure that passes by itself, such as a lost network, is taken for one that
// will. After it the page says that the reviews are not read.
const readPatience = 24 * time.Hour

// readingReviews reads the reviews of one pull request at once and then every WatchPoll, until ctx ends.
func (l *Leader) readingReviews(ctx context.Context) {
	ticker := time.NewTicker(orElse(l.WatchPoll, 30*time.Second))
	defer ticker.Stop()
	// failing is since when the readings of a run fail with what passes by itself.
	next, failing := map[string]time.Time{}, map[string]time.Time{}
	for ctx.Err() == nil {
		l.watch(ctx, next, l.reviewable, func(ctx context.Context, w watched) bool { return l.readReviews(ctx, w, failing) })
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// reviewable are the runs whose reviews are still to be read: not those whose end was read, nor those that
// ended and cannot be read.
func (l *Leader) reviewable(ctx context.Context) ([]watched, error) {
	return l.senders(ctx, func(tx nodes.Tx, w *watched) (bool, error) {
		read, err := nodes.ReviewsOf(tx, w.run.ID)
		if err != nil || read.Over || read.Closed {
			return false, err
		}
		ended, err := tx.RunEvents(nodes.EventFilter{Run: w.run.ID, Types: []string{nodes.PullMerged, nodes.PullUnwatched}, Limit: 1})
		// The look after the end has a turn of its own, which is now.
		if len(ended) > 0 {
			w.turn += " ended"
		}
		return true, err
	})
}

// readReviews reads the reviews of one pull request, and reports false for a run with none.
func (l *Leader) readReviews(ctx context.Context, w watched, failing map[string]time.Time) (looked bool) {
	pull, ok := l.pull(ctx, w)
	if !ok {
		return false
	}
	asking, cancel := context.WithTimeout(ctx, watchLook)
	defer cancel()
	read, err := l.Outbox.Reviews(asking, w.root, w.account, pull)
	if ctx.Err() != nil {
		return true
	}
	live, now := context.WithoutCancel(ctx), l.Engine.Now()
	if err == nil {
		delete(failing, w.run.ID)
		err = l.Engine.RecordReviews(live, w.run.ID, read)
	} else {
		l.log().Debug("the reviews cannot be read", "run", w.run.ID, "error", err)
		why := executors.FailureOf(err)
		goes := asking.Err() != nil || passes(why.Kind)
		if goes {
			if _, seen := failing[w.run.ID]; !seen {
				failing[w.run.ID] = now
			}
			if now.Sub(failing[w.run.ID]) < readPatience {
				return true
			}
		}
		err = l.Engine.ReviewsUnread(live, w.run.ID, string(artifacts.Redact([]byte(why.Message))), !goes)
	}
	if err != nil {
		l.log().Error("what was read of the reviews could not be written", "run", w.run.ID, "error", err)
	}
	return true
}
