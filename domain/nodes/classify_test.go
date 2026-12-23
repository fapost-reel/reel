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
	"github.com/fapost-reel/reel/domain/process/processtest"
)

// classless starts a run of a new task "a" with no class, along the routes of every class.
func (h *harness) classless(position nodes.Switch, depth process.Depth) nodes.Run {
	h.Helper()
	return h.classed(position, "", depth)
}

// writes keeps the reasons a class was written with.
type writes struct {
	tasks
	reasons *[]string
}

func (w writes) SetClass(root, id string, class process.Class, reason, digest string) error {
	*w.reasons = append(*w.reasons, string(class)+": "+reason)
	return w.tasks.SetClass(root, id, class, reason, digest)
}

func (h *harness) reasons() *[]string {
	var out []string
	h.engine.Tasks = writes{h.files, &out}
	return &out
}

func classified(class, reason string) executors.Result {
	return fronted(artifacts.Classification, "class: "+class+"\nclass_reason: "+reason)
}

// classify ends the node the newest run is at with a class.
func (h *harness) classify(class, reason string) {
	h.Helper()
	h.end(h.last().ID, classified(class, reason))
}

func (h *harness) judged(r nodes.Run) (d nodes.Decision, ok bool) {
	h.Helper()
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { d, ok, err = nodes.Judged(tx, r); return err }))
	return d, ok
}

func (h *harness) notes() string {
	h.Helper()
	notes, err := h.engine.Notes(h.ctx, h.last().ID)
	h.must(err)
	return strings.Join(notes, "\n")
}

// counted counts the events of a run of one type.
func (h *harness) counted(run, kind string) (n int) {
	h.Helper()
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) error {
		all, err := tx.RunEvents(nodes.EventFilter{Run: run, Types: []string{kind}})
		n = len(all)
		return err
	}))
	return n
}

// waitsForClass fails unless the run is the only one and waits for a person's word on the class.
func (h *harness) waitsForClass(r nodes.Run, written process.Class) {
	h.Helper()
	got := h.run(r.ID)
	if got.Status != nodes.RunWaiting || got.Need != nodes.NeedClass || got.Class != "" || len(h.runsOf("a")) != 1 || h.files["a"].Class != written {
		h.Fatalf("%s %s %q, %d runs, state %q", got.Status, got.Need, got.Class, len(h.runsOf("a")), h.files["a"].Class)
	}
	if written != "" && h.counted(r.ID, "task.class_written") != 1 {
		h.Errorf("%d events say the class was written", h.counted(r.ID, "task.class_written"))
	}
}

// AC-05.
func TestATaskWithAClassIsNotJudged(t *testing.T) {
	h := newHarness(t, nodes.Free)
	h.classed(nodes.Free, process.T1, "")
	h.expect("T1 analyze", brief)
	if _, ok := h.judged(h.last()); ok {
		t.Error("a class was judged")
	}
}

// An autopilot in either mode goes on by itself, along the route of the class found.
func TestAClasslessTaskRunsTheRouteOfItsClass(t *testing.T) {
	for _, mode := range []nodes.Switch{nodes.Stops, nodes.Free} {
		h := newHarness(t, mode)
		reasons := h.reasons()
		first := h.classless(mode, "")
		h.expect(" classify", brief)
		h.classify("T2", "it crosses components")
		h.expect("T2 analyze", brief, artifacts.Classification)
		if got := h.run(first.ID); got.Status != nodes.RunSuperseded || h.last().Previous != first.ID || h.last().Mode != got.Mode {
			t.Errorf("%s: %s, previous %q", mode, got.Status, h.last().Previous)
		}
		if h.files["a"].Class != process.T2 || !slices.Equal(*reasons, []string{"T2: it crosses components"}) {
			t.Errorf("%s: state %s, %q", mode, h.files["a"].Class, *reasons)
		}
		d, ok := h.judged(h.last())
		if !ok || d.Choice != "T2" || !slices.Equal(d.Options, []string{"T2", "T2"}) || d.Reason != "it crosses components" || d.By != journal.Autopilot {
			t.Errorf("%s: %+v", mode, d)
		}
		if said := h.notes(); said != "" {
			t.Errorf("%s: %q", mode, said)
		}
		var successor string
		var spec, task artifacts.Envelope
		h.done("")
		last := h.last()
		h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) {
			if successor, err = nodes.Successor(tx, first); err != nil {
				return err
			}
			spec, task, err = nodes.CriteriaFrom(tx, last)
			return err
		}))
		if successor != last.ID || spec.Kind != artifacts.Specification || task.Kind != artifacts.Brief {
			t.Errorf("%s: successor %q, %s and %s", mode, successor, spec.Kind, task.Kind)
		}
	}
}

