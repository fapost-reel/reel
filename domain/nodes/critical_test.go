package nodes_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/nodes/nodestest"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

const (
	alternatives = artifacts.Alternatives
	design       = artifacts.Design
	discovery    = artifacts.Discovery
	answered     = artifacts.Answers

	theSpec = "# Specification\n\nWhat is true.\n"
	theAlts = "# Alternatives\n\nTwo ways.\n"
)

// critical starts a run of a new T4 task "a" along the route of T4.
func (h *harness) critical(position nodes.Switch) (nodes.Run, *nodestest.Tasks) {
	h.Helper()
	files := &nodestest.Tasks{}
	h.engine.Tasks, h.source.Proc = files, processtest.Critical()
	h.must(h.engine.CreateTask(h.ctx, h.project, nodes.NewTask{ID: "a", Title: "a", Class: process.T4}))
	var r nodes.Run
	var err error
	if position == nodes.Off {
		r, err = h.engine.StartManual(h.ctx, h.project, "a", "abc")
	} else {
		r, err = h.engine.StartAutopilot(h.ctx, h.project, "a", "abc", "/work/trees/a")
	}
	h.must(err)
	return r, files
}

// documents leads a T4 run from its first stage to the check of its design.
func (h *harness) documents() {
	h.Helper()
	h.done("")
	h.goTo("specify")
	h.send(written(spec, theSpec))
	h.goTo("alternatives")
	h.send(written(alternatives, theAlts))
	h.goTo("design")
	h.send(designed(asked))
	h.goTo("plan-check")
}

func (h *harness) atThree(position nodes.Switch) (nodes.Run, *nodestest.Tasks) {
	h.Helper()
	r, files := h.critical(position)
	h.documents()
	h.done("findings: 0")
	return r, files
}

func (h *harness) texts() artifacts.GateTexts {
	h.Helper()
	g, _, _ := h.shown()
	got, err := g.Texts(h.ctx, h.engine.Content)
	h.must(err)
	return got
}

func (h *harness) standing() nodes.GateStanding {
	h.Helper()
	g, _, digest := h.shown()
	return g.Standing(digest)
}

func (h *harness) nodeCount(stage string) int {
	h.Helper()
	return len(slices.DeleteFunc(h.nodesOf(h.last().ID), func(n nodes.Node) bool { return n.Stage != stage }))
}

func (h *harness) about(kind artifacts.Kind, remark string, choices ...artifacts.Answer) error {
	h.Helper()
	_, _, digest := h.shown()
	err := h.engine.AnswerDesign(h.ctx, h.last().ID, digest, choices, remark, kind)
	if err == nil {
		h.onward()
	}
	return err
}

// AC-02: the yes is to the three texts that stand there, and to nothing less.
func TestTheGateOfT4HoldsThreeTexts(t *testing.T) {
	for _, mode := range []nodes.Switch{nodes.Off, nodes.Stops} {
		h := newHarness(t, mode)
		r, files := h.atThree(mode)
		h.waitsAtTheGate()
		g, text, digest := h.shown()
		got := h.texts()
		if string(got.Specification) != theSpec || string(got.Alternatives) != theAlts || !strings.HasPrefix(string(got.Design), asked) ||
			text != string(got.Encode()) || h.reason("gate.opened") != digest || g.Standing(digest) != nodes.GateWaiting {
			t.Fatalf("%s: %q", mode, text)
		}
		for name, want := range map[string]string{"spec.md": theSpec, "alternatives.md": theAlts, "design.md": string(got.Design)} {
			if file := string(files.GateFile("a", name)); file != want {
				t.Errorf("%s: %s is %q", mode, name, file)
			}
		}
		// The design alone is another text.
		if err := h.engine.ApproveDesign(h.ctx, r.ID, artifacts.Digest(got.Design)); !refused(err) {
			t.Errorf("%s: %v", mode, err)
		}
		h.approve()
		h.expect("T4 implement", brief, spec, design)
		if d := h.gateDecisions(); len(d) != 1 || d[0].Reason != digest || d[0].By != journal.Person ||
			d[0].Question != "Are the specification, the alternatives and the design approved as they are shown?" {
			t.Errorf("%s: %+v", mode, d)
		}
		if err := h.engine.ApproveDesign(h.ctx, r.ID, digest); !refused(err) || h.standing() != nodes.GateApproved {
			t.Errorf("%s: a second yes: %v", mode, err)
		}
	}

	h := newHarness(t, nodes.Stops)
	r, _ := h.atThree(nodes.Stops)
	_, _, old := h.shown()
	h.answerGate("Again.")
	if err := h.engine.ApproveDesign(h.ctx, r.ID, old); !refused(err) {
		t.Errorf("a yes after an answer: %v", err)
	}
	h = newHarness(t, nodes.Stops)
	r, _ = h.atThree(nodes.Stops)
	_, _, digest := h.shown()
	h.must(h.engine.Cancel(h.ctx, r.ID, "enough"))
	if err := h.engine.ApproveDesign(h.ctx, r.ID, digest); !refused(err) || h.nodeCount("implement") != 0 {
		t.Errorf("after a cancel: %v", err)
	}
}

