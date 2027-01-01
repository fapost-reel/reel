package nodes_test

import (
	"slices"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// toReview leads a lean T2 run to its second review and lets it find a P0 or a P1.
func (h *harness) toReview(mode nodes.Switch) nodes.Run {
	h.Helper()
	h.older = true
	r := h.classed(mode, process.T2, process.Lean)
	h.done("")
	h.done("")
	h.done("")
	h.expect("T2 lean review-standards")
	h.done("result: failed")
	return h.run(r.ID)
}

// A P0 or a P1 waits for a person in every mode, is no failure and holds no slot.
func TestAFailedReviewWaits(t *testing.T) {
	for _, mode := range []nodes.Switch{nodes.Off, nodes.Stops, nodes.Free} {
		h := newHarness(t, mode)
		r := h.toReview(mode)
		var taken int
		h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { taken, err = nodes.PlacesTaken(tx, h.project); return err }))
		if r.Status != nodes.RunWaiting || r.Need != nodes.NeedReview || taken != 0 || h.projectNow().Failures != 0 {
			t.Fatalf("%s: %s %s, %d places, %d failures", mode, r.Status, r.Need, taken, h.projectNow().Failures)
		}
		if mode == nodes.Stops {
			h.must(h.engine.SetRunMode(h.ctx, r.ID, nodes.AutopilotFree))
			if got := h.run(r.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedReview {
				t.Errorf("turned free: %s %s", got.Status, got.Need)
			}
		}
	}
}

func TestReworkAfterAFailedReview(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.toReview(nodes.Off)
	list := h.nodesOf(r.ID)
	implement, first, second := list[1], list[2], list[3]
	h.must(h.engine.Rework(h.ctx, r.ID, ""))
	// The stage's own inputs, the change and every report of this round.
	want := append(slices.Clone(implement.Inputs), implement.Output, first.Output, second.Output)
	if n := h.node(r.ID); n.Stage != "implement" || n.From != second.ID || !slices.Equal(n.Inputs, want) {
		t.Fatalf("%+v, want %v", n, want)
	}
	h.done("")
	h.expect("T2 lean review-behaviour")
	h.done("")
	h.done("result: failed")
	if got := h.run(r.ID); got.Need != nodes.NeedReview {
		t.Fatalf("%s %s", got.Status, got.Need)
	}
	h.must(h.engine.Rework(h.ctx, r.ID, ""))
	h.expect("T2 lean implement", brief, spec, changed, artifacts.Review, artifacts.Review)
	if slices.Contains(h.node(r.ID).Inputs, first.Output) {
		t.Error("the report of an earlier round is read again")
	}
	h.follow(r.ID)
	if got := h.run(r.ID).Status; got != nodes.RunCompleted {
		t.Errorf("%s", got)
	}
}

func TestRepeatAFailedReview(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.toReview(nodes.Off)
	before := h.node(r.ID)
	h.must(h.engine.Repeat(h.ctx, r.ID))
	if n := h.node(r.ID); n.ID == before.ID || n.Stage != before.Stage || n.From != before.ID || !slices.Equal(n.Inputs, before.Inputs) {
		t.Errorf("%+v", n)
	}
}