// A step from no class is no raise, so the class found may still be lowered by the analysis.
func TestAClassFoundIsNoRaise(t *testing.T) {
	h := newHarness(t, nodes.Free)
	h.classless(nodes.Free, "")
	h.classify("T2", "large")
	h.done("class: T1\nclass_reason: one file after all")
	h.expect("T1 implement", brief, spec)
	if h.files["a"].Class != process.T1 || !strings.Contains(h.notes(), "lowered from T2 to T1: one file after all") {
		t.Errorf("state %s, notes %q", h.files["a"].Class, h.notes())
	}
}

// An answer with no class is a failed attempt and never the end of the run, nor the lowest class.
func TestAClassificationWithoutAClassFails(t *testing.T) {
	h := newHarness(t, nodes.Free)
	r := h.classless(nodes.Free, "")
	h.end(r.ID, fronted(artifacts.Classification, "class_reason: small"))
	h.end(r.ID, fronted(artifacts.Classification, "class: T1"))
	if got := h.run(r.ID); got.Status != nodes.RunFailed || len(h.runsOf("a")) != 1 || h.files["a"].Class != "" {
		t.Fatalf("%s, %d runs, state %q", got.Status, len(h.runsOf("a")), h.files["a"].Class)
	}
}

// The stage asks one question and no more.
func TestAClassificationAsksOneQuestion(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.classless(nodes.Off, "")
	two := ask
	two.Artifact = []byte(`{"questions":[{"id":"q1","text":"A?","options":["a"],"recommended":"a","reason":"r"},{"id":"q2","text":"B?","options":["b"],"recommended":"b","reason":"r"}]}`)
	h.end(r.ID, two)
	if got := h.run(r.ID); got.Status != nodes.RunRunning || h.node(r.ID).Output != "" || h.counted(r.ID, "attempt.failed") != 1 {
		t.Fatalf("%s %s", got.Status, got.Need)
	}
}

// The person's answer goes on to the stages that work from the brief.
func TestTheAnswerGoesOnWithTheClass(t *testing.T) {
	for _, mode := range []nodes.Switch{nodes.Off, nodes.Free} {
		h := newHarness(t, mode)
		r := h.classless(mode, "")
		h.end(r.ID, ask)
		if mode == nodes.Off {
			h.must(h.engine.Answer(h.ctx, r.ID, []artifacts.Answer{{ID: "q1", Choice: "postgres"}}))
		}
		h.classify("T1", "one component")
		if mode == nodes.Off {
			h.must(h.engine.ChooseClass(h.ctx, r.ID, process.T1))
		}
		h.expect("T1 analyze", brief, artifacts.Questions, artifacts.Answers, artifacts.Classification)
	}
}

// A manual run waits for the person's word, with the class already in the task's file.
func TestAPersonChoosesTheClassOfAManualRun(t *testing.T) {
	for _, chosen := range []process.Class{process.T1, process.T2, process.T3} {
		h := newHarness(t, nodes.Off)
		reasons := h.reasons()
		r := h.classless(nodes.Off, "")
		h.classify("T2", "it crosses components")
		h.waitsForClass(r, process.T2)
		// Nothing is there to keep, and no other word is a class with a route.
		for name, err := range map[string]error{
			"keep":    h.engine.ConfirmClass(h.ctx, r.ID, false),
			"take":    h.engine.ConfirmClass(h.ctx, r.ID, true),
			"none":    h.engine.ChooseClass(h.ctx, r.ID, ""),
			"no word": h.engine.ChooseClass(h.ctx, r.ID, "T9"),
			"T4":      h.engine.ChooseClass(h.ctx, r.ID, process.T4),
		} {
			if !refused(err) {
				t.Errorf("%s: %v", name, err)
			}
		}
		h.waitsForClass(r, process.T2)
		h.must(h.engine.ChooseClass(h.ctx, r.ID, chosen))
		if h.last().Class != chosen || h.run(r.ID).Status != nodes.RunSuperseded || h.files["a"].Class != chosen {
			t.Fatalf("%s: %s, state %s", chosen, h.last().Class, h.files["a"].Class)
		}
		why := "it crosses components"
		if chosen != process.T2 {
			why = "a person chose it; the agent judged T2: it crosses components"
		}
		if d, _ := h.judged(h.last()); d.By != journal.Person || d.Reason != why || !slices.Equal(d.Options, []string{"T2", string(chosen)}) {
			t.Errorf("%s: %+v", chosen, d)
		}
		if got := (*reasons)[len(*reasons)-1]; chosen != process.T2 && got != string(chosen)+": "+why {
			t.Errorf("%s: written with %q", chosen, got)
		}
		lowered := "The class was lowered from T2 to T1: " + why
		if said := h.notes(); (said == lowered) != (chosen == process.T1) {
			t.Errorf("%s: notes %q", chosen, said)
		}
	}
}

