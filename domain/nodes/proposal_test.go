package nodes_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
)

func (h *harness) propose(p nodes.Proposal) nodes.Proposal {
	h.Helper()
	p.Project = h.project
	got, err := h.engine.Propose(h.agentCtx(), p)
	h.must(err)
	return got
}

func (h *harness) proposal(id int64) (p nodes.Proposal) {
	h.Helper()
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { p, err = tx.Proposal(id); return err }))
	return p
}

// proposalEvents are the events of proposals: "type actor conversation reason".
func (h *harness) proposalEvents() (out []string) {
	h.Helper()
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) error {
		list, err := tx.Events(0, 0)
		for _, e := range list {
			if strings.HasPrefix(e.Type, "proposal.") {
				out = append(out, strings.Join([]string{e.Type, string(e.Actor), e.Conversation, e.Client, e.Reason}, " "))
			}
		}
		return err
	}))
	return out
}

func TestOnlyAnAgentProposes(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.manual("a")
	p := nodes.Proposal{Project: h.project, Run: r.ID, Kind: nodes.ProposeCancel, Reason: "no need"}
	if _, err := h.engine.Propose(h.ctx, p); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("a person proposed: %v", err)
	}
	for name, bad := range map[string]nodes.Proposal{
		"a gate":              {Kind: "approve", Run: r.ID, Reason: "fine"},
		"a class":             {Kind: "class", Run: r.ID, Reason: "fine"},
		"no reason":           {Kind: nodes.ProposeCancel, Run: r.ID, Reason: "  "},
		"a position to off":   {Kind: nodes.ProposeAutopilot, Body: nodes.ProposalBody{Position: nodes.Off}, Reason: "fine"},
		"a run not named":     {Kind: nodes.ProposeCancel, Reason: "fine"},
		"a task not named":    {Kind: nodes.ProposeCloseTask, Reason: "fine"},
		"a run of no project": {Kind: nodes.ProposeCancel, Run: "nope", Reason: "fine"},
	} {
		bad.Project = h.project
		if _, err := h.engine.Propose(h.agentCtx(), bad); !errors.Is(err, nodes.ErrRefused) && !errors.Is(err, nodes.ErrNotFound) {
			t.Errorf("%s was proposed: %v", name, err)
		}
	}
	if got := h.proposalEvents(); got != nil {
		t.Errorf("%v", got)
	}
}

// AC-04: the journal says that the agent proposed and the person decided, and an agent never
// settles a proposal as decided, whatever way it takes.
func TestAnAgentNeverDecidesAProposal(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.manual("a")
	p := h.propose(nodes.Proposal{Run: r.ID, Kind: nodes.ProposeCancel, Seen: ":0", Reason: "no need"})
	want := nodes.Proposal{ID: p.ID, Project: h.project, Run: r.ID, Task: "a", Kind: nodes.ProposeCancel, Seen: ":0", Reason: "no need",
		Conversation: "c-1", Client: "claude-code", MadeAt: h.engine.Now(), State: nodes.ProposalOpen}
	if got := h.proposal(p.ID); !reflect.DeepEqual(got, want) || !reflect.DeepEqual(p, want) {
		t.Fatalf("kept %+v\nsaid %+v\nwant %+v", got, p, want)
	}
	for _, state := range []nodes.ProposalState{nodes.ProposalTaken, nodes.ProposalDeclined, nodes.ProposalReplaced, nodes.ProposalOpen} {
		if err := h.engine.SettleProposal(h.agentCtx(), p.ID, state, ""); !errors.Is(err, nodes.ErrRefused) {
			t.Errorf("an agent settled it as %s: %v", state, err)
		}
	}
	if got := h.proposal(p.ID); got.State != nodes.ProposalOpen {
		t.Fatalf("%+v", got)
	}
	h.must(h.engine.SettleProposal(h.ctx, p.ID, nodes.ProposalDeclined, ""))
	if got := h.proposal(p.ID); got.State != nodes.ProposalDeclined || got.SettledBy != journal.Person || got.SettledAt.IsZero() {
		t.Errorf("%+v", got)
	}
	if err := h.engine.SettleProposal(h.ctx, p.ID, nodes.ProposalTaken, "as proposed"); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("decided twice: %v", err)
	}
	second := h.propose(nodes.Proposal{Run: r.ID, Kind: nodes.ProposeCancel, Reason: "still no need"})
	h.must(h.engine.SettleProposal(h.ctx, second.ID, nodes.ProposalRefused, "The run has finished."))
	if got := h.proposal(second.ID); got.SettledBy != journal.Reel || got.Outcome != "The run has finished." {
		t.Errorf("%+v", got)
	}
	want2 := []string{
		"proposal.made agent c-1 claude-code cancel_run: no need",
		"proposal.declined person   ",
		"proposal.made agent c-1 claude-code cancel_run: still no need",
		"proposal.refused reel   The run has finished.",
	}
	if got := h.proposalEvents(); !slices.Equal(got, want2) {
		t.Errorf("%q", got)
	}
}

