package runs_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/reach"
)

type leftShown struct {
	Reason, Do   string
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
