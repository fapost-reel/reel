package jig

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/nodes"
)

const (
	criticalSpec = "# Specification\n\nWhat is true.\n"
	criticalAlts = "# Alternatives\n\nTwo ways.\n"
)

func threeTexts(spec, alternatives, design string) map[string][]byte {
	return map[string][]byte{"spec.md": []byte(spec), "alternatives.md": []byte(alternatives), "design.md": []byte(design)}
}

func newCriticalTask(t *testing.T) gateTask {
	t.Helper()
	g := newGateTask(t)
	put(t, g.root, "workspace/tasks/a/state", "class: T4\nstatus: active\nmine: kept\n")
	return g
}

// recordOfThree is what Reel would write of a gate of T4: the texts shown now, after those shown
// before them.
func (g gateTask) recordOfThree(texts map[string][]byte, decision *nodes.GateDecision, answers []nodes.GateAnswer, before ...map[string][]byte) nodes.GateRecord {
	g.t.Helper()
	files, err := g.tasks.Read(g.root, "a")
	if err != nil {
		g.t.Fatal(err)
	}
	r := nodes.GateRecord{Texts: texts, Shown: map[string][]string{}, Answers: answers, Decision: decision, StateDigest: files.StateDigest}
	for _, shown := range append(before, texts) {
		for name, text := range shown {
			r.Shown[name] = append(r.Shown[name], digest(text))
		}
	}
	return r
}

// AC-05: Jig computes where the gate of three texts stands as Reel does.
func TestJigReadsTheThreeTextsOfAGate(t *testing.T) {
	g := newCriticalTask(t)
	first := threeTexts(criticalSpec, criticalAlts, gated)
	g.set(g.recordOfThree(first, nil, nil))
	if got := g.gate("a"); got.State != "waiting" {
		t.Fatalf("%+v", got)
	}
	at := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	said := []nodes.GateAnswer{{At: at, Texts: first, Words: "On the specification: Narrower."}}
	answered := &nodes.GateDecision{State: "answered", By: "human", Texts: first}
	g.set(g.recordOfThree(first, answered, said))
	if got := g.gate("a"); got.State != "answered" || got.Answer.Text != said[0].Words {
		t.Fatalf("%+v", got)
	}

	// The reworked texts wait; the old answer is named by its own texts, so it is not said twice.
	second := threeTexts(criticalSpec+"Narrower.\n", criticalAlts+"Again.\n", gated+"\nReworked.\n")
	g.set(g.recordOfThree(second, answered, said, first))
	if got := g.gate("a"); got.State != "waiting" || strings.Count(g.file("gate-answers"), "\n") != 1 {
		t.Fatalf("%+v %q", got, g.file("gate-answers"))
	}
	approved := g.recordOfThree(second, &nodes.GateDecision{State: "approved", By: "human", Texts: second}, said, first)
	g.set(approved)
	if got := g.gate("a"); got.State != "approved" {
		t.Fatalf("%+v", got)
	}
	if g.file("spec.md") != string(second["spec.md"]) || g.file("alternatives.md") != string(second["alternatives.md"]) {
		t.Error("the texts are not the ones shown")
	}
	// Jig hashes the specification and the alternatives with the design.
	for _, name := range []string{"spec.md", "alternatives.md"} {
		put(t, g.root, "workspace/tasks/a/"+name, g.file(name)+"Mine.\n")
		if got := g.gate("a"); got.State != "changed" {
			t.Errorf("%s: %+v", name, got)
		}
		put(t, g.root, "workspace/tasks/a/"+name, string(second[name]))
	}
}

func TestAForeignDocumentStopsTheWholeGate(t *testing.T) {
	g := newCriticalTask(t)
	put(t, g.root, "workspace/tasks/a/spec.md", "# Mine\n")
	texts := threeTexts(criticalSpec, criticalAlts, gated)
	before := g.file("state")
	err := g.tasks.SetGate(g.root, "a", g.recordOfThree(texts, &nodes.GateDecision{State: "approved", By: "human", Texts: texts}, nil))
	if !errors.Is(err, nodes.ErrFileChanged) || g.file("spec.md") != "# Mine\n" || g.file("alternatives.md")+g.file("design.md") != "" || g.file("state") != before {
		t.Errorf("%v", err)
	}
}

