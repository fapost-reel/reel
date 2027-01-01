package nodes_test

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

func (h *harness) refused(what string, err error) {
	h.Helper()
	if !errors.Is(err, nodes.ErrShut) || !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "switching") {
		h.Errorf("%s was not refused with the reason: %v", what, err)
	}
}

const why = "Reel is switching to another build"

// The gate is shut before anything is looked at, so nothing begins between the look and the stop:
// a run that started earlier is seen and named, and the gate stands open again.
func TestARunStartedBeforeTheGateShutIsNamed(t *testing.T) {
	h := newHarness(t, nodes.Free)
	r := h.manual("a")
	in, err := h.engine.CloseIfIdle(h.ctx, why)
	h.must(err)
	if len(in) != 1 || in[0].Run != r.ID || h.engine.GateState() != nodes.GateOpen {
		t.Fatalf("%+v, gate %v", in, h.engine.GateState())
	}
}

// A project that is being made in a tracker is in the way of a switch: how it ended would be known to nobody.
func TestAPlaceThatIsBeingMadeIsInTheWay(t *testing.T) {
	h := newHarness(t, nodes.Free)
	leave, err := h.engine.Enter(context.Background(), nodes.Work{Kind: nodes.WorkPlace, Project: h.project, What: "BOOK"})
	h.must(err)
	in, err := h.engine.CloseIfIdle(h.ctx, why)
	h.must(err)
	if len(in) != 1 || in[0].Kind != nodes.WorkPlace || in[0].What != "BOOK" || h.engine.GateState() != nodes.GateOpen {
		t.Fatalf("%+v, gate %v", in, h.engine.GateState())
	}
	leave()
	if in, err := h.engine.CloseIfIdle(h.ctx, why); err != nil || len(in) != 0 {
		t.Errorf("%+v %v", in, err)
	}
}

func TestNoRunStartsThroughAShutGate(t *testing.T) {
	h := newHarness(t, nodes.Free)
	h.task("m")
	h.task("a")
	if in, err := h.engine.CloseIfIdle(h.ctx, why); err != nil || len(in) != 0 || h.engine.GateState() != nodes.GateClosed {
		t.Fatalf("%+v %v, gate %v", in, err, h.engine.GateState())
	}
	for _, shut := range []func(){func() {}, func() { h.engine.Drain(why) }} {
		shut()
		_, err := h.engine.StartManual(h.ctx, h.project, "m", "abc")
		h.refused("a manual run", err)
		_, err = h.engine.StartAutopilot(h.ctx, h.project, "a", "abc", "/work/trees/a")
		h.refused("a run of the autopilot", err)
		for _, kind := range []nodes.WorkKind{nodes.WorkDialog, nodes.WorkIssue, nodes.WorkPlace} {
			_, err := h.engine.Enter(context.Background(), nodes.Work{Kind: kind, Project: h.project})
			h.refused(string(kind), err)
		}
	}
	if len(h.runsOf("m"))+len(h.runsOf("a")) != 0 {
		t.Error("a run was made")
	}
	// Merges, updates and sends of finished runs go on while Reel waits, and not once it is shut. A
	// script, which may run long, waits for the next build.
	_, err := h.engine.Enter(context.Background(), nodes.Work{Kind: nodes.WorkScript, Project: h.project})
	h.refused("a script while Reel waits", err)
	for _, kind := range []nodes.WorkKind{nodes.WorkMerge, nodes.WorkUpdate, nodes.WorkSend} {
		leave, err := h.engine.Enter(context.Background(), nodes.Work{Kind: kind, Project: h.project})
		h.must(err)
		leave()
	}
	h.engine.Reopen()
	if _, err := h.engine.CloseIfIdle(h.ctx, why); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []nodes.WorkKind{nodes.WorkMerge, nodes.WorkScript, nodes.WorkUpdate, nodes.WorkSend} {
		_, err := h.engine.Enter(context.Background(), nodes.Work{Kind: kind, Project: h.project})
		h.refused(string(kind), err)
	}
	h.engine.Reopen()
	_, err = h.engine.StartManual(h.ctx, h.project, "m", "abc")
	h.must(err)
}

// No stage begins through a shut gate: nothing is written of it, so no attempt is spent.
func TestNoStageBeginsThroughAShutGate(t *testing.T) {
	h := newHarness(t, nodes.Free)
	r := h.auto("a")
	h.end(r.ID, output(artifacts.Specification))
	node := h.node(r.ID)
	untouched := func(gate string) {
		t.Helper()
		_, err := h.engine.Claim(h.ctx, node.ID)
		h.refused("a stage while the gate is "+gate, err)
		if got := h.node(r.ID); got.ID != node.ID || got.Status != nodes.NodePending || len(h.attemptsOf(h.node(r.ID).ID)) != 0 {
			t.Errorf("%s: %s %s with %d attempts", gate, got.Stage, got.Status, len(h.attemptsOf(h.node(r.ID).ID)))
		}
	}
	h.engine.Drain(why)
	untouched("draining")
	h.engine.Shut(why)
	untouched("closed")
	h.engine.Reopen()
	if a := h.claim(r.ID); a.Number != 1 {
		t.Errorf("attempt %d", a.Number)
	}
}

