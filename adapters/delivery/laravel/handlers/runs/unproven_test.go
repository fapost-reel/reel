package runs_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/runs"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// A stop for what could not be proven tells the page what, and the journal that it is not proven.
func TestTheStopSaysWhatIsNotProven(t *testing.T) {
	e, r := routed(t, process.T2, process.Lean)
	namedSpec(e, r)
	changed(e, r.ID, 1)
	for e.Node(r.ID).Stage != "verify" {
		reviewed(e, r.ID, nil)
	}
	e.Finish(e.Claim(r.ID).ID, artifacts.Verification, []byte("---\nresult: unproven\njudged: 1\n---\n\n## Judged\n\n- unproven | the page | no browser here\n"))
	e.Serve(e.Deps())

	var waiting runs.Waiting
	var j toldJournal
	e.Get(path(e, r)).Prop(t, "waiting", &waiting)
	e.Get(path(e, r)).Prop(t, "journal", &j)
	if want := []runs.Unproven{{What: "the page", Why: "no browser here"}}; !slices.Equal(waiting.Unproven, want) || waiting.Ports {
		t.Errorf("%+v", waiting)
	}
	results := []string{}
	for _, event := range j.Events {
		if event.Result != "" {
			results = append(results, event.Result)
		}
	}
	if !slices.Equal(results, []string{"unproven"}) {
		t.Errorf("the journal says %q", results)
	}
}

// A criterion is accepted by a press of its own, and the page then says so.
func TestACriterionIsAcceptedByAPress(t *testing.T) {
	e, r := routed(t, process.T2, process.Lean)
	namedSpec(e, r)
	changed(e, r.ID, 1)
	for e.Node(r.ID).Stage != "verify" {
		reviewed(e, r.ID, nil)
	}
	e.Finish(e.Claim(r.ID).ID, artifacts.Verification, []byte("---\nresult: unproven\njudged: 2\n---\n\n## Judged\n\n- unproven | AC-01 | no browser here\n- unproven | AC-02 | no port here\n"))
	e.Serve(e.Deps())

	var waiting runs.Waiting
	e.Get(path(e, r)).Prop(t, "waiting", &waiting)
	accept := func(what, remark string) string {
		return refusal(e, e.Post(path(e, r), path(e, r)+"/criterion", body(map[string]any{
			"node": waiting.Node, "stop": waiting.Stop, "what": what, "remark": remark,
		})), "action")
	}
	if said := accept("AC-01", strings.Repeat("x", 1001)); !strings.Contains(said, "1000 characters") {
		t.Errorf("too long: %q", said)
	}
	if said := accept("AC-01", ""); said != "" || decisions(e, r.ID, "criterion") != 1 {
		t.Fatalf("%q", said)
	}
	e.Get(path(e, r)).Prop(t, "waiting", &waiting)
	want := []runs.Unproven{
		{What: "AC-01", Why: "no browser here", Accepted: true, Words: "Proven well enough for me, I accept it."},
		{What: "AC-02", Why: "no port here"},
	}
	if !slices.Equal(waiting.Unproven, want) {
		t.Errorf("%+v", waiting.Unproven)
	}
}

// namedSpec writes a specification that names what the verification of these tests leaves open.
func namedSpec(e *reeltest.Env, r nodes.Run) {
	e.Finish(e.Claim(r.ID).ID, artifacts.Specification, []byte("# Spec\n\n## Acceptance criteria\n\n- the page\n- AC-01: the list\n- AC-02: the sum\n"))
}
