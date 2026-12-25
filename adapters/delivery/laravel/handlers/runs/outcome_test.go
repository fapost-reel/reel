package runs_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

type shownCancel struct {
	Cancelling bool
	History    []struct{ By, Kind, Stage, Choice, Reason string }
}

// "Cancelling" stands while something is being stopped, and no longer: then the run says who asked
// for it and why.
func TestCancellingStandsWhileAnAttemptIsStopped(t *testing.T) {
	e, _ := shipping(t, reach.PullRequest)
	r := e.Start("a")
	address := "/projects/" + e.Project.ID + "/runs/" + r.ID
	a := e.Claim(r.ID)
	if said := refusal(e, e.Post(address, address+"/cancel", `{"why":"no longer needed"}`), "action"); said != "" {
		t.Fatal(said)
	}
	var run shownCancel
	e.Get(address).Prop(e, "run", &run)
	if !run.Cancelling {
		t.Fatalf("an attempt is being stopped: %+v", run)
	}
	e.Must(e.Engine.Finish(e.Ctx, a.ID, executors.Result{Status: executors.Undetermined, Failure: executors.Failure{Kind: executors.Unknown}}))

	run = shownCancel{}
	page := e.Get(address)
	page.Prop(e, "run", &run)
	var waiting struct {
		Need   string
		Cancel *struct{ By, At, Why string }
	}
	page.Prop(e, "waiting", &waiting)
	if run.Cancelling {
		t.Error("nothing is being stopped any more")
	}
	if waiting.Need != "unknown" || waiting.Cancel == nil || waiting.Cancel.By != "you" || waiting.Cancel.Why != "no longer needed" || waiting.Cancel.At == "" {
		t.Errorf("%+v %+v", waiting, waiting.Cancel)
	}
	if len(run.History) != 1 || run.History[0].By != "person" || run.History[0].Kind != "cancel" || run.History[0].Reason != "no longer needed" {
		t.Errorf("%+v", run.History)
	}
}

func TestTheLookIsAskedOnItsOwn(t *testing.T) {
	e, m := shipping(t, reach.PullRequest)
	r := e.Start("a")
	address := "/projects/" + e.Project.ID + "/runs/" + r.ID
	var shown map[string]any
	ask := func() {
		page := e.Get(address + "/outcome")
		shown = nil
		if err := json.Unmarshal([]byte(page.HTML), &shown); err != nil {
			t.Fatalf("%d %s", page.Status, page.HTML)
		}
	}
	m.outcome = lead.Outcome{Process: lead.ProcessEnded, Files: lead.FilesDifferent}
	ask()
	if shown["process"] != "ended" || shown["files"] != "different" || shown["sent"] != nil || shown["error"] != "" {
		t.Errorf("%v", shown)
	}
	m.outcome = lead.Outcome{Sent: &forge.Sent{Branch: "task/a", Local: forge.HeldNone, Remote: forge.HeldOurs, Pull: forge.PullOpen,
		PullRequest: forge.PullRequest{URL: "https://github.com/o/n/pull/84", Number: 84}}}
	ask()
	want := map[string]any{"branch": "task/a", "local": "none", "remote": "ours", "pull": "open", "number": 84.0, "url": "https://github.com/o/n/pull/84"}
	if fmt.Sprint(shown["sent"]) != fmt.Sprint(want) {
		t.Errorf("%v", shown["sent"])
	}
	m.noOutcome = fmt.Errorf("%w: the run has moved on", nodes.ErrRefused)
	ask()
	if shown["error"] != "The run has moved on." {
		t.Errorf("%v", shown)
	}
	m.noOutcome = errors.New("the database is locked")
	ask()
	if shown["error"] == "" {
		t.Errorf("%v", shown)
	}
	if page := e.Get("/projects/other/runs/" + r.ID + "/outcome"); page.Status != 404 {
		t.Errorf("another project's run: %d", page.Status)
	}
}