func TestARetryWaitsAtAShutGateAndSpendsNothing(t *testing.T) {
	h := newHarness(t, nodes.Free)
	r := h.auto("a")
	h.end(r.ID, failure(executors.Crash))
	h.engine.Drain(why)
	_, err := h.engine.Claim(h.ctx, h.node(r.ID).ID)
	h.refused("a retry", err)
	if n := len(h.attemptsOf(h.node(r.ID).ID)); n != 1 {
		t.Errorf("%d attempts", n)
	}
	if in, err := h.engine.CloseIfIdle(h.ctx, why); err != nil || len(in) != 0 {
		t.Errorf("a run that waits to try again is in the way: %+v %v", in, err)
	}
	h.engine.Reopen()
	if a := h.claim(r.ID); a.Number != 2 {
		t.Errorf("attempt %d", a.Number)
	}
}

func TestShipDoesNotBeginThroughAShutGate(t *testing.T) {
	h := newHarness(t, nodes.Free)
	r := h.verified(nodes.Free)
	for h.stage() != "ship" {
		h.done("")
	}
	h.engine.Drain(why)
	_, _, _, err := h.engine.ClaimShip(h.ctx, h.node(r.ID).ID, nodes.Previewed{})
	h.refused("ship", err)
	if n := len(h.attemptsOf(h.node(r.ID).ID)); n != 0 {
		t.Errorf("%d attempts", n)
	}
	h.engine.Reopen()
	_, _, held, err := h.engine.ClaimShip(h.ctx, h.node(r.ID).ID, nodes.Previewed{})
	h.must(err)
	if held || len(h.attemptsOf(h.node(r.ID).ID)) != 1 {
		t.Errorf("held %v, %d attempts", held, len(h.attemptsOf(h.node(r.ID).ID)))
	}
}

// While Reel waits to switch, the stage under way is in the way of the switch, and a run between its
// stages is not: once it is closed, its next stage is refused.
func TestOnlyAStageUnderWayIsInTheWayOfASwitch(t *testing.T) {
	h := newHarness(t, nodes.Free)
	r := h.auto("a")
	a := h.claim(r.ID)
	h.engine.Drain(why)
	in, err := h.engine.CloseIfIdle(h.ctx, why)
	h.must(err)
	if len(in) != 1 || in[0].Run != r.ID || h.engine.GateState() != nodes.GateDraining {
		t.Fatalf("while a stage runs: %+v, gate %v", in, h.engine.GateState())
	}
	h.must(h.engine.Finish(h.ctx, a.ID, output(artifacts.Specification)))
	if got := h.run(r.ID); got.Status != nodes.RunRunning {
		t.Fatal(got.Status)
	}
	in, err = h.engine.CloseIfIdle(h.ctx, why)
	h.must(err)
	if len(in) != 0 || h.engine.GateState() != nodes.GateClosed {
		t.Fatalf("between stages: %+v, gate %v", in, h.engine.GateState())
	}
	_, err = h.engine.Claim(h.ctx, h.node(r.ID).ID)
	h.refused("the next stage", err)
}

func TestAPauseIsHonouredWhileReelWaits(t *testing.T) {
	h := newHarness(t, nodes.Free)
	r := h.auto("a")
	a := h.claim(r.ID)
	h.must(h.engine.Pause(h.ctx, r.ID, ""))
	h.engine.Drain(why)
	h.must(h.engine.Finish(h.ctx, a.ID, output(artifacts.Specification)))
	h.held(r.ID)
}

// An engine copied by value has the same gate and the same count of who is inside.
func TestACopyOfTheEngineSharesTheGate(t *testing.T) {
	h := newHarness(t, nodes.Free)
	h.engine.Drain(why)
	copied := *h.engine
	_, err := copied.Enter(context.Background(), nodes.Work{Kind: nodes.WorkDialog, Project: h.project})
	h.refused("a copy's dialog", err)
	copied.Reopen()
	leave, err := copied.Enter(context.Background(), nodes.Work{Kind: nodes.WorkDialog, Project: h.project})
	h.must(err)
	in, err := h.engine.CloseIfIdle(h.ctx, why)
	h.must(err)
	if len(in) != 1 {
		t.Fatalf("the engine does not see who is inside its copy: %+v", in)
	}
	leave()
}

