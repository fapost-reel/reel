package runs_test

import (
	"slices"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/runs"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/process"
)

// A stop for what could not be proven tells the page what, and the journal that it is not proven.
func TestTheStopSaysWhatIsNotProven(t *testing.T) {
	e, r := routed(t, process.T2, process.Lean)
	done(e, r.ID, "")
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
