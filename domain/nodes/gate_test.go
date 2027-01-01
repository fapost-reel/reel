package nodes_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/nodes/nodestest"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

const asked = "# Design\n\nThe shape.\n\n## Gate questions\n\n### Which store?\nBoth work.\n- sqlite\n- files\nRecommended: sqlite\n\n" +
	"### A page?\nRecommended: yes\n"

func designed(text string) executors.Result {
	res := output(artifacts.Design)
	res.Artifact = []byte(text)
	return res
}

// gated starts a run of a new T3 task "a" along the gated route and leads it to its design.
func (h *harness) gated(position nodes.Switch) (nodes.Run, *nodestest.Tasks) {
	h.Helper()
	files := &nodestest.Tasks{}
	h.engine.Tasks, h.source.Proc = files, processtest.Gated()
	h.must(h.engine.CreateTask(h.ctx, h.project, nodes.NewTask{ID: "a", Title: "a", Class: process.T3}))
	var r nodes.Run
	var err error
	if position == nodes.Off {
		r, err = h.engine.StartManual(h.ctx, h.project, "a", "abc")
	} else {
		r, err = h.engine.StartAutopilot(h.ctx, h.project, "a", "abc", "/work/trees/a")
	}
	h.must(err)
	h.done("")
	h.goTo("design")
	return r, files
}

// atTheGate leads a run past the check of its design, which finds nothing.
func (h *harness) atTheGate(position nodes.Switch, design string) (nodes.Run, *nodestest.Tasks) {
	h.Helper()
	r, files := h.gated(position)
	h.send(designed(design))
	h.goTo("plan-check")
	h.done("findings: 0")
	return r, files
}

// throughGate leads a run without stops from its first stage to the change of the gated route.
func (h *harness) throughGate() {
	h.Helper()
	h.done("")
	h.done("")
	h.done("findings: 0")
	h.goTo("implement")
}

// onward gives a ready autopilot run its slot.
func (h *harness) onward() {
	h.Helper()
	if h.last().Status == nodes.RunReady {
		h.must(h.activate())
	}
}

// shown is the gate of the newest run, the text of it and its digest.
func (h *harness) shown() (nodes.Gate, string, string) {
	h.Helper()
	var g nodes.Gate
	id := h.last().ID
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { g, err = nodes.GateOf(tx, id); return err }))
	text, err := g.Text(h.ctx, h.engine.Content)
	h.must(err)
	return g, string(text), artifacts.Digest(text)
}

func (h *harness) approve() {
	h.Helper()
	_, _, digest := h.shown()
	h.must(h.engine.ApproveDesign(h.ctx, h.last().ID, digest))
	h.onward()
}

func (h *harness) answerGate(remark string, choices ...artifacts.Answer) {
	h.Helper()
	_, _, digest := h.shown()
	h.must(h.engine.AnswerDesign(h.ctx, h.last().ID, digest, choices, remark))
	h.onward()
}

func (h *harness) waitsAtTheGate() {
	h.Helper()
	if r := h.last(); r.Status != nodes.RunWaiting || r.Need != nodes.NeedGate {
		h.Fatalf("the run is %s %s at %s", r.Status, r.Need, h.stage())
	}
	if slices.ContainsFunc(h.nodesOf(h.last().ID), func(n nodes.Node) bool { return n.Stage == "implement" }) {
		h.Fatal("implement has a node at the gate")
	}
}

func (h *harness) gateDecisions() (list []nodes.Decision) {
	h.Helper()
	for _, d := range h.decisions(h.last().ID) {
		if d.Kind == "gate" {
			list = append(list, d)
		}
	}
	return list
}

// takeBack writes a later word at the gate past the engine, so that no approval holds.
func (h *harness) takeBack() {
	h.Helper()
	r := h.last()
	h.must(h.store.Write(h.ctx, func(tx nodes.Tx) error {
		return tx.AppendDecision(nodes.Decision{Scope: journal.Scope{Project: r.Project, Task: r.Task, Run: r.ID},
			Kind: "gate", Choice: "answered", Reason: strings.Repeat("0", 64), By: journal.Person})
	}))
}

