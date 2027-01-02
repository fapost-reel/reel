package nodes_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
)

const (
	noGo         = "go: static: pass\n\ncould not run here: go: tests\n"
	confirmedRow = "- unproven | AC-02 | no go here | go: tests"
)

func (h *harness) openRows(run string) (rows []nodes.OpenRow) {
	h.Helper()
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { rows, err = nodes.OpenOf(tx, run); return err }))
	return rows
}

// Without stops a criterion Reel's records bear out goes on, and is kept in the words of the documents.
func TestWhatCouldNotRunHereGoesOnWithoutStops(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Free)
	r := h.verifying(nodes.Free)
	h.send(judged("passed", "unproven", noGo, proofRow, confirmedRow))
	if got := h.last(); h.stage() == "verify" || got.Status == nodes.RunWaiting {
		t.Fatalf("at %s, %s %q", h.stage(), got.Status, got.Reason)
	}
	if got, want := h.openRows(r.ID), []nodes.OpenRow{{What: "AC-02: the sum", Left: "go: tests"}}; !slices.Equal(got, want) {
		t.Errorf("%+v", got)
	}
	notes, err := h.engine.Notes(h.ctx, r.ID)
	h.must(err)
	if want := "Not proven here: AC-02: the sum. By the agent's word it rests on go: tests, which could not run here."; !slices.Contains(notes, want) {
		t.Errorf("%q", notes)
	}
}

// An unconfirmed row is sent back once and then stands, and no repair is spent on it. A name Reel did not
// give confirms nothing, and a fault beside a confirmed row is repaired.
func TestWhatReelDoesNotBearOutStillWaits(t *testing.T) {
	t.Parallel()
	for name, row := range map[string]string{"no name": noUIRow, "a name Reel did not give": "- unproven | AC-02 | no go here | go: vet"} {
		h := newHarness(t, nodes.Free)
		r := h.verifying(nodes.Free)
		res := judged("passed", "unproven", noGo, row)
		h.refusedReport(res)
		h.send(res)
		h.waitsOnChecks(nodes.Free, 0)
		if got := h.openRows(r.ID); len(got) != 0 || !strings.HasPrefix(h.last().Reason, "not proven here: ") {
			t.Errorf("%s: %+v %q", name, got, h.last().Reason)
		}
	}
	h := newHarness(t, nodes.Free)
	h.verifying(nodes.Free)
	h.send(judged("passed", "failed", noGo, confirmedRow, faultRow))
	h.goTo("implement")
}

// However the last attempt ends, a run whose criterion nobody tried to prove waits for a person.
func TestAnUntriedCriterionWaitsWhateverEndsTheLastAttempt(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Free)
	h.verifying(nodes.Free)
	h.refusedReport(judged("passed", "unproven", noGo, noUIRow))
	h.send(executors.Result{Status: executors.Failed, Usage: executors.Unused(), Failure: executors.Failure{Kind: executors.Timeout, Message: "out of time"}})
	if got := h.last(); got.Status != nodes.RunWaiting || got.Need != nodes.NeedAttempts {
		t.Errorf("%s %s %q", got.Status, got.Need, got.Reason)
	}
}

func TestKnowledgeNotGivenHoldsWhatCouldNotRunHere(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Free)
	h.source.Knows = commit(map[string]string{goDoc: document("")})
	h.toVerify(nodes.Free)
	h.fed(judged("passed", "unproven", noGo, confirmedRow), goDoc)
	h.goTo("implement")
}

// In every other mode a confirmed row waits as an unconfirmed one, a run turned free too, and who sends the
// change back gives its author the verification.
func TestOtherModesWaitForWhatCouldNotRunHere(t *testing.T) {
	t.Parallel()
	for _, mode := range []nodes.Switch{nodes.Off, nodes.Stops} {
		h := newHarness(t, mode)
		r := h.verifying(mode)
		h.send(judged("passed", "unproven", noGo, confirmedRow))
		h.waitsOnChecks(mode, 0)
		if got := h.said("checks.unproven"); len(got) != 0 {
			t.Errorf("%s: %v", mode, got)
		}
		if got := h.last().Reason; !strings.HasPrefix(got, "not proven here: AC-02: no go here") {
			t.Errorf("%s: %q", mode, got)
		}
		if mode == nodes.Stops {
			h.must(h.engine.SetRunMode(h.ctx, r.ID, nodes.AutopilotFree))
			h.waitsOnChecks(mode, 0)
		}
		h.must(h.engine.Rework(h.ctx, r.ID, ""))
		h.goTo("implement")
		if got := h.given(artifacts.Verification); len(got) != 1 {
			t.Errorf("%s: the author is given %v", mode, got)
		}
	}
}

// A mode or a level changed after the verification sends nothing: the run waits at its verification again.
func TestAChangeAfterTheVerificationHoldsShip(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]struct {
		do   func(h *harness, run string) error
		says []string
	}{
		"stops": {func(h *harness, run string) error { return h.engine.SetRunMode(h.ctx, run, nodes.AutopilotStop) },
			[]string{"not proven here: AC-02: the sum", "Verify again"}},
		"branch": {func(h *harness, _ string) error { return h.engine.SetReach(h.ctx, h.project, reach.Branch) },
			[]string{"the level is branch", "AC-02: the sum", "Verify again"}},
	} {
		h := newHarness(t, nodes.Free)
		h.shipping()
		r := h.started(nodes.Free, process.T1, "")
		h.must(h.engine.SetReach(h.ctx, h.project, reach.Merge))
		h.until("verify")
		h.send(judged("passed", "unproven", noGo, confirmedRow))
		h.until(process.Ship)
		h.must(change.do(h, r.ID))
		node := h.node(r.ID)
		_, _, held, err := h.engine.ClaimShip(h.ctx, node.ID, nodes.Previewed{})
		h.must(err)
		got := h.last()
		if !held || got.Need != nodes.NeedVerification || len(h.attemptsOf(node.ID)) != 0 {
			t.Fatalf("%s: %v %s %s %q", name, held, got.Status, got.Need, got.Reason)
		}
		for _, want := range change.says {
			if !strings.Contains(got.Reason, want) {
				t.Errorf("%s: no %q in %q", name, want, got.Reason)
			}
		}
		h.must(h.engine.Repeat(h.ctx, r.ID))
		if got := h.stage(); got != "verify" {
			t.Errorf("%s: at %s", name, got)
		}
	}
}

// Only Reel says what could not run here.
func TestAnAgentNamesNothingThatCouldNotRun(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Off)
	r := h.verifying(nodes.Off)
	res := judged("passed", "unproven", noGo, confirmedRow)
	res.Framed, res.Checked = false, false
	h.send(res)
	if got := h.attemptsOf(h.node(r.ID).ID); len(got) != 1 || got[0].Status != nodes.AttemptFailed || !strings.Contains(got[0].Failure.Message, "only Reel writes") {
		t.Fatalf("%+v", got)
	}
}
