package nodes_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

var notPassed = executors.Result{Status: executors.Completed, Kind: artifacts.Verification,
	Artifact: []byte("---\nresult: failed\n---\n# Verification\n")}

// failVerification leads a run to its verification and lets it fail.
func (h *harness) failVerification(mode nodes.Switch) nodes.Run {
	h.Helper()
	start := h.auto
	if mode == nodes.Off {
		start = h.manual
	}
	r := start("a")
	h.end(r.ID, output(artifacts.Specification))
	h.end(r.ID, output(artifacts.Change))
	h.end(r.ID, notPassed)
	return h.run(r.ID)
}

// shipping gives the harness a route that ends in Reel's own stage.
func (h *harness) shipping() { h.source.Proc.Routes[process.T1] = processtest.Shipping(process.T1) }

// A verification that did not pass leads no further: not to consolidation and so not to ship.
func TestAFailedVerificationStops(t *testing.T) {
	for _, position := range []nodes.Switch{nodes.Off, nodes.Stops} {
		h := newHarness(t, position)
		h.shipping()
		r := h.failVerification(position)
		verification := h.node(r.ID)
		if r.Status != nodes.RunWaiting || r.Need != nodes.NeedVerification || verification.Stage != "verify" || verification.Status != nodes.NodeCompleted {
			t.Fatalf("%s: %s %s at %s", position, r.Status, r.Need, verification.Stage)
		}
		if _, err := h.engine.Claim(h.ctx, verification.ID); !refused(err) {
			t.Errorf("%s: an attempt of a finished node: %v", position, err)
		}
		// It counts as a failed run of the autopilot, once.
		if want := map[nodes.Switch]int{nodes.Off: 0, nodes.Stops: 1}[position]; h.projectNow().Failures != want {
			t.Errorf("%s: %d failures, want %d", position, h.projectNow().Failures, want)
		}
	}

	h := newHarness(t, nodes.Free)
	h.shipping()
	r := h.failVerification(nodes.Free)
	if r.Status != nodes.RunFailed || !strings.Contains(r.Reason, "did not pass") || len(h.nodesOf(r.ID)) != 3 || h.projectNow().Failures != 1 {
		t.Fatalf("free: %s %q, %d nodes, %d failures", r.Status, r.Reason, len(h.nodesOf(r.ID)), h.projectNow().Failures)
	}

	// Turned free while it waits, the run decides for itself, and is not counted again.
	h = newHarness(t, nodes.Stops)
	h.shipping()
	r = h.failVerification(nodes.Stops)
	h.must(h.engine.SetRunMode(h.ctx, r.ID, nodes.AutopilotFree))
	if got := h.run(r.ID); got.Status != nodes.RunFailed || h.projectNow().Failures != 1 {
		t.Errorf("turned free: %s, %d failures", got.Status, h.projectNow().Failures)
	}
}

// Any stage that writes a verification stops so, whatever its name.
func TestAFailedVerificationStopsByTheOutput(t *testing.T) {
	h := newHarness(t, nodes.Off)
	route := h.source.Proc.Routes[process.T1]
	route.Stages = slices.Clone(route.Stages)
	route.Stages[2].Name = "prove"
	h.source.Proc.Routes[process.T1] = route
	h.source.Proc.Instructions[route.Stages[2].InstructionVersion] = processtest.Instruction("verify")
	r := h.failVerification(nodes.Off)
	if r.Need != nodes.NeedVerification || h.node(r.ID).Stage != "prove" {
		t.Errorf("%s at %s", r.Need, h.node(r.ID).Stage)
	}
}

func TestReworkAfterAFailedVerification(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.shipping()
	r := h.manual("a")
	if err := h.engine.Rework(h.ctx, r.ID); !refused(err) {
		t.Errorf("with nothing failed: %v", err)
	}
	h.end(r.ID, output(artifacts.Specification))
	h.end(r.ID, output(artifacts.Change))
	h.end(r.ID, notPassed)
	verify := h.node(r.ID)
	implement := h.nodesOf(r.ID)[1]
	old := implement.Output

	for range 2 {
		h.must(h.engine.Rework(h.ctx, r.ID))
		again := h.node(r.ID)
		// The stage's own inputs, then the change that failed and why.
		want := append(slices.Clone(implement.Inputs), old, verify.Output)
		if again.Stage != "implement" || again.From != verify.ID || !slices.Equal(again.Inputs, want) || h.run(r.ID).Status != nodes.RunRunning {
			t.Fatalf("%+v, want inputs %v", again, want)
		}
		h.end(r.ID, output(artifacts.Change))
		old = h.node(r.ID).Inputs[2]
		if h.node(r.ID).Stage != "verify" || old == want[len(want)-2] {
			t.Fatalf("verify does not read the new change: %+v", h.node(r.ID))
		}
		h.end(r.ID, notPassed)
		verify = h.node(r.ID)
	}
	if d := h.decisions(r.ID); d[len(d)-1].Kind != "rework" || d[len(d)-1].By != journal.Person {
		t.Errorf("decision %+v", d[len(d)-1])
	}
	h.must(h.engine.Rework(h.ctx, r.ID))
	h.follow(r.ID)
	if got := h.run(r.ID).Status; got != nodes.RunCompleted {
		t.Errorf("after a passed verification: %s", got)
	}
}

func TestRepeatAFailedVerification(t *testing.T) {
	h := newHarness(t, nodes.Stops)
	r := h.failVerification(nodes.Stops)
	before := h.node(r.ID)
	h.must(h.engine.Repeat(h.ctx, r.ID))
	n := h.node(r.ID)
	if n.ID == before.ID || n.Stage != "verify" || n.From != before.ID || !slices.Equal(n.Inputs, before.Inputs) || h.run(r.ID).Status != nodes.RunReady {
		t.Fatalf("%+v, run %s", n, h.run(r.ID).Status)
	}
}
