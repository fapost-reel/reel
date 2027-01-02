package nodes_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

const (
	acceptedWords = "Proven well enough for me, I accept it."
	firstRow      = "- accepted | AC-01 | " + acceptedWords
	secondRow     = "- accepted | AC-02 | " + acceptedWords
)

// twoOpen is a run that waits at its verification with two criteria not proven.
func twoOpen(t *testing.T, mode nodes.Switch) (*harness, nodes.Run) {
	h := newHarness(t, mode)
	r := h.verifying(mode)
	res := byAgent("unproven", "- unproven | AC-01 | no browser here", "- unproven | AC-02 | no port here")
	h.send(res)
	// Without stops what Reel's records do not bear out is sent back once.
	if mode == nodes.Free {
		h.send(res)
	}
	h.waitsOnChecks(mode, 0)
	return h, r
}

func (h *harness) accept(run, what, remark string) {
	h.Helper()
	h.must(h.engine.AcceptCriterion(h.ctx, run, what, remark))
}

// refusedRows says that the attempt of the verification was refused and its stage takes another.
func (h *harness) refusedRows(res executors.Result, says ...string) {
	h.Helper()
	r := h.last()
	h.send(res)
	h.goTo("verify")
	got := h.toldNext(r.ID, "verify")
	for _, want := range append([]string{artifacts.NoGrounds}, says...) {
		if !strings.Contains(got, want) {
			h.Errorf("the next attempt is not told %q: %q", want, got)
		}
	}
}

// A press on one of two records the person's word and the run waits; with the last it verifies again, and the
// stage is told the rows to write.
func TestAPersonAcceptsCriterionByCriterion(t *testing.T) {
	t.Parallel()
	for _, mode := range modes {
		h, r := twoOpen(t, mode)
		stood := h.node(r.ID).ID
		h.accept(r.ID, "AC-01", "")
		if got := h.run(r.ID); got.Status != nodes.RunWaiting || h.node(r.ID).ID != stood || h.decided("criterion") != 1 {
			t.Fatalf("%s: %s %s", mode, got.Status, got.Need)
		}
		for _, d := range h.decisions(r.ID) {
			if d.Kind == "criterion" && (d.By != journal.Person || d.Choice != "AC-01") {
				t.Errorf("%s: %+v", mode, d)
			}
		}
		h.accept(r.ID, "AC-02", "I looked at the port")
		h.goTo("verify")
		// An autopilot run waits for a slot before its stage begins.
		if mode != nodes.Off {
			_, _, err := h.engine.Activate(h.ctx, h.project)
			h.must(err)
		}
		if h.node(r.ID).ID == stood {
			t.Fatalf("%s: the stage was not taken again", mode)
		}
		if got := h.given(artifacts.Answers); len(got) != 2 || !strings.Contains(got[1], "I accept it: I looked at the port") {
			t.Errorf("%s: given %v", mode, got)
		}
		other := "- accepted | AC-02 | " + "Proven well enough for me, I accept it: I looked at the port"
		if got := h.toldNext(r.ID, "verify"); !strings.Contains(got, firstRow) || !strings.Contains(got, other) {
			t.Errorf("%s: told %q", mode, got)
		}
		h.send(byAgent("passed", firstRow, other))
		if got := h.stage(); got == "verify" {
			t.Errorf("%s: %s %q", mode, h.last().Need, h.last().Reason)
		}
	}
}

// What a person pressed is neither lost nor rewritten by the agent, and it accepts nothing else.
func TestTheAgentKeepsWhatWasPressed(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		rows   []string
		result string
	}{
		"lost":        {[]string{secondRow}, "passed"},
		"other words": {[]string{"- accepted | AC-01 | fine", secondRow}, "passed"},
		"proven":      {[]string{"- proven | AC-01 | a test", secondRow}, "passed"},
		"never asked": {[]string{firstRow, secondRow, "- accepted | AC-03 | " + acceptedWords}, "passed"},
		"open beside": {[]string{firstRow, secondRow, "- unproven | AC-01 | no browser"}, "unproven"},
	} {
		h, r := twoOpen(t, nodes.Off)
		h.accept(r.ID, "AC-01", "")
		h.accept(r.ID, "AC-02", "")
		h.refusedRows(byAgent(c.result, c.rows...))
		if t.Failed() {
			t.Fatal(name)
		}
	}
	// Broken stays a fault.
	h, r := twoOpen(t, nodes.Off)
	h.accept(r.ID, "AC-01", "")
	h.accept(r.ID, "AC-02", "")
	h.send(byAgent("failed", "- broken | AC-01 | nothing shows", secondRow))
	if got := h.run(r.ID); got.Need != nodes.NeedVerification {
		t.Errorf("%s %s %q", got.Status, got.Need, got.Reason)
	}
}

