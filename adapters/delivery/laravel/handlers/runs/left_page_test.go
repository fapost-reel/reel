package runs_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

type leftShown struct {
	Reason, Do   string
	Here         string
	Waits, Again bool
	End          int64
}

// The run's page is sent why Reel stopped leading its pull request and the end that "Check again" names,
// for the run that is open and in the list of the task's runs, and neither once it was pressed.
func TestTheRunPageIsSentTheLeftPullRequest(t *testing.T) {
	t.Parallel()
	e, _ := shipping(t, reach.Merge)
	r := shippedForMerge(e, "a", strings.Repeat("0", 40))
	address := "/projects/" + e.Project.ID + "/runs/" + r.ID
	read := func() (run struct {
		PullLeft *leftShown
		Runs     []struct{ PullLeft *leftShown }
	}) {
		e.Get(address).Prop(e, "run", &run)
		return run
	}
	e.Must(e.Engine.Pull(e.Ctx, r.ID, false, "a check failed"))
	got := read()
	if p := got.PullLeft; p == nil || p.Reason != "a check failed" || p.Do == "" || !p.Waits || !p.Again || p.End == 0 {
		t.Fatalf("%+v", p)
	}
	if here := got.PullLeft.Here; here == "" || strings.Contains(here, "on the page of its run") {
		t.Errorf("the advice on the run's own page: %q", here)
	}
	if len(got.Runs) != 1 || got.Runs[0].PullLeft == nil || *got.Runs[0].PullLeft != *got.PullLeft {
		t.Errorf("the list of the task's runs: %+v", got.Runs)
	}
	if said := refusal(e, e.Post(address, address+"/check-again", fmt.Sprintf(`{"left":%d}`, got.PullLeft.End)), "action"); said != "" {
		t.Fatalf("the press: %q", said)
	}
	if got := read(); got.PullLeft != nil || got.Runs[0].PullLeft != nil {
		t.Errorf("after the press: %+v", got.PullLeft)
	}
}

// The panel of the ship stage offers "Check again" by merge.left, so it is sent only where Reel would take
// the press and another look may end otherwise.
func TestNoCheckAgainThatReelWouldRefuse(t *testing.T) {
	t.Parallel()
	e, _ := shipping(t, reach.Merge)
	left := func(r nodes.Run) int64 {
		var run struct{ Merge *struct{ Left int64 } }
		e.Get("/projects/"+e.Project.ID+"/runs/"+r.ID).Prop(e, "run", &run)
		if run.Merge == nil {
			e.Fatal("the run says nothing of its merge")
		}
		return run.Merge.Left
	}
	moved := shippedForMerge(e, "a", strings.Repeat("0", 40))
	e.Must(e.Engine.Pull(e.Ctx, moved.ID, false, nodes.LeftMoved))
	if got := left(moved); got != 0 {
		t.Errorf("notes that fell behind: %d", got)
	}
	lowered := shippedForMerge(e, "b", strings.Repeat("0", 40))
	e.Must(e.Engine.Pull(e.Ctx, lowered.ID, false, "a check failed"))
	if got := left(lowered); got == 0 {
		t.Error("no press where Reel takes it")
	}
	e.Must(e.Engine.SetReach(e.Ctx, e.Project.ID, reach.PullRequest))
	if got := left(lowered); got != 0 {
		t.Errorf("a lowered level: %d", got)
	}
	// A watch that ended afterwards names the same end.
	e.Must(e.Engine.Unwatch(e.Ctx, lowered.ID, "the pull request was closed"))
	if got := left(lowered); got != 0 {
		t.Errorf("closed at a lowered level: %d", got)
	}
}

// The run's page is sent what did not run here of a merge nobody was asked about, without the commit, and
// nothing of it once the pull request was left open.
func TestTheRunPageIsSentWhatDidNotRunHere(t *testing.T) {
	t.Parallel()
	e, _ := shipping(t, reach.Merge)
	read := func(r nodes.Run) []string {
		var run struct{ Unchecked []string }
		e.Get("/projects/"+e.Project.ID+"/runs/"+r.ID).Prop(e, "run", &run)
		return run.Unchecked
	}
	commit := strings.Repeat("0", 40)
	for _, merged := range []bool{true, false} {
		r := shippedForMerge(e, fmt.Sprintf("merged-%t", merged), commit)
		e.Must(e.Engine.RecordUnchecked(e.Ctx, r.ID, commit))
		e.Must(e.Engine.Pull(e.Ctx, r.ID, merged, "a check failed"))
		if got := read(r); (len(got) == 1 && got[0] != commit && got[0] != "") != merged {
			t.Errorf("merged %t: %q", merged, got)
		}
	}
}