// A run begun on a route of T3 shows the design and the report alone, as the bytes it always did.
func TestTheTextOfAT3GateIsTheDesignAlone(t *testing.T) {
	h := newHarness(t, nodes.Stops)
	h.atTheGate(nodes.Stops, asked)
	g, text, digest := h.shown()
	got := h.texts()
	want := string(artifacts.GateText([]byte(asked), []byte("---\nfindings: 0\n---\n# plan_check\n"), ""))
	if text != want || string(got.Design) != want || got.Specification != nil || got.Alternatives != nil || g.Specification.ID != "" {
		t.Errorf("%q", text)
	}
	if artifacts.Digest([]byte(want)) != digest {
		t.Error("the digest names another text")
	}
}

// forge publishes a newer document of the kind past the engine, written after the last word at the
// gate.
func (h *harness) forge(kind artifacts.Kind, text string) {
	h.Helper()
	r := h.last()
	digest, err := h.engine.Content.Put(h.ctx, []byte(text))
	h.must(err)
	d := h.gateDecisions()
	at := d[len(d)-1].At.Add(time.Hour)
	node := "forged-" + string(kind)
	h.must(h.store.Write(h.ctx, func(tx nodes.Tx) error {
		if err := tx.InsertArtifact(artifacts.Envelope{ID: node, Project: r.Project, Task: r.Task, Kind: kind, SchemaVersion: 1,
			Producer: artifacts.Producer{Actor: journal.Executor, Node: node}, Digest: digest, CreatedAt: at}); err != nil {
			return err
		}
		return tx.InsertNode(nodes.Node{ID: node, Run: r.ID, Stage: "forged", Status: nodes.NodeCompleted, Output: node, CreatedAt: at})
	}))
}

// AC-02: a text written after the yes takes it back.
func TestAnyOfTheThreeTextsBringsTheGateBack(t *testing.T) {
	for kind, text := range map[artifacts.Kind]string{spec: theSpec + "More.\n", alternatives: theAlts + "More.\n", design: asked + "\nMore.\n"} {
		h := newHarness(t, nodes.Off)
		h.atThree(nodes.Off)
		h.approve()
		h.send(changing(1, ""))
		h.send(clean())
		h.goTo("review-standards")
		a := h.claim(h.last().ID)
		h.forge(kind, text)
		g, _, now := h.shown()
		if _, yes := g.Yes(); yes || g.Standing(now) != nodes.GateChanged {
			t.Errorf("%s: %s", kind, g.Standing(now))
		}
		before := h.nodeCount("implement")
		if err := h.engine.Finish(h.ctx, a.ID, reviewed([]string{p1})); !refused(err) || h.nodeCount("implement") != before {
			t.Errorf("%s: %v", kind, err)
		}
	}
}

