package jig

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/nodes"
)

const gated = "# Design\n\nThe shape.\n\n## Gate questions\n\n### Which store?\nBoth work.\n- sqlite\n- files\nRecommended: sqlite\n"

func sum(text string) string {
	b := sha256.Sum256([]byte(text))
	return hex.EncodeToString(b[:])
}

// jigGate is what Jig says of a task's gate.
type jigGate struct {
	State     string
	By        *string
	Questions []struct{ Question, Recommendation string }
	Answer    *struct{ Text, By string }
}

func (p jigAt) gate(id string) (g jigGate) {
	p.t.Helper()
	var list struct {
		Tasks []struct {
			ID   string
			Gate *jigGate
		}
	}
	if err := json.Unmarshal(p.jig("task", "list"), &list); err != nil {
		p.t.Fatal(err)
	}
	for _, t := range list.Tasks {
		if t.ID == id && t.Gate != nil {
			return *t.Gate
		}
	}
	p.t.Fatalf("Jig shows no gate of %s", id)
	return g
}

type gateTask struct {
	jigAt
	tasks Tasks
}

func newGateTask(t *testing.T) gateTask {
	t.Helper()
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	p := newJigProject(t, now)
	folder(t, p.root, "a", "", "")
	put(t, p.root, "workspace/tasks/a/state", "class: T3\nstatus: active\nmine: kept\n")
	return gateTask{p, Tasks{Now: func() time.Time { return now }}}
}

func designOf(text string) map[string][]byte { return map[string][]byte{"design.md": []byte(text)} }

// record is what Reel would write: the text shown now, every text shown before it and the run's
// answers, with the state as it is read now.
func (g gateTask) record(text string, decision *nodes.GateDecision, answers []nodes.GateAnswer, before ...string) nodes.GateRecord {
	g.t.Helper()
	files, err := g.tasks.Read(g.root, "a")
	if err != nil {
		g.t.Fatal(err)
	}
	r := nodes.GateRecord{Texts: designOf(text), Shown: map[string][]string{"design.md": {sum(text)}}, Answers: answers, Decision: decision, StateDigest: files.StateDigest}
	for _, b := range before {
		r.Shown["design.md"] = append(r.Shown["design.md"], sum(b))
	}
	return r
}

func (g gateTask) set(r nodes.GateRecord) {
	g.t.Helper()
	if err := g.tasks.SetGate(g.root, "a", r); err != nil {
		g.t.Fatal(err)
	}
}

func (g gateTask) file(name string) string {
	g.t.Helper()
	b, err := os.ReadFile(filepath.Join(tasksDir(g.root), "a", name))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		g.t.Fatal(err)
	}
	return string(b)
}

func TestJigReadsWhatReelWroteOfAGate(t *testing.T) {
	g := newGateTask(t)
	g.set(g.record(gated, nil, nil))
	got := g.gate("a")
	if got.State != "waiting" || len(got.Questions) != 1 || got.Questions[0].Recommendation != "sqlite" || got.Answer != nil {
		t.Fatalf("%+v", got)
	}
	if strings.Contains(g.file("state"), "gate") {
		t.Errorf("a state without a decision: %s", g.file("state"))
	}
	at := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	first := nodes.GateAnswer{At: at, Texts: designOf(gated), Words: "Which store?: files"}
	answered := &nodes.GateDecision{State: "answered", By: "human", Texts: designOf(gated)}
	record := g.record(gated, answered, []nodes.GateAnswer{first})
	g.set(record)
	if got := g.gate("a"); got.State != "answered" || got.Answer == nil || got.Answer.Text != first.Words || got.Answer.By != "human" {
		t.Fatalf("%+v", got)
	}

	// The reworked design waits again, and its approval holds it.
	reworked := gated + "\nReworked.\n"
	g.set(g.record(reworked, answered, []nodes.GateAnswer{first}, gated))
	if got := g.gate("a"); got.State != "waiting" {
		t.Fatalf("%+v", got)
	}
	second := nodes.GateAnswer{At: at.Add(time.Hour), Texts: designOf(reworked), Words: "Smaller."}
	g.set(g.record(reworked, &nodes.GateDecision{State: "answered", By: "human", Texts: designOf(reworked)}, []nodes.GateAnswer{first, second}, gated))
	if lines := strings.Count(g.file("gate-answers"), "\n"); lines != 2 {
		t.Errorf("%d lines: %q", lines, g.file("gate-answers"))
	}
	if got := g.gate("a"); got.State != "answered" || got.Answer.Text != "Smaller." {
		t.Fatalf("%+v", got)
	}
	approved := g.record(reworked, &nodes.GateDecision{State: "approved", By: "agent", Texts: designOf(reworked)}, []nodes.GateAnswer{first, second}, gated)
	g.set(approved)
	if got := g.gate("a"); got.State != "approved" || got.By == nil || *got.By != "agent" {
		t.Fatalf("%+v", got)
	}
	state := g.file("state")
	if !strings.Contains(state, "mine: kept\n") || !strings.Contains(state, "updated_at: 2026-12-24\n") {
		t.Errorf("%s", state)
	}
	// Written again it changes nothing.
	approved.StateDigest = sum(state)
	g.set(approved)
	if g.file("state") != state || strings.Count(g.file("gate-answers"), "\n") != 2 {
		t.Errorf("written twice: %s", g.file("state"))
	}
}

