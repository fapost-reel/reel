package nodes_test

import (
	"slices"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// atTheCheck leads a T2 run to the reading of its plan.
func (h *harness) atTheCheck(mode nodes.Switch) nodes.Run {
	h.Helper()
	r := h.classed(mode, process.T2, "")
	h.done("")
	h.done("")
	h.expect("T2 plan-check")
	return r
}

// Findings send the plan back to the stage that wrote it, once; the plan is not read again.
func TestFindingsOfThePlanCheckAreSettledOnce(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.atTheCheck(nodes.Off)
	planned, check := h.nodesOf(r.ID)[1], h.node(r.ID)
	h.done("findings: 2")
	h.expect("T2 plan", brief, spec, plan, report)
	if n := h.node(r.ID); n.From != check.ID || len(h.attemptsOf(planned.ID)) != 1 {
		t.Errorf("%+v", n)
	}
	// A question on the way does not bring the reader back.
	h.end(r.ID, ask)
	h.must(h.engine.Answer(h.ctx, r.ID, []artifacts.Answer{{ID: "q1", Choice: "sqlite"}}))
	h.expect("T2 plan")
	h.done("")
	h.expect("T2 implement", brief, spec, plan)
}

// A reader that cannot be started is a record and not a stop, in every mode.
func TestAPlanCheckWithNoAttemptLeftGoesOn(t *testing.T) {
	for _, mode := range []nodes.Switch{nodes.Off, nodes.Stops, nodes.Free} {
		h := newHarness(t, mode)
		r := h.atTheCheck(mode)
		check := h.node(r.ID)
		h.end(r.ID, failure(executors.Crash))
		h.end(r.ID, failure(executors.Crash))
		h.expect("T2 implement", brief, spec, plan)
		if got := h.run(r.ID); got.Status != nodes.RunRunning || h.projectNow().Failures != 0 {
			t.Errorf("%s: %s, %d failures", mode, got.Status, h.projectNow().Failures)
		}
		if h.reason("plan.unchecked") == "" || h.nodesOf(r.ID)[2].ID != check.ID || h.nodesOf(r.ID)[2].Status != nodes.NodeFailed {
			t.Errorf("%s: %+v", mode, h.nodesOf(r.ID)[2])
		}
	}
}

// Stopped with the daemon, or without access, is not the reader's own failure.
func TestAPlanCheckStoppedFromOutsideWaits(t *testing.T) {
	for kind, need := range map[executors.ErrorKind]nodes.Need{executors.Cancelled: nodes.NeedAttempts, executors.Authentication: nodes.NeedAccess} {
		h := newHarness(t, nodes.Free)
		r := h.atTheCheck(nodes.Free)
		h.end(r.ID, failure(executors.Crash))
		h.end(r.ID, failure(kind))
		if got := h.run(r.ID); got.Status != nodes.RunWaiting || got.Need != need {
			t.Errorf("%s: %s %s", kind, got.Status, got.Need)
		}
	}
}

func TestACancelledPlanCheckClosesTheRun(t *testing.T) {
	h := newHarness(t, nodes.Free)
	r := h.atTheCheck(nodes.Free)
	h.end(r.ID, failure(executors.Crash))
	a := h.claim(r.ID)
	h.must(h.engine.Cancel(h.ctx, r.ID, "no"))
	h.must(h.engine.Finish(h.ctx, a.ID, failure(executors.Crash)))
	if got := h.run(r.ID).Status; got != nodes.RunCancelled || len(h.nodesOf(r.ID)) != 3 {
		t.Errorf("%s, %d nodes", got, len(h.nodesOf(r.ID)))
	}
}

// A later stage that a project lets read the check goes on without one that could not be made.
func TestALaterReaderOfAMissingPlanCheckGoesOn(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.source.Loaded = func(string, string) {
		stages := h.source.Proc.Routes[process.T2].Stages
		at := slices.IndexFunc(stages, func(s process.Stage) bool { return s.Name == "implement" })
		if !slices.Contains(stages[at].Inputs, artifacts.PlanCheck) {
			stages[at].Inputs = append(slices.Clone(stages[at].Inputs), artifacts.PlanCheck)
		}
	}
	r := h.atTheCheck(nodes.Off)
	h.end(r.ID, failure(executors.Crash))
	h.end(r.ID, failure(executors.Crash))
	h.expect("T2 implement", brief, spec, plan)
}
