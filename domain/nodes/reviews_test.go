package nodes_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// byApproval gives the route of T1 stages after ship, the ones named "team-review" to be ended by the
// approval of the pull request and the others by a person.
func (h *harness) byApproval(names ...string) {
	h.shipping()
	route := h.source.Proc.Routes[process.T1]
	route.External = nil
	for _, name := range names {
		signal := external.Person
		if name == "team-review" {
			signal = external.Approved
		}
		route.External = append(route.External, external.Stage{Name: name, Signal: signal})
	}
	h.source.Proc.Routes[process.T1] = route
}

// clock has the engine tell the time that the returned pointer holds.
func (h *harness) clock() *time.Time {
	now := h.engine.Now()
	h.engine.Now = func() time.Time { return now }
	return &now
}

func (h *harness) reviewsOf(run string) (got nodes.ReviewsStanding) {
	h.Helper()
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { got, err = nodes.ReviewsOf(tx, run); return err }))
	return got
}

func open(approved time.Time) forge.Reviews {
	return forge.Reviews{Author: "author", Opened: []time.Time{time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}, Approved: approved}
}

// The approval ends its stage at the time it was given and has the next one begin then, once.
func TestAnApprovalEndsItsStageAndNoOther(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.byApproval("team-review", "qa")
	now := h.clock()
	r := h.manual("a")
	h.follow(r.ID)
	began := h.waits(r.ID)[0].Began
	*now = now.Add(time.Hour)
	h.must(h.engine.RecordReviews(h.ctx, r.ID, open(time.Time{})))
	if got := h.beyond(r.ID); got != firstWaits {
		t.Fatalf("without an approval: %s", got)
	}
	approved := began.Add(20 * time.Minute)
	for range 3 {
		h.must(h.engine.RecordReviews(h.ctx, r.ID, open(approved)))
	}
	if got := h.beyond(r.ID); got != secondWaits {
		t.Fatalf("approved: %s", got)
	}
	if w := h.waits(r.ID); !w[0].Ended.Equal(approved) || !w[1].Began.Equal(approved) {
		t.Errorf("ended %v, the next began %v, want %v", w[0].Ended, w[1].Began, approved)
	}
	if ended := h.said(external.Ended); len(ended) != 1 || ended[0].Actor != journal.Reel || !ended[0].RecordedAt.Equal(*now) {
		t.Errorf("%+v", ended)
	}
	if read := h.said(nodes.PullReviews); len(read) != 2 {
		t.Errorf("three readings of the same are %d events with the one before", len(read))
	}
}

func TestTheEndOfAStageIsWithinItsWait(t *testing.T) {
	for name, c := range map[string]struct {
		names []string
		// before is how long before the stage began the approval came.
		before, want time.Duration
	}{
		"before it began":  {names: []string{"team-review"}, before: time.Hour, want: 0},
		"from the future":  {names: []string{"team-review"}, before: -5 * time.Hour, want: 2 * time.Hour},
		"in between":       {names: []string{"team-review"}, before: -time.Hour, want: time.Hour},
		"behind the other": {names: []string{"qa", "team-review"}, before: time.Hour, want: 0},
	} {
		h := newHarness(t, nodes.Off)
		h.byApproval(c.names...)
		now := h.clock()
		r := h.manual("a")
		h.follow(r.ID)
		at := len(c.names) - 1
		if at > 0 {
			// It is the person's turn: the approval waits for it, and ends nothing of theirs.
			h.must(h.engine.RecordReviews(h.ctx, r.ID, open(now.Add(-c.before))))
			if w := h.waits(r.ID); !w[0].Open() || w[1].Seq != 0 {
				t.Fatalf("%s: %s", name, h.beyond(r.ID))
			}
			h.must(h.engine.EndExternal(h.ctx, r.ID, h.waits(r.ID)[0].Seq))
		}
		began := h.waits(r.ID)[at].Began
		*now = now.Add(2 * time.Hour)
		// Behind the other, nothing changed since the last reading: the stage is looked at all the same.
		h.must(h.engine.RecordReviews(h.ctx, r.ID, open(began.Add(-c.before))))
		if w := h.waits(r.ID)[at]; w.Open() || w.Seq == 0 || w.Ended.Sub(w.Began) != c.want {
			t.Errorf("%s: %+v", name, w)
		}
	}
}

