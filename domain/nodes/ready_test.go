package nodes_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
	"github.com/fapost-reel/reel/domain/reach"
)

// table is a table of what can break that names one test.
func table(test string) string {
	return "| What can break | Test that shows it |\n| --- | --- |\n| it breaks | `" + test + "` |\n"
}

func written(kind artifacts.Kind, text string) executors.Result {
	res := output(kind)
	res.Artifact = []byte(text)
	return res
}

const (
	red     = "risk test: a_test.go: fail (never seen red: it passes without the change too)"
	skipped = "## Tests not seen red first\n- a_test.go | cannot fail\n"
)

func proved() executors.Result { return checked("passed", "passed", "go: test: pass") }

// started leads a run of the class and depth of the task "a" to its first stage. Every route sends its
// work, as Reel's own does, and shape may then change the process.
func (h *harness) started(mode nodes.Switch, class process.Class, depth process.Depth, shape ...func(*process.Process)) nodes.Run {
	h.Helper()
	p := processtest.Gated()
	ship := processtest.Shipping(process.T1).Stages[4]
	hotfix := p.Depths[process.Hotfix][process.T1]
	hotfix.Class = process.T0
	p.Depths[process.Hotfix][process.T0] = hotfix
	for _, routes := range []process.Routes{p.Routes, p.Depths[process.Lean], p.Depths[process.Hotfix]} {
		for c, route := range routes {
			sends := ship
			// A T0 and a T3 have no specification to send.
			if c == process.T0 || c == process.T3 {
				sends.Inputs = slices.DeleteFunc(slices.Clone(ship.Inputs), func(k artifacts.Kind) bool { return k == artifacts.Specification })
			}
			route.Stages = append(slices.Clone(route.Stages), sends)
			routes[c] = route
		}
	}
	for _, change := range shape {
		change(&p)
	}
	h.source.Proc = p
	h.must(h.engine.CreateTask(h.ctx, h.project, nodes.NewTask{ID: "a", Title: "a", Class: class, Depth: depth}))
	start := func(ctx context.Context, project, task, base string) (nodes.Run, error) {
		return h.engine.StartManual(ctx, project, task, base)
	}
	if mode != nodes.Off {
		start = func(ctx context.Context, project, task, base string) (nodes.Run, error) {
			return h.engine.StartAutopilot(ctx, project, task, base, "/work/trees/a")
		}
	}
	r, err := start(h.ctx, h.project, "a", "abc")
	h.must(err)
	return r
}

// until ends each stage with its output until the newest run is at the stage.
func (h *harness) until(stage string) {
	h.Helper()
	for range 10 {
		if h.stage() == stage {
			return
		}
		h.done("")
	}
	h.Fatal(h.walked())
}

// verified leads an autopilot T1 run through a passed verification.
func (h *harness) verified(mode nodes.Switch, shape ...func(*process.Process)) nodes.Run {
	h.Helper()
	r := h.started(mode, process.T1, "", shape...)
	h.until("implement")
	h.send(changing(1, ""))
	h.send(proved())
	return r
}

func (h *harness) evidenceOf(run string) *artifacts.Evidence {
	h.Helper()
	got, err := h.engine.Evidence(h.ctx, run)
	h.must(err)
	return got
}

// reopening does one turn of the leader.
func (h *harness) reopening() []string {
	h.Helper()
	list, err := h.engine.Unready(h.ctx)
	h.must(err)
	for _, run := range list {
		h.must(h.engine.ReopenTask(h.ctx, run))
	}
	return list
}

func (h *harness) state(status string, events map[string]int) {
	h.Helper()
	if got := h.files["a"].Status; got != status {
		h.Errorf("the task is %s, want %s", got, status)
	}
	for kind, want := range events {
		if got := h.said(kind); len(got) != want {
			h.Errorf("%d times %s, want %d: %+v", len(got), kind, want, got)
		}
	}
}

