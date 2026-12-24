package nodes_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/knowledge"
	"github.com/fapost-reel/reel/domain/nodes"
)

func decision(id, shown string) knowledge.Decision {
	return knowledge.Decision{Verdict: knowledge.Accepted, ID: id, Path: ".ai/knowledge/" + id + ".md", Shown: shown}
}

func (h *harness) set(id string, anew nodes.Anew, decisions ...knowledge.Decision) error {
	h.Helper()
	return h.engine.RecordFileChange(h.ctx, nodes.FileChange{ID: id, Project: h.project, Kind: nodes.KnowledgeDecisions,
		Decisions: decisions, State: nodes.ChangeSending}, anew)
}

func (h *harness) endSet(id string, state nodes.ChangeState) {
	h.Helper()
	var c nodes.FileChange
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { c, err = tx.FileChange(id); return err }))
	c.State = state
	h.must(h.engine.MoveFileChange(h.ctx, c))
}

func heldOf(err error) []string {
	var held *nodes.HeldError
	if errors.As(err, &held) {
		return held.IDs
	}
	return nil
}

// A second press opens no second pull request: not while the first set is under way, not after it
// ended however it ended, and not after it was merged.
func TestASecondPressMakesNoSecondSet(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.must(h.set("one", nodes.Anew{}, decision("a", "1")))
	again := decision("a", "1")
	again.Again = true
	if err := h.set("two", nodes.Anew{}, again); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("while the first is under way: %v", err)
	}
	// A change of the team's file is another kind and is not held.
	h.must(h.engine.RecordFileChange(h.ctx, nodes.FileChange{ID: "team", Project: h.project, Kind: nodes.TeamSettings, State: nodes.ChangeSending}, nodes.Anew{}))
	h.endSet("one", nodes.ChangeFailed)
	if err := h.set("two", nodes.Anew{}, decision("a", "1")); !slices.Equal(heldOf(err), []string{"a"}) {
		t.Errorf("after it ended: %v", err)
	}
}

// After it ended a set holds what it decided, however it ended, until it is found released or the
// document is another text.
func TestAnEndedSetHoldsWhatItDecided(t *testing.T) {
	for _, state := range []nodes.ChangeState{nodes.ChangeOpened, nodes.ChangePushed, nodes.ChangeKept, nodes.ChangeFailed} {
		h := newHarness(t, nodes.Off)
		h.must(h.set("one", nodes.Anew{}, decision("a", "1")))
		h.endSet("one", state)
		if err := h.set("two", nodes.Anew{}, decision("a", "1")); !errors.Is(err, nodes.ErrRefused) || !slices.Equal(heldOf(err), []string{"a"}) {
			t.Errorf("after %s: %v", state, err)
		}
		if err := h.set("released", nodes.Anew{Released: []string{"one"}}, decision("a", "1")); err != nil {
			t.Errorf("released after %s: %v", state, err)
		}
		h.endSet("released", state)
		if err := h.set("moved", nodes.Anew{}, decision("a", "2")); err != nil {
			t.Errorf("another text after %s: %v", state, err)
		}
	}
}

// A merged set holds nothing, but none is recorded that was prepared before it was merged: it was
// worked out from a default branch without it.
func TestAMergeSinceTheSetBeganRefusesIt(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.must(h.set("one", nodes.Anew{}, decision("a", "1")))
	now := h.engine.Now()
	h.endSet("one", nodes.ChangeMerged)
	if err := h.set("two", nodes.Anew{Since: now.Add(-time.Second)}, decision("a", "1")); !errors.Is(err, nodes.ErrFileChanged) {
		t.Errorf("prepared before the merge: %v", err)
	}
	if err := h.set("three", nodes.Anew{Since: now.Add(time.Second)}, decision("a", "1")); err != nil {
		t.Errorf("prepared after it: %v", err)
	}
}

// "Decide again" frees the document it is asked for and no other.
func TestDecideAgainFreesThatDocumentAlone(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.must(h.set("one", nodes.Anew{}, decision("a", "1"), decision("b", "1")))
	h.endSet("one", nodes.ChangeOpened)
	a := decision("a", "1")
	a.Again = true
	if err := h.set("two", nodes.Anew{}, a, decision("b", "1")); !slices.Equal(heldOf(err), []string{"b"}) {
		t.Errorf("%v", err)
	}
	h.must(h.set("three", nodes.Anew{}, a))
}