func TestOnlyARunWithNoClassIsGivenOne(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.classed(nodes.Off, process.T2, "")
	h.done("")
	h.done("class: T3")
	if err := h.engine.ChooseClass(h.ctx, r.ID, process.T1); !refused(err) || h.run(r.ID).Status != nodes.RunWaiting {
		t.Errorf("%v", err)
	}
}

// A class a person writes while it is judged wins over the agent's, in a manual run too.
func TestAClassSetWhileItIsJudgedWins(t *testing.T) {
	for _, mode := range []nodes.Switch{nodes.Off, nodes.Free} {
		h := newHarness(t, mode)
		r := h.classless(mode, "")
		a := h.claim(r.ID)
		f := h.files["a"]
		f.Class = process.T1
		h.files["a"] = f
		h.must(h.engine.Finish(h.ctx, a.ID, classified("T3", "large")))
		// The classification argues for the class that was overruled, so it is not handed on.
		h.expect("T1 analyze", brief)
		d, _ := h.judged(h.last())
		if d.By != journal.ExternalEdit || d.Choice != "T1" || !strings.Contains(d.Reason, "set in the task's file") || h.files["a"].Class != process.T1 {
			t.Errorf("%s: %+v, state %s", mode, d, h.files["a"].Class)
		}
	}
}

// What a person wrote into the file while the run waited is not passed over in silence.
func TestAFileChangedWhileTheRunWaitsIsNotPassedOver(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.classless(nodes.Off, "")
	h.classify("T2", "large")
	f := h.files["a"]
	f.Class = process.T3
	h.files["a"] = f
	err := h.engine.ChooseClass(h.ctx, r.ID, process.T1)
	if !refused(err) || !strings.Contains(err.Error(), "T3") || len(h.runsOf("a")) != 1 || h.files["a"].Class != process.T3 {
		t.Fatalf("%v, %d runs, state %s", err, len(h.runsOf("a")), h.files["a"].Class)
	}
	h.must(h.engine.ChooseClass(h.ctx, r.ID, process.T3))
	if h.last().Class != process.T3 || h.files["a"].Class != process.T3 {
		t.Errorf("%s, state %s", h.last().Class, h.files["a"].Class)
	}
}

// With no route for the class found nothing is worked, and the class is written all the same.
func TestAClassWithNoRouteIsWrittenAndNotWorked(t *testing.T) {
	h := newHarness(t, nodes.Free)
	r := h.classless(nodes.Free, "")
	h.classify("T4", "money moves")
	h.waitsForClass(r, process.T4)
	if h.counted(r.ID, "run.route_missing") != 1 || len(h.nodesOf(r.ID)) != 1 {
		t.Errorf("%d events, %d nodes", h.counted(r.ID, "run.route_missing"), len(h.nodesOf(r.ID)))
	}
}

// What was asked of a run that waits is asked again when its mode changes.
func TestAModeSwitchedWhileTheRunWaitsKeepsTheClass(t *testing.T) {
	h := newHarness(t, nodes.Stops)
	h.source.Proc = processtest.Process(process.T1)
	h.must(h.engine.CreateTask(h.ctx, h.project, nodes.NewTask{ID: "a", Title: "a"}))
	r, err := h.engine.StartAutopilot(h.ctx, h.project, "a", "abc", "/work/trees/a")
	h.must(err)
	h.classify("T2", "large")
	h.waitsForClass(r, process.T2)
	h.source.Proc = processtest.Classes()
	h.must(h.engine.SetRunMode(h.ctx, r.ID, nodes.AutopilotFree))
	h.expect("T2 analyze", brief, artifacts.Classification)
	if h.files["a"].Class != process.T2 || h.run(r.ID).Status != nodes.RunSuperseded {
		t.Errorf("%s, state %s", h.run(r.ID).Status, h.files["a"].Class)
	}
}

// A crash between the wait and the writing leaves the file for the recovery, which writes it once.
func TestACrashBeforeAWaitingClassIsWrittenIsMadeGood(t *testing.T) {
	h := newHarness(t, nodes.Off)
	var died bool
	var reasons []string
	h.engine.Tasks = dyingTasks{h.files, &died, &reasons}
	r := h.classless(nodes.Off, "")
	func() {
		defer func() { recover() }()
		h.classify("T2", "large")
	}()
	if !died || h.files["a"].Class != "" {
		t.Fatalf("died %v, state %q", died, h.files["a"].Class)
	}
	h.must(h.engine.Recover(h.ctx, nil))
	h.must(h.engine.Recover(h.ctx, nil))
	h.waitsForClass(r, process.T2)
	if len(reasons) != 1 {
		t.Errorf("written %d times", len(reasons))
	}
}