func TestWhoIsAskedForEvidence(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		class         process.Class
		depth         process.Depth
		asked, hotfix bool
	}{
		"T0": {class: process.T0}, "T1": {class: process.T1}, "lean T1": {class: process.T1, depth: process.Lean},
		"T3": {class: process.T3, asked: true},
		"T2": {class: process.T2, asked: true}, "lean T2": {class: process.T2, depth: process.Lean, asked: true},
		"hotfix T0": {class: process.T0, depth: process.Hotfix, asked: true, hotfix: true},
		"hotfix T1": {class: process.T1, depth: process.Hotfix, asked: true, hotfix: true},
		"hotfix T2": {class: process.T2, depth: process.Hotfix, asked: true, hotfix: true},
	} {
		h := newHarness(t, nodes.Off)
		got := h.evidenceOf(h.started(nodes.Off, c.class, c.depth).ID)
		if (got != nil) != c.asked || got != nil && got.Hotfix != c.hotfix {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

// The tables of the last brief, discovery, design, specification, plan and change report name the
// tests, those of the runs a run replaced too, and the last change report its skips.
func TestTheTestsOfTheRecords(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Free)
	// The brief is what the files hold when the run starts.
	r := h.started(nodes.Free, process.T2, "", func(*process.Process) {})
	h.send(written(artifacts.Specification, "# spec\n"+table("spec_test.go")))
	h.send(written(artifacts.Plan, "---\nclass: T3\n---\n# plan\n"+table("plan_test.go")))
	next := h.last()
	if next.ID == r.ID || next.Class != process.T3 {
		t.Fatalf("%+v", next)
	}
	h.goTo("discover")
	h.send(written(artifacts.Discovery, "# found\n"+table("discovery_test.go")))
	h.send(designed("# Design\n\n" + table("design_test.go") + "\n## Gate questions\n\nNone.\n"))
	h.done("findings: 0")
	h.goTo("implement")
	h.send(changing(1, table("change_test.go")+skipped))
	got := h.evidenceOf(next.ID)
	if got == nil || !slices.Equal(got.Tests, []string{"discovery_test.go", "design_test.go", "spec_test.go", "plan_test.go", "change_test.go"}) ||
		!slices.Equal(got.Skips, []artifacts.Skip{{Path: "a_test.go", Reason: "cannot fail"}}) || got.Hotfix {
		t.Errorf("%+v", got)
	}

	h = newHarness(t, nodes.Off)
	h.started(nodes.Off, process.T2, "")
	f := h.files["a"]
	f.Brief = []byte("# a\n" + table("brief_test.go"))
	h.files["a"] = f
	h.must(h.engine.Cancel(h.ctx, h.last().ID, "again"))
	again, err := h.engine.StartManual(h.ctx, h.project, "a", "abc")
	h.must(err)
	if got := h.evidenceOf(again.ID); got == nil || !slices.Equal(got.Tests, []string{"brief_test.go"}) {
		t.Errorf("%+v", got)
	}
}

// A test that is not proved is repaired as a red check is: twice, and then a person is asked.
func TestAnUnprovedTestIsRepairedTwice(t *testing.T) {
	t.Parallel()
	for _, mode := range []nodes.Switch{nodes.Off, nodes.Stops, nodes.Free} {
		h := newHarness(t, mode)
		r := h.started(mode, process.T1, "")
		h.until("implement")
		for tree := 1; tree <= 3; tree++ {
			h.send(changing(tree, ""))
			h.goTo("verify")
			h.send(checked("failed", "failed", red))
		}
		h.waitsOnChecks(mode, 2)
		if mode == nodes.Stops {
			h.must(h.engine.SetRunMode(h.ctx, r.ID, nodes.AutopilotFree))
			h.waitsOnChecks(mode, 2)
		}
		h.must(h.engine.Repeat(h.ctx, r.ID))
		h.goTo("verify")
		if h.run(r.ID).Status == nodes.RunReady {
			h.must(h.activate())
		}
		h.send(checked("failed", "failed", red))
		h.must(h.engine.Rework(h.ctx, r.ID, ""))
		h.goTo("implement")
	}
}

// What a repair is told again is about the proof, not about an expectation to update.
func TestTheRepairerIsToldWhatIsNotProved(t *testing.T) {
	t.Parallel()
	const bug = "bug test: b_test.go: fail (it does not pass run by itself: TestB2)"
	const alone = "risk test: a_test.go: fail (it does not pass run by itself: TestA)"
	proof := "a_test.go is still not proved after repair 1: never seen red: it passes without the change too. " +
		"The test has to fail without the change's code, or the change report says under ## Tests not seen red first why it cannot."
	for name, c := range map[string]struct {
		first, second []string
		told          []string
	}{
		"a risk test": {[]string{red}, []string{red}, []string{proof}},
		"a bug test": {[]string{bug}, []string{bug},
			[]string{"b_test.go is still not proved after repair 1: it does not pass run by itself: TestB2. The test has to pass run by itself."}},
		// Its green run is what fails, so it is told what it lacks there.
		"a risk test that fails alone": {[]string{alone}, []string{alone},
			[]string{"a_test.go is still not proved after repair 1: it does not pass run by itself: TestA. The test has to pass run by itself, or the change report says under ## Tests not seen red first why it cannot."}},
		"beside a check": {[]string{"go: test: fail (1 of 3)", red}, []string{"go: test: fail (2 of 3)", red},
			[]string{proof, "go: test: fail is red again after repair 1."}},
		"another number": {[]string{bug}, []string{strings.Replace(bug, "TestB2", "TestB3", 1)}, nil},
		"another test":   {[]string{red}, []string{strings.Replace(red, "a_test", "c_test", 1)}, nil},
	} {
		h := newHarness(t, nodes.Off)
		h.started(nodes.Off, process.T1, "")
		h.until("implement")
		h.send(changing(1, ""))
		h.send(checked("failed", "failed", c.first...))
		h.send(changing(2, ""))
		h.send(checked("failed", "failed", c.second...))
		h.goTo("implement")
		said := h.reason("run.stuck")
		if c.told == nil {
			if said != "" {
				t.Errorf("%s: %q", name, said)
			}
			continue
		}
		for _, want := range c.told {
			if !strings.Contains(h.ledgerGiven(), want) || !strings.Contains(said, want) {
				t.Errorf("%s: %q\n%s", name, said, h.ledgerGiven())
			}
		}
		if len(c.told) == 1 && strings.Contains(said, "update that expectation") {
			t.Errorf("%s: %q", name, said)
		}
	}
}

// A skip added after the reviews is read by a new reader, once for each text of them.
func TestASkipAddedAfterTheReviewsIsRead(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Off)
	h.started(nodes.Off, process.T2, process.Lean)
	h.until("implement")
	h.send(changing(1, ""))
	h.send(clean())
	h.send(clean())
	h.send(checked("failed", "failed", red))
	h.send(changing(1, skipped))
	h.goTo("re-review")
	if got := h.given(artifacts.Change); len(got) != 2 || !strings.Contains(got[1], "cannot fail") {
		t.Fatal(got)
	}
	h.send(clean())
	h.goTo("verify")
	h.send(checked("failed", "failed", red))
	if got := h.reason("run.stuck"); strings.Contains(got, "Nothing in the task's own files") {
		t.Errorf("%q", got)
	}
	h.send(changing(1, skipped))
	h.goTo("verify")
	h.send(checked("failed", "failed", red))
	h.waitsOnChecks(nodes.Off, 2)
	if got := h.walked(); strings.Count(strings.Join(got, " "), "re-review") != 1 {
		t.Error(got)
	}

	// A route that asks no evidence reads only a change of the tree.
	h = newHarness(t, nodes.Off)
	h.started(nodes.Off, process.T2, process.Lean, unmarked)
	h.until("implement")
	h.send(changing(1, ""))
	h.send(clean())
	h.send(clean())
	h.send(checked("failed", "failed", red))
	h.send(changing(1, skipped))
	h.goTo("verify")
}

