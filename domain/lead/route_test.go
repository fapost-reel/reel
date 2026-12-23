package lead_test

import (
	"testing"
	"testing/synctest"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

// Without stops a run merges by itself, so a P0 or a P1 of a review has to stop it short of that.
func TestABlockingReviewIsNotMergedWithoutStops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		classes := processtest.Classes()
		route := classes.Routes[process.T2]
		route.Stages = append(route.Stages, processtest.Shipping(process.T2).Stages[4])
		classes.Routes[process.T2] = route
		w.source.Proc = classes
		w.outbox.state.Passed = 1
		w.must(w.engine(w.store).CreateTask(w.ctx, w.project, nodes.NewTask{ID: "a", Title: "a", Class: process.T2}))
		w.must(w.engine(w.store).SetAutopilot(w.ctx, w.project, nodes.Free))
		w.agent.do = func(req executors.Request) turn {
			switch req.Stage {
			case "review-behaviour":
				return turn{result: &executors.Result{Status: executors.Completed, Kind: artifacts.Review, Artifact: []byte("---\nresult: failed\n---\n# Review\n")}}
			case "plan-check":
				return turn{result: &executors.Result{Status: executors.Completed, Kind: artifacts.PlanCheck, Artifact: []byte("---\nfindings: 0\n---\nNo findings\n")}}
			}
			return turn{}
		}
		r, err := w.engine(w.store).StartAutopilot(w.ctx, w.project, "a", head, "/work/trees/a")
		w.must(err)
		stop := w.daemon(w.store)
		defer stop()
		settle()

		if got := w.run(r.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedReview {
			t.Fatalf("%s %s", got.Status, got.Need)
		}
		if len(w.shipped()) != 0 || len(w.outbox.merged) != 0 {
			t.Error("the work left the machine")
		}
	})
}
