package nodes_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

// reviewed is a report of a review: its findings and its verdicts, without their marks.
func reviewed(findings []string, verdicts ...string) executors.Result {
	result := "passed"
	body := "## Findings\n"
	for _, f := range findings {
		body += "- " + f + "\n"
		if strings.HasPrefix(f, "P0") || strings.HasPrefix(f, "P1") {
			result = "failed"
		}
	}
	if len(findings) == 0 {
		body += "None\n"
	}
	if len(verdicts) > 0 {
		body += "## Each repaired finding\n"
		for _, v := range verdicts {
			body += "- " + v + "\n"
			if strings.Contains(v, "not repaired") {
				result = "failed"
			}
		}
	}
	res := output(artifacts.Review)
	res.Artifact = fmt.Appendf(nil, "---\nresult: %s\nfindings: %d\n---\n# Review\n%s", result, len(findings), body)
	return res
}

func clean() executors.Result { return reviewed(nil) }

// changing is a change that leaves the tree of the number, which touched the files.
func changing(tree int, summary string, files ...string) executors.Result {
	patch := ""
	for _, name := range append(files, "a.go") {
		patch += fmt.Sprintf("diff --git a/%s b/%s\n--- a/%s\n+++ b/%s\n@@ -1 +1 @@\n+%d\n", name, name, name, name, tree)
	}
	res := output(artifacts.Change)
	if !strings.HasPrefix(summary, "---") {
		summary = "report\n" + summary
	}
	res.Artifact, _ = artifacts.EncodeChange(artifacts.ChangeContent{Summary: summary,
		Base: strings.Repeat("0", 40), Tree: fmt.Sprintf("%040d", tree), Patch: patch})
	return res
}

func (h *harness) send(res executors.Result) {
	h.Helper()
	h.end(h.last().ID, res)
}

func (h *harness) stage() string {
	h.Helper()
	return h.node(h.last().ID).Stage
}

func (h *harness) goTo(stage string) {
	h.Helper()
	if got := h.stage(); got != stage {
		h.Fatalf("at %s of a run that is %s %s, want %s; %v", got, h.last().Status, h.last().Need, stage, h.ledger())
	}
}

// reading leads a lean T2 run to its first reader, with the change of tree 1.
func (h *harness) reading(mode nodes.Switch) nodes.Run {
	h.Helper()
	r := h.classed(mode, process.T2, process.Lean)
	h.done("")
	h.send(changing(1, ""))
	h.goTo("review-behaviour")
	return r
}

// repairing leads it on until both readers are done and the change is back to be repaired.
func (h *harness) repairing(mode nodes.Switch, findings ...string) nodes.Run {
	h.Helper()
	r := h.reading(mode)
	h.send(reviewed(findings))
	h.send(clean())
	h.goTo("implement")
	return r
}

// ledger is each finding of the newest run as it stands.
func (h *harness) ledger() (out []string) {
	h.Helper()
	for _, f := range h.findings() {
		out = append(out, fmt.Sprintf("%s %s %s %s %s", f.ID, f.Severity, f.Status, f.Where, f.Summary))
	}
	return out
}

func (h *harness) findings() (list []nodes.Finding) {
	h.Helper()
	r := h.last()
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { list, err = nodes.CurrentFindings(tx, r); return err }))
	return list
}