// Accepting one of two and sending the change back leaves the route as it was: it is reviewed before it is
// verified, and the stage that writes it is told what was accepted.
func TestSendingBackAfterOneAcceptIsStillReviewed(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Off)
	r := h.classed(nodes.Off, process.T2, process.Lean)
	h.done("")
	h.send(changing(1, ""))
	h.until("verify")
	h.send(byAgent("unproven", "- unproven | AC-01 | no browser here", "- unproven | AC-02 | no port here"))
	h.accept(r.ID, "AC-01", "")
	h.must(h.engine.Rework(h.ctx, r.ID, ""))
	h.goTo("implement")
	if got := h.given(artifacts.Answers); len(got) != 1 {
		t.Errorf("implement is given %v", got)
	}
	h.send(changing(2, ""))
	if got := h.stage(); got == "verify" || got == "implement" {
		t.Fatalf("at %s: %v", got, h.walked())
	}
	h.until("verify")
	if got := h.given(artifacts.Answers); len(got) != 1 {
		t.Errorf("verify is given %v", got)
	}
}

// A press is refused while somebody talks or a draft waits: the new node it would make leaves the draft
// impossible to confirm.
func TestAPressIsRefusedWhileAConversationHolds(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Off)
	talk := talking(h)
	r := h.verifying(nodes.Off)
	h.send(byAgent("unproven", noUIRow))
	talk.open(r.ID, "verify")
	if err := h.engine.AcceptCriterion(h.ctx, r.ID, "the page in a browser", ""); !refused(err) {
		t.Errorf("while somebody talks: %v", err)
	}
	talk.close(r.ID, nodes.TalkDrafted, "Look at the page again.")
	if err := h.engine.AcceptCriterion(h.ctx, r.ID, "the page in a browser", ""); !refused(err) {
		t.Errorf("while a draft waits: %v", err)
	}
	h.must(h.engine.ConfirmAgreement(h.ctx, r.ID, h.talkOf(r.ID).Draft, "Look at the page again.", nil))
	h.goTo("verify")
}

// accepted01 is a run with a press on AC-01 of its two open criteria, and a conversation to talk in.
func accepted01(t *testing.T) (*harness, *talker, nodes.Run) {
	h := newHarness(t, nodes.Off)
	talk := talking(h)
	r := h.verifying(nodes.Off)
	h.send(byAgent("unproven", "- unproven | AC-01 | no browser here", "- unproven | AC-02 | no port here"))
	h.accept(r.ID, "AC-01", "")
	return h, talk, r
}

// What the person takes back as they confirm has the last word, however their agreement words it: the row
// follows it, no stage is given the press, and the history says that it was taken back.
func TestWhatThePersonTakesBackAsTheyConfirm(t *testing.T) {
	t.Parallel()
	h, talk, r := accepted01(t)
	talk.confirm(r.ID, "verify", "I changed my mind about the list: prove it.", "AC-01")
	h.goTo("verify")
	if got := h.given(artifacts.Answers); len(got) != 1 || strings.Contains(got[0], acceptedWords) {
		t.Errorf("given %v", got)
	}
	if got := h.toldNext(r.ID, "verify"); strings.Contains(got, firstRow) {
		t.Errorf("told %q", got)
	}
	var list []nodes.Intervention
	now := h.run(r.ID)
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { list, err = nodes.History(tx, now); return err }))
	var said []string
	for _, i := range list {
		if i.Kind == "criterion" {
			said = append(said, i.Question+" "+i.Choice+" "+i.Reason)
		}
	}
	if want := []string{"Accept it as proven? AC-01 " + acceptedWords, "Take the acceptance back? AC-01 "}; !slices.Equal(said, want) {
		t.Errorf("%q", said)
	}
	h.send(byAgent("passed", "- proven | AC-01 | a test", "- proven | AC-02 | a test"))
	if got := h.stage(); got == "verify" {
		t.Errorf("%s %q", h.last().Need, h.last().Reason)
	}
}

