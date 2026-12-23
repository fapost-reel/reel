package decisions_test

import (
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// AC-05: what the autopilot decided without the person, with the question and the way to the run.
func TestDecisionsPage(t *testing.T) {
	e := reeltest.New(t)
	e.Must(e.Engine.SetAutopilot(e.Ctx, e.Project.ID, nodes.Free))
	e.Must(e.Engine.CreateTask(e.Ctx, e.Project.ID, nodes.NewTask{ID: "small-change", Title: "A small change", Goal: "It changes.", Class: process.T1}))
	r, err := e.Engine.StartAutopilot(e.Ctx, e.Project.ID, "small-change", "abc", "/work/trees/small-change")
	e.Must(err)
	e.Finish(e.Claim(r.ID).ID, artifacts.Questions, []byte(`{"questions":[{"id":"q1","text":"Which way?","options":["short","long"],"recommended":"short","reason":"less to break"}]}`))
	e.Serve(e.Deps())

	page := e.Get("/projects/" + e.Project.ID + "/decisions")
	if page.Component != "Decisions" {
		t.Fatalf("%d %q", page.Status, page.Component)
	}
	var got []struct {
		Run, Task, Question, Choice, Reason string
		Options                             []string
	}
	page.Prop(t, "decisions", &got)
	if len(got) != 1 || got[0].Run != r.ID || got[0].Task != "small-change" || got[0].Question != "Which way?" ||
		got[0].Choice != "short" || got[0].Reason != "less to break" || len(got[0].Options) != 2 {
		t.Errorf("%+v", got)
	}
	var count int
	e.Get("/projects/"+e.Project.ID).Prop(t, "decidedCount", &count)
	if count != 1 {
		t.Errorf("counted %d", count)
	}
}

// The list beside the runs has how many there are and the three newest.
func TestTheNewestDecisionsStandByTheRuns(t *testing.T) {
	e := reeltest.New(t)
	e.Must(e.Engine.SetAutopilot(e.Ctx, e.Project.ID, nodes.Free))
	var last nodes.Run
	e.Must(e.Engine.SetParallel(e.Ctx, e.Project.ID, 10))
	for _, task := range []string{"one", "two", "three", "four"} {
		e.Must(e.Engine.CreateTask(e.Ctx, e.Project.ID, nodes.NewTask{ID: task, Title: task, Goal: "It changes.", Class: process.T1}))
		r, err := e.Engine.StartAutopilot(e.Ctx, e.Project.ID, task, "abc", "/work/trees/"+task)
		e.Must(err)
		e.Finish(e.Claim(r.ID).ID, artifacts.Questions, []byte(`{"questions":[{"id":"q1","text":"For `+task+`?","options":["short","long"],"recommended":"short","reason":"less to break"}]}`))
		last = r
	}
	e.Serve(e.Deps())

	page := e.Get("/projects/" + e.Project.ID + "/runs/" + last.ID)
	var count int
	page.Prop(t, "decidedCount", &count)
	var newest []struct{ Run, Task, Question, Choice string }
	page.Prop(t, "decided", &newest)
	if count != 4 || len(newest) != 3 || newest[0].Task != "four" || newest[0].Run != last.ID || newest[2].Task != "two" || newest[0].Choice != "short" {
		t.Errorf("%d, %+v", count, newest)
	}
	var now string
	page.Prop(t, "now", &now)
	if now == "" {
		t.Error("the page does not say when it was read")
	}
}
