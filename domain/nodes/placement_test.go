package nodes_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

// placed starts a run along a project's own route of the stages, which ends in ship. A stage named
// polish is a second writer of the change.
func (h *harness) placed(stages ...string) nodes.Run {
	h.Helper()
	proc := processtest.Classes()
	route := proc.Depths[process.Lean][process.T2]
	have := map[string]process.Stage{process.Ship: processtest.Shipping(process.T2).Stages[4]}
	for _, s := range route.Stages {
		have[s.Name] = s
	}
	polish := have["implement"]
	polish.Name = "polish"
	have["polish"] = polish
	route.Stages = nil
	for _, name := range append([]string{"analyze"}, stages...) {
		route.Stages = append(route.Stages, have[name])
	}
	h.must(route.Validate())
	proc.Depths[process.Lean][process.T2] = route
	h.source.Proc = proc
	h.must(h.engine.CreateTask(h.ctx, h.project, nodes.NewTask{ID: "a", Title: "a", Class: process.T2, Depth: process.Lean}))
	r, err := h.engine.StartManual(h.ctx, h.project, "a", "abc")
	h.must(err)
	h.done("")
	h.send(changing(1, ""))
	return r
}

// shipped ends the run, holding that ship reads a verification made after the last change.
func (h *harness) shipped(want ...string) {
	h.Helper()
	r := h.last()
	for h.stage() != process.Ship && h.last().Status == nodes.RunRunning {
		h.done("")
	}
	var changedAt, verifiedAt, checked int
	list := h.nodesOf(r.ID)
	ship := list[len(list)-1]
	for i, n := range list[:len(list)-1] {
		stage, _ := r.Route.Stage(n.Stage)
		switch stage.Output {
		case artifacts.Change:
			changedAt = i
		case artifacts.Verification:
			verifiedAt = i
			if slices.Contains(ship.Inputs, n.Output) {
				checked = i
			}
		}
	}
	if ship.Stage != process.Ship || verifiedAt < changedAt || checked != verifiedAt {
		h.Fatalf("ship after %v: the change at %d, the verification at %d, ship reads %d", h.walked(), changedAt, verifiedAt, checked)
	}
	if got := h.walked(); !slices.Equal(got, append([]string{"analyze", "implement"}, want...)) {
		h.Fatalf("%v, want %v", got, want)
	}
}

func TestARepairOnAProjectsOwnRoute(t *testing.T) {
	repaired := reviewed(nil, "F1 | repaired | a test")
	t.Run("verify before the readers", func(t *testing.T) {
		h := newHarness(t, nodes.Off)
		h.placed("implement", "verify", "review-behaviour", "review-standards", "consolidate", "ship")
		h.done("")
		h.send(reviewed([]string{p1}))
		h.send(clean())
		h.send(changing(2, ""))
		h.send(repaired)
		h.shipped("verify", "review-behaviour", "review-standards", "implement", "re-review", "verify", "consolidate", "ship")
	})
	t.Run("verify between the readers", func(t *testing.T) {
		h := newHarness(t, nodes.Off)
		h.placed("implement", "review-behaviour", "verify", "review-standards", "consolidate", "ship")
		h.send(reviewed([]string{p1}))
		h.send(changing(2, ""))
		h.send(repaired)
		h.done("")
		// The second reader has not read this change: it too is asked about the repair.
		h.send(repaired)
		h.shipped("review-behaviour", "implement", "re-review", "verify", "review-standards", "consolidate", "ship")
	})
	t.Run("a second writer of the change", func(t *testing.T) {
		h := newHarness(t, nodes.Off)
		h.placed("implement", "review-behaviour", "polish", "verify", "consolidate", "ship")
		h.send(reviewed([]string{p1}))
		h.send(changing(2, ""))
		h.send(repaired)
		h.goTo("polish")
		h.send(changing(3, ""))
		h.send(clean())
		h.shipped("review-behaviour", "implement", "re-review", "polish", "re-review", "verify", "consolidate", "ship")
	})
	t.Run("a second writer that changes nothing", func(t *testing.T) {
		h := newHarness(t, nodes.Off)
		h.placed("implement", "review-behaviour", "polish", "verify", "consolidate", "ship")
		h.send(clean())
		h.send(changing(1, ""))
		h.shipped("review-behaviour", "polish", "verify", "consolidate", "ship")
	})
}

// What a person dismissed at a stop is dismissed for the reader that comes after it too, though the
// stop was at a reader of the same round.
func TestALaterReaderSeesWhatWasDismissed(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.placed("implement", "review-behaviour", "verify", "review-standards", "consolidate", "ship")
	h.send(reviewed([]string{p1}))
	for tree := range 2 {
		h.send(changing(tree+2, ""))
		h.send(reviewed(nil, "F1 | not repaired | still"))
	}
	h.must(h.engine.Dismiss(h.ctx, r.ID, "F1", "it cannot happen"))
	h.done("")
	h.goTo("review-standards")
	if got := h.ledgerGiven(); !strings.Contains(got, "F1 | P1 | dismissed") {
		t.Fatal(got)
	}
}
