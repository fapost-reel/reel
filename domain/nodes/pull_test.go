package nodes_test

import (
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

func (h *harness) pullOf(run string) (p nodes.PullStanding) {
	h.Helper()
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) {
		p, err = nodes.PullOf(tx, run)
		return err
	}))
	return p
}

// A branch that is brought up to date holds another commit: the question and the yes were about the
// one before.
func TestAnUpdatedPullRequestIsAskedAboutAnew(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.manual("a")
	h.must(h.engine.AskMerge(h.ctx, r.ID, "one"))
	h.must(h.engine.AllowMerge(h.ctx, r.ID, "one"))
	before := h.pullOf(r.ID)
	if before.Commit != "one" || before.Yes.IsZero() || before.Answered != before.Yes {
		t.Fatalf("%+v", before)
	}

	h.must(h.engine.UpdatePull(h.ctx, r.ID, "one", "two", "main1", false))
	got := h.pullOf(r.ID)
	if got.Commit != "" || !got.Yes.IsZero() || got.Answered != before.Answered || got.Waits() ||
		len(got.Updates) != 1 || got.Updates[0].Commit != "two" || got.Updates[0].Base != "main1" || got.Updates[0].Held {
		t.Fatalf("after the update: %+v", got)
	}
	// Only the last commit is asked about, once.
	h.must(h.engine.AskMerge(h.ctx, r.ID, "one"))
	if h.pullOf(r.ID).Waits() {
		t.Fatal("asked about the old commit")
	}
	h.must(h.engine.AskMerge(h.ctx, r.ID, "two"))
	h.must(h.engine.AskMerge(h.ctx, r.ID, "three"))
	if got := h.pullOf(r.ID); got.Commit != "two" || !got.Waits() || !got.Yes.IsZero() {
		t.Fatalf("asked anew: %+v", got)
	}
	if err := h.engine.AllowMerge(h.ctx, r.ID, "one"); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("a yes to the old commit: %v", err)
	}
	h.must(h.engine.AllowMerge(h.ctx, r.ID, "two"))
	if got := h.pullOf(r.ID); got.Yes.IsZero() {
		t.Errorf("%+v", got)
	}
}

func TestWhatAnUpdateRefuses(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.manual("a")
	h.must(h.engine.UpdatePull(h.ctx, r.ID, "c0", "c1", "m1", true))
	// The same one again, as after a crash, writes nothing.
	h.must(h.engine.UpdatePull(h.ctx, r.ID, "c0", "c1", "m1", true))
	if got := h.pullOf(r.ID); len(got.Updates) != 1 || !got.Updates[0].Held {
		t.Fatalf("%+v", got.Updates)
	}
	for name, err := range map[string]error{
		"from an old commit":   h.engine.UpdatePull(h.ctx, r.ID, "c0", "other", "m1", false),
		"another base":         h.engine.UpdatePull(h.ctx, r.ID, "c0", "c1", "m2", true),
		"no commit":            h.engine.UpdatePull(h.ctx, r.ID, "c1", "", "m2", false),
		"words for one commit": h.engine.UpdatePull(h.ctx, r.ID, "c1", "a b", "m2", false),
	} {
		if !errors.Is(err, nodes.ErrRefused) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for i := 1; i < nodes.MaxPullUpdates; i++ {
		h.must(h.engine.UpdatePull(h.ctx, r.ID, "c"+strconv.Itoa(i), "c"+strconv.Itoa(i+1), "m", false))
	}
	last := "c" + strconv.Itoa(nodes.MaxPullUpdates)
	if err := h.engine.UpdatePull(h.ctx, r.ID, last, "more", "m", false); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("past the limit: %v", err)
	}
	h.must(h.engine.Pull(h.ctx, r.ID, false, "a check failed"))
	if err := h.engine.UpdatePull(h.ctx, r.ID, "c2", last, "m", false); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("after the wait ended: %v", err)
	}
}

// A merge found on the forge is written once, whatever end the run has, with the time the forge said:
// never one to come.
func TestAMergeFoundOnTheForgeIsWrittenOnce(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.manual("a")
	now := h.engine.Now().UTC()
	h.must(h.engine.AskMerge(h.ctx, r.ID, "one"))
	h.must(h.engine.Pull(h.ctx, r.ID, false, "a check failed"))
	h.must(h.engine.Landed(h.ctx, r.ID, now.Add(-time.Hour)))
	h.must(h.engine.Landed(h.ctx, r.ID, now))
	merged := h.said(nodes.PullMerged)
	if len(merged) != 1 || !merged[0].OccurredAt.Equal(now.Add(-time.Hour)) || merged[0].RecordedAt.Before(now) {
		t.Fatalf("%+v", merged)
	}
	if got := h.pullOf(r.ID); !got.Ended || got.Left || got.Waits() {
		t.Errorf("%+v", got)
	}
	for name, err := range map[string]error{
		"a late yes": h.engine.AllowMerge(h.ctx, r.ID, "one"),
		"a late no":  h.engine.LeaveOpen(h.ctx, r.ID, "one"),
	} {
		if !errors.Is(err, nodes.ErrRefused) {
			t.Errorf("%s: %v", name, err)
		}
	}
	later := h.manual("b")
	h.must(h.engine.Landed(h.ctx, later.ID, now.Add(48*time.Hour)))
	if e := h.said(nodes.PullMerged)[1]; e.OccurredAt.After(e.RecordedAt) {
		t.Errorf("a time to come: %+v", e)
	}
}

