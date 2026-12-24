package nodes_test

import (
	"slices"
	"testing"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

func TestTheNotesOfARoute(t *testing.T) {
	notes := func(h *harness) []string {
		t.Helper()
		got, err := h.engine.Notes(h.ctx, h.last().ID)
		h.must(err)
		return got
	}
	h := newHarness(t, nodes.Free)
	h.classed(nodes.Free, process.T2, "")
	h.done("")
	h.done("")
	if got := notes(h); got != nil {
		t.Errorf("nothing to say: %q", got)
	}
	h.end(h.last().ID, failure(executors.Crash))
	h.end(h.last().ID, failure(executors.Crash))
	h.done("class: T1\nclass_reason: one file")
	// The report of a change lowers nothing.
	want := []string{"The plan was not checked: crash"}
	if got := notes(h); !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}

	h = newHarness(t, nodes.Free)
	h.classed(nodes.Free, process.T2, process.Hotfix)
	h.done("class: T1\nclass_reason: one file")
	want = []string{"Hotfix route: no plan and no review.", "The class was lowered from T2 to T1: one file"}
	if got := notes(h); !slices.Equal(got, want) || !slices.Equal(notes(h), want) {
		t.Errorf("%q", got)
	}
}

// What a tree was not given stands with the pull request, and a run that replaces one keeps its tree.
func TestTheNotesSayWhatATreeWasNotGiven(t *testing.T) {
	h := newHarness(t, nodes.Free)
	h.classed(nodes.Free, process.T2, "")
	first := h.last()
	h.must(h.engine.LeftOut(h.ctx, first.ID, []string{".env is not taken: it may hold secrets", "vendor is not there"}))
	h.done("class: T1\nclass_reason: one file")
	if h.last().ID == first.ID {
		t.Fatal("control: no run replaced the first")
	}
	got, err := h.engine.Notes(h.ctx, h.last().ID)
	h.must(err)
	for _, line := range []string{".env is not taken: it may hold secrets", "vendor is not there"} {
		if !slices.Contains(got, line) {
			t.Errorf("%q lacks %q", got, line)
		}
	}
}
