package runs_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

// "Check again" begins the wait of a pull request that was left open anew. It names the end it was
// shown beside, so a page that is behind, and a second press, are refused.
func TestCheckAgainOnThePage(t *testing.T) {
	t.Parallel()
	e, _ := shipping(t, reach.Merge)
	commit := strings.Repeat("0", 40)
	r := shippedForMerge(e, "a", commit)
	address := "/projects/" + e.Project.ID + "/runs/" + r.ID
	type merge struct {
		Merged bool
		Reason string
		Left   int64
	}
	read := func() (run struct {
		MergeSince string
		Allowed    bool
		Asked      *struct{ Commit string }
		Merge      *merge
	}) {
		e.Get(address).Prop(e, "run", &run)
		return run
	}
	press := func(left int64) string {
		return refusal(e, e.Post(address, address+"/check-again", fmt.Sprintf(`{"left":%d}`, left)), "action")
	}
	if said := press(0); !strings.Contains(said, "moved on") {
		t.Errorf("while it waits: %q", said)
	}
	since := read().MergeSince
	e.Must(e.Engine.Pull(e.Ctx, r.ID, false, "a check failed"))
	got := read()
	if got.Merge == nil || got.Merge.Merged || got.Merge.Left == 0 {
		t.Fatalf("left: %+v", got.Merge)
	}
	first := got.Merge.Left
	if said := press(first - 1); !strings.Contains(said, "moved on") {
		t.Errorf("another end: %q", said)
	}
	if said := press(first); said != "" {
		t.Fatalf("the press: %q", said)
	}
	if got := read(); got.Merge != nil || got.MergeSince == since || got.Allowed {
		t.Errorf("after the press: %+v", got)
	}
	if said := press(first); !strings.Contains(said, "moved on") {
		t.Errorf("pressed twice: %q", said)
	}
	e.Must(e.Engine.AskMerge(e.Ctx, r.ID, commit))
	if got := read(); got.Asked == nil || got.Asked.Commit != commit {
		t.Errorf("asked: %+v", got)
	}
	e.Must(e.Engine.AllowMerge(e.Ctx, r.ID, commit))
	e.Must(e.Engine.Pull(e.Ctx, r.ID, false, "a check failed"))
	if got := read(); got.Merge == nil || got.Merge.Left <= first {
		t.Fatalf("left again: %+v", got.Merge)
	}
	if said := press(first); !strings.Contains(said, "moved on") {
		t.Errorf("a page that shows the first end: %q", said)
	}
	// What the domain refuses is said in place.
	left := read().Merge.Left
	e.Must(e.Engine.SetReach(e.Ctx, e.Project.ID, reach.PullRequest))
	if said := press(left); !strings.Contains(said, "level") {
		t.Errorf("a lowered level: %q", said)
	}
	e.Must(e.Store.Read(e.Ctx, func(tx nodes.Tx) error {
		again, err := tx.RunEvents(nodes.EventFilter{Run: r.ID, Types: []string{nodes.PullAgain}})
		if len(again) != 1 {
			t.Errorf("%+v", again)
		}
		return err
	}))
}

// That a pull request was closed, or may have been merged, is said at the level Pull request too, with
// "Check again" only where an end left it open, which that press answers.
func TestHowTheWatchEndedOnThePage(t *testing.T) {
	t.Parallel()
	commit := strings.Repeat("0", 40)
	for name, c := range map[string]struct {
		level reach.Level
		left  bool
	}{
		"at the level Pull request": {level: reach.PullRequest},
		"after it was left open":    {level: reach.Merge, left: true},
	} {
		t.Run(name, func(t *testing.T) {
			e, _ := shipping(t, c.level)
			r := shippedForMerge(e, "a", commit)
			if c.left {
				e.Must(e.Engine.Pull(e.Ctx, r.ID, false, "a check failed"))
			}
			e.Must(e.Engine.Unwatch(e.Ctx, r.ID, "the pull request was closed"))
			var run struct {
				Merge *struct {
					Merged bool
					Reason string
					Left   int64
				}
			}
			e.Get("/projects/"+e.Project.ID+"/runs/"+r.ID).Prop(e, "run", &run)
			if m := run.Merge; m == nil || m.Merged || m.Reason != "the pull request was closed" || (m.Left != 0) != c.left {
				t.Fatalf("%+v", run.Merge)
			}
			var end int64
			e.Must(e.Store.Read(e.Ctx, func(tx nodes.Tx) error {
				standing, err := nodes.PullOf(tx, r.ID)
				end = standing.End
				return err
			}))
			if c.left && run.Merge.Left != end {
				t.Errorf("the press would answer %d, the end is %d", run.Merge.Left, end)
			}
		})
	}
}