// AC-03: an answer is no yes. The named text is written again, and those that stand on it.
func TestARemarkGoesToTheTextItNames(t *testing.T) {
	choice := artifacts.Answer{ID: "Which store?", Choice: "files"}
	gate := func(t *testing.T, mode nodes.Switch) (*harness, nodes.Run) {
		h := newHarness(t, mode)
		r, _ := h.critical(mode)
		h.documents()
		h.done("findings: 1")
		h.goTo("design")
		h.send(designed(asked + "\n## Design check\n- 1 | changed | x\n"))
		h.waitsAtTheGate()
		return h, r
	}
	// reworkDesign writes the design again, which has to settle its check still, up to the gate.
	reworkDesign := func(h *harness) {
		h.refusedReport(designed(asked))
		h.send(designed(asked + "\n## Design check\n- 1 | changed | y\n"))
		h.waitsAtTheGate()
		if got := h.nodeCount("plan-check"); got != 1 {
			h.Fatalf("%d checks", got)
		}
	}
	decidedAbout := func(h *harness, words string) {
		d := h.gateDecisions()
		if got := d[len(d)-1]; got.Choice != "answered" || !strings.Contains(got.Reason, words) {
			h.Fatalf("%+v", got)
		}
	}

	t.Run("the specification", func(t *testing.T) {
		h, r := gate(t, nodes.Stops)
		if err := h.about(spec, " ", choice); !refused(err) {
			t.Errorf("a document is written again with nothing said of it: %v", err)
		}
		h.must(h.about(spec, "Narrower.", choice))
		h.expect("T4 specify", brief, discovery, spec, answered)
		decidedAbout(h, "Which store?: files; On the specification: Narrower.")
		if got := h.given(answered); !strings.Contains(got[0], `"said of the specification"`) {
			t.Errorf("the answer does not say what it is on: %s", got[0])
		}
		if got := h.standing(); got != nodes.GateAnswered {
			t.Errorf("%s", got)
		}
		h.send(written(spec, theSpec+"Narrower.\n"))
		h.expect("T4 alternatives", brief, discovery, spec, alternatives, answered)
		if got := h.given(spec); got[0] != theSpec+"Narrower.\n" {
			t.Errorf("the alternatives read %q", got)
		}
		h.send(written(alternatives, theAlts+"Again.\n"))
		h.expect("T4 design", brief, discovery, spec, alternatives, report, design, answered)
		if got := h.given(alternatives); got[0] != theAlts+"Again.\n" {
			t.Errorf("the design reads %q", got)
		}
		reworkDesign(h)

		// The next remark reaches with the earlier one.
		h.must(h.about(alternatives, "A third way."))
		h.expect("T4 alternatives", brief, discovery, spec, answered, alternatives, answered)
		h.send(written(alternatives, theAlts+"Three.\n"))
		h.expect("T4 design", brief, discovery, spec, alternatives, report, answered, design, answered)
		reworkDesign(h)
		h.approve()
		h.expect("T4 implement", brief, spec, design)
		if h.nodeCount("implement") != 1 || r.ID != h.last().ID {
			t.Error("another run, or two changes")
		}
	})

	t.Run("the alternatives", func(t *testing.T) {
		h, _ := gate(t, nodes.Off)
		h.must(h.about(alternatives, "A third way."))
		h.expect("T4 alternatives", brief, discovery, spec, alternatives, answered)
		decidedAbout(h, "On the alternatives: A third way.")
		h.send(written(alternatives, theAlts+"Three.\n"))
		h.expect("T4 design", brief, discovery, spec, alternatives, report, design, answered)
		reworkDesign(h)
	})

	t.Run("the design", func(t *testing.T) {
		for _, named := range [][]artifacts.Kind{nil, {design}} {
			h, _ := gate(t, nodes.Stops)
			_, _, digest := h.shown()
			h.must(h.engine.AnswerDesign(h.ctx, h.last().ID, digest, []artifacts.Answer{choice}, "", named...))
			h.onward()
			h.expect("T4 design", brief, discovery, spec, alternatives, report, design, answered)
			if d := h.gateDecisions(); d[0].Reason != digest+" Which store?: files" {
				t.Errorf("%q", d[0].Reason)
			}
			reworkDesign(h)
			h.must(h.engine.SetRunMode(h.ctx, h.last().ID, nodes.AutopilotFree))
			h.goTo("implement")
		}
	})

	t.Run("refused", func(t *testing.T) {
		h, r := gate(t, nodes.Stops)
		_, _, digest := h.shown()
		events := len(h.events())
		for name, about := range map[string][]artifacts.Kind{"two": {spec, design}, "another": {discovery}} {
			if err := h.engine.AnswerDesign(h.ctx, r.ID, digest, nil, "x", about...); !refused(err) {
				t.Errorf("%s: %v", name, err)
			}
		}
		if len(h.events()) != events {
			t.Error("something was written")
		}
		// A gate of one text takes no remark on another.
		h = newHarness(t, nodes.Stops)
		h.atTheGate(nodes.Stops, asked)
		for _, kind := range []artifacts.Kind{spec, alternatives} {
			if err := h.about(kind, "x"); !refused(err) {
				t.Errorf("%s: %v", kind, err)
			}
		}
		h.waitsAtTheGate()
	})
}

