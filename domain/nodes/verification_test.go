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
	Artifact: []byte("---\nresult: failed\njudged: 1\n---\n# Verification\n" + aFault)}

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
	if err := h.engine.Rework(h.ctx, r.ID, ""); !refused(err) {
		t.Errorf("with nothing failed: %v", err)
	}
	h.end(r.ID, output(artifacts.Specification))
	h.end(r.ID, output(artifacts.Change))
	h.end(r.ID, notPassed)
	verify := h.node(r.ID)
	implement := h.nodesOf(r.ID)[1]
	old := implement.Output

	for range 2 {
		h.must(h.engine.Rework(h.ctx, r.ID, ""))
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
	h.must(h.engine.Rework(h.ctx, r.ID, ""))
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

// checked is a verification Reel ran the checks for, with what Reel says of them and the agent's result. A
// failure over checks that did not fail names the agent's fault.
func checked(checks, result string, lines ...string) executors.Result {
	res := output(artifacts.Verification)
	res.Framed = true
	res.Artifact = []byte("---\nresult: " + result + "\nchecks: " + checks + "\njudged: 1\n---\n# Verification\n## Checks run by Reel\n" + strings.Join(lines, "\n") + "\n")
	row := proofRow
	if result == "failed" {
		row = faultRow
	}
	if checks != "failed" && checks != "blocked" {
		res.Artifact = append(res.Artifact, "\n## The agent's report\n\n## Judged\n\n"+row+"\n"...)
	}
	return res
}

// verifying leads a T1 run, whose verification Reel runs, to that stage.
func (h *harness) verifying(mode nodes.Switch) nodes.Run {
	h.Helper()
	r := h.classed(mode, process.T1, "")
	h.done("")
	h.send(changing(1, ""))
	h.goTo("verify")
	return r
}

// waitsOnChecks says that the newest run waits at its verification after so many repairs, and that
// a stop counts as one failed run of an autopilot.
func (h *harness) waitsOnChecks(mode nodes.Switch, repairs int) {
	h.Helper()
	r, failures := h.last(), map[nodes.Switch]int{nodes.Off: 0, nodes.Stops: 1, nodes.Free: 1}[mode]
	if r.Status != nodes.RunWaiting || r.Need != nodes.NeedVerification || h.decided("repair") != repairs || h.projectNow().Failures != failures {
		h.Fatalf("%s: %s %s, %d repairs, %d failures", mode, r.Status, r.Need, h.decided("repair"), h.projectNow().Failures)
	}
}

// A red verification goes back to be repaired twice in every mode, and neither repair is a failed
// run. Then it waits in every mode, a run turned free too.
func TestARedVerificationIsRepairedTwice(t *testing.T) {
	t.Parallel()
	for _, mode := range []nodes.Switch{nodes.Off, nodes.Stops, nodes.Free} {
		h := newHarness(t, mode)
		r := h.verifying(mode)
		for tree := 2; tree <= 3; tree++ {
			h.send(checked("failed", "failed", "go: test: fail"))
			h.goTo("implement")
			if got := h.given(artifacts.Verification); len(got) != 1 || !strings.Contains(got[0], "go: test: fail") {
				t.Fatalf("%s: the repair is given %v", mode, got)
			}
			if h.projectNow().Failures != 0 || h.reason("run.repair") != "go: test: fail" {
				t.Fatalf("%s: %d failures, %q", mode, h.projectNow().Failures, h.reason("run.repair"))
			}
			h.send(changing(tree, ""))
			h.goTo("verify")
		}
		h.send(checked("failed", "failed", "go: test: fail"))
		h.waitsOnChecks(mode, 2)
		// The person is told that the last repair changed nothing.
		again := "go: test: fail is red again after repair 2."
		if got := h.last().Reason; !strings.HasPrefix(got, again) {
			t.Errorf("%s: %q", mode, got)
		}
		if mode == nodes.Stops {
			h.must(h.engine.SetRunMode(h.ctx, r.ID, nodes.AutopilotFree))
			h.waitsOnChecks(mode, 2)
		}
	}
}

// Checks that could not run are not the change's to mend: no repair is spent and a person decides.
func TestABlockedVerificationWaits(t *testing.T) {
	t.Parallel()
	for _, mode := range []nodes.Switch{nodes.Off, nodes.Stops, nodes.Free} {
		h := newHarness(t, mode)
		r := h.verifying(mode)
		h.send(checked("blocked", "failed", "go: test: blocked"))
		h.waitsOnChecks(mode, 0)
		if mode == nodes.Stops {
			h.must(h.engine.SetRunMode(h.ctx, r.ID, nodes.AutopilotFree))
			h.waitsOnChecks(mode, 0)
		}
		h.must(h.engine.Rework(h.ctx, r.ID, ""))
		h.goTo("implement")
	}
}

// Green checks and an agent that says no are repaired the same way.
func TestAVerificationTheAgentFailedIsRepaired(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Free)
	h.verifying(nodes.Free)
	h.send(checked("passed", "failed", "go: test: pass"))
	h.goTo("implement")
	if got := h.reason("run.repair"); got != "the verification did not pass" {
		t.Errorf("%q", got)
	}
}

