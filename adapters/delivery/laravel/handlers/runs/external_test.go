package runs_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

// goesOutside has the runs of T1 end in two stages outside Reel.
func goesOutside(e *reeltest.Env) {
	route := processtest.Shipping(process.T1)
	route.External = []external.Stage{{Name: "team-review", Signal: external.Person}, {Name: "qa", Signal: external.Person}}
	source := processtest.New()
	source.Proc.Routes[process.T1] = route
	e.Engine.Source = source
}

type shownOutside struct {
	Status  string
	Outside []struct {
		Name, Signal string
		Wait         int64
		Span         *struct{ Open bool }
	}
	History []struct{ By, Kind, Stage string }
	Stages  []struct{ Name string }
}

// The page shows the stages outside in their order, ends the one that waits and is refused what it
// showed before. The run of another project is not this one's to end.
func TestTheWaitOutsideIsEndedOnThePage(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	goesOutside(e)
	serveWith(e, &machine{e: e})
	r := e.Start("a")
	address := path(e, r)
	show := func() (run shownOutside) {
		e.Get(address).Prop(e, "run", &run)
		if len(run.Outside) != 2 {
			t.Fatalf("the stages outside: %+v", run)
		}
		return run
	}
	if got := show(); got.Outside[0].Span != nil || got.Outside[0].Wait != 0 || len(got.Stages) != 5 {
		t.Fatalf("before the end of the run: %+v", got)
	}
	upToShip(e, r)
	pull, err := artifacts.EncodePullRequest(artifacts.PullRequestContent{
		URL: "https://example.invalid/pull/1", Number: 1, Branch: "b", Commit: strings.Repeat("0", 40),
	})
	e.Must(err)
	e.Finish(e.Claim(r.ID).ID, artifacts.PullRequest, pull)

	first := show()
	if o := first.Outside; first.Status != "completed" || o[0].Name != "team-review" || o[0].Signal != "person" ||
		o[0].Wait == 0 || o[0].Span == nil || !o[0].Span.Open || o[1].Wait != 0 || o[1].Span != nil {
		t.Fatalf("after the end of the run: %+v", first)
	}
	end := func(project string) reeltest.Page {
		return e.Post(address, "/projects/"+project+"/runs/"+r.ID+"/end-external", fmt.Sprintf(`{"wait":%d}`, first.Outside[0].Wait))
	}
	if page := end(e.AddProject("other").ID); page.Status != 404 || !show().Outside[0].Span.Open {
		t.Errorf("from another project: %d", page.Status)
	}
	if said := refusal(e, end(e.Project.ID), "action"); said != "" {
		t.Fatal(said)
	}
	second := show()
	if o := second.Outside; o[0].Span.Open || o[1].Span == nil || !o[1].Span.Open {
		t.Fatalf("after the first press: %+v", o)
	}
	if said := refusal(e, end(e.Project.ID), "action"); !strings.Contains(said, "ended already") {
		t.Errorf("the second press: %q", said)
	}
	if !show().Outside[1].Span.Open {
		t.Error("the second press ended the next stage")
	}
	if h := second.History; len(h) != 1 || h[0].By != "person" || h[0].Kind != external.Ended || h[0].Stage != "team-review" {
		t.Errorf("decisions: %+v", h)
	}
}