// The depth of a task goes on to the run that follows the classification.
func TestTheDepthOfAClasslessTaskIsKept(t *testing.T) {
	for depth, stage := range map[process.Depth]string{
		process.Hotfix: "T2 hotfix analyze", process.Lean: "T2 lean analyze",
	} {
		h := newHarness(t, nodes.Free)
		h.classless(nodes.Free, depth)
		h.classify("T2", "large")
		h.expect(stage)
	}
	// The person's own setting counts as the task's.
	h := newHarness(t, nodes.Free)
	h.must(h.engine.SetDepth(h.ctx, h.project, process.Lean))
	h.classless(nodes.Free, "")
	h.classify("T2", "large")
	h.expect("T2 lean analyze")
}

// Nor is it after a person chose another class; what was asked and answered still goes.
func TestAnOverruledClassificationIsNotHandedOn(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.classless(nodes.Off, "")
	h.end(r.ID, ask)
	h.must(h.engine.Answer(h.ctx, r.ID, []artifacts.Answer{{ID: "q1", Choice: "postgres"}}))
	h.classify("T2", "it crosses components")
	h.must(h.engine.ChooseClass(h.ctx, r.ID, process.T1))
	h.expect("T1 analyze", brief, artifacts.Questions, artifacts.Answers)
}

// edit is a person's hand on the task's file: Jig ends a hotfix with a class of T3 or T4.
func (h *harness) edit(classes ...process.Class) {
	f := h.files["a"]
	for _, class := range classes {
		f.Class = class
		if class >= process.T3 {
			f.Depth = process.Full
		}
	}
	h.files["a"] = f
}

// full fails unless the newest run is along the whole route, with its plan and its reviews.
func (h *harness) full() {
	h.Helper()
	route := h.last().Route
	writes := func(kind artifacts.Kind) bool {
		return slices.ContainsFunc(route.Stages, func(s process.Stage) bool { return s.Output == kind })
	}
	if route.Depth == process.Hotfix || !writes(artifacts.Plan) || !writes(artifacts.Review) || h.files["a"].Depth == process.Hotfix {
		h.Errorf("a run of depth %q, a task of depth %q, stages %v", route.Depth, h.files["a"].Depth, route.Stages)
	}
}

// A class of T3 or T4 ends a hotfix in the task's file, and no run that follows is one.
func TestAHotfixJudgedTooHighIsNoHotfix(t *testing.T) {
	for _, mode := range []nodes.Switch{nodes.Off, nodes.Stops} {
		h := newHarness(t, mode)
		r := h.classless(mode, process.Hotfix)
		h.classify("T4", "money moves")
		h.waitsForClass(r, process.T4)
		h.must(h.engine.ChooseClass(h.ctx, r.ID, process.T2))
		h.expect("T2 analyze", brief)
		h.full()
	}
}

// Below T3 the hotfix stands.
func TestAHotfixJudgedLowStaysOne(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.classless(nodes.Off, process.Hotfix)
	h.classify("T1", "one component")
	h.must(h.engine.ChooseClass(h.ctx, r.ID, process.T1))
	h.expect("T1 hotfix analyze", brief, artifacts.Classification)
}

// The file a person took to T3 and back while the class was judged holds a hotfix no longer.
func TestAHotfixEndedWhileItWasJudged(t *testing.T) {
	for _, mode := range []nodes.Switch{nodes.Off, nodes.Free} {
		h := newHarness(t, mode)
		r := h.classless(mode, process.Hotfix)
		a := h.claim(r.ID)
		h.edit(process.T3, process.T2)
		h.must(h.engine.Finish(h.ctx, a.ID, classified("T2", "large")))
		h.expect("T2 analyze", brief, artifacts.Classification)
		h.full()
	}
}

// Nor does the run a change of mode starts, when the file ended the hotfix while the run waited.
func TestAHotfixEndedWhileItWaited(t *testing.T) {
	h := newHarness(t, nodes.Stops)
	h.source.Proc = processtest.Process(process.T1)
	h.must(h.engine.CreateTask(h.ctx, h.project, nodes.NewTask{ID: "a", Title: "a", Depth: process.Hotfix}))
	r, err := h.engine.StartAutopilot(h.ctx, h.project, "a", "abc", "/work/trees/a")
	h.must(err)
	h.classify("T2", "large")
	h.waitsForClass(r, process.T2)
	h.edit(process.T3, process.T2)
	h.source.Proc = processtest.Classes()
	h.must(h.engine.SetRunMode(h.ctx, r.ID, nodes.AutopilotFree))
	h.expect("T2 analyze", brief, artifacts.Classification)
	h.full()
}
