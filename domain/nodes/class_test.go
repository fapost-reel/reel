package nodes_test

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

// classed starts a run of a new task "a" of the class and depth, along the routes of every class.
// With the switch off a person starts it.
func (h *harness) classed(position nodes.Switch, class process.Class, depth process.Depth) nodes.Run {
	h.Helper()
	h.source.Proc = processtest.Gated()
	if h.older {
		withoutRepairs(h.source.Proc)
	}
	h.must(h.engine.CreateTask(h.ctx, h.project, nodes.NewTask{ID: "a", Title: "a", Class: class, Depth: depth}))
	start := func() (nodes.Run, error) {
		return h.engine.StartAutopilot(h.ctx, h.project, "a", "abc", "/work/trees/a")
	}
	if position == nodes.Off {
		start = func() (nodes.Run, error) { return h.engine.StartManual(h.ctx, h.project, "a", "abc") }
	}
	r, err := start()
	h.must(err)
	return r
}

// withoutRepairs takes the reader of a repair out of every route.
func withoutRepairs(p process.Process) {
	for _, routes := range append([]process.Routes{p.Routes}, slices.Collect(maps.Values(p.Depths))...) {
		for class, route := range routes {
			route.ReReview = process.Stage{}
			routes[class] = route
		}
	}
}

// last is the newest run of task "a".
func (h *harness) last() nodes.Run {
	h.Helper()
	list := h.runsOf("a")
	return list[len(list)-1]
}

// done ends the node the newest run is at with its stage's output, which has the front matter.
func (h *harness) done(front string) {
	h.Helper()
	r := h.last()
	stage, _ := r.Route.Stage(h.node(r.ID).Stage)
	h.end(r.ID, fronted(stage.Output, front))
}

func fronted(kind artifacts.Kind, front string) executors.Result {
	res := output(kind)
	if front == "" {
		return res
	}
	if kind == artifacts.Verification && front == "result: failed" {
		front += "\njudged: 1"
	}
	body := "---\n" + front + "\n---\n# " + string(kind) + "\n"
	if kind == artifacts.Verification && strings.HasPrefix(front, "result: failed") {
		body += aFault
	}
	res.Artifact = []byte(body)
	if kind == artifacts.Change || kind == artifacts.Knowledge {
		hash := strings.Repeat("0", 40)
		res.Artifact, _ = artifacts.EncodeChange(artifacts.ChangeContent{Summary: body, Base: hash, Tree: hash, Patch: "p"})
	}
	return res
}

// reads are the kinds the newest run's node is given.
func (h *harness) reads() (kinds []artifacts.Kind) {
	h.Helper()
	for _, id := range h.node(h.last().ID).Inputs {
		h.must(h.store.Read(h.ctx, func(tx nodes.Tx) error {
			a, err := tx.Artifact(id)
			kinds = append(kinds, a.Kind)
			return err
		}))
	}
	return kinds
}

// at says where the newest run is: its class, depth and stage.
func (h *harness) at() string {
	h.Helper()
	r := h.last()
	return strings.TrimSpace(string(r.Class)+" "+string(r.Route.Depth)) + " " + h.node(r.ID).Stage
}

func (h *harness) expect(where string, kinds ...artifacts.Kind) {
	h.Helper()
	if got := h.at(); got != where || kinds != nil && !slices.Equal(h.reads(), kinds) {
		h.Fatalf("at %s with %v, want %s with %v (run %s %s)", got, h.reads(), where, kinds, h.last().Status, h.last().Need)
	}
}

const (
	brief   = artifacts.Brief
	spec    = artifacts.Specification
	plan    = artifacts.Plan
	report  = artifacts.PlanCheck
	changed = artifacts.Change
)

// A raised class does not repeat what is done: the new route starts at the first stage whose result
// is not at hand.
func TestARaisedClassStartsAtTheFirstMissingStage(t *testing.T) {
	h := newHarness(t, nodes.Free)
	h.classed(nodes.Free, process.T1, "")
	h.done("class: T2")
	h.expect("T2 plan", brief, spec)
	if first := h.runsOf("a")[0]; first.Status != nodes.RunSuperseded || h.last().Previous != first.ID {
		t.Fatalf("%s, previous %q", first.Status, h.last().Previous)
	}
	h.done("")
	h.expect("T2 plan-check", brief, spec, plan)
	h.done("findings: 0")
	h.expect("T2 implement", brief, spec, plan)
}