// A second run of the task shows a new design: Jig does not take the old approval for it.
func TestJigSeesTheDesignOfASecondRun(t *testing.T) {
	g := newGateTask(t)
	g.set(g.record(gated, &nodes.GateDecision{State: "approved", By: "human", Texts: designOf(gated)}, nil))
	second := gated + "\nAnother run.\n"
	g.set(g.record(second, nil, nil, gated))
	if got := g.gate("a"); got.State != "changed" {
		t.Fatalf("%+v", got)
	}
}

func TestAForeignDesignIsNotWrittenOver(t *testing.T) {
	g := newGateTask(t)
	put(t, g.root, "workspace/tasks/a/design.md", "# Mine\n")
	answer := []nodes.GateAnswer{{At: time.Now(), Texts: designOf(gated), Words: "x"}}
	before := g.file("state")
	err := g.tasks.SetGate(g.root, "a", g.record(gated, &nodes.GateDecision{State: "approved", By: "human", Texts: designOf(gated)}, answer))
	if !errors.Is(err, nodes.ErrFileChanged) || g.file("design.md") != "# Mine\n" || g.file("gate-answers") != "" || g.file("state") != before {
		t.Errorf("%v", err)
	}
}

func TestAStateChangedSinceItWasReadIsKept(t *testing.T) {
	g := newGateTask(t)
	r := g.record(gated, &nodes.GateDecision{State: "approved", By: "human", Texts: designOf(gated)}, nil)
	g.tasks.written = func(file string) error {
		if file == "design.md" {
			put(t, g.root, "workspace/tasks/a/state", "class: T3\nstatus: paused\n")
		}
		return nil
	}
	if err := g.tasks.SetGate(g.root, "a", r); !errors.Is(err, nodes.ErrFileChanged) {
		t.Fatal(err)
	}
	if got := g.file("state"); got != "class: T3\nstatus: paused\n" {
		t.Errorf("%q", got)
	}
}

// A crash after any of the files is mended by writing the record again.
func TestAGateWrittenHalfwayIsFinished(t *testing.T) {
	for _, after := range []string{"design.md", "gate-answers", "state"} {
		g := newGateTask(t)
		answers := []nodes.GateAnswer{{At: time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC), Texts: designOf(gated), Words: "x"}}
		decision := &nodes.GateDecision{State: "approved", By: "human", Texts: designOf(gated)}
		var wrote []string
		g.tasks.written = func(file string) error {
			wrote = append(wrote, file)
			if file == after {
				return errors.New("died")
			}
			return nil
		}
		if err := g.tasks.SetGate(g.root, "a", g.record(gated, decision, answers)); err == nil {
			t.Fatalf("%s: no failure", after)
		}
		if !slices.Contains(wrote, after) {
			t.Fatalf("%s: wrote %v", after, wrote)
		}
		g.tasks.written = nil
		g.set(g.record(gated, decision, answers))
		if got := g.gate("a"); got.State != "approved" || got.Answer == nil || strings.Count(g.file("gate-answers"), "\n") != 1 {
			t.Errorf("after %s: %+v %q", after, got, g.file("gate-answers"))
		}
	}
}