// unmarked is the process of a Reel that asked no evidence.
func unmarked(p *process.Process) {
	for _, routes := range []process.Routes{p.Routes, p.Depths[process.Lean], p.Depths[process.Hotfix]} {
		for class, route := range routes {
			route.Stages = slices.Clone(route.Stages)
			for i := range route.Stages {
				route.Stages[i].Evidence = false
			}
			routes[class] = route
		}
	}
}

// waitsUnready says that the run waits because the records lack something, which no repair brings,
// and that turning it free changes nothing.
func (h *harness) waitsUnready(want string) {
	h.Helper()
	r := h.last()
	check := func() {
		got := h.last()
		if got.Status != nodes.RunWaiting || got.Need != nodes.NeedVerification || !strings.HasPrefix(got.Reason, "not ready: ") ||
			!strings.Contains(got.Reason, want) || h.decided("repair") != 0 || h.projectNow().Failures != 0 {
			h.Fatalf("%s %s %q, %d repairs, %d failures", got.Status, got.Need, got.Reason, h.decided("repair"), h.projectNow().Failures)
		}
		h.state("active", map[string]int{"run.not_ready": 1, "run.proven": 0, "task.ready": 0})
	}
	check()
	h.must(h.engine.SetRunMode(h.ctx, r.ID, nodes.AutopilotFree))
	check()
}