func (h *harness) holds(want ...string) {
	h.Helper()
	if got := h.ledger(); !slices.Equal(got, want) {
		h.Fatalf("the ledger is\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// given are the contents of the inputs of a kind of the node the newest run is at.
func (h *harness) given(kind artifacts.Kind) (out []string) {
	h.Helper()
	for _, id := range h.node(h.last().ID).Inputs {
		var a artifacts.Envelope
		h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { a, err = tx.Artifact(id); return err }))
		if a.Kind == kind {
			content, err := h.engine.Content.Get(h.ctx, a.Digest)
			h.must(err)
			out = append(out, string(content))
		}
	}
	return out
}

// ledgerGiven is the one findings artifact the node is given.
func (h *harness) ledgerGiven() string {
	h.Helper()
	got := h.given(artifacts.Findings)
	if len(got) != 1 {
		h.Fatalf("%s is given %d findings", h.stage(), len(got))
	}
	return got[0]
}

// walked are the stages of the newest run's nodes, in order.
func (h *harness) walked() (out []string) {
	h.Helper()
	for _, n := range h.nodesOf(h.last().ID) {
		out = append(out, n.Stage)
	}
	return out
}

func (h *harness) decided(kind string) (n int) {
	h.Helper()
	for _, d := range h.decisions(h.last().ID) {
		if d.Kind == kind {
			n++
		}
	}
	return n
}

// refusedReport says that the report failed its attempt and the node waits for another.
func (h *harness) refusedReport(res executors.Result) {
	h.Helper()
	before := h.node(h.last().ID)
	h.send(res)
	list := h.attemptsOf(before.ID)
	if a := list[len(list)-1]; a.Status != nodes.AttemptFailed || a.Failure.Kind != executors.Validation || h.node(h.last().ID).ID != before.ID {
		h.Fatalf("%s %s at %s, want a refused report of %s", a.Status, a.Failure.Kind, h.stage(), before.Stage)
	}
}

const p1 = "P1 | a.go:1 | one"

// AC-01: both readers read before the one repair of the round.
func TestTwoReadersShareOneRepair(t *testing.T) {
	for _, mode := range []nodes.Switch{nodes.Off, nodes.Stops, nodes.Free} {
		h := newHarness(t, mode)
		h.reading(mode)
		h.send(reviewed([]string{p1}))
		h.goTo("review-standards")
		if got := h.given(artifacts.Findings); got != nil {
			t.Fatalf("the second reader is led by the first: %s", got)
		}
		h.send(reviewed([]string{"P1 | b.go:2 | two"}))
		h.goTo("implement")
		h.holds("F1 P1 open a.go:1 one", "F2 P1 open b.go:2 two")
		if got := h.ledgerGiven(); !strings.Contains(got, "F1 | P1 | open") || !strings.Contains(got, "F2 | P1 | open") {
			t.Fatal(got)
		}
		if h.decided("repair") != 1 || h.reason("run.repair") == "" {
			t.Fatal("the repair is not on record")
		}
		h.send(changing(2, ""))
		h.goTo("re-review")
		h.holds("F1 P1 fixed a.go:1 one", "F2 P1 fixed b.go:2 two")
		if got := h.given(artifacts.Change); len(got) != 2 || got[0] == got[1] || !strings.Contains(h.ledgerGiven(), "reviewed") {
			t.Fatalf("%d changes, %s", len(got), h.ledgerGiven())
		}
		if text, err := h.engine.Instruction(h.ctx, h.node(h.last().ID).ID); err != nil || len(text) == 0 {
			t.Fatal(err)
		}
		h.send(reviewed(nil, "F1 | repaired | a test", "F2 | repaired | a test"))
		h.holds("F1 P1 closed a.go:1 one", "F2 P1 closed b.go:2 two")
		h.follow(h.last().ID)
		want := []string{"analyze", "implement", "review-behaviour", "review-standards", "implement", "re-review", "verify", "consolidate"}
		if got := h.walked(); !slices.Equal(got, want) || h.last().Status != nodes.RunCompleted {
			t.Fatalf("%s %v", h.last().Status, got)
		}
	}
}

// AC-02: neither the author nor a report without its verdicts closes a P0 or a P1.
func TestOnlyAReReviewClosesAP1(t *testing.T) {
	for _, word := range []string{"fixed", "dismissed"} {
		h := newHarness(t, nodes.Off)
		h.repairing(nodes.Off, p1, "P2 | b.go | minor")
		h.send(changing(2, "## Repairs\n- F1 | "+word+" | my word\n"))
		h.holds("F1 P1 fixed a.go:1 one", "F2 P2 open b.go minor")
		h.goTo("re-review")
		for _, bad := range []executors.Result{
			clean(),
			reviewed(nil, "F1 | repaired | a", "F9 | repaired | a"),
			reviewed(nil, "F1 | repaired | a", "F2 | repaired | a"),
		} {
			h.refusedReport(bad)
			h.holds("F1 P1 fixed a.go:1 one", "F2 P2 open b.go minor")
			// The node's second refusal is its last attempt.
			if h.last().Status == nodes.RunWaiting {
				h.must(h.engine.Repeat(h.ctx, h.last().ID))
			}
		}
	}
}

// AC-03: a report that cannot be read in full is a failed attempt and no clean one.
func TestABrokenReportIsAFailedAttempt(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.reading(nodes.Off)
	res := reviewed([]string{p1})
	res.Artifact = []byte(strings.Replace(string(res.Artifact), "result: failed", "result: passed", 1))
	h.refusedReport(res)
	h.holds()
}

func TestASecondReaderCannotTakeAP1Back(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.reading(nodes.Off)
	h.send(reviewed([]string{p1}))
	h.refusedReport(reviewed(nil, "F1 | repaired | it is fine"))
	h.send(clean())
	h.holds("F1 P1 open a.go:1 one")
	h.goTo("implement")
}

// A P1 nobody repaired is listed open, and saying it was repaired is refused. The run of the new
// class is given what the one before found, and keeps its count.
func TestANewClassKeepsTheFindingsAndTheCount(t *testing.T) {
	h := newHarness(t, nodes.Free)
	h.classed(nodes.Free, process.T2, process.Lean)
	// The route of the higher class sends its work.
	higher := h.source.Proc.Routes[process.T3]
	// No reader of its own, so that the reader of the repair is what reads the change.
	higher.Stages = slices.DeleteFunc(slices.Clone(higher.Stages), func(s process.Stage) bool { return s.Name == "architecture-review" })
	ship := processtest.Shipping(process.T3).Stages[4]
	ship.Inputs = []artifacts.Kind{artifacts.Brief, artifacts.Change, artifacts.Verification, artifacts.Knowledge}
	higher.Stages = append(higher.Stages, ship)
	h.source.Proc.Routes[process.T3] = higher
	h.done("")
	h.send(changing(1, ""))
	h.send(reviewed([]string{p1}))
	h.send(clean())
	h.goTo("implement")
	h.send(changing(1, "---\nclass: T3\n---\n"))
	if h.last().Class != process.T3 {
		t.Fatalf("%s", h.last().Class)
	}
	h.throughGate()
	h.holds("F1 P1 open a.go:1 one")
	if got := h.ledgerGiven(); !strings.Contains(got, "F1 | P1 | open") {
		t.Fatal(got)
	}
	h.send(changing(3, ""))
	h.goTo("re-review")
	h.send(reviewed(nil, "F1 | not repaired | still"))
	h.goTo("implement")
	h.send(changing(4, ""))
	h.send(reviewed(nil, "F1 | not repaired | still"))
	if r := h.last(); r.Status != nodes.RunWaiting || r.Need != nodes.NeedReview {
		t.Fatalf("%s %s after two repairs in the chain", r.Status, r.Need)
	}
	if slices.Contains(h.walked(), process.Ship) {
		t.Fatal(h.walked())
	}
}

// openAtAReader leads a run to a reader of a change whose P1 nobody repaired: the run of a higher
// class reads it first.
func openAtAReader(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t, nodes.Free)
	h.classed(nodes.Free, process.T2, process.Lean)
	again := h.source.Proc.Routes[process.T3]
	again.Stages = slices.Clone(again.Stages)
	_, at := again.Stage("architecture-review")
	again.Stages[at].Name = "review-behaviour"
	h.source.Proc.Routes[process.T3] = again
	h.done("")
	h.send(changing(1, ""))
	h.send(reviewed([]string{p1}))
	h.send(clean())
	h.send(changing(1, "---\nclass: T3\n---\n"))
	h.throughGate()
	h.send(changing(1, ""))
	h.goTo("review-behaviour")
	return h
}