// A crash after any of the files is mended by writing the record again.
func TestAGateOfThreeWrittenHalfwayIsFinished(t *testing.T) {
	all := []string{"spec.md", "alternatives.md", "design.md", "gate-answers", "state"}
	for _, after := range all {
		g := newCriticalTask(t)
		texts := threeTexts(criticalSpec, criticalAlts, gated)
		answers := []nodes.GateAnswer{{At: time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC), Texts: texts, Words: "x"}}
		decision := &nodes.GateDecision{State: "approved", By: "human", Texts: texts}
		var wrote []string
		g.tasks.written = func(file string) error {
			wrote = append(wrote, file)
			if file == after {
				return errors.New("died")
			}
			return nil
		}
		if err := g.tasks.SetGate(g.root, "a", g.recordOfThree(texts, decision, answers)); err == nil {
			t.Fatalf("%s: no failure", after)
		}
		if !slices.Equal(wrote, all[:slices.Index(all, after)+1]) {
			t.Fatalf("%s: wrote %v", after, wrote)
		}
		g.tasks.written = nil
		g.set(g.recordOfThree(texts, decision, answers))
		if got := g.gate("a"); got.State != "approved" || got.Answer == nil || strings.Count(g.file("gate-answers"), "\n") != 1 {
			t.Errorf("after %s: %+v %q", after, got, g.file("gate-answers"))
		}
	}
}

// A T4 closes on the receipt of its review over the three files as they are, and where Jig asks
// evidence of its route on those files and the yes too.
func TestAT4IsClosedWithItsRecordsOnly(t *testing.T) {
	texts := threeTexts(criticalSpec, criticalAlts, gated)
	pinned := designHash("sha1", "", "T4", texts)
	all := map[string]string{
		"spec.md": criticalSpec, "alternatives.md": criticalAlts, "design.md": gated,
		"receipt": "stage: review\nstages: review\ndesign: " + pinned + "\n",
	}
	yes := "gate: approved\ngate_design: " + pinned + "\n"
	for name, c := range map[string]struct {
		change        map[string]string
		gate          string
		strict, filed bool
	}{
		"all there":                 {nil, yes, true, true},
		"no receipt":                {map[string]string{"receipt": ""}, yes, false, false},
		"an architecture review":    {map[string]string{"receipt": "stages: architecture-review\ndesign: " + pinned + "\n"}, yes, false, false},
		"alternatives changed":      {map[string]string{"alternatives.md": criticalAlts + "More.\n"}, yes, false, false},
		"specification changed":     {map[string]string{"spec.md": criticalSpec + "More.\n"}, yes, false, false},
		"no design":                 {map[string]string{"design.md": ""}, yes, false, false},
		"no design and no hash":     {map[string]string{"design.md": "", "receipt": "stages: review\n"}, yes, false, false},
		"no yes":                    {nil, "", false, true},
		"a yes to older texts":      {nil, strings.Replace(yes, pinned, strings.Repeat("0", 40), 1), false, true},
		"no alternatives, repinned": {map[string]string{"alternatives.md": "", "receipt": "stages: review\ndesign: " + designHash("sha1", "", "T4", map[string][]byte{"design.md": []byte(gated), "spec.md": []byte(criticalSpec)}) + "\n"}, yes, false, true},
		"an empty specification":    {map[string]string{"spec.md": "", "receipt": "stages: review\ndesign: " + designHash("sha1", "", "T4", map[string][]byte{"design.md": []byte(gated), "alternatives.md": []byte(criticalAlts)}) + "\n"}, yes, false, true},
	} {
		for _, evidence := range []bool{true, false} {
			state := strings.Replace(openState, "class: T1", "class: T4", 1) + c.gate
			if !evidence {
				state = strings.Replace(state, "route_evidence: required\n", "", 1)
			}
			root, a := closing(t, state)
			for file, content := range all {
				if other, changed := c.change[file]; changed {
					content = other
				}
				if content != "" {
					put(t, root, "workspace/tasks/a/"+file, content)
				}
			}
			closes := c.filed
			if evidence {
				closes = c.strict
			}
			err := a.Close(root, "a")
			if closes && err != nil || !closes && !errors.Is(err, nodes.ErrRefused) {
				t.Errorf("%s, evidence %t: %v", name, evidence, err)
			}
		}
	}
}

// The receipt of a T4 pins the three approved texts, as Jig computes the hash of their files.
func TestAReceiptOfT4PinsTheThreeTexts(t *testing.T) {
	g := newCriticalTask(t)
	texts := threeTexts(criticalSpec, criticalAlts, gated)
	r := signed()
	r.Approved = texts
	if _, err := g.tasks.WriteReview(g.root, "a", nil, r); err != nil {
		t.Fatal(err)
	}
	if want := "design: " + designHash("sha1", "", "T4", texts) + "\n"; !strings.Contains(g.file("receipt"), want) {
		t.Errorf("want %q in\n%s", want, g.file("receipt"))
	}
}
