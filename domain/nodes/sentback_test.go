package nodes_test

import (
	"slices"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
)

// returns are the interventions of a run that sent it back, and how many causes its journal holds.
func (h *harness) returns(run string) (out []nodes.Intervention, causes int) {
	h.Helper()
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) error {
		r, err := tx.Run(run)
		if err != nil {
			return err
		}
		all, err := nodes.History(tx, r)
		if err != nil {
			return err
		}
		out = slices.DeleteFunc(all, func(i nodes.Intervention) bool { return i.Kind != "rework" && i.Kind != "gate" })
		events, err := tx.RunEvents(nodes.EventFilter{Run: run, Types: []string{nodes.SentBack}})
		causes = len(events)
		return err
	}))
	return out, causes
}

// A return says why where somebody named a cause, one of the list; without one it reads as the
// returns of an older Reel do.
func TestAReturnKeepsItsCause(t *testing.T) {
	for name, c := range map[string]struct {
		cause  nodes.BackCause
		causes int
	}{"named": {nodes.FailedCheck, 1}, "not named": {}} {
		t.Run("rework "+name, func(t *testing.T) {
			h := newHarness(t, nodes.Off)
			h.shipping()
			r := h.failVerification(nodes.Off)
			if err := h.engine.Rework(h.ctx, r.ID, "bored"); !refused(err) {
				t.Fatal("a word of no list was taken", err)
			}
			h.must(h.engine.Rework(h.ctx, r.ID, c.cause))
			got, causes := h.returns(r.ID)
			if len(got) != 1 || got[0].Cause != c.cause || got[0].By != journal.Person || causes != c.causes {
				t.Error(got, causes)
			}
		})
		t.Run("gate "+name, func(t *testing.T) {
			h := newHarness(t, nodes.Stops)
			r, _ := h.atTheGate(nodes.Stops, asked)
			_, _, digest := h.shown()
			if err := h.engine.AnswerDraft(h.ctx, r.ID, digest, "", "bored", nil, "Again."); !refused(err) {
				t.Fatal("a word of no list was taken", err)
			}
			h.must(h.engine.AnswerDraft(h.ctx, r.ID, digest, "", c.cause, nil, "Again."))
			got, causes := h.returns(r.ID)
			if len(got) != 1 || got[0].Cause != c.cause || got[0].Reason != "Again." || causes != c.causes {
				t.Error(got, causes)
			}
		})
		t.Run("before it is sent "+name, func(t *testing.T) {
			l := lookingAt(t, nodes.Off, seenBase, seenAfter, noteReport)
			if err := l.engine.SendBack(l.ctx, l.run, artifacts.Change, "bored", "Again."); !refused(err) {
				t.Fatal("a word of no list was taken", err)
			}
			l.must(l.engine.SendBack(l.ctx, l.run, artifacts.Change, c.cause, "Again."))
			got, causes := l.returns(l.run)
			if len(got) != 1 || got[0].Cause != c.cause || got[0].Reason != "Again." || causes != c.causes {
				t.Error(got, causes)
			}
		})
	}
}