func TestRepairedIsRefusedForAnOpenP1(t *testing.T) {
	openAtAReader(t).refusedReport(reviewed(nil, "F1 | repaired | a"))
}

// The third P1 waits: the second repair gets one list, and its reader the change read last.
func TestTwoRepairsAndNoThird(t *testing.T) {
	h := newHarness(t, nodes.Free)
	h.repairing(nodes.Free, p1)
	h.send(changing(2, ""))
	h.send(reviewed(nil, "F1 | not repaired | still"))
	h.goTo("implement")
	h.holds("F1 P1 open a.go:1 one")
	if got := h.ledgerGiven(); !strings.Contains(got, "still") {
		t.Fatal(got)
	}
	if got := h.given(artifacts.Review); len(got) != 1 || !strings.Contains(got[0], "not repaired") {
		t.Fatalf("the reports of the round: %v", got)
	}
	h.send(changing(3, "", "b.go"))
	changes := h.given(artifacts.Change)
	if len(changes) != 2 || !strings.Contains(changes[0], fmt.Sprintf("%040d", 2)) || !strings.Contains(h.ledgerGiven(), "- b.go") {
		t.Fatalf("%v %s", changes, h.ledgerGiven())
	}
	h.send(reviewed(nil, "F1 | not repaired | still"))
	r := h.last()
	var taken int
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { taken, err = nodes.PlacesTaken(tx, h.project); return err }))
	if r.Status != nodes.RunWaiting || r.Need != nodes.NeedReview || h.decided("repair") != 2 || taken != 0 || h.projectNow().Failures != 0 {
		t.Fatalf("%s %s, %d repairs, %d places", r.Status, r.Need, h.decided("repair"), taken)
	}
}

// atLimit is a run that waits with F1 open after two repairs, and F2, a P2.
func (h *harness) atLimit(mode nodes.Switch) nodes.Run {
	h.Helper()
	h.repairing(mode, p1, "P2 | b.go | minor")
	h.send(changing(2, ""))
	h.send(reviewed(nil, "F1 | not repaired | still"))
	h.send(changing(3, ""))
	h.send(reviewed(nil, "F1 | not repaired | still"))
	r := h.last()
	if r.Need != nodes.NeedReview {
		h.Fatalf("%s %s", r.Status, r.Need)
	}
	return r
}