// Nothing is ready while the records lack something, and no repair is spent on it.
func TestAWorkThatIsNotReadyWaits(t *testing.T) {
	t.Parallel()
	t.Run("an open P1", func(t *testing.T) {
		h := newHarness(t, nodes.Stops)
		r := h.started(nodes.Stops, process.T1, "")
		h.until("implement")
		h.send(changing(1, ""))
		h.must(h.store.Write(h.ctx, func(tx nodes.Tx) error {
			f := nodes.Finding{ID: "F9", Severity: "P1", Status: nodes.FindingOpen, Where: "a.go:1", Summary: "one"}
			f.Project, f.Task, f.Run = r.Project, r.Task, r.ID
			return tx.AppendFinding(f)
		}))
		h.send(proved())
		h.waitsUnready("F9")
	})
	t.Run("a change after the review", func(t *testing.T) {
		h := newHarness(t, nodes.Stops)
		h.started(nodes.Stops, process.T1, "", func(p *process.Process) {
			route, two := p.Routes[process.T1], p.Routes[process.T2]
			review, _ := two.Stage("review-behaviour")
			again, _ := two.Stage("implement")
			again.Name = "tidy"
			review.Inputs = []artifacts.Kind{artifacts.Brief, artifacts.Specification, artifacts.Change}
			again.Inputs = []artifacts.Kind{artifacts.Brief, artifacts.Specification}
			route.Stages = slices.Insert(slices.Clone(route.Stages), 2, review, again)
			route.ReReview = process.Stage{}
			p.Routes[process.T1] = route
		})
		h.until("implement")
		h.send(changing(1, ""))
		h.send(clean())
		h.send(changing(2, ""))
		h.send(proved())
		h.waitsUnready("re-review")
	})
	t.Run("a stage with no record", func(t *testing.T) {
		h := newHarness(t, nodes.Stops)
		r := h.started(nodes.Stops, process.T1, "")
		h.until("implement")
		h.send(changing(1, ""))
		run := h.run(r.ID)
		plan, _ := h.source.Proc.Routes[process.T2].Stage("plan")
		run.Route.Stages = slices.Insert(slices.Clone(run.Route.Stages), 1, plan)
		h.must(h.store.Write(h.ctx, func(tx nodes.Tx) error { return tx.UpdateRun(run) }))
		h.send(proved())
		h.waitsUnready("the stage plan gives this")
	})
	t.Run("a design nobody said yes to", func(t *testing.T) {
		h := newHarness(t, nodes.Stops)
		r := h.started(nodes.Stops, process.T1, "")
		h.until("implement")
		h.send(changing(1, ""))
		run := h.run(r.ID)
		design, _ := h.source.Proc.Routes[process.T3].Stage("design")
		run.Class = process.T3
		run.Route.Class = process.T3
		run.Route.Stages = slices.Insert(slices.Clone(run.Route.Stages), 1, design)
		h.must(h.store.Write(h.ctx, func(tx nodes.Tx) error { return tx.UpdateRun(run) }))
		h.send(proved())
		h.waitsUnready("the gate of the design gives this")
	})
}

