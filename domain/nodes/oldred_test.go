package nodes_test

import (
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/nodes"
)

const oldLine = "go: tests (go test): blocked (red without the change too: example/settings TestX: no Node 24.15 or later: Node v23.6.1 is older)"

// AC-01: a red that was there without the change waits for a person in every mode, with no repair, and the
// run says why. AC-03: repeating the stage checks again.
func TestARunSaysWhyAnOldRedWaits(t *testing.T) {
	t.Parallel()
	for _, mode := range []nodes.Switch{nodes.Off, nodes.Stops, nodes.Free} {
		h := newHarness(t, mode)
		r := h.verifying(mode)
		h.send(checked("blocked", "failed", "go: static (go vet): pass", oldLine))
		h.waitsOnChecks(mode, 0)
		if got := h.run(r.ID).Reason; got != oldLine {
			t.Errorf("%s: %q", mode, got)
		}
		before := h.node(r.ID)
		h.must(h.engine.Repeat(h.ctx, r.ID))
		if n := h.node(r.ID); n.ID == before.ID || n.Stage != "verify" || n.From != before.ID {
			t.Fatalf("%s: %+v", mode, n)
		}
		h.onward()
		h.send(checked("passed", "passed", "go: tests (go test): pass"))
		h.follow(r.ID)
		if got := h.run(r.ID); got.Status == nodes.RunWaiting && got.Need == nodes.NeedVerification {
			t.Errorf("%s: green and it waits: %+v", mode, got)
		}
	}
}

// Beside a fault of the change that is still there, an old red is not why the run waits.
func TestAnOldRedDoesNotHideAFault(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Free)
	r := h.verifying(nodes.Free)
	for tree := 1; tree <= 3; tree++ {
		h.send(checked("failed", "failed", "go: test: fail", oldLine))
		if tree < 3 {
			h.goTo("implement")
			h.send(changing(tree+1, ""))
			h.goTo("verify")
		}
	}
	h.waitsOnChecks(nodes.Free, 2)
	if got := h.run(r.ID).Reason; strings.Contains(got, oldLine) {
		t.Errorf("%q", got)
	}
}

const reason = "the test asks for Node 24.15, which this Mac does not have"

var nothing = "## Nothing to repair\n\n" + reason + "\n"

// An agent that leaves the tree as it was and says why spends no second repair, and the run says its word.
func TestNothingToRepairAsksAPerson(t *testing.T) {
	t.Parallel()
	for _, mode := range []nodes.Switch{nodes.Off, nodes.Stops, nodes.Free} {
		h := newHarness(t, mode)
		r := h.verifying(mode)
		h.send(checked("failed", "failed", "go: test: fail"))
		h.goTo("implement")
		h.send(changing(1, nothing))
		h.goTo("verify")
		h.send(checked("failed", "failed", "go: test: fail"))
		h.waitsOnChecks(mode, 1)
		if got := h.run(r.ID).Reason; !strings.Contains(got, reason) || strings.Contains(got, "red again") {
			t.Errorf("%s: %q", mode, got)
		}
		// Checking again is judged by the same word.
		h.must(h.engine.Repeat(h.ctx, r.ID))
		if n := h.node(r.ID); n.Stage != "verify" {
			t.Fatalf("%s: %+v", mode, n)
		}
	}
}

// The word counts for nothing where the tree changed, where no reason is given, and it lets no red pass.
func TestTheWordOfAnAgentStopsNoRepairOfAChange(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		tree    int
		summary string
	}{
		"the tree changed": {2, nothing},
		"no section":       {1, ""},
		"it says none":     {1, "## Nothing to repair\n\nNone.\n"},
		"a quoted one":     {1, "```\n## Nothing to repair\n\n" + reason + "\n```\n"},
	} {
		h := newHarness(t, nodes.Free)
		h.verifying(nodes.Free)
		h.send(checked("failed", "failed", "go: test: fail"))
		h.send(changing(c.tree, c.summary))
		h.send(checked("failed", "failed", "go: test: fail"))
		if h.stage() != "implement" || h.decided("repair") != 2 {
			t.Errorf("%s: at %s, %d repairs", name, h.stage(), h.decided("repair"))
		}
	}
	// A first change has no change before it to be the same as.
	h := newHarness(t, nodes.Free)
	h.classed(nodes.Free, "T1", "")
	h.done("")
	h.send(changing(1, nothing))
	h.goTo("verify")
	h.send(checked("failed", "failed", "go: test: fail"))
	h.goTo("implement")
}

// A reason is one in any language: a word of another alphabet is no punctuation.
func TestAReasonInAnotherLanguageIsAReason(t *testing.T) {
	t.Parallel()
	for summary, want := range map[string]string{"Чинить тут nothing": "Чинить тут nothing", "— None. —": ""} {
		if got := artifacts.NothingToRepair("## Nothing to repair\n\n" + summary + "\n"); got != want {
			t.Errorf("%q gives %q", summary, got)
		}
	}
}

// Green checks lead the run on whatever the agent said.
func TestNothingToRepairAndGreenChecksGoOn(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Free)
	r := h.verifying(nodes.Free)
	h.send(checked("failed", "failed", "go: test: fail"))
	h.send(changing(1, nothing))
	h.send(checked("passed", "passed", "go: test: pass"))
	h.follow(r.ID)
	if got := h.run(r.ID); got.Status == nodes.RunWaiting && got.Need == nodes.NeedVerification {
		t.Errorf("%+v", got)
	}
}

// The reason of the author is not what a reader is led by.
func TestAReaderIsNotGivenNothingToRepair(t *testing.T) {
	t.Parallel()
	change, err := artifacts.EncodeChange(artifacts.ChangeContent{Summary: "## Evidence\n\nrun\n\n" + nothing,
		Base: strings.Repeat("0", 40), Tree: strings.Repeat("1", 40),
		Patch: "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1 +1 @@\n+1\n"})
	if err != nil {
		t.Fatal(err)
	}
	read, err := artifacts.ForReader(change)
	if err != nil || strings.Contains(string(read), reason) || !strings.Contains(string(read), "## Evidence") {
		t.Errorf("%s %v", read, err)
	}
}

// Nobody is told that tests of macOS alone were checked where CI may run on another system.
func TestTheNoteOfWhatWasLeftSaysWhoCheckedNothing(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Free)
	r := h.verifying(nodes.Free)
	h.send(checked("passed", "passed", "go: tests (go test): pass", "go: tests (go test): left to CI (packages a: the sandbox refused them)"))
	h.follow(r.ID)
	notes, err := h.engine.Notes(h.ctx, r.ID)
	h.must(err)
	want := "Left to CI, not checked here: go: tests (go test), packages a. If CI does not run on macOS, nobody checked the tests that are for macOS alone."
	if got := strings.Join(notes, "\n"); !strings.Contains(got, want) {
		t.Errorf("%q", got)
	}
}