func TestADocumentOfTheGateIsWhole(t *testing.T) {
	h := newHarness(t, nodes.Stops)
	h.critical(nodes.Stops)
	h.done("")
	h.goTo("specify")
	h.refusedReport(written(spec, "# S\n\n```\ncut\n"))
	h.send(written(spec, theSpec))
	h.goTo("alternatives")
	h.refusedReport(written(alternatives, "---\nclass: T4\nclass_reason: money\n---\n"))
	h.send(written(alternatives, theAlts))
	h.goTo("design")

	h = newHarness(t, nodes.Stops)
	h.critical(nodes.Stops)
	h.done("")
	h.refusedReport(written(spec, "---\nclass: T4\nclass_reason: money\n---\n"))

	// A specification of another route is not shown, and is taken as it was before.
	h = newHarness(t, nodes.Off)
	h.classed(nodes.Off, process.T2, "")
	h.send(written(spec, "# S\n\n```\ncut\n"))
	h.goTo("plan")
}

func TestWithoutStopsAT4IsLoweredToT3Only(t *testing.T) {
	for asks, kept := range map[string]bool{"T2": true, "T3": false} {
		h := newHarness(t, nodes.Free)
		h.critical(nodes.Free)
		h.done("")
		h.send(written(spec, theSpec))
		h.send(written(alternatives, theAlts))
		h.send(designed("---\nclass: " + asks + "\nclass_reason: a revert takes it back\n---\n" + asked))
		h.onward()
		if got := h.last().Class; kept && (got != process.T4 || h.reason("class.kept") == "") || !kept && got != process.T3 {
			t.Errorf("%s: the run is %s", asks, got)
		}
	}
}

// A run that another class replaces writes its documents again and reads the person's words beside.
func TestAChangeOfClassKeepsWhatThePersonSaid(t *testing.T) {
	t.Run("raised from implement", func(t *testing.T) {
		h := newHarness(t, nodes.Free)
		h.source.Proc = processtest.Critical()
		files := &nodestest.Tasks{}
		h.engine.Tasks = files
		h.must(h.engine.SetAutopilot(h.ctx, h.project, nodes.Stops))
		h.must(h.engine.CreateTask(h.ctx, h.project, nodes.NewTask{ID: "a", Title: "a", Class: process.T3}))
		_, err := h.engine.StartAutopilot(h.ctx, h.project, "a", "abc", "/work/trees/a")
		h.must(err)
		h.done("")
		h.send(designed(asked))
		h.done("findings: 0")
		h.answerGate("Never charge twice.")
		h.send(designed(asked + "\nReworked.\n"))
		h.approve()
		h.goTo("implement")
		h.must(h.engine.SetRunMode(h.ctx, h.last().ID, nodes.AutopilotFree))
		h.send(fronted(changed, "class: T4\nclass_reason: money moves"))
		h.onward()
		h.expect("T4 specify", brief, discovery, design, answered, changed)
		if got := h.given(design); got[0] != string(artifacts.GateText([]byte(asked+"\nReworked.\n"), nil, "")) && got[0] != asked+"\nReworked.\n" {
			t.Errorf("another design: %q", got)
		}
		h.send(written(spec, theSpec))
		h.send(written(alternatives, theAlts))
		// The old design is not taken for the run's own.
		h.expect("T4 design", brief, discovery, spec, alternatives)
		h.send(designed(asked))
		h.done("findings: 0")
		h.goTo("implement")
		if d := h.gateDecisions(); len(d) != 1 || d[0].By != journal.Autopilot {
			t.Errorf("%+v", d)
		}
	})

	t.Run("lowered from T4", func(t *testing.T) {
		h := newHarness(t, nodes.Stops)
		r, _ := h.atThree(nodes.Stops)
		h.answerGate("Never charge twice.")
		h.send(designed("---\nclass: T3\nclass_reason: a revert takes it back\n---\n" + asked))
		h.must(h.engine.ConfirmClass(h.ctx, r.ID, true))
		h.onward()
		h.expect("T3 design", brief, discovery, spec, alternatives, design, answered)
		h.send(designed(asked))
		h.done("findings: 0")
		h.waitsAtTheGate()
		if got := h.texts(); got.Specification != nil || got.Alternatives != nil {
			t.Error("a T3 gate shows the texts of the run it replaced")
		}
	})
}