// What the person keeps stays, though the agreement names it: its row is still told and still asked.
func TestWhatThePersonKeepsStaysThoughTheTextNamesIt(t *testing.T) {
	t.Parallel()
	const withdrawn = "- accepted | AC-02 | not needed"
	for _, rows := range [][]string{{"- proven | AC-01 | a test", withdrawn}, {withdrawn}} {
		h, talk, r := accepted01(t)
		talk.confirm(r.ID, "verify", "AC-02 is not needed, AC-01 stays accepted.")
		h.goTo("verify")
		if got := h.toldNext(r.ID, "verify"); !strings.Contains(got, firstRow) || h.decided("criterion") != 1 {
			t.Errorf("told %q", got)
		}
		h.refusedRows(byAgent("passed", rows...), firstRow)
		h.send(byAgent("passed", firstRow, withdrawn))
		if got := h.stage(); got == "verify" {
			t.Errorf("%s %q", h.last().Need, h.last().Reason)
		}
	}
}

// A press made again after one was taken back stands.
func TestAPressAfterTakingBackStands(t *testing.T) {
	t.Parallel()
	h, talk, r := accepted01(t)
	talk.confirm(r.ID, "verify", "I take it back: prove AC-01.", "AC-01")
	h.goTo("verify")
	h.send(byAgent("unproven", "- unproven | AC-01 | still no browser", "- proven | AC-02 | a test"))
	h.accept(r.ID, "AC-01", "after all")
	h.goTo("verify")
	row := "- accepted | AC-01 | Proven well enough for me, I accept it: after all"
	if got := h.toldNext(r.ID, "verify"); !strings.Contains(got, row) {
		t.Errorf("told %q", got)
	}
	got := h.given(artifacts.Answers)
	if n := len(slices.DeleteFunc(got, func(a string) bool { return !strings.Contains(a, "Proven well enough") })); n != 1 {
		t.Errorf("%d presses given", n)
	}
	// A stage that begins anew reads the later word after the former, of whatever kind each is.
	h.send(byAgent("passed", row, "- proven | AC-02 | a test"))
	if got = h.given(artifacts.Answers); h.stage() == "verify" || len(got) != 2 || !strings.Contains(got[0], "I take it back") || !strings.Contains(got[1], "after all") {
		t.Errorf("%s is given %q", h.stage(), got)
	}
}

// Only a press that stands is taken back, and a confirmation that says nothing of the presses is a page
// from before the list: each refusal writes nothing and the agreement still waits.
func TestWhatTakingBackRefuses(t *testing.T) {
	t.Parallel()
	const text = "Look at the list again."
	h, talk, r := accepted01(t)
	draft := talk.agree(r.ID, "verify", text)
	refuses := func(name string, takeBack []string) {
		t.Helper()
		criteria, agreements := h.decided("criterion"), h.decided("agreement")
		if err := h.engine.ConfirmAgreement(h.ctx, r.ID, draft, text, takeBack); !refused(err) {
			t.Fatalf("%s: %v", name, err)
		}
		if h.talkOf(r.ID).Draft != draft || h.decided("criterion") != criteria || h.decided("agreement") != agreements {
			t.Fatalf("%s: something was written", name)
		}
	}
	refuses("no list", nil)
	refuses("not accepted", []string{"AC-02"})
	refuses("unknown beside one that stands", []string{"AC-01", "AC-09"})
	// Named twice is taken back once.
	h.must(h.engine.ConfirmAgreement(h.ctx, r.ID, draft, text, []string{"AC-01", "AC-01"}))
	if got := h.decided("criterion"); got != 2 {
		t.Errorf("%d records", got)
	}
	h.goTo("verify")
	draft = talk.agree(r.ID, "verify", text)
	refuses("taken back already", []string{"AC-01"})
}

// A conversation about another stage takes nothing back, and has no list to send.
func TestAnAgreementAboutAnotherStageTakesNothingBack(t *testing.T) {
	t.Parallel()
	h, talk, r := accepted01(t)
	const text = "AC-01: show the list sorted."
	draft := talk.agree(r.ID, "implement", text)
	if err := h.engine.ConfirmAgreement(h.ctx, r.ID, draft, text, []string{"AC-01"}); !refused(err) {
		t.Fatalf("%v", err)
	}
	if h.talkOf(r.ID).Draft != draft {
		t.Fatal("the draft no longer waits")
	}
	h.must(h.engine.ConfirmAgreement(h.ctx, r.ID, draft, text, nil))
	if got := h.decided("criterion"); got != 1 {
		t.Errorf("%d records", got)
	}
}