func TestWithStopsReelWaits(t *testing.T) {
	for _, mode := range []nodes.Switch{nodes.Off, nodes.Stops} {
		h := newHarness(t, mode)
		h.atTheGate(mode, asked)
		h.waitsAtTheGate()
		g, text, digest := h.shown()
		if !strings.HasPrefix(text, asked) || g.Standing(digest) != nodes.GateWaiting || h.reason("gate.opened") != digest {
			t.Errorf("%s: %q", mode, text)
		}
		if h.projectNow().Failures != 0 || len(h.gateDecisions()) != 0 {
			t.Errorf("%s: the gate counts", mode)
		}
		if _, err := h.engine.Content.Get(h.ctx, digest); err != nil {
			t.Errorf("%s: the text is not kept: %v", mode, err)
		}
	}
}

func TestAnApprovalGoesOn(t *testing.T) {
	for _, mode := range []nodes.Switch{nodes.Off, nodes.Stops} {
		h := newHarness(t, mode)
		h.atTheGate(mode, asked)
		_, _, digest := h.shown()
		h.approve()
		h.goTo("implement")
		h.expect("T3 implement", brief, artifacts.Design)
		d := h.gateDecisions()[0]
		if d.Choice != "approved" || d.By != journal.Person || d.Reason != digest {
			t.Errorf("%+v", d)
		}
		g, _, now := h.shown()
		if g.Standing(now) != nodes.GateApproved {
			t.Errorf("%s", g.Standing(now))
		}
		if _, files := h.engine.Tasks.(*nodestest.Tasks); !files {
			t.Fatal("no fake")
		}
	}
}

func TestWithoutStopsReelApprovesAndSaysSo(t *testing.T) {
	h := newHarness(t, nodes.Free)
	r, files := h.gated(nodes.Free)
	h.send(designed(asked))
	h.done("findings: 2")
	h.goTo("design")
	h.send(designed(asked + "\n## Design check\n\n- 1 | changed | the store\n- 2 | rejected | not so\n"))
	h.goTo("implement")
	d := h.gateDecisions()
	if len(d) != 1 || d[0].By != journal.Autopilot || d[0].Choice != "approved" || !strings.Contains(d[0].Reason, " ") {
		t.Fatalf("%+v", d)
	}
	var answers, rejected []string
	for _, d := range h.decisions(r.ID) {
		switch d.Kind {
		case "answer":
			answers = append(answers, d.Question+"="+d.Choice)
		case "design_check":
			rejected = append(rejected, d.Choice+" "+d.Reason)
		}
	}
	if !slices.Equal(answers, []string{"Which store?=sqlite", "A page?=yes"}) || !slices.Equal(rejected, []string{"rejected not so"}) {
		t.Errorf("%q %q", answers, rejected)
	}
	if h.projectNow().Failures != 0 || h.reason("gate.opened") == "" {
		t.Error("the gate counts, or it was never opened")
	}
	if _, _, decision, by := files.Gate("a"); decision != "approved" || by != "agent" {
		t.Errorf("the files say %s by %s", decision, by)
	}
}

// A run switched to go without stops while it waits is approved by Reel.
func TestAGateIsApprovedWhenTheRunStopsWaiting(t *testing.T) {
	h := newHarness(t, nodes.Stops)
	r, _ := h.atTheGate(nodes.Stops, asked)
	h.must(h.engine.SetRunMode(h.ctx, r.ID, nodes.AutopilotFree))
	h.goTo("implement")
	if d := h.gateDecisions(); len(d) != 1 || d[0].By != journal.Autopilot {
		t.Errorf("%+v", d)
	}
}