func TestAPersonDismissesAP1(t *testing.T) {
	h := newHarness(t, nodes.Stops)
	r := h.atLimit(nodes.Stops)
	for name, err := range map[string]error{
		"no reason":   h.engine.Dismiss(h.ctx, r.ID, "F1", "  "),
		"another id":  h.engine.Dismiss(h.ctx, r.ID, "F9", "no"),
		"a P2":        h.engine.Dismiss(h.ctx, r.ID, "F2", "no"),
		"read again?": h.engine.Repeat(h.ctx, r.ID),
	} {
		if !refused(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	h.must(h.engine.Dismiss(h.ctx, r.ID, "F1", "it cannot happen"))
	if f := h.findings()[0]; f.Status != nodes.FindingDismissed || f.Reason != "it cannot happen" || h.decided("dismiss") != 1 {
		t.Fatalf("%+v", f)
	}
	h.goTo("verify")
	h.must(h.activate())
	if !refused(h.engine.Dismiss(h.ctx, r.ID, "F1", "again")) {
		t.Error("dismissed twice")
	}
	h.follow(r.ID)
	deferred, dismissed, err := h.engine.ReviewNotes(h.ctx, r.ID)
	h.must(err)
	if !slices.Equal(deferred, []string{"F2 P2 b.go — minor"}) || !slices.Equal(dismissed, []string{"F1 P1 a.go:1 — one: it cannot happen"}) {
		t.Errorf("%q %q", deferred, dismissed)
	}
}

// The reason goes into an artifact and the pull request, so it holds no key.
func TestADismissalHoldsNoSecret(t *testing.T) {
	h := newHarness(t, nodes.Stops)
	r := h.atLimit(nodes.Stops)
	if err := h.engine.Dismiss(h.ctx, r.ID, "F1", "see ghp_"+strings.Repeat("a1B2", 9)); !refused(err) {
		t.Fatal(err)
	}
	if f := h.findings()[0]; f.Status == nodes.FindingDismissed || h.decided("dismiss") != 0 {
		t.Errorf("%+v", f)
	}
}

func TestASendBackByAPersonStartsTheCountAgain(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.atLimit(nodes.Off)
	h.must(h.engine.Rework(h.ctx, r.ID, ""))
	h.goTo("implement")
	h.send(changing(4, ""))
	h.send(reviewed(nil, "F1 | not repaired | still"))
	h.goTo("implement")
	if h.decided("repair") != 3 {
		t.Fatal(h.decided("repair"))
	}
}

// Without ship, a P2 is deferred as the run completes; what a review left for consolidation reaches it.
func TestWhatIsLeftAtTheEnd(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.reading(nodes.Off)
	note := reviewed([]string{"P2 | b.go | minor"})
	note.Artifact = append(note.Artifact, "## For consolidation\nThe cart is new.\n"...)
	h.send(note)
	h.send(clean())
	h.send(output(artifacts.Verification))
	h.goTo("consolidate")
	if got := h.ledgerGiven(); !strings.Contains(got, "The cart is new.") || !strings.Contains(got, "F1 | P2 | open") {
		t.Fatal(got)
	}
	h.send(output(artifacts.Knowledge))
	h.holds("F1 P2 deferred b.go minor")
}

// A repair after a red verification is read again, and an unchanged tree is not.
func TestARepairOfAVerification(t *testing.T) {
	for tree, want := range map[int]string{2: "re-review", 1: "verify"} {
		h := newHarness(t, nodes.Off)
		r := h.reading(nodes.Off)
		h.send(clean())
		h.send(clean())
		h.done("result: failed")
		h.must(h.engine.Rework(h.ctx, r.ID, ""))
		h.goTo("implement")
		h.send(changing(tree, ""))
		h.goTo(want)
	}
}

// A run that waited for another word and is then held by a P1 says that it waits for the P1.
func TestADeclinedClassStillStopsAtTheP1(t *testing.T) {
	h := newHarness(t, nodes.Stops)
	r := h.repairing(nodes.Stops, p1)
	h.send(changing(2, ""))
	h.send(reviewed(nil, "F1 | not repaired | still"))
	h.send(changing(2, "---\nclass: T3\n---\n"))
	if got := h.last(); got.Need != nodes.NeedClass {
		t.Fatalf("%s %s", got.Status, got.Need)
	}
	h.must(h.engine.ConfirmClass(h.ctx, r.ID, false))
	if got := h.last(); got.Status != nodes.RunWaiting || got.Need != nodes.NeedReview {
		t.Fatalf("%s %s", got.Status, got.Need)
	}
}