// takenBackAfterPassing is a run whose verification passed with both rows as pressed, after which a
// conversation about it took the press on AC-01 back: its new stage is given the report with that row.
func takenBackAfterPassing(t *testing.T, text string) (*harness, nodes.Run) {
	h, talk, r := accepted01(t)
	h.accept(r.ID, "AC-02", "")
	h.goTo("verify")
	h.send(byAgent("passed", firstRow, secondRow))
	if got := h.stage(); got == "verify" {
		t.Fatalf("%s %q", h.last().Need, h.last().Reason)
	}
	talk.confirm(r.ID, "verify", text, "AC-01")
	h.goTo("verify")
	return h, r
}

// The words of a press that was taken back hold no more, though an earlier report still says them: the stage
// is told so, and a row copied from that report is refused.
func TestARowOfATakenBackPressIsNotCopied(t *testing.T) {
	t.Parallel()
	const header = "## No longer accepted"
	h, r := takenBackAfterPassing(t, "I changed my mind about the list: prove it.")
	told := h.toldNext(r.ID, "verify")
	if _, after, ok := strings.Cut(told, header); !ok || !strings.Contains(after, "- AC-01") || strings.Contains(after, "- AC-02") {
		t.Errorf("told %q", told)
	}
	h.refusedRows(byAgent("passed", firstRow, secondRow), "took back")
	h.send(byAgent("passed", "- proven | AC-01 | a test", secondRow))
	if got := h.stage(); got == "verify" {
		t.Errorf("%s %q", h.last().Need, h.last().Reason)
	}
	// What the conversation agreed is written in its own words.
	h, _ = takenBackAfterPassing(t, "AC-01 is not needed: withdraw it.")
	h.send(byAgent("passed", "- accepted | AC-01 | not needed", secondRow))
	if got := h.stage(); got == "verify" {
		t.Errorf("withdrawn: %s %q", h.last().Need, h.last().Reason)
	}
}

// A press names one thing the stop says is not proven, once, with no key in its words.
func TestWhatAPressRefuses(t *testing.T) {
	t.Parallel()
	h, r := twoOpen(t, nodes.Off)
	for name, c := range map[string]struct{ what, remark string }{
		"not listed": {"AC-03", ""},
		"nothing":    {"", ""},
		"a key":      {"AC-01", "it is " + madeUp()},
	} {
		if err := h.engine.AcceptCriterion(h.ctx, r.ID, c.what, c.remark); !refused(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	h.accept(r.ID, "AC-01", "")
	if err := h.engine.AcceptCriterion(h.ctx, r.ID, "AC-01", ""); !refused(err) {
		t.Errorf("twice: %v", err)
	}
	if got := h.decided("criterion"); got != 1 {
		t.Errorf("%d", got)
	}
}

// The history says the person's words, not the number of the document that holds them.
func TestTheHistorySaysTheWordsOfAPress(t *testing.T) {
	t.Parallel()
	h, r := twoOpen(t, nodes.Off)
	h.accept(r.ID, "AC-01", "seen myself")
	var list []nodes.Intervention
	now := h.run(r.ID)
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { list, err = nodes.History(tx, now); return err }))
	at := slices.IndexFunc(list, func(i nodes.Intervention) bool { return i.Kind == "criterion" })
	if at < 0 || list[at].Choice != "AC-01" || list[at].Reason != "Proven well enough for me, I accept it: seen myself" {
		t.Errorf("%+v", list)
	}
}

// The stage is told the names its documents gave before anything of it was refused.
func TestTheVerificationIsToldTheNames(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Off)
	r := h.verifying(nodes.Off)
	var inputs []executors.Input
	for _, id := range h.node(r.ID).Inputs {
		var a artifacts.Envelope
		h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { a, err = tx.Artifact(id); return err }))
		content, err := h.engine.Content.Get(h.ctx, a.Digest)
		h.must(err)
		inputs = append(inputs, executors.Input{Kind: a.Kind, Content: content})
	}
	told, err := h.engine.Knowledge(h.ctx, r.ID, "verify", inputs)
	h.must(err)
	if got := string(told.Text); !strings.Contains(got, "## What may stay open") || !strings.Contains(got, "- AC-01: the list") {
		t.Errorf("told %q", got)
	}
}