// A plan that went on without its reader, and what an earlier run of the chain left, are records.
func TestWhatCountsAsARecord(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Free)
	h.started(nodes.Free, process.T2, "")
	h.until("plan-check")
	h.send(failure(executors.Unknown))
	h.send(failure(executors.Unknown))
	h.until("verify")
	h.send(proved())
	h.state("active", map[string]int{"plan.unchecked": 1, "run.proven": 1, "run.not_ready": 0})

	h = newHarness(t, nodes.Free)
	h.started(nodes.Free, process.T2, "")
	h.send(output(artifacts.Specification))
	h.done("class: T3")
	h.throughGate()
	h.send(changing(1, ""))
	h.goTo("architecture-review")
	h.send(clean())
	h.send(proved())
	h.state("active", map[string]int{"run.proven": 1, "run.not_ready": 0})
}

// A proven work marks its task ready, when Reel will close it itself.
func TestAProvenWorkMarksItsTaskReady(t *testing.T) {
	t.Parallel()
	for _, mode := range []nodes.Switch{nodes.Stops, nodes.Free} {
		h := newHarness(t, mode)
		h.verified(mode)
		h.goTo("consolidate")
		h.state("ready", map[string]int{"run.proven": 1, "task.ready": 1, "task.not_ready": 0})
	}
	for name, c := range map[string]func(h *harness){
		"manual": func(h *harness) { h.verified(nodes.Off) },
		"a level below merge": func(h *harness) {
			h.must(h.engine.SetReach(h.ctx, h.project, reach.PullRequest))
			h.verified(nodes.Free)
		},
		"a route that sends nothing": func(h *harness) {
			h.verified(nodes.Free, func(p *process.Process) {
				route := p.Routes[process.T1]
				route.Stages = route.Stages[:len(route.Stages)-1]
				p.Routes[process.T1] = route
			})
		},
	} {
		h := newHarness(t, nodes.Free)
		c(h)
		h.goTo("consolidate")
		h.state("active", map[string]int{"run.proven": 1, "task.ready": 0, "task.not_ready": 0})
		if t.Failed() {
			t.Fatal(name)
		}
	}
	h := newHarness(t, nodes.Free)
	h.started(nodes.Free, process.T2, process.Lean)
	h.until("verify")
	h.send(proved())
	h.goTo("consolidate")
	h.state("active", map[string]int{"run.proven": 1, "task.ready": 0, "task.not_ready": 1})

	// A route that asks no evidence says nothing.
	h = newHarness(t, nodes.Free)
	h.verified(nodes.Free, unmarked)
	h.goTo("consolidate")
	h.state("active", map[string]int{"run.proven": 0, "run.not_ready": 0, "task.ready": 0, "task.not_ready": 0})
}

// Ready asks the folder, where the receipt is.
func (f mirror) Ready(root, id string) error {
	if err := f.files.Ready(root, id); err != nil {
		return err
	}
	held := f.tasks[id]
	held.Status = "ready"
	f.tasks[id] = held
	return nil
}

// A T2 is ready by the receipt that Reel signed of its review, which stands before it is asked for.
func TestAReviewedT2IsMarkedReady(t *testing.T) {
	t.Parallel()
	h, f := mirrored(t, nodes.Free)
	h.started(nodes.Free, process.T2, "")
	h.until("implement")
	h.send(changing(1, ""))
	h.send(clean())
	h.send(clean())
	h.send(proved())
	h.goTo("consolidate")
	h.receiptOf(f, 1)
	h.state("ready", map[string]int{"run.proven": 1, "task.ready": 1, "task.not_ready": 0})
}