func TestANewerProposalTakesTheOldOnesPlace(t *testing.T) {
	h := newHarness(t, nodes.Stops)
	a, b := h.manual("a"), h.auto("b")
	old := h.propose(nodes.Proposal{Run: a.ID, Kind: nodes.ProposeCancel, Reason: "first"})
	other := h.propose(nodes.Proposal{Run: b.ID, Kind: nodes.ProposeCancel, Reason: "another run"})
	kind := h.propose(nodes.Proposal{Run: a.ID, Kind: nodes.ProposeMerge, Reason: "another kind"})
	position := h.propose(nodes.Proposal{Kind: nodes.ProposeAutopilot, Body: nodes.ProposalBody{Position: nodes.Stops}, Reason: "idle"})
	newer := h.propose(nodes.Proposal{Run: a.ID, Kind: nodes.ProposeCancel, Reason: "second"})
	again := h.propose(nodes.Proposal{Kind: nodes.ProposeAutopilot, Body: nodes.ProposalBody{Position: nodes.Free}, Reason: "more"})
	for id, want := range map[int64]nodes.ProposalState{
		old.ID: nodes.ProposalReplaced, position.ID: nodes.ProposalReplaced, other.ID: nodes.ProposalOpen,
		kind.ID: nodes.ProposalOpen, newer.ID: nodes.ProposalOpen, again.ID: nodes.ProposalOpen,
	} {
		if got := h.proposal(id); got.State != want {
			t.Errorf("%d is %s, want %s", id, got.State, want)
		}
	}
	if got := h.proposal(old.ID); got.SettledBy != journal.Agent || got.Outcome != "5" {
		t.Errorf("%+v", got)
	}
}

// Nothing that counts a person's decisions counts a proposal: it is no decision of the run. The
// run's history tells it as what it is, the agent's proposal and the person's word on it.
func TestAProposalIsNoDecisionOfTheRun(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.manual("a")
	read := func() (decisions []nodes.Decision, history []string) {
		h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) {
			if decisions, err = tx.Decisions(r.ID); err != nil {
				return err
			}
			list, err := nodes.History(tx, r)
			for _, i := range list {
				history = append(history, string(i.By)+" "+i.Kind)
			}
			return err
		}))
		return decisions, history
	}
	decisions, _ := read()
	p := h.propose(nodes.Proposal{Run: r.ID, Kind: nodes.ProposeCancel, Reason: "no need"})
	h.must(h.engine.SettleProposal(h.ctx, p.ID, nodes.ProposalDeclined, ""))
	after, history := read()
	if len(after) != len(decisions) {
		t.Errorf("decisions %d, were %d", len(after), len(decisions))
	}
	if want := []string{"agent proposal.made", "person proposal.declined"}; !slices.Equal(history, want) {
		t.Errorf("history %q, want %q", history, want)
	}
}

// A newer edit of a specification takes the place of the older one of the same specification alone,
// and an agent settles none.
func TestAnEditOfASpecificationReplacesItsOwn(t *testing.T) {
	h := newHarness(t, nodes.Off)
	draft := func(spec string) nodes.Proposal {
		return nodes.Proposal{Kind: nodes.ProposeSpec, Reason: "why", Body: nodes.ProposalBody{Spec: &nodes.SpecDraft{ID: spec, Commit: "c",
			Files: []nodes.DraftFile{{Path: ".ai/specs/" + spec + "/spec.md", Before: "a", After: "b"}}}}}
	}
	old, other := h.propose(draft("reel")), h.propose(draft("other"))
	newer := h.propose(draft("reel"))
	for id, want := range map[int64]nodes.ProposalState{old.ID: nodes.ProposalReplaced, other.ID: nodes.ProposalOpen, newer.ID: nodes.ProposalOpen} {
		if got := h.proposal(id); got.State != want {
			t.Errorf("%d is %s, want %s", id, got.State, want)
		}
	}
	if got := h.proposal(newer.ID); got.Run != "" || got.Task != "" || got.Body.Spec == nil || got.Body.Spec.Files[0].After != "b" {
		t.Errorf("%+v", got)
	}
	if err := h.engine.SettleProposal(h.agentCtx(), newer.ID, nodes.ProposalTaken, ""); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("an agent took it: %v", err)
	}
	for name, body := range map[string]nodes.ProposalBody{
		"no draft": {}, "no files": {Spec: &nodes.SpecDraft{ID: "reel"}}, "no specification": {Spec: &nodes.SpecDraft{Files: draft("reel").Body.Spec.Files}},
	} {
		p := nodes.Proposal{Project: h.project, Kind: nodes.ProposeSpec, Reason: "why", Body: body}
		if _, err := h.engine.Propose(h.agentCtx(), p); !errors.Is(err, nodes.ErrRefused) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
