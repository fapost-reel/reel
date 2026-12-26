package sqlite

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
)

// The database itself keeps a proposal as it was written and lets its state move once.
func TestAProposalIsWrittenOnceAndSettledOnce(t *testing.T) {
	f := newFixture(t)
	at := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	p := nodes.Proposal{Project: f.project.ID, Run: "r", Task: "a", Kind: nodes.ProposeAnswer, Seen: "n:4",
		Body:   nodes.ProposalBody{Answers: []artifacts.Answer{{ID: "q1", Choice: "yes"}}},
		Reason: "it is safe", Conversation: "c-1", Client: "claude-code", MadeAt: at, State: nodes.ProposalOpen}
	write := func(fn func(nodes.Tx) error) error { return f.store.Write(f.ctx, fn) }
	add := func(p nodes.Proposal) (id int64) {
		f.must(write(func(tx nodes.Tx) (err error) { id, err = tx.AddProposal(p); return err }))
		return id
	}
	first, second := add(p), add(p)
	if first == 0 || second == first {
		t.Fatalf("numbers %d and %d", first, second)
	}
	p.ID = first
	var got nodes.Proposal
	f.read(func(tx nodes.Tx) (err error) { got, err = tx.Proposal(first); return err })
	if !reflect.DeepEqual(got, p) {
		t.Fatalf("read %+v\nwant %+v", got, p)
	}

	for _, column := range []string{"project_id", "run_id", "task_id", "kind", "seen", "body", "reason", "conversation", "client", "made_at"} {
		if _, err := f.store.db.Pool().ExecContext(f.ctx, "update proposals set "+column+" = 'x' where id = ?", first); err == nil {
			t.Errorf("%s was rewritten", column)
		}
	}
	if _, err := f.store.db.Pool().ExecContext(f.ctx, "delete from proposals where id = ?", first); err == nil {
		t.Error("a proposal was deleted")
	}

	settle := func(id int64, state nodes.ProposalState, after time.Duration) error {
		return write(func(tx nodes.Tx) error {
			return tx.SettleProposal(id, state, "as proposed", journal.Person, at.Add(after))
		})
	}
	f.must(settle(second, nodes.ProposalDeclined, time.Second))
	f.must(settle(first, nodes.ProposalTaken, 2*time.Second+time.Millisecond))
	for _, state := range []nodes.ProposalState{nodes.ProposalOpen, nodes.ProposalTaken, nodes.ProposalDeclined} {
		if err := settle(first, state, time.Hour); !errors.Is(err, nodes.ErrRefused) {
			t.Errorf("moved again to %s: %v", state, err)
		}
	}
	if err := settle(99, nodes.ProposalTaken, 0); !errors.Is(err, nodes.ErrNotFound) {
		t.Errorf("an unknown one: %v", err)
	}
	third := add(p)

	list := func(filter nodes.ProposalFilter) (ids []int64) {
		f.read(func(tx nodes.Tx) error {
			list, err := tx.Proposals(filter)
			for _, p := range list {
				ids = append(ids, p.ID)
			}
			return err
		})
		return ids
	}
	for name, c := range map[string]struct {
		filter nodes.ProposalFilter
		want   []int64
	}{
		"all":            {nodes.ProposalFilter{Project: f.project.ID}, []int64{first, second, third}},
		"open":           {nodes.ProposalFilter{Project: f.project.ID, Open: true}, []int64{third}},
		"settled":        {nodes.ProposalFilter{Project: f.project.ID, Settled: true}, []int64{first, second}},
		"the last one":   {nodes.ProposalFilter{Project: f.project.ID, Settled: true, Limit: 1}, []int64{first}},
		"of another one": {nodes.ProposalFilter{Project: "other"}, nil},
	} {
		if got := list(c.filter); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}