// The watch is given up for what will not be merged, and not for what the wait for the merge looks at
// or what is merged. A question that stands ends with it.
func TestWhenTheWatchIsGivenUp(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.must(h.engine.SetReach(h.ctx, h.project, reach.Merge))
	waiting, asked, merged := h.manual("waiting"), h.manual("asked"), h.manual("merged")
	h.must(h.engine.Unwatch(h.ctx, waiting.ID, "closed"))
	if got := h.said(nodes.PullUnwatched); len(got) != 0 {
		t.Fatalf("while the wait has it: %+v", got)
	}
	h.must(h.engine.Pull(h.ctx, merged.ID, true, ""))
	h.must(h.engine.Unwatch(h.ctx, merged.ID, "closed"))
	h.must(h.engine.AskMerge(h.ctx, asked.ID, "one"))
	h.must(h.engine.Unwatch(h.ctx, asked.ID, "closed"))
	h.must(h.engine.Unwatch(h.ctx, asked.ID, "closed"))
	if got := h.pullOf(asked.ID); !got.Left || got.Waits() || !got.Unwatched || len(h.said(nodes.PullUnwatched)) != 1 || len(h.said(nodes.PullLeft)) != 1 {
		t.Fatalf("%+v", got)
	}
	// "Check again" takes the end of the watch back, and the wait has the run again.
	h.must(h.store.Write(h.ctx, func(tx nodes.Tx) error {
		asked.Status = nodes.RunCompleted
		return tx.UpdateRun(asked)
	}))
	h.must(h.engine.CheckAgain(h.ctx, asked.ID, h.pullOf(asked.ID).End))
	h.must(h.engine.Unwatch(h.ctx, asked.ID, "closed"))
	if got := h.pullOf(asked.ID); got.Unwatched || got.Ended {
		t.Errorf("looked at again: %+v", got)
	}
	h.must(h.engine.BeginWatch(h.ctx))
	h.must(h.engine.BeginWatch(h.ctx))
	if got := h.said(nodes.PullsWatched); len(got) != 1 || got[0].Project != "" || got[0].Run != "" {
		t.Errorf("%+v", got)
	}
}

// What the list of runs keeps on top: a pull request that was sent and is not yet merged or closed,
// whoever it is that it waits for.
func TestWhenAPullRequestIsStillOpen(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.must(h.engine.SetReach(h.ctx, h.project, reach.Merge))
	opened := func(task string) nodes.Run {
		r := h.manual(task)
		h.write(func(tx nodes.Tx) error {
			return tx.AppendEvent(journal.Event{Scope: journal.Scope{Project: h.project, Task: r.Task, Run: r.ID}, Type: nodes.PullOpened,
				Actor: journal.Reel, Reason: "https://example.invalid/pull/1", OccurredAt: h.engine.Now(), RecordedAt: h.engine.Now()})
		})
		return r
	}
	open := func(name string, r nodes.Run, want bool) {
		t.Helper()
		if got := h.pullOf(r.ID); got.Open() != want {
			t.Errorf("%s: open %v, %+v", name, !want, got)
		}
	}

	plain := opened("plain")
	open("opened", plain, true)
	if got := h.pullOf(plain.ID); got.Ended {
		t.Errorf("an opened pull request ends no wait: %+v", got)
	}
	left := opened("left")
	h.must(h.engine.AskMerge(h.ctx, left.ID, "one"))
	h.must(h.engine.LeaveOpen(h.ctx, left.ID, "one"))
	open("left by choice", left, true)
	end := h.pullOf(left.ID).End
	h.write(func(tx nodes.Tx) error {
		left.Status = nodes.RunCompleted
		return tx.UpdateRun(left)
	})
	h.must(h.engine.CheckAgain(h.ctx, left.ID, end))
	open("checked again", left, true)
	h.must(h.engine.Unwatch(h.ctx, left.ID, "closed"))
	open("unwatched while the wait has it", left, true)

	merged := opened("merged")
	h.must(h.engine.Pull(h.ctx, merged.ID, true, ""))
	open("merged", merged, false)

	gone := opened("gone")
	h.must(h.engine.Pull(h.ctx, gone.ID, false, "a check failed"))
	open("left", gone, true)
	h.must(h.engine.Unwatch(h.ctx, gone.ID, "closed"))
	open("not watched", gone, false)

	// Sent to a level that opens none, and left because none was opened.
	none := h.manual("none")
	h.must(h.engine.Pull(h.ctx, none.ID, false, "no pull request was opened"))
	open("never sent", none, false)

	asked := h.manual("asked")
	h.must(h.engine.AskMerge(h.ctx, asked.ID, "one"))
	open("asked about, sent before pull.opened was written", asked, true)
	updated := h.manual("updated")
	h.must(h.engine.UpdatePull(h.ctx, updated.ID, "c0", "c1", "m1", false))
	open("brought up to date", updated, true)
}
