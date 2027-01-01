package lead_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

func (w *world) reads() (n int) {
	w.outbox.set(func(o *outbox) { n = o.reads })
	return n
}

// readings are the reasons of the events about the reviews of a run, a digest cut to its first letters.
func (w *world) readings(run string) (out []string) {
	w.t.Helper()
	for _, e := range w.events(run, nodes.PullReviews) {
		digest, over, _ := strings.Cut(e.Reason, " ")
		out = append(out, strings.TrimSpace(digest[:4]+" "+over))
	}
	for _, e := range w.events(run, nodes.PullReviewsUnread) {
		out = append(out, "unread: "+e.Reason)
	}
	return out
}

func (w *world) standing(run string) (s nodes.ReviewsStanding) {
	w.t.Helper()
	w.read(func(tx nodes.Tx) (err error) { s, err = nodes.ReviewsOf(tx, run); return err })
	return s
}

var (
	noAccount = fault{executors.Authentication}
	noNetwork = fault{executors.Network}
)

// What was said shortly before the end is not lost: the pull request is read once more after it, at once
// and whatever its turn was, and never again.
func TestTheReviewsAreReadOnceMoreAfterTheEnd(t *testing.T) {
	for name, end := range map[string]func(*outbox){"merged": byHand, "closed": func(o *outbox) { o.closed = true }} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				r := w.opened("a")
				w.watched()
				first := w.standing(r.ID)
				if first.Digest == "" || first.Over {
					t.Fatalf("%q", w.readings(r.ID))
				}
				// So old that its turn comes once a day.
				time.Sleep(60 * 24 * time.Hour)
				stop := w.daemon(w.store)
				settle()
				approved := time.Now()
				w.outbox.set(func(o *outbox) { end(o); o.reviews.Approved = approved })
				// The watch sees the end within a day, and the reading follows it.
				time.Sleep(24*time.Hour + 10*time.Minute)
				synctest.Wait()
				stop()
				last := w.standing(r.ID)
				if !last.Over || last.Digest == first.Digest {
					t.Fatalf("%q", w.readings(r.ID))
				}
				if got, err := w.engine(w.store).Reviews(w.ctx, last.Digest); err != nil || !got.Approved.Equal(approved) {
					t.Errorf("%+v %v", got, err)
				}
				asked := w.reads()
				w.watched()
				if w.reads() != asked {
					t.Error("read again after a restart")
				}
			})
		})
	}
}

// Every run that sent a pull request is read, also one that Reel itself waits to merge, and at once after
// a restart.
func TestARunThatReelMergesIsReadToo(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		r := w.sentAndPending()
		if len(w.events(r.ID, nodes.PullReviews)) != 1 {
			t.Errorf("%q", w.readings(r.ID))
		}
		asked := w.reads()
		stop := w.daemon(w.store)
		defer stop()
		time.Sleep(time.Second)
		synctest.Wait()
		if w.reads() != asked+1 || len(w.events(r.ID, nodes.PullReviews)) != 1 {
			t.Errorf("%d looks after the restart, %q", w.reads()-asked, w.readings(r.ID))
		}
		w.outbox.set(green)
		settle()
		if len(w.events(r.ID, lead.PullMerged)) != 1 {
			t.Errorf("the merge was held back: %+v", w.events(r.ID, "pull."))
		}
		if !w.standing(r.ID).Over {
			t.Errorf("after the merge: %q", w.readings(r.ID))
		}
	})
}

// A refusal no repeat changes is said once. An open pull request is asked about all the same, and one
// that is over no more.
func TestARefusalIsSaidOnceAndEndsWithThePullRequest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.outbox.set(func(o *outbox) { o.readErr = noAccount })
		r := w.opened("a")
		asked := w.reads()
		w.watched()
		if got := w.readings(r.ID); w.reads() < asked+2 || len(got) != 1 || got[0] != "unread: "+noAccount.Error() {
			t.Fatalf("%d looks, %q", w.reads()-asked, got)
		}
		w.outbox.set(func(o *outbox) { o.readErr = nil })
		w.watched()
		if s := w.standing(r.ID); s.Unread != "" || s.Digest == "" {
			t.Fatalf("read again: %q", w.readings(r.ID))
		}
		w.outbox.set(func(o *outbox) { byHand(o); o.readErr = noAccount })
		w.watched()
		w.watched()
		if s := w.standing(r.ID); !s.Closed || s.Digest == "" {
			t.Fatalf("after the merge: %q", w.readings(r.ID))
		}
		asked = w.reads()
		w.watched()
		if w.reads() != asked {
			t.Errorf("asked %d times about one that is over", w.reads()-asked)
		}
	})
}