// Review and verification share the two repairs.
func TestTheRepairsOfAReviewAndAVerificationAreCountedTogether(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Free)
	h.repairing(nodes.Free, p1)
	h.send(changing(2, ""))
	h.send(reviewed(nil, "F1 | repaired | a test"))
	h.goTo("verify")
	h.send(checked("failed", "failed", "go: test: fail"))
	h.goTo("implement")
	h.send(changing(3, ""))
	h.goTo("re-review")
	h.send(clean())
	h.send(checked("failed", "failed", "go: vet: fail"))
	h.waitsOnChecks(nodes.Free, 2)
}

// The same checks red after a repair are told to the next one, with Jig's words, though no finding
// is open; other checks are not.
func TestTheRepairerIsToldThatTheSameIsRed(t *testing.T) {
	t.Parallel()
	for second, again := range map[string]bool{"go: test: fail (7 of 9)": true, "go: vet: fail": false} {
		h := newHarness(t, nodes.Off)
		h.verifying(nodes.Off)
		h.send(checked("failed", "failed", "go: test: fail (1 of 3)"))
		if got := h.given(artifacts.Findings); got != nil {
			t.Fatalf("the first repair is told %s", got)
		}
		h.send(changing(2, ""))
		h.send(checked("failed", "failed", second))
		h.goTo("implement")
		if !again {
			if got := h.given(artifacts.Findings); got != nil || h.reason("run.stuck") != "" {
				t.Errorf("another check: %s %q", got, h.reason("run.stuck"))
			}
			continue
		}
		want := "go: test: fail is red again after repair 1. If the failing test is outside your change"
		if got := h.ledgerGiven(); !strings.Contains(got, want) || !strings.HasPrefix(h.reason("run.stuck"), want) {
			t.Errorf("%s\njournal: %s", got, h.reason("run.stuck"))
		}
	}
}

// A verification that says nothing of checks goes as before on a route that repairs too.
func TestAVerificationWithoutChecksIsNotRepaired(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Free)
	h.verifying(nodes.Free)
	h.send(notPassed)
	if r := h.last(); r.Status != nodes.RunFailed || h.decided("repair") != 0 {
		t.Errorf("%s %s", r.Status, r.Need)
	}
}

// A route with no reader of repairs goes as before, whatever the document says.
func TestARunWithoutAReReviewIsNotRepaired(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Free)
	r := h.auto("a")
	h.end(r.ID, output(artifacts.Specification))
	h.end(r.ID, output(artifacts.Change))
	h.end(r.ID, checked("failed", "failed", "go: test: fail"))
	if got := h.run(r.ID); got.Status != nodes.RunFailed {
		t.Errorf("%s %s", got.Status, got.Need)
	}
}
