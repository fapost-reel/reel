package runs_test

import (
	"slices"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/runs"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

// A run turned free while it waits for what was not proven still says what that is.
func TestTheStopKeepsItsRowsWhenTheModeChanges(t *testing.T) {
	e := reeltest.New(t)
	e.Engine.Source = &processtest.Source{Proc: processtest.Classes()}
	e.Must(e.Engine.CreateTask(e.Ctx, e.Project.ID, nodes.NewTask{ID: "a", Title: "A change", Goal: "It changes.", Class: process.T2, Depth: process.Lean}))
	e.Must(e.Engine.SetAutopilot(e.Ctx, e.Project.ID, nodes.Stops))
	r, err := e.Engine.StartAutopilot(e.Ctx, e.Project.ID, "a", "abc", t.TempDir())
	e.Must(err)
	namedSpec(e, r)
	changed(e, r.ID, 1)
	for e.Node(r.ID).Stage != "verify" {
		reviewed(e, r.ID, nil)
	}
	e.Must(e.Engine.Finish(e.Ctx, e.Claim(r.ID).ID, executors.Result{
		Status: executors.Completed, Model: "sonnet-5", RuntimeVersion: "test", TreeHash: "tree", Framed: true, Kind: artifacts.Verification,
		Artifact: []byte("---\nresult: unproven\njudged: 1\n---\n\n## Checks run by Reel\n\ncould not run here: go: tests\n\n" +
			"## The agent's report\n\n## Judged\n\n- unproven | the page | no browser here | go: tests\n"),
	}))
	e.Must(e.Engine.SetRunMode(e.Ctx, r.ID, nodes.AutopilotFree))
	e.Serve(e.Deps())

	var waiting runs.Waiting
	e.Get(path(e, r)).Prop(t, "waiting", &waiting)
	if want := []runs.Unproven{{What: "the page", Why: "no browser here"}}; !slices.Equal(waiting.Unproven, want) {
		t.Errorf("%+v", waiting)
	}
}
