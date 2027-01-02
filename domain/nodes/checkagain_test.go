package nodes_test

import (
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

// lastLeft is the number of the newest end of the wait, as the page shows it.
func (h *harness) lastLeft() int64 {
	h.Helper()
	left := h.said(nodes.PullLeft)
	if len(left) == 0 {
		h.Fatal("nothing was left")
	}
	return left[len(left)-1].Seq
}

// leftOpen is an autopilot run that sent its pull request, which was then left open.
func leftOpen(t *testing.T) (*harness, nodes.Run) {
	t.Helper()
	h := newHarness(t, nodes.Free)
	r := h.verified(nodes.Free)
	h.follow(r.ID)
	h.must(h.engine.Pull(h.ctx, r.ID, false, "a check failed"))
	return h, r
}

// "Check again" begins the wait anew: its end, the question and the yes of before say nothing of it,
// while the commits Reel made for the branch are still known.
func TestCheckAgainBeginsTheWaitAnew(t *testing.T) {
	h := newHarness(t, nodes.Free)
	r := h.verified(nodes.Free)
	h.follow(r.ID)
	h.must(h.engine.UpdatePull(h.ctx, r.ID, "c0", "c1", "m1", false))
	h.must(h.engine.AskMerge(h.ctx, r.ID, "c1"))
	h.must(h.engine.AllowMerge(h.ctx, r.ID, "c1"))
	h.must(h.engine.Pull(h.ctx, r.ID, false, "a check failed"))
	h.must(h.engine.CheckAgain(h.ctx, r.ID, h.lastLeft()))
	again := h.said(nodes.PullAgain)
	if len(again) != 1 || again[0].Actor != "person" {
		t.Fatalf("%+v", again)
	}
	got := h.pullOf(r.ID)
	if got.Ended || got.Left || got.Waits() || got.Commit != "" || !got.Yes.IsZero() || !got.Answered.Equal(again[0].RecordedAt) || len(got.Updates) != 1 || got.Tries != 0 {
		t.Fatalf("%+v", got)
	}
	// The yes was given before: the same commit is asked about anew, and may be left again.
	h.must(h.engine.AskMerge(h.ctx, r.ID, "c1"))
	if got := h.pullOf(r.ID); !got.Waits() || got.Commit != "c1" {
		t.Fatalf("asked anew: %+v", got)
	}
	h.must(h.engine.LeaveOpen(h.ctx, r.ID, "c1"))
	if got := h.pullOf(r.ID); !got.Ended || !got.Left || len(h.said(nodes.PullLeft)) != 2 {
		t.Fatalf("left again: %+v", got)
	}
	h.must(h.engine.CheckAgain(h.ctx, r.ID, h.lastLeft()))
	// The updates are counted from the press.
	commit := "c1"
	for _, next := range []string{"c2", "c3", "c4"} {
		h.must(h.engine.UpdatePull(h.ctx, r.ID, commit, next, "m"+next, false))
		commit = next
	}
	if err := h.engine.UpdatePull(h.ctx, r.ID, commit, "c5", "m5", false); !refused(err) {
		t.Errorf("a fourth update: %v", err)
	}
	h.must(h.engine.Pull(h.ctx, r.ID, true, ""))
	h.must(h.engine.Pull(h.ctx, r.ID, false, "late"))
	if got := h.pullOf(r.ID); !got.Ended || got.Left || len(h.said(nodes.PullMerged)) != 1 || len(h.said(nodes.PullLeft)) != 2 {
		t.Errorf("merged: %+v", got)
	}
}

func TestWhatCheckAgainRefuses(t *testing.T) {
	refuses := func(name string, h *harness, run string, left int64, why string) {
		t.Helper()
		err := h.engine.CheckAgain(h.ctx, run, left)
		if !refused(err) || !strings.Contains(err.Error(), why) || len(h.said(nodes.PullAgain)) != 0 {
			t.Errorf("%s: %v, %+v", name, err, h.said(nodes.PullAgain))
		}
	}
	h := newHarness(t, nodes.Free)
	r := h.verified(nodes.Free)
	h.follow(r.ID)
	refuses("it still waits", h, r.ID, 0, "not left open")
	h.must(h.engine.Pull(h.ctx, r.ID, true, ""))
	refuses("merged", h, r.ID, 0, "not left open")

	h, r = leftOpen(t)
	refuses("another end", h, r.ID, h.lastLeft()-1, "not left open")
	h.must(h.engine.SetReach(h.ctx, h.project, reach.PullRequest))
	refuses("a lowered level", h, r.ID, h.lastLeft(), "level")

	h, r = leftOpen(t)
	h.must(h.engine.ReturnToAutopilot(h.ctx, h.project, "a", "again"))
	// The autopilot would merge a second pull request of the task.
	refuses("given back", h, r.ID, h.lastLeft(), "given back")
	_, err := h.engine.StartAutopilot(h.ctx, h.project, "a", "abc", "/work/trees/a2")
	h.must(err)
	refuses("a later run", h, r.ID, h.lastLeft(), "later run")

	// What was sent under a nearer level is not merged by a press either, whatever the level is now.
	h = newHarness(t, nodes.Free)
	r = h.verified(nodes.Free)
	for h.stage() != "ship" {
		h.done("")
	}
	h.must(h.engine.SetReach(h.ctx, h.project, reach.PullRequest))
	_, _, held, err := h.engine.ClaimShip(h.ctx, h.node(r.ID).ID, nodes.Previewed{})
	h.must(err)
	if held {
		t.Fatal("held for a yes")
	}
	h.must(h.engine.SetReach(h.ctx, h.project, reach.Merge))
	refuses("sent under a nearer level", h, r.ID, h.lastLeft(), "level")
}

// The task of a pull request that is looked at again is neither taken back while it waits nor kept
// open once it is merged.
func TestTheTaskOfAPullRequestLookedAtAgain(t *testing.T) {
	for name, taken := range map[string]bool{"before it was taken back": false, "after": true} {
		t.Run(name, func(t *testing.T) {
			h, r := leftOpen(t)
			status, reopened := "ready", 0
			if taken {
				h.reopening()
				status, reopened = "active", 1
			}
			h.must(h.engine.CheckAgain(h.ctx, r.ID, h.lastLeft()))
			if list := h.reopening(); len(list) != 0 {
				t.Errorf("while it waits: %v", list)
			}
			h.state(status, map[string]int{"task.reopened": reopened})
			h.merged(r.ID)
			h.closing()
			h.reopening()
			h.state("consolidated", map[string]int{"task.closed": 1, "task.reopened": reopened})
		})
	}
}