func TestAnAnswerIsNoApproval(t *testing.T) {
	h := newHarness(t, nodes.Stops)
	r, files := h.atTheGate(nodes.Stops, asked)
	_, _, digest := h.shown()
	// Every recommendation is taken, and it is still no yes.
	h.answerGate("Keep it\nsmall.", artifacts.Answer{ID: "Which store?", Choice: "sqlite"}, artifacts.Answer{ID: "A page?", Choice: "yes"})
	h.goTo("design")
	d := h.gateDecisions()
	if len(d) != 1 || d[0].Choice != "answered" || d[0].By != journal.Person || !strings.HasPrefix(d[0].Reason, digest+" ") ||
		strings.Contains(d[0].Reason, "\n") || !strings.Contains(d[0].Reason, "Keep it small.") {
		t.Fatalf("%+v", d)
	}
	h.expect("T3 design", brief, artifacts.Discovery, artifacts.Design, artifacts.Answers)
	got := h.given(artifacts.Answers)
	answers, err := artifacts.ParseAnswers([]byte(got[0]))
	if err != nil || len(answers) != 3 || answers[2].ID != "remark" || answers[2].Choice != "Keep it\nsmall." {
		t.Fatal(answers, err)
	}
	g, _, now := h.shown()
	if g.Standing(now) != nodes.GateAnswered || g.Answered != digest {
		t.Errorf("%s %s", g.Standing(now), g.Answered)
	}
	if _, lines, decision, _ := files.Gate("a"); decision != "answered" || len(lines) != 1 {
		t.Errorf("%s %q", decision, lines)
	}
	// The reworked design goes to the gate again, without another reader, and keeps earlier words.
	h.send(designed(asked + "\nReworked.\n"))
	h.waitsAtTheGate()
	h.answerGate("Once more.")
	h.expect("T3 design", brief, artifacts.Discovery, artifacts.Answers, artifacts.Design, artifacts.Answers)
	h.send(designed(asked))
	h.waitsAtTheGate()
	if checks := len(slices.DeleteFunc(h.nodesOf(r.ID), func(n nodes.Node) bool { return n.Stage != "plan-check" })); checks != 1 {
		t.Errorf("%d checks", checks)
	}
	h.approve()
	h.goTo("implement")
}

func TestADesignWithoutQuestionsIsSentBackWithARemark(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.atTheGate(nodes.Off, "# D\n\n## Gate questions\n\nNone.\n")
	h.answerGate("Smaller.")
	h.goTo("design")
}

func TestTheCheckIsReadOnceAndStaysAfterAnAnswer(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r, _ := h.gated(nodes.Off)
	h.send(designed(asked))
	h.done("findings: 1")
	h.expect("T3 design", brief, artifacts.Discovery, artifacts.Design, report)
	// A design that does not settle each finding is no design.
	h.refusedReport(designed(asked))
	h.send(designed(asked + "\n## Design check\n- 1 | changed | x\n"))
	h.waitsAtTheGate()
	_, text, _ := h.shown()
	if !strings.Contains(text, "- 1 | changed | x\n") || !strings.Contains(text, "findings: 1") {
		t.Errorf("%q", text)
	}
	h.answerGate("Again.")
	h.refusedReport(designed(asked))
	h.send(designed(asked + "\n## Design check\n- 1 | changed | y\n"))
	h.waitsAtTheGate()
	if _, text, _ := h.shown(); !strings.Contains(text, "findings: 1") {
		t.Errorf("the report is gone: %q", text)
	}
	if checks := len(slices.DeleteFunc(h.nodesOf(r.ID), func(n nodes.Node) bool { return n.Stage != "plan-check" })); checks != 1 {
		t.Errorf("%d checks", checks)
	}
}

func TestAGateSaysThatNobodyReadTheDesign(t *testing.T) {
	h := newHarness(t, nodes.Stops)
	h.gated(nodes.Stops)
	h.send(designed(asked))
	h.send(failure(executors.Crash))
	h.send(failure(executors.Crash))
	h.waitsAtTheGate()
	g, text, _ := h.shown()
	if g.Unread == "" || !strings.Contains(text, "## Design check") || !strings.Contains(text, g.Unread) {
		t.Errorf("%q %q", g.Unread, text)
	}
	h.approve()
	notes, err := h.engine.Notes(h.ctx, h.last().ID)
	h.must(err)
	if len(notes) != 1 || !strings.HasPrefix(notes[0], "The design was not checked: ") {
		t.Errorf("%q", notes)
	}
}