// Raised after the code, the plan is still missing; the change that asked stands beside, and the
// code is written again against the plan.
func TestAClassRaisedByTheChangePlansFirst(t *testing.T) {
	h := newHarness(t, nodes.Free)
	h.classed(nodes.Free, process.T1, "")
	h.done("")
	h.done("class: T2")
	h.expect("T2 plan", brief, spec, changed)
	h.done("")
	h.done("findings: 0")
	h.expect("T2 implement", brief, spec, plan)
}

func TestARaisedT0StartsAtTheAnalysis(t *testing.T) {
	h := newHarness(t, nodes.Free)
	h.classed(nodes.Free, process.T0, "")
	h.done("class: T1")
	h.expect("T1 analyze", brief, changed)
}

// The specification of a lean T1 is a few lines, and a lean T2 keeps its plan inside the analysis.
func TestALeanT1RaisedToT2AnalysesAgain(t *testing.T) {
	h := newHarness(t, nodes.Free)
	h.classed(nodes.Free, process.T1, process.Lean)
	h.expect("T1 lean analyze")
	h.done("class: T2")
	h.expect("T2 lean analyze", brief, spec)
	h.done("")
	h.expect("T2 lean implement", brief, spec)
}

func TestARaisedHotfixRunsInFull(t *testing.T) {
	h := newHarness(t, nodes.Free)
	h.classed(nodes.Free, process.T2, process.Hotfix)
	h.done("class: T3")
	h.expect("T3 discover")
	if got := h.files["a"]; got.Class != process.T3 || got.Depth != process.Full {
		t.Errorf("state says %s %s", got.Class, got.Depth)
	}
}

// After a raise nothing lowers, and what argued for the lower class is written again. So a chain
// of runs ends.
func TestLoweringAndRaisingDoNotAlternate(t *testing.T) {
	h := newHarness(t, nodes.Free)
	h.classed(nodes.Free, process.T2, "")
	h.done("")
	h.done("class: T1\nclass_reason: one file")
	h.expect("T1 implement", brief, spec, plan)
	if got := h.files["a"].Class; got != process.T1 {
		t.Fatalf("state says %s", got)
	}
	h.done("class: T2")
	// The plan asked for T1 is not at hand: it is written again, with the change beside.
	h.expect("T2 plan", brief, spec, changed)
	raised := h.last().ID
	h.done("class: T1\nclass_reason: one file, really")
	h.expect("T2 plan-check")
	if h.last().ID != raised || len(h.runsOf("a")) != 3 {
		t.Fatalf("%d runs", len(h.runsOf("a")))
	}
	if said := h.reason("class.kept"); !strings.Contains(said, "raised before") {
		t.Errorf("%q", said)
	}
}

// A lower class needs a reason, and the report of a change cannot give one.
func TestAClassIsNotLoweredWithoutGrounds(t *testing.T) {
	for _, mode := range []nodes.Switch{nodes.Off, nodes.Stops, nodes.Free} {
		h := newHarness(t, mode)
		h.classed(mode, process.T2, "")
		h.done("class: T1")
		h.expect("T2 plan")
		h.done("")
		h.done("findings: 0")
		h.done("class: T1\nclass_reason: small after all")
		h.expect("T2 review-behaviour")
		if h.last().Status != nodes.RunRunning || len(h.runsOf("a")) != 1 || h.files["a"].Class != process.T2 {
			t.Errorf("%s: %s", mode, h.last().Status)
		}
	}
}