// A stage that raises the class while Reel waits replaces its run, which goes on. A person's yes to
// a higher class of a waiting manual run would replace it and set it going, so it is refused.
func TestARaisedClassWhileReelWaits(t *testing.T) {
	h := newHarness(t, nodes.Free)
	r := h.classed(nodes.Free, process.T1, "")
	stage, _ := r.Route.Stage(h.node(r.ID).Stage)
	a := h.claim(r.ID)
	h.engine.Drain(why)
	h.must(h.engine.Finish(h.ctx, a.ID, fronted(stage.Output, "class: T2")))
	h.expect("T2 plan", brief, spec)
	if r := h.last(); r.Status != nodes.RunRunning {
		t.Fatal(r.Status)
	}

	h = newHarness(t, nodes.Off)
	r = h.classed(nodes.Off, process.T1, "")
	h.done("class: T2")
	if got := h.run(r.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedClass {
		t.Fatalf("%s %s", got.Status, got.Need)
	}
	h.engine.Drain(why)
	h.refused("the higher class", h.engine.ConfirmClass(h.ctx, r.ID, true))
	if got := h.run(r.ID); got.Status != nodes.RunWaiting || len(h.runsOf("a")) != 1 {
		t.Fatalf("%s, %d runs", got.Status, len(h.runsOf("a")))
	}
}

func TestAManualRunDoesNotGoOnThroughAShutGate(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.manual("a")
	h.end(r.ID, ask)
	if got := h.run(r.ID); got.Status != nodes.RunWaiting {
		t.Fatal(got.Status)
	}
	h.engine.Drain(why)
	h.refused("an answer", h.engine.Answer(h.ctx, r.ID, []artifacts.Answer{{ID: "q1", Choice: "sqlite"}}))
	if got := h.run(r.ID); got.Status != nodes.RunWaiting || len(h.nodesOf(r.ID)) != 1 {
		t.Fatalf("%s with %d nodes", got.Status, len(h.nodesOf(r.ID)))
	}
	h.engine.Reopen()
	h.answer(r.ID)
}

func TestAReadyRunGetsNoSlotThroughAShutGate(t *testing.T) {
	h := newHarness(t, nodes.Stops)
	r := h.auto("a")
	h.end(r.ID, ask)
	h.answer(r.ID)
	if got := h.run(r.ID); got.Status != nodes.RunReady {
		t.Fatal(got.Status)
	}
	h.engine.Drain(why)
	_, ok, err := h.engine.Activate(h.ctx, h.project)
	h.refused("a slot", err)
	if ok || h.run(r.ID).Status != nodes.RunReady {
		t.Error("it runs")
	}
}

// The end of a conversation is written whatever the gate says, and a manual run it held is left
// held rather than set going.
func TestTheEndOfATalkIsWrittenUnderAShutGate(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.manual("a")
	h.end(r.ID, output(artifacts.Specification))
	node := h.node(r.ID)
	h.must(h.engine.TalkStarted(h.ctx, r.ID, node.ID, "talk-1"))
	if got := h.run(r.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedDiscussed {
		h.claim(r.ID)
		t.Fatalf("%s %s", got.Status, got.Need)
	}
	h.engine.Drain(why)
	h.must(h.engine.TalkEnded(h.ctx, r.ID, "talk-1", nodes.TalkDone, nil))
	if got := h.run(r.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedDiscussed {
		t.Fatalf("%s %s", got.Status, got.Need)
	}
	h.engine.Reopen()
	h.must(h.engine.LeaveTalk(h.ctx, r.ID))
	if got := h.run(r.ID); got.Status != nodes.RunRunning {
		t.Fatal(got.Status)
	}
}

// Every change of a run's row goes through the engine's change, which asks the gate. A new way to
// write one past it fails here.
func TestEveryWriteOfARunPassesTheGate(t *testing.T) {
	for _, dir := range []string{"../../domain", "../../adapters", "../../cmd"} {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				// The stores write what they are given, and the fake stands in for one.
				if d.Name() == "nodestest" || d.Name() == "store" || d.Name() == "node_modules" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			if err != nil {
				return err
			}
			ast.Inspect(file, func(n ast.Node) bool {
				s, ok := n.(*ast.SelectorExpr)
				if !ok || s.Sel.Name != "InsertRun" && s.Sel.Name != "UpdateRun" {
					return true
				}
				if x, ok := s.X.(*ast.Ident); ok && x.Name == "c" && filepath.Base(filepath.Dir(path)) == "nodes" {
					return true
				}
				// The gate's own two, which hand on to the records.
				if x, ok := s.X.(*ast.SelectorExpr); ok && x.Sel.Name == "Tx" && filepath.Base(path) == "gatekeeper.go" {
					return true
				}
				t.Errorf("%s writes a run past the gate: call it on the engine's change", path)
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
