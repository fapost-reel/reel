package nodes_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

func TestNoticedAreDeferredFromTheFirstReportOnly(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.classed(nodes.Off, process.T2, process.Lean)
	h.done("")
	noticed := "## Noticed\n"
	for _, place := range []string{"a", "b", "c", "d", "e", "f"} {
		noticed += "- P3 | " + place + ".go | a name\n"
	}
	h.send(changing(1, noticed))
	got := h.findings()
	if len(got) != 5 || got[0].ID != "F1" || got[4].ID != "F5" || got[0].Status != nodes.FindingDeferred || got[0].FoundBy != "implement" || got[0].Round != 0 {
		t.Fatalf("%+v", got)
	}
	h.send(reviewed([]string{p1}))
	h.send(clean())
	h.send(changing(2, "## Noticed\n- P3 | z.go | another\n"))
	if got := h.findings(); len(got) != 6 || got[5].ID != "F6" || got[5].FoundBy != "review" {
		t.Fatalf("%+v", got)
	}
}

// All P0 and P1, and five of the rest, P2 before P3.
func TestMinorFindingsAreCapped(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.reading(nodes.Off)
	h.send(reviewed([]string{"P3 | a | x", "P3 | b | x", "P2 | c | x", "P2 | d | x", "P3 | e | x", "P2 | f | x", "P2 | g | x", "P1 | h | x"}))
	h.holds("F1 P3 open a x", "F2 P2 open c x", "F3 P2 open d x", "F4 P2 open f x", "F5 P2 open g x", "F6 P1 open h x")
	if said := h.reason("finding.left_out"); !strings.Contains(said, "2") {
		t.Errorf("%q", said)
	}
}

func TestTwoReadersAtOnePlace(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.reading(nodes.Off)
	h.send(reviewed([]string{"P2 | a.go:1 | one", "P1 | b.go:1 | broken", "P3 | - | a gap"}))
	h.send(reviewed([]string{"P1 | a.go:1 | two", "P2 | b.go:1 | also this", "P3 | - | a gap", "P3 | - | another"}))
	h.holds("F1 P1 open a.go:1 one; two", "F2 P1 open b.go:1 broken; also this", "F3 P3 open - a gap", "F4 P3 open - another")
}

// A P2 that was settled is not written again; a P0 or a P1 found again where one was closed is.
func TestASettledFindingReportedAgain(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.classed(nodes.Off, process.T2, process.Lean)
	h.done("")
	h.send(changing(1, "## Noticed\n- P3 | n.go | noticed\n"))
	h.send(reviewed([]string{p1, "P2 | b.go | minor", "P2 | c.go | other"}))
	h.send(clean())
	h.send(changing(2, "## Repairs\n- F3 | fixed | TestB\n- F4 | dismissed | no\n"))
	h.send(reviewed([]string{"P3 | n.go | noticed", "P2 | b.go | minor", "P2 | c.go | other", p1}, "F2 | repaired | a test"))
	h.holds("F1 P3 deferred n.go noticed", "F2 P1 closed a.go:1 one", "F3 P2 closed b.go minor", "F4 P2 dismissed c.go other", "F5 P1 open a.go:1 one")
}

// Only the form moves the list, and a line without it fails nothing.
func TestTheAuthorsLinesMoveMinorOnes(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.repairing(nodes.Off, p1, "P2 | b.go | b", "P2 | c.go | c", "P3 | d.go | d")
	h.send(changing(2, "## Repairs\n- F1 | fixed | TestA\n- F2 | fixed | TestB\n- F3 | dismissed | it is wrong\n- F9 | fixed | x\n- F4: done\n"))
	h.holds("F1 P1 fixed a.go:1 one", "F2 P2 closed b.go b", "F3 P2 dismissed c.go c", "F4 P3 open d.go d")
	got := h.findings()
	if got[0].Reason != "TestA" || got[1].Reason != "evidence: TestB" || got[2].Reason != "it is wrong" || got[1].FoundBy != "review" || got[1].Round != 1 {
		t.Fatalf("%+v", got)
	}
	var ignored []string
	for _, e := range h.events() {
		if e.Type == "finding.line_ignored" {
			ignored = append(ignored, e.Reason)
		}
	}
	if len(ignored) != 2 || !slices.ContainsFunc(ignored, func(s string) bool { return strings.Contains(s, "F4: done") }) {
		t.Fatalf("%q", ignored)
	}
}

// Nothing changed, so nothing was fixed.
func TestAFixWithNothingChanged(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.repairing(nodes.Off, p1, "P2 | b.go | b", "P2 | c.go | c")
	h.send(changing(1, "## Repairs\n- F1 | fixed | TestA\n- F2 | fixed | TestB\n- F3 | dismissed | no\n"))
	h.holds("F1 P1 open a.go:1 one", "F2 P2 open b.go b", "F3 P2 dismissed c.go c")
	if h.reason("finding.line_ignored") == "" {
		t.Error("the line is not named")
	}
}

func TestARoundAndAFinder(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.repairing(nodes.Off, p1)
	h.send(changing(2, ""))
	h.send(reviewed([]string{"P1 | n.go | new"}, "F1 | repaired | a"))
	got := h.findings()
	if got[0].Round != 1 || got[0].FoundBy != "review" || got[0].Status != nodes.FindingClosed || got[1].Round != 2 {
		t.Fatalf("%+v", got)
	}
}
