package runs_test

import (
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
	"github.com/fapost-reel/reel/domain/reach"
)

// The run's page is sent whether the task of its merged run waits to be closed or stays open, and why,
// and nothing once it is closed or for a run merged before Reel closed the tasks of a person's runs.
func TestTheRunPageIsSentWhatBecameOfTheTask(t *testing.T) {
	t.Parallel()
	type shown struct {
		Merged    bool
		Task, Why string
	}
	for name, c := range map[string]struct {
		checked      bool
		before       bool
		left         string
		close        bool
		task, reason string
	}{
		"waits":         {checked: true, task: "waits"},
		"closed":        {checked: true, close: true},
		"open":          {close: true, task: "open", reason: "did not run the checks"},
		"refused":       {left: "refused: the task is abandoned", task: "open", reason: "the task is abandoned"},
		"merged before": {checked: true, before: true, close: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e, _ := shipping(t, reach.Merge)
			if c.checked {
				route := e.Engine.Source.(*processtest.Source).Proc.Routes[process.T1]
				for i, stage := range route.Stages {
					route.Stages[i].Checks = stage.Output == artifacts.Verification
				}
			}
			r := shippedForMerge(e, "a", strings.Repeat("0", 40))
			record := func(kind, reason string) {
				e.Must(e.Store.Write(e.Ctx, func(tx nodes.Tx) error {
					now := e.Engine.Now()
					return tx.AppendEvent(journal.Event{Scope: journal.Scope{Project: r.Project, Task: r.Task, Run: r.ID}, Type: kind,
						Actor: journal.Reel, Reason: reason, Version: "reel-test", OccurredAt: now, RecordedAt: now})
				}))
			}
			if c.before {
				record(nodes.PullMerged, "")
			} else {
				e.Must(e.Engine.Pull(e.Ctx, r.ID, true, ""))
			}
			if c.left != "" {
				record("task.left_open", c.left)
			}
			if c.close {
				e.Must(e.Engine.CloseTask(e.Ctx, r.ID))
			}
			var run struct{ Merge *shown }
			e.Get("/projects/"+e.Project.ID+"/runs/"+r.ID).Prop(e, "run", &run)
			got := run.Merge
			if got == nil || !got.Merged || got.Task != c.task || !strings.Contains(got.Why, c.reason) || strings.Contains(got.Why, "refused:") || c.reason == "" && got.Why != "" {
				t.Errorf("%+v", got)
			}
		})
	}
}
