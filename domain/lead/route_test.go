package lead_test

import (
	"fmt"
	"slices"
	"strings"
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
		// A run that began before there were repairs.
		route.ReReview = process.Stage{}
		classes.Routes[process.T2] = route
		w.source.Proc = classes
		w.outbox.state.Passed = 1
		w.must(w.engine(w.store).CreateTask(w.ctx, w.project, nodes.NewTask{ID: "a", Title: "a", Class: process.T2}))
		w.must(w.engine(w.store).SetAutopilot(w.ctx, w.project, nodes.Free))
		change, err := artifacts.EncodeChange(artifacts.ChangeContent{Summary: "## What changed\nthe story\n", Base: strings.Repeat("0", 40), Tree: strings.Repeat("1", 40), Patch: "diff --git a/a.go b/a.go\n"})
		w.must(err)
		w.agent.do = func(req executors.Request) turn {
			switch req.Stage {
			case "implement":
				return turn{result: &executors.Result{Status: executors.Completed, Kind: artifacts.Change, Artifact: change}}
			case "review-behaviour":
				if !slices.ContainsFunc(req.Inputs, func(in executors.Input) bool { return strings.Contains(string(in.Content), "the story") }) {
					t.Error("the reader of an older run is not given the report as before")
				}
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

// repairing has a run of T2 without stops whose first reader finds a P1 and a P2, and whose reader
// of the repair says of the P1 what verdict says.
func repairing(t *testing.T, verdict string) (*world, nodes.Run) {
	w := newWorld(t)
	classes := processtest.Classes()
	route := classes.Routes[process.T2]
	route.Stages = append(route.Stages, processtest.Shipping(process.T2).Stages[4])
	classes.Routes[process.T2] = route
	w.source.Proc = classes
	w.outbox.state.Passed = 1
	w.must(w.engine(w.store).CreateTask(w.ctx, w.project, nodes.NewTask{ID: "a", Title: "a", Class: process.T2}))
	w.must(w.engine(w.store).SetAutopilot(w.ctx, w.project, nodes.Free))
	review := func(result, body string) turn {
		content := fmt.Sprintf("---\nresult: %s\nfindings: %d\n---\n## Findings\n%s", result, strings.Count(body, "- P"), body)
		return turn{result: &executors.Result{Status: executors.Completed, Kind: artifacts.Review, Artifact: []byte(content)}}
	}
	trees := 0
	w.agent.do = func(req executors.Request) turn {
		switch req.Stage {
		case "implement":
			trees++
			change, err := artifacts.EncodeChange(artifacts.ChangeContent{
				Summary: "## What changed\nthe story\n## Evidence\nthe proof\n",
				Base:    strings.Repeat("0", 40), Tree: fmt.Sprintf("%040d", trees),
				Patch: fmt.Sprintf("diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1 +1 @@\n+%d\n", trees),
			})
			w.must(err)
			return turn{result: &executors.Result{Status: executors.Completed, Kind: artifacts.Change, Artifact: change}}
		case "review-behaviour":
			return review("failed", "- P1 | a.go:1 | broken\n- P2 | a.go:2 | untidy\n")
		case "re-review":
			result := "passed"
			if verdict != "repaired" {
				result = "failed"
			}
			return review(result, "None\n## Each repaired finding\n- F1 | "+verdict+" | a test\n")
		case "plan-check":
			return turn{result: &executors.Result{Status: executors.Completed, Kind: artifacts.PlanCheck, Artifact: []byte("---\nfindings: 0\n---\nNo findings\n")}}
		}
		return turn{}
	}
	r, err := w.engine(w.store).StartAutopilot(w.ctx, w.project, "a", head, "/work/trees/a")
	w.must(err)
	return w, r
}

// After two repairs a P1 waits: nothing is sent or merged, and the next task has the slot.
func TestNoMergeAfterTheLastRepair(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w, r := repairing(t, "not repaired")
		stop := w.daemon(w.store)
		defer stop()
		settle()

		if got := w.run(r.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedReview {
			t.Fatal(w.state(r.ID))
		}
		if len(w.shipped()) != 0 || len(w.outbox.merged) != 0 {
			t.Error("the work left the machine")
		}
		if n := len(w.events(r.ID, "run.repair")); n != 2 {
			t.Errorf("%d repairs", n)
		}
		w.task("b")
		if _, err := w.engine(w.store).StartAutopilot(w.ctx, w.project, "b", head, "/work/trees/b"); err != nil {
			t.Error(err)
		}
	})
}

// A repair and a clean reading of it take the run to the merge. A reader is given the author's
// evidence and not the story, and its knowledge by the files of the whole change.
func TestARepairedRunIsMerged(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w, r := repairing(t, "repaired")
		stop := w.daemon(w.store)
		defer stop()
		settle()

		if got := w.run(r.ID); got.Status != nodes.RunCompleted || len(w.outbox.merged) != 1 {
			t.Fatal(w.state(r.ID))
		}
		var readers int
		for _, req := range w.agent.requests() {
			for _, in := range req.Inputs {
				if in.Kind != artifacts.Change {
					continue
				}
				reader := req.Output == artifacts.Review
				if told := strings.Contains(string(in.Content), "the story"); told == reader {
					t.Errorf("%s is given the story: %v", req.Stage, told)
				}
				if reader {
					readers++
					if !strings.Contains(string(in.Content), "the proof") {
						t.Errorf("%s: %s", req.Stage, in.Content)
					}
				}
			}
			if req.Stage == process.Ship && (!slices.Equal(req.Run.Deferred, []string{"F2 P2 a.go:2 — untidy"}) || req.Run.Dismissed != nil) {
				t.Errorf("%q %q", req.Run.Deferred, req.Run.Dismissed)
			}
		}
		// Both readers, and the reader of the repair, which is given two changes.
		if readers != 4 {
			t.Errorf("%d changes were given to readers", readers)
		}
		var told []string
		for _, e := range w.events(r.ID, "knowledge.given") {
			if strings.HasPrefix(e.Reason, "stage: re-review;") {
				told = append(told, e.Reason)
			}
		}
		if len(told) != 1 || !strings.Contains(told[0], "files: a.go;") {
			t.Errorf("%q", told)
		}
	})
}
