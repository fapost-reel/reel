package nodes_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

// stubborn is a run at its first reader, whose stage has attempts to spare.
func (h *harness) stubborn(mode nodes.Switch) nodes.Run {
	h.Helper()
	proc := processtest.Classes()
	route := proc.Depths[process.Lean][process.T2]
	route.Stages[2].MaxAttempts = 20
	if h.older {
		withoutRepairs(proc)
		route = proc.Depths[process.Lean][process.T2]
		route.Stages[2].MaxAttempts = 20
	}
	h.source.Proc = proc
	h.must(h.engine.CreateTask(h.ctx, h.project, nodes.NewTask{ID: "a", Title: "a", Class: process.T2, Depth: process.Lean}))
	var r nodes.Run
	var err error
	if mode == nodes.Off {
		r, err = h.engine.StartManual(h.ctx, h.project, "a", "abc")
	} else {
		r, err = h.engine.StartAutopilot(h.ctx, h.project, "a", "abc", "/work/trees/a")
	}
	h.must(err)
	h.done("")
	h.send(changing(1, ""))
	return r
}

// miscounted is refused with a message that differs in its numbers alone.
func miscounted(n int) executors.Result {
	res := clean()
	res.Artifact = []byte(strings.Replace(string(res.Artifact), "findings: 0", "findings: "+string(rune('0'+n)), 1))
	return res
}

func TestTheThirdSameRefusalStops(t *testing.T) {
	h := newHarness(t, nodes.Stops)
	r := h.stubborn(nodes.Stops)
	h.send(miscounted(1))
	h.send(miscounted(2))
	// Another refusal and a fault of the network are not the same.
	h.send(executors.Result{Status: executors.Completed, Kind: "review", Artifact: []byte("no result")})
	for range 3 {
		h.send(failure(executors.Network))
	}
	if got := h.run(r.ID); got.Status != nodes.RunRunning {
		t.Fatalf("%s %s", got.Status, got.Need)
	}
	h.send(miscounted(3))
	got := h.run(r.ID)
	said := h.reason("run.stuck")
	if got.Status != nodes.RunWaiting || got.Need != nodes.NeedAttempts || got.Reason != said ||
		!strings.HasPrefix(said, "going in circles: review-behaviour refused three times the same way: ") {
		t.Fatalf("%s %s %q, %q", got.Status, got.Need, got.Reason, said)
	}
	// A person's decision opens a new window.
	h.must(h.engine.Repeat(h.ctx, r.ID))
	h.must(h.activate())
	h.send(miscounted(4))
	h.send(miscounted(5))
	if got := h.run(r.ID); got.Status != nodes.RunRunning {
		t.Fatalf("after a repeat: %s %s", got.Status, got.Need)
	}
}

// keyIn is refused for a key in a file of that name.
func keyIn(name string) executors.Result {
	res := clean()
	res.Artifact = []byte("diff --git a/" + name + " b/" + name + "\n@@ -0,0 +1 @@\n+" + madeUp() + "\n")
	return res
}

// A key that moves from file to file is refused in the same words.
func TestTheThirdRefusalForASecretStops(t *testing.T) {
	h := newHarness(t, nodes.Stops)
	r := h.stubborn(nodes.Stops)
	for _, name := range []string{"a.go", "b.go", "c.go"} {
		h.send(keyIn(name))
	}
	if got := h.run(r.ID); got.Status != nodes.RunWaiting || !strings.HasPrefix(got.Reason, "going in circles: ") || !strings.Contains(got.Reason, "in c.go line 1") {
		t.Fatalf("%s %s %q", got.Status, got.Need, artifacts.Redact([]byte(got.Reason)))
	}
}

func TestWithoutStopsACircleCloses(t *testing.T) {
	h := newHarness(t, nodes.Free)
	r := h.stubborn(nodes.Free)
	for n := range 3 {
		h.send(miscounted(n + 1))
	}
	if got := h.run(r.ID); got.Status != nodes.RunFailed || !strings.HasPrefix(got.Reason, "going in circles: ") || h.projectNow().Failures != 1 {
		t.Fatalf("%s %q", got.Status, got.Reason)
	}
}

