package nodes_test

import (
	"errors"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/nodes/nodestest"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
	"github.com/fapost-reel/reel/domain/reach"
)

// held reports that the node the run is at is not given an attempt because of a pause.
func (h *harness) held(run string) {
	h.Helper()
	if _, err := h.engine.Claim(h.ctx, h.node(run).ID); !errors.Is(err, nodes.ErrHeld) {
		h.Fatalf("claimed under a pause: %v", err)
	}
	h.paused(run)
}

func (h *harness) paused(run string) {
	h.Helper()
	if got := h.run(run); got.Status != nodes.RunWaiting || got.Need != nodes.NeedPaused {
		h.Fatalf("%s %s %q, want a paused run", got.Status, got.Need, got.Reason)
	}
}

func (h *harness) kind(run, kind string) (out []nodes.Decision) {
	h.Helper()
	for _, d := range h.decisions(run) {
		if d.Kind == kind {
			out = append(out, d)
		}
	}
	return out
}

// A stage under way is finished, the next is not begun, and a resume goes on from there.
func TestAPauseStandsAtTheNextStage(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.manual("a")
	a := h.claim(r.ID)
	h.must(h.engine.Pause(h.ctx, r.ID, "  waiting for the\nAPI  "))
	if got := h.run(r.ID); got.Status != nodes.RunRunning {
		t.Fatalf("a stage under way was broken off: %s %s", got.Status, got.Need)
	}
	asked := h.kind(r.ID, "pause")
	if len(asked) != 1 || asked[0].Reason != "waiting for the API" || asked[0].By != journal.Person || asked[0].Choice != "pause" {
		t.Fatalf("%+v", asked)
	}
	h.must(h.engine.Finish(h.ctx, a.ID, output(artifacts.Specification)))
	h.held(r.ID)
	if n := h.node(r.ID); n.Stage != "implement" || n.Status != nodes.NodePending || len(h.attemptsOf(n.ID)) != 0 {
		t.Fatalf("the stage that did not begin: %+v", n)
	}
	h.must(h.engine.Resume(h.ctx, r.ID, ""))
	if got := h.run(r.ID); got.Status != nodes.RunRunning {
		t.Fatalf("resumed: %s %s", got.Status, got.Need)
	}
	h.follow(r.ID)
	if got := h.run(r.ID).Status; got != nodes.RunCompleted {
		t.Fatal(got)
	}
}

// A request that is taken back before the boundary leaves nothing of it.
func TestAPauseTakenBack(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.manual("a")
	a := h.claim(r.ID)
	h.must(h.engine.Pause(h.ctx, r.ID, ""))
	h.must(h.engine.Resume(h.ctx, r.ID, ""))
	if len(h.kind(r.ID, "pause")) != 2 {
		t.Fatalf("%+v", h.kind(r.ID, "pause"))
	}
	h.must(h.engine.Finish(h.ctx, a.ID, output(artifacts.Specification)))
	h.claim(r.ID)
}

// Between two attempts and while a run waits for a place nothing is under way, so the pause is at once.
func TestAPauseWithNothingUnderWayIsAtOnce(t *testing.T) {
	h := newHarness(t, nodes.Stops)
	r := h.auto("a")
	h.end(r.ID, failure("network"))
	h.must(h.engine.Pause(h.ctx, r.ID, ""))
	h.paused(r.ID)

	ready := h.auto("b")
	h.end(ready.ID, ask)
	h.answer(ready.ID)
	if h.run(ready.ID).Status != nodes.RunReady {
		t.Fatal(h.run(ready.ID).Status)
	}
	h.must(h.engine.Pause(h.ctx, ready.ID, ""))
	h.paused(ready.ID)
}

func (h *harness) answer(run string) {
	h.Helper()
	h.must(h.engine.Answer(h.ctx, run, []artifacts.Answer{{ID: "q1", Choice: "sqlite"}}))
}

// A paused run takes no place, holds no new task and is no failure.
func TestAPausedRunHoldsNothing(t *testing.T) {
	h := newHarness(t, nodes.Free)
	h.must(h.engine.SetParallel(h.ctx, h.project, 1))
	r := h.auto("a")
	a := h.claim(r.ID)
	h.must(h.engine.Pause(h.ctx, r.ID, ""))
	h.must(h.engine.Finish(h.ctx, a.ID, output(artifacts.Specification)))
	h.held(r.ID)
	if p := h.projectNow(); p.Failures != 0 || p.Suspended != "" {
		t.Errorf("%+v", p)
	}
	other := h.auto("b")
	h.follow(other.ID)
	if got := h.run(other.ID).Status; got != nodes.RunCompleted {
		t.Errorf("the next task: %s", got)
	}
}

// What the autopilot decides by the outcome of a stage it still decides, but it begins nothing, and
// no change of mode lifts a pause.
func TestNoModeLiftsAPause(t *testing.T) {
	h := newHarness(t, nodes.Stops)
	r := h.auto("a")
	h.end(r.ID, output(artifacts.Specification))
	h.must(h.engine.Pause(h.ctx, r.ID, ""))
	h.paused(r.ID)
	h.must(h.engine.SetRunMode(h.ctx, r.ID, nodes.AutopilotFree))
	h.paused(r.ID)
	if _, again, err := h.engine.Activate(h.ctx, h.project); err != nil || again {
		t.Errorf("activated: %v %v", again, err)
	}

	free := newHarness(t, nodes.Free)
	f := free.auto("a")
	a := free.claim(f.ID)
	free.must(free.engine.Pause(free.ctx, f.ID, ""))
	free.must(free.engine.Finish(free.ctx, a.ID, ask))
	if len(free.kind(f.ID, "answer")) != 1 {
		t.Fatal("the autopilot did not answer by itself")
	}
	free.held(f.ID)
}