func TestOnlyARunAtItsGateIsDecided(t *testing.T) {
	h := newHarness(t, nodes.Stops)
	r, _ := h.gated(nodes.Stops)
	digest := strings.Repeat("0", 64)
	for _, run := range []string{r.ID, "no such run"} {
		if h.engine.ApproveDesign(h.ctx, run, digest) == nil || h.engine.AnswerDesign(h.ctx, run, digest, nil, "x") == nil {
			t.Errorf("%s was decided", run)
		}
	}
	if len(h.gateDecisions()) != 0 {
		t.Error("a decision was written")
	}
}

func TestARefusedDecisionWritesNothing(t *testing.T) {
	h := newHarness(t, nodes.Stops)
	r, _ := h.atTheGate(nodes.Stops, asked)
	_, _, digest := h.shown()
	events := len(h.events())
	for name, err := range map[string]error{
		"another digest":    h.engine.ApproveDesign(h.ctx, r.ID, strings.Repeat("0", 64)),
		"no answer":         h.engine.AnswerDesign(h.ctx, r.ID, digest, nil, "  \n"),
		"another question":  h.engine.AnswerDesign(h.ctx, r.ID, digest, []artifacts.Answer{{ID: "What?", Choice: "x"}}, ""),
		"the remark's name": h.engine.AnswerDesign(h.ctx, r.ID, digest, []artifacts.Answer{{ID: "remark", Choice: "x"}}, "y"),
		"twice":             h.engine.AnswerDesign(h.ctx, r.ID, digest, []artifacts.Answer{{ID: "A page?", Choice: "x"}, {ID: "A page?", Choice: "y"}}, ""),
		"a secret":          h.engine.AnswerDesign(h.ctx, r.ID, digest, nil, "use ghp_"+strings.Repeat("a1B2", 9)),
	} {
		if !refused(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(h.events()) != events {
		t.Error("something was written")
	}
	h.waitsAtTheGate()
	// A cancel on the way stands.
	h.must(h.engine.Cancel(h.ctx, r.ID, "enough"))
	if err := h.engine.ApproveDesign(h.ctx, r.ID, digest); !refused(err) {
		t.Error(err)
	}
}

func TestAStaleTextIsNotApproved(t *testing.T) {
	h := newHarness(t, nodes.Stops)
	r, _ := h.atTheGate(nodes.Stops, asked)
	_, _, old := h.shown()
	h.answerGate("Again.")
	h.send(designed(asked + "\nReworked.\n"))
	h.waitsAtTheGate()
	if err := h.engine.ApproveDesign(h.ctx, r.ID, old); !refused(err) {
		t.Fatal(err)
	}
	h.approve()
	// The second press finds no gate.
	_, _, digest := h.shown()
	if err := h.engine.ApproveDesign(h.ctx, r.ID, digest); !refused(err) {
		t.Error(err)
	}
}

func TestAnApprovedDesignTakesNoAnswer(t *testing.T) {
	h := newHarness(t, nodes.Stops)
	r, _ := h.atTheGate(nodes.Stops, asked)
	_, _, digest := h.shown()
	h.approve()
	if err := h.engine.AnswerDesign(h.ctx, r.ID, digest, nil, "Late."); !refused(err) {
		t.Error(err)
	}
}

// Every way a node of a stage that writes a change is made asks for the yes.
func TestNoChangeIsStartedWithoutAYesToTheText(t *testing.T) {
	implement := func(t *testing.T) *harness {
		h := newHarness(t, nodes.Off)
		h.atTheGate(nodes.Off, asked)
		h.approve()
		h.goTo("implement")
		return h
	}
	count := func(h *harness) int { return len(h.nodesOf(h.last().ID)) }
	t.Run("answer", func(t *testing.T) {
		h := implement(t)
		h.send(ask)
		h.takeBack()
		before := count(h)
		if err := h.engine.Answer(h.ctx, h.last().ID, []artifacts.Answer{{ID: "q1", Choice: "sqlite"}}); !refused(err) || count(h) != before {
			t.Error(err)
		}
	})
	t.Run("repeat", func(t *testing.T) {
		h := implement(t)
		h.send(failure(executors.Crash))
		h.send(failure(executors.Crash))
		h.takeBack()
		before := count(h)
		if err := h.engine.Repeat(h.ctx, h.last().ID); !refused(err) || count(h) != before {
			t.Error(err)
		}
	})
	t.Run("repair", func(t *testing.T) {
		h := implement(t)
		h.send(changing(1, ""))
		h.goTo("architecture-review")
		h.takeBack()
		before := count(h)
		a := h.claim(h.last().ID)
		if err := h.engine.Finish(h.ctx, a.ID, reviewed([]string{p1})); !refused(err) || count(h) != before {
			t.Error(err)
		}
	})
	t.Run("rework", func(t *testing.T) {
		h := implement(t)
		h.send(changing(1, ""))
		h.send(clean())
		h.goTo("verify")
		h.done("result: failed")
		h.takeBack()
		before := count(h)
		if err := h.engine.Rework(h.ctx, h.last().ID, ""); !refused(err) || count(h) != before {
			t.Error(err)
		}
	})
	// And with the yes each of them goes on, and keeps it.
	t.Run("with a yes", func(t *testing.T) {
		h := implement(t)
		h.send(ask)
		h.must(h.engine.Answer(h.ctx, h.last().ID, []artifacts.Answer{{ID: "q1", Choice: "sqlite"}}))
		h.send(changing(1, ""))
		h.send(reviewed([]string{p1}))
		h.goTo("implement")
		h.send(changing(2, ""))
		h.goTo("re-review")
	})
}

func TestANewDesignGoesBackToTheGate(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.source.Proc = processtest.Gated()
	proc := h.source.Proc
	route := proc.Routes[process.T3]
	// A project's route with a second design after the first change.
	second, more := route.Stages[1], route.Stages[3]
	second.Name, more.Name = "design-again", "implement-again"
	route.Stages = []process.Stage{route.Stages[0], route.Stages[1], route.Stages[3], second, more}
	route.ReReview = process.Stage{}
	proc.Routes[process.T3] = route
	h.engine.Tasks = &nodestest.Tasks{}
	h.must(h.engine.CreateTask(h.ctx, h.project, nodes.NewTask{ID: "a", Title: "a", Class: process.T3}))
	_, err := h.engine.StartManual(h.ctx, h.project, "a", "abc")
	h.must(err)
	h.done("")
	h.send(designed(asked))
	h.approve()
	h.send(changing(1, ""))
	h.goTo("design-again")
	h.send(designed(asked + "\nMore.\n"))
	if r := h.last(); r.Need != nodes.NeedGate {
		t.Fatalf("%s %s at %s", r.Status, r.Need, h.stage())
	}
	g, _, now := h.shown()
	if g.Standing(now) != nodes.GateChanged {
		t.Errorf("%s", g.Standing(now))
	}
	h.approve()
	h.goTo("implement-again")
}

func TestTheStandingOfAGate(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.gated(nodes.Off)
	g, _, now := h.shown()
	if g.Standing(now) != nodes.GateNone {
		t.Errorf("%s", g.Standing(now))
	}
}

func TestTheNotesNameAnApprovalWithoutAPerson(t *testing.T) {
	h := newHarness(t, nodes.Free)
	h.gated(nodes.Free)
	h.send(designed(asked))
	h.done("findings: 1")
	h.send(designed(asked + "\n## Design check\n- 1 | rejected | not so\n"))
	h.goTo("implement")
	notes, err := h.engine.Notes(h.ctx, h.last().ID)
	h.must(err)
	want := "The design was approved by Reel, not by a person: 2 recommendations taken, 1 finding of its check rejected."
	if !slices.Equal(notes, []string{want}) {
		t.Errorf("%q", notes)
	}
}

// A run of T2 that turns out to be T3 writes a design and not the plan it has, and reads it.
func TestARaisedT2WritesADesign(t *testing.T) {
	h := newHarness(t, nodes.Free)
	h.source.Proc = processtest.Gated()
	h.must(h.engine.CreateTask(h.ctx, h.project, nodes.NewTask{ID: "a", Title: "a", Class: process.T2}))
	_, err := h.engine.StartAutopilot(h.ctx, h.project, "a", "abc", "/work/trees/a")
	h.must(err)
	// What was analysed and planned is read beside, for it holds the person's answers. The class it
	// names was the task's own then.
	h.done("class: T2")
	h.done("")
	h.end(h.last().ID, failure(executors.Crash))
	h.end(h.last().ID, failure(executors.Crash))
	h.done("class: T3")
	h.expect("T3 discover", brief, artifacts.Specification, artifacts.Plan, artifacts.Change)
	h.done("")
	h.expect("T3 design", brief, artifacts.Discovery)
	h.send(designed(asked))
	h.expect("T3 plan-check", brief, artifacts.Discovery, artifacts.Design)
	h.done("findings: 0")
	notes, err := h.engine.Notes(h.ctx, h.last().ID)
	h.must(err)
	if strings.Contains(strings.Join(notes, "\n"), "was not checked") {
		t.Errorf("the plan nobody works from is told of: %q", notes)
	}
}

func TestADesignMayAskForAnotherClass(t *testing.T) {
	h := newHarness(t, nodes.Stops)
	r, _ := h.gated(nodes.Stops)
	h.send(designed("---\nclass: T2\nclass_reason: one file\n---\n" + asked))
	if got := h.last(); got.Need != nodes.NeedClass {
		t.Fatalf("%s %s", got.Status, got.Need)
	}
	// Declined, the design is read and waits at its gate.
	h.must(h.engine.ConfirmClass(h.ctx, r.ID, false))
	h.onward()
	h.goTo("plan-check")
	h.done("findings: 0")
	h.waitsAtTheGate()
}

func TestAT3WithoutADesignIsNotStarted(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.source.Proc = processtest.Classes()
	h.must(h.engine.CreateTask(h.ctx, h.project, nodes.NewTask{ID: "a", Title: "a", Class: process.T3}))
	if _, err := h.engine.StartManual(h.ctx, h.project, "a", "abc"); !refused(err) || !strings.Contains(err.Error(), "design") {
		t.Fatal(err)
	}
	// Nor is a class raised to it along that route.
	h.task("b")
	r, err := h.engine.StartManual(h.ctx, h.project, "b", "abc")
	h.must(err)
	h.end(r.ID, fronted(artifacts.Specification, "class: T3"))
	if err := h.engine.ConfirmClass(h.ctx, r.ID, true); !refused(err) || !strings.Contains(err.Error(), "design") {
		t.Error(err)
	}
}

type dying struct{ *nodestest.Tasks }

func (dying) SetGate(string, string, nodes.GateRecord) error { panic("the daemon died") }

// A crash between the decision and Jig's files is mended at the next start.
func TestRecoveryWritesTheGateAgain(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r, files := h.atTheGate(nodes.Off, asked)
	_, _, digest := h.shown()
	h.engine.Tasks = dying{files}
	func() {
		defer func() { _ = recover() }()
		_ = h.engine.ApproveDesign(h.ctx, r.ID, digest)
	}()
	if _, _, decision, _ := files.Gate("a"); decision != "" {
		t.Fatal("written")
	}
	h.engine.Tasks = files
	h.must(h.engine.Recover(h.ctx, nil))
	if _, _, decision, by := files.Gate("a"); decision != "approved" || by != "human" {
		t.Errorf("%s by %s", decision, by)
	}
	events := len(h.events())
	h.must(h.engine.Recover(h.ctx, nil))
	if len(h.events()) != events {
		t.Error("it was written twice")
	}
}

func TestAForeignDesignStandsAndIsSaid(t *testing.T) {
	h := newHarness(t, nodes.Off)
	_, files := h.gated(nodes.Off)
	files.SetDesign("a", []byte("# Mine\n"))
	h.send(designed(asked))
	h.done("findings: 0")
	h.waitsAtTheGate()
	design, _, _, _ := files.Gate("a")
	if string(design) != "# Mine\n" || h.reason("task.gate_not_written") == "" {
		t.Errorf("%q", design)
	}
}

// A raise that leads to a route nobody may start says why, not that the route cannot be read.
func TestARaiseToARouteThatCannotStartSaysWhy(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.source.Proc = processtest.Classes()
	h.engine.Tasks = &nodestest.Tasks{}
	h.must(h.engine.CreateTask(h.ctx, h.project, nodes.NewTask{ID: "a", Title: "a", Class: process.T2}))
	r, err := h.engine.StartManual(h.ctx, h.project, "a", "abc")
	h.must(err)
	h.done("class: T3\nclass_reason: a new boundary")
	err = h.engine.ConfirmClass(h.ctx, r.ID, true)
	if err == nil || !strings.HasPrefix(err.Error(), "refused: no run can start along the route of T3: the route of T3 writes a change") ||
		strings.Contains(err.Error(), "cannot be read") || strings.Contains(err.Error(), "process:") {
		t.Errorf("%v", err)
	}
}

// A text that is gone from the disk is a file that cannot be written, not an error: the yes stands,
// and a restart leads the other runs.
func TestAGateWhoseTextIsGoneStopsNoRecovery(t *testing.T) {
	h := newHarness(t, nodes.Stops)
	h.atTheGate(nodes.Stops, asked)
	_, _, digest := h.shown()
	delete(h.engine.Content.(contents), digest)
	if err := h.engine.ApproveDesign(h.ctx, h.last().ID, digest); err != nil {
		t.Errorf("the yes that was recorded is told as an error: %v", err)
	}
	if h.counted(h.last().ID, "task.gate_not_written") != 1 {
		t.Error("nothing says that the gate was not written")
	}
	if err := h.engine.Recover(h.ctx, nil); err != nil {
		t.Errorf("the recovery fails: %v", err)
	}
}

// A project's route may have no reader of the design, or give it another input: the gate says so.
func TestADesignNoStageReadsIsSaidToBeUnread(t *testing.T) {
	h := newHarness(t, nodes.Stops)
	files := &nodestest.Tasks{}
	proc := processtest.Gated()
	route := proc.Routes[process.T3]
	route.Stages = slices.Clone(route.Stages)
	_, at := route.Stage("plan-check")
	route.Stages[at].Inputs = []artifacts.Kind{artifacts.Brief}
	proc.Routes[process.T3] = route
	h.engine.Tasks, h.source.Proc = files, proc
	h.must(h.engine.CreateTask(h.ctx, h.project, nodes.NewTask{ID: "a", Title: "a", Class: process.T3}))
	_, err := h.engine.StartAutopilot(h.ctx, h.project, "a", "abc", "/work/trees/a")
	h.must(err)
	h.done("")
	h.send(designed(asked))
	h.done("findings: 0")
	h.waitsAtTheGate()
	if _, text, _ := h.shown(); !strings.Contains(text, "The design was not read by a second agent") {
		t.Errorf("%s", text)
	}
	notes, err := h.engine.Notes(h.ctx, h.last().ID)
	h.must(err)
	if !strings.Contains(strings.Join(notes, "\n"), "The design was not checked") {
		t.Errorf("%q", notes)
	}
}

// A yes goes with a run continued on a newer base, and not on to a run of another class after it.
func TestAContinuedRunKeepsTheYesAndARaisedClassDoesNot(t *testing.T) {
	h := newHarness(t, nodes.Free)
	h.gated(nodes.Free)
	h.source.Proc = processtest.Critical()
	h.done("")
	h.done("findings: 0")
	h.goTo("implement")
	h.send(changing(1, ""))
	h.send(clean())
	h.send(redElsewhere())
	h.continued()
	h.onward()
	if g, _, digest := h.shown(); g.Standing(digest) != nodes.GateApproved {
		t.Fatalf("the continued run stands %v", g.Standing(digest))
	}
	h.send(ownRed())
	h.goTo("implement")
	h.send(changing(2, "---\nclass: T4\nclass_reason: it moves money\n---\n"))
	if r := h.last(); r.Class != process.T4 {
		t.Fatalf("the run is %s", r.Class)
	}
	if g, _, _ := h.shown(); g.Design.ID != "" || len(h.gateDecisions()) != 0 {
		t.Errorf("the raised run has the design of the continued one: %+v", g)
	}
}