// What passes by itself is not said, until it has lasted a day; a merged one is asked about until it is
// read.
func TestAFailureThatPassesIsSaidAfterADay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		r := w.opened("a")
		w.outbox.set(func(o *outbox) { byHand(o); o.readErr = noNetwork })
		stop := w.daemon(w.store)
		defer stop()
		time.Sleep(23 * time.Hour)
		synctest.Wait()
		if s := w.standing(r.ID); s.Unread != "" {
			t.Fatalf("within the day: %q", w.readings(r.ID))
		}
		time.Sleep(3 * time.Hour)
		synctest.Wait()
		if s := w.standing(r.ID); s.Unread != noNetwork.Error() || s.Closed {
			t.Fatalf("after it: %+v %q", s, w.readings(r.ID))
		}
		w.outbox.set(func(o *outbox) { o.readErr = nil })
		time.Sleep(3 * time.Hour)
		synctest.Wait()
		if s := w.standing(r.ID); !s.Over || s.Unread != "" {
			t.Errorf("once it is back: %q", w.readings(r.ID))
		}
	})
}

// The day is counted over restarts: a Mac that sleeps at night has none in one piece.
func TestAFailureThatPassesIsSaidThoughReelIsStartedEveryDay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		r := w.opened("a")
		w.outbox.set(func(o *outbox) { o.readErr = noNetwork })
		for range 4 {
			stop := w.daemon(w.store)
			time.Sleep(10 * time.Hour)
			synctest.Wait()
			stop()
			time.Sleep(14 * time.Hour)
		}
		if got := w.events(r.ID, nodes.PullReviewsUnread); len(got) != 1 || got[0].Reason != noNetwork.Error() {
			t.Errorf("%q", w.readings(r.ID))
		}
	})
}

// A forge that does not answer holds the readings alone, and not for good.
func TestASilentForgeHoldsOnlyTheReadings(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.opened("a")
		w.outbox.set(func(o *outbox) { o.reading = func(ctx context.Context) { <-ctx.Done() } })
		w.reach(reach.Merge)
		w.outbox.set(green)
		b := w.auto("b", nodes.Free)
		asked := w.reads()
		stop := w.daemon(w.store)
		time.Sleep(time.Minute + 30*time.Second)
		synctest.Wait()
		if got := w.events(b.ID, lead.PullMerged); len(got) != 1 {
			t.Errorf("the merge was held back: %s", w.state(b.ID))
		}
		settle()
		if got := w.reads(); got < asked+2 {
			t.Errorf("a look that hangs was not ended: %d", got-asked)
		}
		// In the middle of one.
		stop()
		if got := w.readings(b.ID); len(got) != 0 {
			t.Errorf("%q", got)
		}
	})
}

// Many old pull requests, of which none can be read, take no turn of a new one.
func TestTheReviewsOfANewPullRequestAreNotHeldUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		for i := range 30 {
			w.opened(fmt.Sprintf("old%d", i))
		}
		time.Sleep(100 * 24 * time.Hour)
		r := w.opened("new")
		stop := w.daemon(w.store)
		defer stop()
		time.Sleep(time.Second)
		synctest.Wait()
		approved := time.Now()
		w.outbox.set(func(o *outbox) { o.reviews = forge.Reviews{Approved: approved} })
		time.Sleep(6 * time.Minute)
		synctest.Wait()
		if got := w.events(r.ID, nodes.PullReviews); len(got) != 2 {
			t.Errorf("not seen within its five minutes: %q", w.readings(r.ID))
		}
	})
}

func TestTheReviewsOfADisconnectedProjectAreNotRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.outbox.set(func(o *outbox) { o.readErr = noNetwork })
		r := w.opened("a")
		e := w.engine(w.store)
		w.must(e.DisconnectProject(w.ctx, w.project))
		w.outbox.set(func(o *outbox) { o.readErr = nil })
		asked := w.reads()
		w.watched()
		if w.reads() != asked || len(w.readings(r.ID)) != 0 {
			t.Fatalf("%d looks, %q", w.reads()-asked, w.readings(r.ID))
		}
		back, err := e.AddProject(w.ctx, root)
		w.must(err)
		w.must(e.SetTrust(w.ctx, back.ID, "", true))
		w.watched()
		if len(w.events(r.ID, nodes.PullReviews)) != 1 {
			t.Errorf("%q", w.readings(r.ID))
		}
	})
}