// A run that replaced another for its class is held by the same request.
func TestAPauseGoesToTheRunOfAnotherClass(t *testing.T) {
	h := newHarness(t, nodes.Free)
	h.source.Proc = processtest.Process(process.T1, process.T2)
	r := h.auto("a")
	a := h.claim(r.ID)
	h.must(h.engine.Pause(h.ctx, r.ID, ""))
	h.must(h.engine.Finish(h.ctx, a.ID, fronted(artifacts.Specification, "class: T2")))
	next := h.last()
	if next.ID == r.ID {
		t.Fatal("no new run")
	}
	h.paused(next.ID)
	h.must(h.engine.Resume(h.ctx, next.ID, ""))
	if _, again, err := h.engine.Activate(h.ctx, h.project); err != nil || !again {
		t.Fatalf("resumed: %v %v", again, err)
	}
	h.claim(next.ID)
}

// An answer to a question does not begin a stage of a run that was asked to pause, and the run does
// not stand ready in front of new tasks.
func TestAnAnswerDoesNotStartAPausedRun(t *testing.T) {
	h := newHarness(t, nodes.Stops)
	r := h.auto("a")
	a := h.claim(r.ID)
	h.must(h.engine.Pause(h.ctx, r.ID, ""))
	h.must(h.engine.Finish(h.ctx, a.ID, ask))
	if got := h.run(r.ID); got.Need != nodes.NeedAnswer {
		t.Fatalf("%s %s", got.Status, got.Need)
	}
	h.answer(r.ID)
	h.paused(r.ID)
	if _, again, err := h.engine.Activate(h.ctx, h.project); err != nil || again {
		t.Errorf("activated: %v %v", again, err)
	}
	h.auto("b")
}

// A run that waits for the person is set aside at its question: that stays theirs to answer, and what
// comes after the answer does not begin.
func TestAPauseAtAQuestionHoldsWhatComesAfterTheAnswer(t *testing.T) {
	for _, back := range []bool{false, true} {
		h := newHarness(t, nodes.Off)
		files := &nodestest.Tasks{}
		h.engine.Tasks = files
		filedAll(h, files, "a")
		r, err := h.engine.StartManual(h.ctx, h.project, "a", "abc")
		h.must(err)
		h.end(r.ID, ask)
		h.must(h.engine.Pause(h.ctx, r.ID, ""))
		if got := h.run(r.ID); got.Need != nodes.NeedAnswer {
			t.Fatalf("the question is gone: %s", got.Need)
		}
		queue, err := h.engine.Queue(h.ctx, h.project)
		h.must(err)
		if len(queue.Items) != 1 || !queue.Items[0].RunPaused || queue.Items[0].Hold != nodes.HoldStopped {
			t.Errorf("%+v", queue.Items)
		}
		if back {
			h.must(h.engine.TakeBack(h.ctx, r.ID, ""))
		}
		h.must(h.engine.Answer(h.ctx, r.ID, []artifacts.Answer{{ID: "q1", Choice: "x"}}))
		_, err = h.engine.Claim(h.ctx, h.node(r.ID).ID)
		if got := h.run(r.ID); (got.Need == nodes.NeedPaused) == back {
			t.Errorf("taken back %v: %s %s %v", back, got.Status, got.Need, err)
		}
	}
}

func TestWhatAPauseRefuses(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.manual("a")
	h.end(r.ID, ask)
	if err := h.engine.Pause(nodes.As(h.ctx, journal.Who{Actor: journal.Agent}), r.ID, ""); !refused(err) {
		t.Errorf("an agent's pause of a run that waits for the person: %v", err)
	}
	h.must(h.engine.Cancel(h.ctx, r.ID, "no"))
	if err := h.engine.Pause(h.ctx, r.ID, ""); !refused(err) {
		t.Errorf("a finished run: %v", err)
	}
	if err := h.engine.Pause(h.ctx, "nothing", ""); !errors.Is(err, nodes.ErrNotFound) {
		t.Errorf("no run: %v", err)
	}
	b := h.manual("b")
	h.claim(b.ID)
	h.must(h.engine.Cancel(h.ctx, b.ID, ""))
	if err := h.engine.Pause(h.ctx, b.ID, ""); !refused(err) {
		t.Errorf("a run being cancelled: %v", err)
	}
}

// The time of a pause is nobody's waiting for an answer.
func TestAPauseIsNoWaiting(t *testing.T) {
	at := func(minute int, kind, reason string) journal.Event {
		return journal.Event{Type: kind, Reason: reason, OccurredAt: time.Date(2026, 12, 24, 12, minute, 0, 0, time.UTC)}
	}
	got := nodes.TimesOf([]journal.Event{
		at(0, "run.waiting", "question"), at(1, "run.waiting", "paused"), at(5, "run.running", ""),
	}, time.Time{})
	if got.Waiting != time.Minute || len(got.Spans) != 2 || !got.Spans[1].Paused || got.Spans[1].To.Sub(got.Spans[1].From) != 4*time.Minute {
		t.Fatalf("%+v", got)
	}
}

// sent is a finished manual run whose work was sent at the level merge.
func (h *harness) sent(task string) nodes.Run {
	h.Helper()
	h.shipping()
	h.must(h.engine.SetReach(h.ctx, h.project, reach.Merge))
	r := h.manual(task)
	for _, kind := range []artifacts.Kind{artifacts.Specification, artifacts.Change, artifacts.Verification, artifacts.Knowledge, artifacts.PullRequest} {
		h.end(r.ID, output(kind))
	}
	return h.run(r.ID)
}
