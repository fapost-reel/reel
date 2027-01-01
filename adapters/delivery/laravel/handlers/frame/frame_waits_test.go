package frame_test

import (
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

type autopilot struct {
	Suspended, Waits string
	Again            *time.Time
}

// The page says why the autopilot waits and when Reel tries again, and a person's press ends the wait.
func TestThePageSaysWhenReelTriesAgain(t *testing.T) {
	e := reeltest.New(t)
	e.Must(e.Engine.SetAutopilot(e.Ctx, e.Project.ID, nodes.Free))
	e.Must(e.Engine.CreateTask(e.Ctx, e.Project.ID, nodes.NewTask{ID: "a", Title: "A small change", Goal: "It changes.", Class: process.T1}))
	r, err := e.Engine.StartAutopilot(e.Ctx, e.Project.ID, "a", "abc", "/work/trees/a")
	e.Must(err)
	e.Serve(e.Deps())
	said := func() (got autopilot) {
		t.Helper()
		e.Get("/projects/"+e.Project.ID).Prop(t, "autopilot", &got)
		return got
	}
	if got := said(); got.Again != nil || got.Waits != "" {
		t.Fatalf("with nothing to wait for: %+v", got)
	}
	reset := time.Now().Add(2 * time.Hour).Truncate(time.Second)
	e.Must(e.Engine.Finish(e.Ctx, e.Claim(r.ID).ID, executors.Result{Status: executors.Failed, ResetsAt: reset,
		Failure: executors.Failure{Kind: executors.ProviderLimit, Message: "no"}}))
	if got := said(); got.Waits != "provider_limit" || got.Again == nil || !got.Again.Equal(reset) {
		t.Fatalf("at a limit: %+v", got)
	}
	e.Post("/projects/"+e.Project.ID, "/projects/"+e.Project.ID+"/autopilot/resume", "{}")
	if got := said(); got.Again != nil || got.Waits != "" {
		t.Errorf("after Try now: %+v", got)
	}
	e.Must(e.Engine.SuspendAutopilot(e.Ctx, e.Project.ID, "no login"))
	// A suspension with a run of the autopilot at work is tried once that run ended.
	got := said()
	if got.Suspended != "no login" || got.Waits != "" || got.Again == nil || got.Again.Sub(time.Now()).Round(time.Minute) != 30*time.Minute {
		t.Errorf("suspended: %+v", got)
	}
}
