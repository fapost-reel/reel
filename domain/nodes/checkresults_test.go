package nodes_test

import (
	"math"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
)

func (h *harness) checkResults(run string) (out []journal.CheckResult) {
	h.Helper()
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { out, err = tx.CheckResults(run); return err }))
	return out
}

func checkEnds(states ...string) (out []journal.CheckEnd) {
	seconds := 3.0
	for _, state := range states {
		out = append(out, journal.CheckEnd{Profile: "go", Check: "tests", State: state, Seconds: &seconds, Availability: journal.Measured, Source: "checks", MethodVersion: "1"})
	}
	return out
}

// How the checks ended is written with the result, whatever the attempt came to: one that ran out of its
// time has no document, and this is all that is left of it.
func TestTheResultsOfTheChecksAreKeptWithTheAttempt(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.manual("a")
	node := h.node(r.ID)
	res := failure(executors.Timeout)
	res.CheckResults = checkEnds("pass", "incomplete")
	h.end(r.ID, res)
	got := h.checkResults(r.ID)
	if len(got) != 2 {
		t.Fatalf("results %+v", got)
	}
	a := h.attemptsOf(node.ID)[0]
	for i, state := range []string{"pass", "incomplete"} {
		c := got[i]
		if c.State != state || c.Profile != "go" || c.Check != "tests" || c.Seconds == nil || *c.Seconds != 3 || c.Run != r.ID ||
			c.Node != node.ID || c.Attempt != a.ID || c.Task != "a" || c.Project != h.project || c.OccurredAt.IsZero() {
			t.Errorf("result %+v", c)
		}
	}
}

// A row that cannot be read is a fault of the adapter: it is left out with a warning, and neither the
// other rows nor the attempt are lost for it.
func TestAnInvalidResultOfACheckLosesNoWork(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.manual("a")
	first := h.node(r.ID)
	res := output(artifacts.Specification)
	res.CheckResults = checkEnds("pass", "green", "pass", "pass", "fail", "pass", "pass")
	res.CheckResults[2].Seconds = nil
	nan := math.NaN()
	res.CheckResults[3].Seconds = &nan
	// A time that does not say how it was taken cannot be told from one taken another way.
	res.CheckResults[5].Source, res.CheckResults[6].MethodVersion = "", ""
	h.end(r.ID, res)
	if got := h.attemptsOf(first.ID)[0].Status; got != nodes.AttemptCompleted || h.node(r.ID).Stage != "implement" {
		t.Fatalf("attempt %s at %s", got, h.node(r.ID).Stage)
	}
	got := h.checkResults(r.ID)
	if len(got) != 2 || got[0].State != "pass" || got[1].State != "fail" {
		t.Errorf("results %+v", got)
	}
	warnings := 0
	for _, e := range h.events() {
		if e.Type == "observation.invalid" && e.Reason != "" {
			warnings++
		}
	}
	if warnings != 5 {
		t.Errorf("%d warnings, want 5", warnings)
	}
}

// A run that a person cancelled keeps what its last attempt had checked.
func TestACancelledAttemptKeepsTheResultsOfItsChecks(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.manual("a")
	a := h.claim(r.ID)
	h.must(h.engine.Cancel(h.ctx, r.ID, "no"))
	res := executors.Result{Status: executors.Stopped, CheckResults: checkEnds("fail")}
	h.must(h.engine.Finish(h.ctx, a.ID, res))
	if got := h.run(r.ID).Status; got != nodes.RunCancelled {
		t.Fatal(got)
	}
	if got := h.checkResults(r.ID); len(got) != 1 {
		t.Errorf("results %+v", got)
	}
}