// gateFiles are tasks that keep the last record of a gate they were given.
type gateFiles struct {
	*nodestest.Tasks
	last *nodes.GateRecord
}

func (f gateFiles) SetGate(root, id string, g nodes.GateRecord) error {
	*f.last = g
	return f.Tasks.SetGate(root, id, g)
}

// Reel's own files are known by everything it ever showed, whatever class the run had then.
func TestEveryShownTextMakesAFileReelsOwn(t *testing.T) {
	h := newHarness(t, nodes.Stops)
	h.source.Proc = processtest.Critical()
	files := gateFiles{&nodestest.Tasks{}, &nodes.GateRecord{}}
	h.engine.Tasks = files
	h.must(h.engine.CreateTask(h.ctx, h.project, nodes.NewTask{ID: "a", Title: "a", Class: process.T3}))
	_, err := h.engine.StartAutopilot(h.ctx, h.project, "a", "abc", "/work/trees/a")
	h.must(err)
	h.done("")
	h.send(designed(asked))
	h.done("findings: 0")
	_, _, first := h.shown()
	old := h.texts().Design
	h.answerGate("Money moves.")
	h.send(designed("---\nclass: T4\nclass_reason: money moves\n---\n" + asked))
	h.must(h.engine.ConfirmClass(h.ctx, h.last().ID, true))
	h.onward()
	h.send(written(spec, theSpec))
	h.send(written(alternatives, theAlts))
	h.send(designed(asked + "\nAgain.\n"))
	h.done("findings: 0")
	h.waitsAtTheGate()
	shown := files.last.Shown
	if !slices.Contains(shown["design.md"], artifacts.Digest(old)) || !slices.Contains(shown["spec.md"], artifacts.Digest([]byte(theSpec))) ||
		!slices.Contains(shown["alternatives.md"], artifacts.Digest([]byte(theAlts))) {
		t.Errorf("%v", shown)
	}
	// A second showing writes over the first.
	h.answerGate("Once more.")
	h.send(designed(asked + "\nA third time.\n"))
	h.waitsAtTheGate()
	if got := string(files.GateFile("a", "design.md")); !strings.HasPrefix(got, asked+"\nA third time.\n") {
		t.Errorf("%q", got)
	}
	// An old record that is gone from the disk is no reason to write nothing.
	delete(h.engine.Content.(contents), first)
	h.answerGate("And again.")
	h.send(designed(asked + "\nA fourth time.\n"))
	h.waitsAtTheGate()
	if got := string(files.GateFile("a", "design.md")); !strings.HasPrefix(got, asked+"\nA fourth time.\n") || !slices.Contains(files.last.Shown["design.md"], first) {
		t.Errorf("%q %v", got, files.last.Shown)
	}
	// A specification somebody else wrote stops the whole writing.
	files.SetGateFile("a", "spec.md", []byte("# Mine\n"))
	h.answerGate("Last.")
	h.send(designed(asked + "\nA fifth time.\n"))
	h.waitsAtTheGate()
	if string(files.GateFile("a", "spec.md")) != "# Mine\n" || !strings.HasPrefix(string(files.GateFile("a", "design.md")), asked+"\nA fourth time.\n") || h.reason("task.gate_not_written") == "" {
		t.Errorf("%q", files.GateFile("a", "design.md"))
	}
}

