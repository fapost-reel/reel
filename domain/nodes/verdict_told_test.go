package nodes_test

import (
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/nodes"
)

// The second attempt of a re-review is told the line that was not taken and how to write it.
func TestARefusedVerdictIsToldWithItsForm(t *testing.T) {
	for _, c := range []struct{ line, told, form string }{
		{"**F1, level key:** repaired", "- **F1, level key:** repaired", "- F1 | repaired | what shows it"},
		// A line that does not begin with the number is passed over, and the verdict is missed.
		{"Finding F1 | repaired | x", "gives no verdict on F1", "- F1 | repaired | what shows it"},
	} {
		h := newHarness(t, nodes.Off)
		r := h.repairing(nodes.Off, p1)
		h.send(changing(2, ""))
		h.goTo("re-review")
		h.refusedReport(reviewed(nil, c.line))
		got := h.toldNext(r.ID, "re-review")
		for _, want := range []string{refusedBefore, c.told, c.form} {
			if !strings.Contains(got, want) {
				t.Errorf("%s: the second attempt is not told %q: %s", c.line, want, got)
			}
		}
	}
}

// A label is read only when its words are the finding's own.
func TestALabelIsHeldAgainstItsFinding(t *testing.T) {
	const leveled = "P1 | a.go:1 | the level key is read as a flow"
	h := newHarness(t, nodes.Off)
	r := h.repairing(nodes.Off, leveled)
	h.send(changing(2, ""))
	h.goTo("re-review")
	h.refusedReport(reviewed(nil, "F1 (level key, first path) | repaired | x"))
	for _, want := range []string{"not of that finding", "level key, first path", "- F1 | repaired | what shows it"} {
		if got := h.toldNext(r.ID, "re-review"); !strings.Contains(got, want) {
			t.Errorf("the second attempt is not told %q: %s", want, got)
		}
	}
	h.send(reviewed(nil, "F1 (level key vs. flow) | repaired | x"))
	h.holds("F1 P1 closed a.go:1 the level key is read as a flow")
}

// A label opens no way round what nobody repaired.
func TestAnOpenFindingWithALabelIsNotRepaired(t *testing.T) {
	h := openAtAReader(t)
	h.holds("F1 P1 open a.go:1 one")
	h.refusedReport(reviewed(nil, "F1 (one) | repaired | x"))
	list := h.attemptsOf(h.node(h.last().ID).ID)
	if got := list[len(list)-1].Failure.Message; !strings.Contains(got, "F1 was repaired, and nothing was changed for it") {
		t.Errorf("refused for another reason: %s", got)
	}
}