// With nobody to read the reason, a T3 or a T4 does not go under T3; with stops a person says.
func TestAT3IsNotLoweredUnderItWithoutAPerson(t *testing.T) {
	h := newHarness(t, nodes.Free)
	h.classed(nodes.Free, process.T3, "")
	h.done("class: T2\nclass_reason: smaller")
	h.expect("T3 design")
	if h.reason("class.kept") == "" {
		t.Error("nothing says the class stayed")
	}

	h = newHarness(t, nodes.Stops)
	r := h.classed(nodes.Stops, process.T3, "")
	h.done("class: T2\nclass_reason: smaller")
	if got := h.run(r.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedClass {
		t.Fatalf("%s %s", got.Status, got.Need)
	}
	h.must(h.engine.ConfirmClass(h.ctx, r.ID, true))
	// The discovery is no document of a T2 route, so it starts at its beginning.
	h.expect("T2 analyze", brief, artifacts.Discovery)
	if f := h.files["a"]; f.Class != process.T2 {
		t.Errorf("state says %s", f.Class)
	}
}

// What a person said no to does not stop the run again.
func TestADeclinedClassIsNotAskedTwice(t *testing.T) {
	h := newHarness(t, nodes.Stops)
	r := h.classed(nodes.Stops, process.T2, "")
	h.done("")
	h.done("class: T3")
	if got := h.run(r.ID); got.Need != nodes.NeedClass {
		t.Fatalf("%s %s", got.Status, got.Need)
	}
	h.must(h.engine.ConfirmClass(h.ctx, r.ID, false))
	h.must(h.activate())
	h.done("findings: 1")
	h.expect("T2 plan")
	h.done("class: T3")
	h.expect("T2 implement")

	h = newHarness(t, nodes.Stops)
	r = h.classed(nodes.Stops, process.T2, "")
	h.done("")
	h.done("class: T3")
	h.must(h.engine.ConfirmClass(h.ctx, r.ID, false))
	h.must(h.activate())
	h.done("findings: 1")
	h.done("class: T4")
	if got := h.run(r.ID); got.Need != nodes.NeedClass {
		t.Errorf("another class: %s %s", got.Status, got.Need)
	}
}

// activate gives the project's ready run its slot.
func (h *harness) activate() error {
	_, _, err := h.engine.Activate(h.ctx, h.project)
	return err
}

// A stop raised by a plan is decided at once when its run is turned free.
func TestAClassStopTurnedFreeStartsTheNewRun(t *testing.T) {
	h := newHarness(t, nodes.Stops)
	r := h.classed(nodes.Stops, process.T2, "")
	h.done("")
	h.done("class: T1\nclass_reason: one file")
	h.must(h.engine.SetRunMode(h.ctx, r.ID, nodes.AutopilotFree))
	h.expect("T1 implement", brief, spec, plan)
	if got := h.run(r.ID).Status; got != nodes.RunSuperseded || h.files["a"].Class != process.T1 {
		t.Errorf("%s, state %s", got, h.files["a"].Class)
	}
}

// dyingTasks dies when the class is to be written, once.
type dyingTasks struct {
	tasks
	died    *bool
	reasons *[]string
}

func (c dyingTasks) SetClass(root, id string, class process.Class, reason, digest string) error {
	if !*c.died {
		*c.died = true
		panic("the daemon dies")
	}
	*c.reasons = append(*c.reasons, reason)
	return c.tasks.SetClass(root, id, class, reason, digest)
}

func TestACrashBeforeTheClassIsWrittenKeepsItsReason(t *testing.T) {
	h := newHarness(t, nodes.Free)
	var died bool
	var reasons []string
	h.engine.Tasks = dyingTasks{h.files, &died, &reasons}
	h.classed(nodes.Free, process.T2, "")
	h.done("")
	func() {
		defer func() { recover() }()
		h.done("class: T1\nclass_reason: \"one\tfile\"")
	}()
	h.must(h.engine.Recover(h.ctx, nil))
	if !died || !slices.Equal(reasons, []string{"one file"}) || h.files["a"].Class != process.T1 {
		t.Errorf("died %v, reasons %q, class %s", died, reasons, h.files["a"].Class)
	}
}

// A T2 analysis names T2, as its form asks. Lowering keeps it: written again it would only raise
// the class back.
func TestLoweringKeepsTheAnalysisThatNamedTheHigherClass(t *testing.T) {
	h := newHarness(t, nodes.Free)
	h.classed(nodes.Free, process.T2, "")
	h.done("class: T2")
	h.done("class: T1\nclass_reason: one file")
	h.expect("T1 implement", brief, spec, plan)
}