// A ready task whose work is not merged after all is taken back; one that is merged is closed.
func TestAReadyTaskIsTakenBackOrClosed(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]func(h *harness, r nodes.Run){
		"cancelled": func(h *harness, r nodes.Run) { h.must(h.engine.Cancel(h.ctx, r.ID, "no")) },
		"failed consolidation": func(h *harness, r nodes.Run) {
			h.send(failure(executors.Validation))
			h.send(failure(executors.Validation))
		},
		"left open": func(h *harness, r nodes.Run) {
			h.follow(r.ID)
			if list := h.reopening(); len(list) != 0 {
				h.Fatalf("while it waits to be merged: %v", list)
			}
			h.must(h.engine.Pull(h.ctx, r.ID, false, "a check failed"))
		},
	} {
		h := newHarness(t, nodes.Free)
		r := h.verified(nodes.Free)
		if list := h.reopening(); len(list) != 0 {
			t.Fatalf("%s: under way: %v", name, list)
		}
		end(h, r)
		h.reopening()
		h.state("active", map[string]int{"task.reopened": 1})
		if list := h.reopening(); len(list) != 0 {
			t.Errorf("%s: again %v", name, list)
		}
	}

	h := newHarness(t, nodes.Free)
	r := h.verified(nodes.Free)
	h.follow(r.ID)
	h.merged(r.ID)
	h.closing()
	h.reopening()
	h.state("consolidated", map[string]int{"task.closed": 1, "task.reopened": 0})

	// A run that came after keeps its task.
	h = newHarness(t, nodes.Free)
	r = h.verified(nodes.Free)
	h.must(h.engine.Cancel(h.ctx, r.ID, "again"))
	h.must(h.engine.ReturnToAutopilot(h.ctx, h.project, "a", "again"))
	_, err := h.engine.StartAutopilot(h.ctx, h.project, "a", "abc", "/work/trees/a2")
	h.must(err)
	h.reopening()
	h.state("ready", map[string]int{"task.reopened": 1})
	if got := h.reason("task.reopened"); !strings.Contains(got, "later run") {
		t.Error(got)
	}
}

// tidied is a route of a project's own with a second stage that writes a change after the first
// verification.
func tidied(p *process.Process) {
	route := p.Routes[process.T1]
	tidy, _ := route.Stage("implement")
	tidy.Name = "tidy"
	// What it writes is verified again, or the route could not be taken.
	again, at := route.Stage("verify")
	again.Name = "recheck"
	route.Stages = slices.Insert(slices.Clone(route.Stages), at+1, tidy, again)
	p.Routes[process.T1] = route
}

// A ready run that was replaced is answered for by the run that replaced it last.
func TestAReplacedRunsReadyTaskIsTakenBack(t *testing.T) {
	t.Parallel()
	replaced := func() (*harness, nodes.Run) {
		h := newHarness(t, nodes.Free)
		r := h.verified(nodes.Free, tidied)
		h.goTo("tidy")
		h.send(changing(2, "---\nclass: T2\n---\nreport\n"))
		next := h.last()
		if h.run(r.ID).Status != nodes.RunSuperseded || next.ID == r.ID {
			t.Fatalf("%s %+v", h.run(r.ID).Status, next)
		}
		if list := h.reopening(); len(list) != 0 {
			t.Fatalf("under way: %v", list)
		}
		h.state("ready", map[string]int{"task.ready": 1, "task.reopened": 0})
		return h, next
	}

	h, next := replaced()
	h.must(h.engine.Cancel(h.ctx, next.ID, "no"))
	h.reopening()
	h.state("active", map[string]int{"task.reopened": 1})
	if list := h.reopening(); len(list) != 0 {
		t.Errorf("again %v", list)
	}

	// A run after the one that replaced it keeps the task.
	h, next = replaced()
	h.must(h.engine.Cancel(h.ctx, next.ID, "again"))
	h.must(h.engine.ReturnToAutopilot(h.ctx, h.project, "a", "again"))
	_, err := h.engine.StartAutopilot(h.ctx, h.project, "a", "abc", "/work/trees/a2")
	h.must(err)
	h.reopening()
	h.state("ready", map[string]int{"task.reopened": 1})
	if got := h.reason("task.reopened"); !strings.Contains(got, "later run") {
		t.Error(got)
	}
}