// AC-09: the pull request says who said yes and on which model the change was read.
func TestTheNotesOfAT4(t *testing.T) {
	const approved = "The specification, the alternatives and the design were approved by Reel, not by a person: 2 recommendations taken, 0 findings of its check rejected."
	// answered is the model that the change and its readers ran on, where the runtime named one.
	read := func(h *harness, answered string) []string {
		send := func(res executors.Result) {
			res.Model = answered
			h.send(res)
		}
		h.documents()
		h.done("findings: 0")
		h.goTo("implement")
		send(changing(1, ""))
		send(reviewed([]string{p1}))
		send(clean())
		h.goTo("implement")
		send(changing(2, ""))
		send(reviewed(nil, "F1 | repaired | a test"))
		notes, err := h.engine.Notes(h.ctx, h.last().ID)
		h.must(err)
		return notes
	}
	for name, c := range map[string]struct {
		other []string
		want  []string
		// typed is the name asked for the implementation, answered what every one of them ran on.
		typed, answered string
	}{
		"one model":           {nil, []string{approved, "The independent review ran on the model of the implementation: review-behaviour, review-standards, re-review."}, "", ""},
		"one reader of three": {[]string{"review-behaviour", "re-review"}, []string{approved, "The independent review ran on the model of the implementation: review-standards."}, "", ""},
		"other readers":       {[]string{"review-behaviour", "review-standards", "re-review"}, []string{approved}, "", ""},
		"a typed name that leads to the model of the readers": {[]string{"review-behaviour", "review-standards", "re-review"}, []string{approved, "The independent review ran on the model of the implementation: review-behaviour, review-standards, re-review."}, "claude-opus-5-6", "claude-opus-5-6"},
	} {
		h := newHarness(t, nodes.Free)
		h.critical(nodes.Free)
		// The route is pinned in the run, so another is another run.
		h.must(h.engine.Cancel(h.ctx, h.last().ID, "start again"))
		proc := processtest.Critical()
		route := proc.Routes[process.T4]
		route.Stages = slices.Clone(route.Stages)
		for i, s := range route.Stages {
			if slices.Contains(c.other, s.Name) {
				route.Stages[i].Executor.Model = "opus"
			}
		}
		for i, s := range route.Stages {
			if s.Name == "implement" && c.typed != "" {
				route.Stages[i].Executor.Model = c.typed
			}
		}
		if slices.Contains(c.other, process.ReReview) {
			route.ReReview.Executor.Model = "opus"
		}
		proc.Routes[process.T4], h.source.Proc = route, proc
		h.must(h.engine.ReturnToAutopilot(h.ctx, h.project, "a", ""))
		_, err := h.engine.StartAutopilot(h.ctx, h.project, "a", "abc", "/work/trees/a")
		h.must(err)
		if got := read(h, c.answered); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q", name, got)
		}
	}

	// Another class is told nothing of its models.
	h := newHarness(t, nodes.Free)
	h.reading(nodes.Free)
	h.send(clean())
	h.send(clean())
	notes, err := h.engine.Notes(h.ctx, h.last().ID)
	h.must(err)
	if strings.Contains(strings.Join(notes, "\n"), "independent") {
		t.Errorf("%q", notes)
	}
}

// gatedMirror keeps the files of the gate beside the ledger and the receipt, where a close looks.
type gatedMirror struct{ mirror }

func (f gatedMirror) SetGate(root, id string, g nodes.GateRecord) error {
	return f.files.SetGate(root, id, g)
}