// After the last reading no other comes to end a stage that begins only then: what was read last does.
func TestAStageThatBeginsAfterTheLastReadingEndsByIt(t *testing.T) {
	for name, approved := range map[string]bool{"approved": true, "not approved": false} {
		h := newHarness(t, nodes.Off)
		h.byApproval("qa", "team-review", "check")
		now := h.clock()
		r := h.manual("a")
		h.follow(r.ID)
		read := open(time.Time{})
		if approved {
			read.Approved = *now
		}
		read.Ended = *now
		h.must(h.engine.RecordReviews(h.ctx, r.ID, read))
		*now = now.Add(time.Hour)
		h.must(h.engine.EndExternal(h.ctx, r.ID, h.waits(r.ID)[0].Seq))
		w := h.waits(r.ID)
		if w[0].Open() || w[1].Seq == 0 || w[1].Open() == approved || (w[2].Seq != 0) != approved {
			t.Fatalf("%s: %s", name, h.beyond(r.ID))
		}
		if ended := h.said(external.Ended); approved && (!w[1].Ended.Equal(*now) || ended[0].Actor != journal.Person || ended[1].Actor != journal.Reel) {
			t.Errorf("%+v", ended)
		}
	}
}

func TestWhatAPersonEndedStaysEnded(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.byApproval("team-review", "qa")
	r := h.manual("a")
	h.follow(r.ID)
	h.must(h.engine.EndExternal(h.ctx, r.ID, h.waits(r.ID)[0].Seq))
	h.must(h.engine.RecordReviews(h.ctx, r.ID, open(h.engine.Now())))
	if got := h.beyond(r.ID); got != secondWaits || len(h.said(external.Ended)) != 1 {
		t.Errorf("%s", got)
	}
}

// A reading is written when it says something new, and its digest leads to the whole of it.
func TestAReadingIsWrittenWhenItChanged(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.shipping()
	now := h.clock()
	r := h.manual("a")
	h.follow(r.ID)
	if got := h.reviewsOf(r.ID); got != (nodes.ReviewsStanding{}) {
		t.Errorf("before any: %+v", got)
	}
	first := *now
	for range 2 {
		h.must(h.engine.RecordReviews(h.ctx, r.ID, open(time.Time{})))
		*now = now.Add(time.Hour)
	}
	got := h.reviewsOf(r.ID)
	if got.Digest == "" || got.Over || got.Unread != "" || !got.At.Equal(first) || len(h.said(nodes.PullReviews)) != 1 {
		t.Errorf("%+v, %d events", got, len(h.said(nodes.PullReviews)))
	}
	if read, err := h.engine.Reviews(h.ctx, got.Digest); err != nil || read.Author != "author" {
		t.Errorf("%+v %v", read, err)
	}
	over := open(time.Time{})
	over.Ended = *now
	h.must(h.engine.RecordReviews(h.ctx, r.ID, over))
	if last := h.reviewsOf(r.ID); !last.Over || last.Digest == got.Digest || len(h.said(nodes.PullReviews)) != 2 {
		t.Errorf("%+v", last)
	}
}

