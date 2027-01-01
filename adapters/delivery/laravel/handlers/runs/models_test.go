package runs_test

import (
	"slices"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

// A stage that began is labelled with the model it runs on, one still to come with what it would
// begin on now; the route alone would name the template for both.
func TestTheRunPageNamesTheModelOfEachStage(t *testing.T) {
	e, r := routed(t, process.T1, "")
	e.Serve(e.Deps())
	chosen := func(model string) executors.Executor {
		return executors.Executor{Runtime: "claude-code", Provider: "subscription", Model: model}
	}
	e.Must(e.Engine.SetStageModel(e.Ctx, e.Project.ID, "analyze", chosen("opus")))
	begun := e.Claim(r.ID)
	e.Must(e.Engine.SetModel(e.Ctx, e.Project.ID, chosen("haiku")))
	e.Must(e.Engine.SetStageModel(e.Ctx, e.Project.ID, "analyze", executors.Executor{}))

	shown := func() map[string]string {
		var run struct {
			Stages []struct {
				Name     string
				Executor struct{ Runtime, Model string }
			}
		}
		e.Get("/projects/"+e.Project.ID+"/runs/"+r.ID).Prop(e, "run", &run)
		out := map[string]string{}
		for _, s := range run.Stages {
			out[s.Name] = s.Executor.Model
			if s.Name == process.Ship && s.Executor.Runtime != executors.Reel {
				t.Errorf("ship: %+v", s.Executor)
			}
		}
		return out
	}
	got := shown()
	if got["analyze"] != "opus" || got["implement"] != "haiku" {
		t.Errorf("an unfinished run: %v", got)
	}
	// A stage to be repeated begins anew, on what is chosen then.
	e.Must(e.Engine.Finish(e.Ctx, begun.ID, executors.Result{Status: executors.Failed, Failure: executors.Failure{Kind: executors.Configuration, Message: "no"}}))
	e.Must(e.Engine.Repeat(e.Ctx, r.ID))
	var page struct{ Executor struct{ Model string } }
	e.Get("/projects/"+e.Project.ID+"/runs/"+r.ID).Prop(e, "node", &page)
	if got = shown(); got["analyze"] != "haiku" || page.Executor.Model != "haiku" {
		t.Errorf("before the repeat begins: %v, its node %q", got, page.Executor.Model)
	}
	begun = e.Claim(r.ID)
	e.Must(e.Engine.SetModel(e.Ctx, e.Project.ID, chosen("opus")))
	// What is over is told from what ran, and what never began from the route.
	e.Must(e.Engine.Cancel(e.Ctx, r.ID, "enough"))
	e.Must(e.Engine.Finish(e.Ctx, begun.ID, executors.Result{Status: executors.Stopped}))
	if status := theRun(e, r.ID).Status; !status.Finished() {
		t.Fatalf("the run is %s", status)
	}
	got = shown()
	if got["analyze"] != "haiku" || got["implement"] != "sonnet" {
		t.Errorf("a finished run: %v", got)
	}
}

// A stage a run took as done from the one it replaced is labelled with the model it ran on there.
func TestTheRunPageNamesTheModelOfAStageDoneBefore(t *testing.T) {
	e, r := routed(t, process.T1, "")
	e.Serve(e.Deps())
	opus := executors.Executor{Runtime: "claude-code", Provider: "subscription", Model: "opus"}
	e.Must(e.Engine.SetStageModel(e.Ctx, e.Project.ID, "analyze", opus))
	done(e, r.ID, "class: T2")
	e.Must(e.Engine.ConfirmClass(e.Ctx, r.ID, true))
	raised := allRuns(e)
	next := raised[slices.IndexFunc(raised, func(x nodes.Run) bool { return x.Previous == r.ID })]
	var run struct {
		Stages []struct {
			Name     string
			Before   bool
			Executor struct{ Model string }
		}
	}
	e.Get("/projects/"+e.Project.ID+"/runs/"+next.ID).Prop(e, "run", &run)
	if len(run.Stages) == 0 || run.Stages[0].Name != "analyze" || !run.Stages[0].Before || run.Stages[0].Executor.Model != "opus" {
		t.Errorf("after the raise: %+v", run.Stages)
	}
}

func TestTheRunPageNamesTheModelOfAStageAnotherOneDidBefore(t *testing.T) {
	e := reeltest.New(t)
	e.Engine.Source = &processtest.Source{Proc: processtest.Critical()}
	e.Must(e.Engine.CreateTask(e.Ctx, e.Project.ID, nodes.NewTask{ID: "a", Title: "A change", Goal: "It changes.", Class: process.T4}))
	r, err := e.Engine.StartManual(e.Ctx, e.Project.ID, "a", "abc")
	e.Must(err)
	e.Serve(e.Deps())
	opus := executors.Executor{Runtime: "claude-code", Provider: "subscription", Model: "opus"}
	e.Must(e.Engine.SetStageModel(e.Ctx, e.Project.ID, "specify", opus))
	done(e, r.ID, "")
	// The specification of a T4 is what "analyze" writes on the route of a T2.
	done(e, r.ID, "class: T2\nclass_reason: one file")
	e.Must(e.Engine.ConfirmClass(e.Ctx, r.ID, true))
	lowered := allRuns(e)
	next := lowered[slices.IndexFunc(lowered, func(x nodes.Run) bool { return x.Previous == r.ID })]
	var run struct {
		Stages []struct {
			Name     string
			Before   bool
			Executor struct{ Model string }
		}
	}
	e.Get("/projects/"+e.Project.ID+"/runs/"+next.ID).Prop(e, "run", &run)
	if len(run.Stages) == 0 || run.Stages[0].Name != "analyze" || !run.Stages[0].Before || run.Stages[0].Executor.Model != "opus" {
		t.Errorf("after the lowering: %+v", run.Stages)
	}
}

// The page names what the run will begin on: the choice for its class, over that for every class,
// and none made for another class. So does the panel of a node that waits to begin anew.
func TestTheRunPageNamesTheModelChosenForItsClass(t *testing.T) {
	e, r := routed(t, process.T1, "")
	e.Serve(e.Deps())
	chosen := func(model string) executors.Executor {
		return executors.Executor{Runtime: "claude-code", Provider: "subscription", Model: model}
	}
	for _, stage := range []string{"analyze", "implement"} {
		e.Must(e.Engine.SetStageModel(e.Ctx, e.Project.ID, stage, chosen("opus")))
		e.Must(e.Engine.SetClassModel(e.Ctx, e.Project.ID, "T1", stage, chosen("haiku")))
		e.Must(e.Engine.SetClassModel(e.Ctx, e.Project.ID, "T4", stage, chosen("fable")))
	}
	begun := e.Claim(r.ID)
	e.Must(e.Engine.Finish(e.Ctx, begun.ID, executors.Result{Status: executors.Failed, Failure: executors.Failure{Kind: executors.Configuration, Message: "no"}}))
	e.Must(e.Engine.Repeat(e.Ctx, r.ID))
	var run struct {
		Stages []struct {
			Name     string
			Executor struct{ Model string }
		}
	}
	var node struct{ Executor struct{ Model string } }
	got := e.Get("/projects/" + e.Project.ID + "/runs/" + r.ID)
	got.Prop(e, "run", &run)
	got.Prop(e, "node", &node)
	for _, s := range run.Stages {
		if (s.Name == "analyze" || s.Name == "implement") && s.Executor.Model != "haiku" {
			t.Errorf("%s: %q", s.Name, s.Executor.Model)
		}
	}
	if len(run.Stages) == 0 || node.Executor.Model != "haiku" {
		t.Errorf("%+v, the node %q", run.Stages, node.Executor.Model)
	}
}