// AC-05: a T4 closes after its merge on the receipt of its readers, and stays open without one.
func TestAMergedT4ClosesItsTask(t *testing.T) {
	for _, readers := range []bool{true, false} {
		h, f := mirrored(t, nodes.Free)
		h.engine.Tasks = gatedMirror{f}
		proc := processtest.Critical()
		if !readers {
			route := proc.Routes[process.T4]
			route.Stages = slices.DeleteFunc(slices.Clone(route.Stages), func(s process.Stage) bool { return s.Output == artifacts.Review })
			route.ReReview = process.Stage{}
			proc.Routes[process.T4] = route
		}
		h.source.Proc = proc
		h.must(h.engine.CreateTask(h.ctx, h.project, nodes.NewTask{ID: "a", Title: "a", Class: process.T4}))
		r, err := h.engine.StartAutopilot(h.ctx, h.project, "a", "abc", "/work/trees/a")
		h.must(err)
		for range 20 {
			if h.run(r.ID).Status != nodes.RunRunning {
				break
			}
			stage, _ := h.run(r.ID).Route.Stage(h.node(r.ID).Stage)
			if stage.Output == changed {
				h.send(changing(1, ""))
				continue
			}
			h.send(output(stage.Output))
		}
		if got := h.run(r.ID).Status; got != nodes.RunCompleted {
			t.Fatal(got, h.stage())
		}
		if readers {
			got := h.texts()
			want := "design: " + jigformat.BlobHash(strings.Repeat("0", 40), slices.Concat(got.Design, got.Specification, got.Alternatives)) + "\n"
			if !strings.Contains(f.receipt(), "stages: review\n") || !strings.Contains(f.receipt(), want) {
				t.Errorf("want %q in\n%s", want, f.receipt())
			}
		}
		h.merged(r.ID)
		h.closing()
		if readers && len(h.journaled(nodes.TaskClosed)) != 1 || !readers && len(h.journaled(nodes.TaskLeftOpen)) != 1 {
			t.Errorf("readers %t: %+v", readers, h.journaled(nodes.TaskLeftOpen))
		}
		if !readers && !strings.Contains(h.journaled(nodes.TaskLeftOpen)[0].Reason, "no reviewer") {
			t.Errorf("%s", h.journaled(nodes.TaskLeftOpen)[0].Reason)
		}
	}
}

// The specification of T4 states every criterion, and its design may name only some.
func TestTheCriteriaOfAT4AreItsSpecifications(t *testing.T) {
	h := newHarness(t, nodes.Stops)
	r, _ := h.atThree(nodes.Stops)
	var from artifacts.Envelope
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { from, _, err = nodes.CriteriaFrom(tx, r); return err }))
	if from.Kind != spec {
		t.Errorf("read from the %s", from.Kind)
	}
}

// A T4 is proven with the yes to its three texts, and not when one of them is another now.
func TestAT4IsReadyOnlyWithTheYesToItsTexts(t *testing.T) {
	for _, changed := range []artifacts.Kind{"", spec, alternatives, design} {
		h := newHarness(t, nodes.Off)
		r, _ := h.atThree(nodes.Off)
		h.approve()
		h.send(changing(1, ""))
		h.send(clean())
		h.send(clean())
		h.goTo("verify")
		a := h.claim(r.ID)
		if changed != "" {
			h.forge(changed, "# Another\n")
		}
		h.must(h.engine.Finish(h.ctx, a.ID, proved()))
		got := h.last()
		if changed == "" {
			if len(h.journaled("run.proven")) != 1 || got.Status == nodes.RunWaiting {
				t.Errorf("not proven: %+v", got)
			}
		} else if got.Need != nodes.NeedVerification || !strings.Contains(got.Reason, "nobody said yes to the specification, the alternatives and the design as they are now") {
			t.Errorf("%s: %s %q", changed, got.Need, got.Reason)
		}
	}
}

// The readers of a continued run are those of the run it continues, and the request says of them
// what it would have said there.
func TestTheNotesOfAContinuedRunNameTheModelOfItsReaders(t *testing.T) {
	h := newHarness(t, nodes.Free)
	h.critical(nodes.Free)
	// Two names of one model, which only what answered tells: the carried change has no attempt of its own.
	for stage, model := range map[string]string{"implement": "claude-opus-5-6", "review-behaviour": "opus", "review-standards": "opus"} {
		h.must(h.engine.SetStageModel(h.ctx, h.project, stage, executors.Executor{Runtime: "claude-code", Provider: "subscription", Model: model}))
	}
	h.documents()
	h.done("findings: 0")
	h.goTo("implement")
	for _, res := range []executors.Result{changing(1, ""), clean(), clean()} {
		res.Model = "claude-opus-5-6"
		h.send(res)
	}
	h.send(redElsewhere())
	h.continued()
	h.onward()
	h.done("")
	h.done("")
	notes, err := h.engine.Notes(h.ctx, h.last().ID)
	h.must(err)
	want := "The independent review ran on the model of the implementation: review-behaviour, review-standards."
	if !slices.Contains(notes, want) {
		t.Errorf("%q", notes)
	}
}