// A failure stands once until a reading or another reason follows it, and takes nothing away. After the end of the
// pull request it is said once more: then it is the last word.
func TestAFailureIsWrittenOnceAndTakesNothingAway(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.shipping()
	now := h.clock()
	r := h.manual("a")
	h.follow(r.ID)
	h.must(h.engine.RecordReviews(h.ctx, r.ID, open(time.Time{})))
	digest := h.reviewsOf(r.ID).Digest
	*now = now.Add(time.Hour)
	since := *now
	for _, why := range []string{"no account", "no account", "another reason: request 8F2A:01", "another reason: request 77C0:5D"} {
		h.must(h.engine.ReviewsUnread(h.ctx, r.ID, why, true))
		*now = now.Add(time.Hour)
	}
	got := h.reviewsOf(r.ID)
	if got.Digest != digest || got.Unread != "another reason: request 8F2A:01" || !got.UnreadAt.Equal(since) || got.Closed || len(h.said(nodes.PullReviewsUnread)) != 2 {
		t.Errorf("%+v, %d events", got, len(h.said(nodes.PullReviewsUnread)))
	}
	h.must(h.engine.RecordReviews(h.ctx, r.ID, open(time.Time{})))
	if got := h.reviewsOf(r.ID); got.Unread != "" || !got.UnreadAt.IsZero() || got.Digest != digest || len(h.said(nodes.PullReviews)) != 2 {
		t.Errorf("read again: %+v", got)
	}
	h.must(h.engine.ReviewsUnread(h.ctx, r.ID, "no account", true))
	h.must(h.engine.Landed(h.ctx, r.ID, *now))
	if h.reviewsOf(r.ID).Closed {
		t.Error("closed by a failure from before the merge")
	}
	// One that may pass is not the last word.
	h.must(h.engine.ReviewsUnread(h.ctx, r.ID, "no network", false))
	if got := h.reviewsOf(r.ID); got.Closed || got.Unread != "no network" {
		t.Errorf("closed by what passes: %+v", got)
	}
	for range 2 {
		h.must(h.engine.ReviewsUnread(h.ctx, r.ID, "no account", true))
	}
	if got := h.reviewsOf(r.ID); !got.Closed || got.Unread != "no account" || len(h.said(nodes.PullReviewsUnread)) != 5 {
		t.Errorf("after the merge: %+v, %d events", got, len(h.said(nodes.PullReviewsUnread)))
	}
}

// Without its event a reading is none: a content that was kept and not named ends no stage.
func TestAReadingThatCannotBeWrittenEndsNothing(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.byApproval("team-review")
	r := h.manual("a")
	h.follow(r.ID)
	h.engine.Content = full{}
	if err := h.engine.RecordReviews(h.ctx, r.ID, open(h.engine.Now())); err == nil || !strings.Contains(err.Error(), "disk") {
		t.Fatalf("%v", err)
	}
	if got := h.reviewsOf(r.ID); got != (nodes.ReviewsStanding{}) || !h.waits(r.ID)[0].Open() {
		t.Errorf("%+v, %s", got, h.beyond(r.ID))
	}
}

// What is kept says in what form it is. One without that is of the first, one of a newer Reel is not guessed at, and a
// Reel from before the forms had numbers reads this one as its own.
func TestAReadingSaysInWhatFormItIsKept(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.shipping()
	r := h.manual("a")
	h.follow(r.ID)
	want := open(time.Time{})
	h.must(h.engine.RecordReviews(h.ctx, r.ID, want))
	content, err := h.engine.Content.Get(h.ctx, h.reviewsOf(r.ID).Digest)
	h.must(err)
	var before forge.Reviews
	if err := json.Unmarshal(content, &before); err != nil || !reflect.DeepEqual(before, want) || !strings.Contains(string(content), `"schema":1`) {
		t.Errorf("%v, kept as %s", err, content)
	}
	for kept, newer := range map[string]bool{
		string(content): false,
		`{"author":"author","opened":["2026-12-01T00:00:00Z"]}`:            false,
		`{"schema":2,"author":"author","opened":["2026-12-01T00:00:00Z"]}`: true,
	} {
		digest, err := h.engine.Content.Put(h.ctx, []byte(kept))
		h.must(err)
		got, err := h.engine.Reviews(h.ctx, digest)
		if newer != (err != nil) || !newer && !reflect.DeepEqual(got, want) || newer && !reflect.DeepEqual(got, forge.Reviews{}) {
			t.Errorf("%s is read as %+v, %v", kept, got, err)
		}
	}
}