// faulty is a harness's tasks whose Ready or Reopen fails or dies.
type faulty struct {
	tasks
	ready, reopen error
	dies          bool
}

func (f faulty) Ready(root, id string) error {
	if f.dies {
		panic("the daemon died")
	}
	if f.ready != nil {
		return f.ready
	}
	return f.tasks.Ready(root, id)
}

func (f faulty) Reopen(root, id string) error {
	if f.reopen != nil {
		return f.reopen
	}
	return f.tasks.Reopen(root, id)
}

// A daemon that died between the record and the file writes it at its next start; a file that cannot
// be written is said once, without the person's paths, and is not tried again.
func TestTheFileOfAReadyTask(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Free)
	h.engine.Tasks = faulty{tasks: h.files, dies: true}
	func() {
		defer func() { _ = recover() }()
		h.verified(nodes.Free)
	}()
	h.state("active", map[string]int{"run.proven": 1, "task.ready": 0})
	h.engine.Tasks = h.files
	h.must(h.engine.Recover(h.ctx, nil))
	h.state("ready", map[string]int{"task.ready": 1})
	h.must(h.engine.Recover(h.ctx, nil))
	h.state("ready", map[string]int{"task.ready": 1})

	h = newHarness(t, nodes.Free)
	h.engine.Tasks = faulty{tasks: h.files, ready: errors.New("open /Users/someone/state: denied")}
	h.verified(nodes.Free)
	h.engine.Tasks = h.files
	h.must(h.engine.Recover(h.ctx, nil))
	h.state("active", map[string]int{"task.ready": 0, "task.not_ready": 1})
	if got := h.reason("task.not_ready"); got == "" || strings.Contains(got, "/Users") {
		t.Errorf("%q", got)
	}

	// Taking back is tried until it is done, and a status somebody set stays.
	h = newHarness(t, nodes.Free)
	r := h.verified(nodes.Free)
	h.must(h.engine.Cancel(h.ctx, r.ID, "no"))
	busy := errors.New("a session of Jig works on it")
	h.engine.Tasks = faulty{tasks: h.files, reopen: busy}
	if err := h.engine.ReopenTask(h.ctx, r.ID); !errors.Is(err, busy) {
		t.Fatal(err)
	}
	h.state("ready", map[string]int{"task.reopened": 0})
	f := h.files["a"]
	f.Status = "abandoned"
	h.files["a"] = f
	h.engine.Tasks = h.files
	h.reopening()
	h.reopening()
	h.state("abandoned", map[string]int{"task.reopened": 1})
}

// The pull request says what was not seen red.
func TestTheNotesSayWhatWasNotProved(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Free)
	r := h.started(nodes.Free, process.T1, "")
	h.until("implement")
	h.send(changing(1, ""))
	h.send(checked("passed", "passed", "risk test: a_test.go: skip (not seen red first: cannot fail)"))
	if got := h.notes(); !strings.Contains(got, "Not seen red first: `a_test.go`: cannot fail") {
		t.Errorf("%s %q", r.ID, got)
	}
}

// listing is a harness's tasks with a queue of one ready task.
type listing struct{ tasks }

func (listing) Queue(string) (nodes.Queue, error) {
	return nodes.Queue{Items: []nodes.Queued{{ID: "a", Level: "-", Hold: nodes.HoldClosed, Why: "its status is ready"}}}, nil
}

// A ready task with a run under way is shown by its run, not as closed.
func TestAReadyTaskIsShownByItsRun(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Free)
	r := h.verified(nodes.Free)
	h.engine.Tasks = listing{h.files}
	hold := func() nodes.Hold {
		q, err := h.engine.Queue(h.ctx, h.project)
		h.must(err)
		return q.Items[0].Hold
	}
	if got := hold(); got != nodes.HoldInProgress {
		t.Errorf("under way: %s", got)
	}
	h.must(h.engine.Cancel(h.ctx, r.ID, "no"))
	if got := hold(); got != nodes.HoldClosed {
		t.Errorf("cancelled: %s", got)
	}
}