func TestACircleTurnedFreeClosesWithItsReason(t *testing.T) {
	h := newHarness(t, nodes.Stops)
	r := h.stubborn(nodes.Stops)
	for n := range 3 {
		h.send(miscounted(n + 1))
	}
	h.must(h.engine.SetRunMode(h.ctx, r.ID, nodes.AutopilotFree))
	if got := h.run(r.ID); got.Status != nodes.RunFailed || !strings.HasPrefix(got.Reason, "going in circles: ") {
		t.Fatalf("%s %q", got.Status, got.Reason)
	}
}

func TestAnOlderRunUsesItsAttempts(t *testing.T) {
	h := newHarness(t, nodes.Free)
	h.older = true
	r := h.stubborn(nodes.Free)
	for range 4 {
		h.send(failure(executors.Validation))
	}
	if got := h.run(r.ID); got.Status != nodes.RunRunning {
		t.Fatalf("%s %q", got.Status, got.Reason)
	}
}

// signs are what the journal said of going round in circles.
func (h *harness) signs() (out []string) {
	h.Helper()
	for _, e := range h.events() {
		if e.Type == "run.stuck" {
			out = append(out, e.Reason)
		}
	}
	return out
}

const (
	unmoved = "Nothing in the task's own files changed since repair 1: the last fix was undone or never written."
	back    = "The task's files are back to what they were at repair 1: an edit is going back and forth."
	again   = "Review found a P0 or a P1 in a.go again."
)

func TestARepairThatChangesNothingIsNamed(t *testing.T) {
	h := newHarness(t, nodes.Free)
	h.repairing(nodes.Free, p1)
	if h.signs() != nil {
		t.Fatalf("the first repair: %q", h.signs())
	}
	h.send(changing(1, ""))
	h.goTo("implement")
	if !slices.Equal(h.signs(), []string{unmoved}) || !strings.Contains(h.ledgerGiven(), "## What repeats\n\n- "+unmoved) {
		t.Fatalf("%q %s", h.signs(), h.ledgerGiven())
	}
	h.send(changing(1, ""))
	r := h.last()
	if r.Need != nodes.NeedReview || !strings.Contains(r.Reason, "since repair 2") {
		t.Fatalf("%s %q %q", r.Need, r.Reason, h.signs())
	}
}

func TestAnEditThatGoesBackIsNamed(t *testing.T) {
	h := newHarness(t, nodes.Free)
	h.repairing(nodes.Free, p1)
	h.send(changing(2, ""))
	h.send(reviewed(nil, "F1 | not repaired | still"))
	h.send(changing(1, ""))
	h.goTo("re-review")
	h.send(reviewed(nil, "F1 | not repaired | still"))
	if got := h.signs(); !slices.Equal(got, []string{back}) || h.last().Reason != back {
		t.Fatalf("%q %q", got, h.last().Reason)
	}
}

func TestAP1AgainInTheSameFileIsNamed(t *testing.T) {
	h := newHarness(t, nodes.Free)
	h.repairing(nodes.Free, p1)
	h.send(changing(2, ""))
	h.send(reviewed([]string{"P1 | a.go:9 | another"}, "F1 | repaired | a test"))
	h.goTo("implement")
	if got := h.signs(); !slices.Equal(got, []string{again}) {
		t.Fatalf("%q", got)
	}
}

// An agent's pause and resume are no decision of a person, so the count of refusals goes on.
func TestAnAgentDoesNotOpenANewWindow(t *testing.T) {
	h := newHarness(t, nodes.Stops)
	r := h.stubborn(nodes.Stops)
	h.send(miscounted(1))
	h.send(miscounted(2))
	agent := h.agentCtx()
	h.must(h.engine.Pause(agent, r.ID, ""))
	h.must(h.engine.Resume(agent, r.ID, ""))
	if got := h.run(r.ID); got.Status == nodes.RunReady {
		h.must(h.activate())
	}
	h.send(miscounted(3))
	if got := h.run(r.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedAttempts {
		t.Fatalf("%s %s %q: the agent's decision started the count anew", got.Status, got.Need, got.Reason)
	}
}
