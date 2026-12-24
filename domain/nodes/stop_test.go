package nodes_test

import (
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

var stoppedBy = executors.Result{Status: executors.Stopped}

// stop claims an attempt and asks to stop it.
func (h *harness) stop(run string) nodes.Attempt {
	h.Helper()
	a := h.claim(run)
	h.must(h.engine.Stop(h.ctx, run, a.ID, "it was rewriting the parser"))
	if asked, err := h.engine.StopRequested(h.ctx, a.ID); err != nil || !asked {
		h.Fatalf("not recorded: %v %v", asked, err)
	}
	return a
}

func (h *harness) isStopped(run string) {
	h.Helper()
	got := h.run(run)
	if n := h.node(run); got.Status != nodes.RunWaiting || got.Need != nodes.NeedStopped || n.Status != nodes.NodeCancelled {
		h.Fatalf("%s %s, node %s: want a stopped stage", got.Status, got.Need, n.Status)
	}
}

// A stage a person stopped is no failure of the task or of the runtime, and is run again whole.
func TestAStopIsNoFailure(t *testing.T) {
	ends := map[string]executors.Result{
		"stopped": stoppedBy, "failed": failure(executors.Crash), "failed of access": failure(executors.Authentication),
	}
	for name, res := range ends {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, nodes.Free)
			r := h.auto("a")
			a := h.stop(r.ID)
			h.must(h.engine.Finish(h.ctx, a.ID, res))
			h.isStopped(r.ID)
			if p := h.projectNow(); p.Failures != 0 || p.Suspended != "" {
				t.Errorf("%d failures, suspended %q", p.Failures, p.Suspended)
			}
			first := h.node(r.ID)
			h.must(h.engine.Repeat(h.ctx, r.ID))
			n := h.node(r.ID)
			if n.ID == first.ID || n.From != first.ID || n.Stage != first.Stage || n.MaxAttempts != first.MaxAttempts {
				t.Fatalf("%+v", n)
			}
			_, _, err := h.engine.Activate(h.ctx, h.project)
			h.must(err)
			h.follow(r.ID)
		})
	}
}

// An outcome nobody knows waits for the person in every mode, and is counted against nothing.
func TestAStopOfUnknownOutcome(t *testing.T) {
	h := newHarness(t, nodes.Free)
	r := h.auto("a")
	a := h.stop(r.ID)
	h.must(h.engine.Finish(h.ctx, a.ID, executors.Result{Status: executors.Undetermined}))
	if got := h.run(r.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedUnknown {
		t.Fatalf("%s %s", got.Status, got.Need)
	}
	if p := h.projectNow(); p.Failures != 0 || len(h.kind(r.ID, "retry")) != 0 {
		t.Errorf("%d failures, %d retries by itself", p.Failures, len(h.kind(r.ID, "retry")))
	}
}

// A request that comes after the attempt ended stops nothing and touches nothing after it.
func TestAStopOfAnAttemptThatEnded(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.manual("a")
	a := h.claim(r.ID)
	h.must(h.engine.Finish(h.ctx, a.ID, output(artifacts.Specification)))
	if err := h.engine.Stop(h.ctx, r.ID, a.ID, ""); !refused(err) {
		t.Fatalf("stopped what had ended: %v", err)
	}
	next := h.claim(r.ID)
	if err := h.engine.Stop(h.ctx, r.ID, a.ID, ""); !refused(err) {
		t.Fatalf("stopped the one before: %v", err)
	}
	if asked, err := h.engine.StopRequested(h.ctx, next.ID); err != nil || asked || len(h.kind(r.ID, "stop")) != 0 {
		t.Errorf("the next attempt is asked to stop: %v %v", asked, err)
	}
}

// A result that was faster than the stop is kept, and then nothing more is begun.
func TestAStopThatCameTooLate(t *testing.T) {
	t.Run("a result", func(t *testing.T) {
		h := newHarness(t, nodes.Off)
		r := h.manual("a")
		first := h.node(r.ID)
		a := h.stop(r.ID)
		h.must(h.engine.Finish(h.ctx, a.ID, output(artifacts.Specification)))
		if h.nodesOf(r.ID)[0].Status != nodes.NodeCompleted || h.nodesOf(r.ID)[0].ID != first.ID {
			t.Fatal("the result is lost")
		}
		if paused := h.kind(r.ID, "pause"); len(paused) != 1 || paused[0].By != "reel" {
			t.Fatalf("%+v", paused)
		}
		h.held(r.ID)
	})
	t.Run("a question", func(t *testing.T) {
		h := newHarness(t, nodes.Free)
		r := h.auto("a")
		a := h.stop(r.ID)
		h.must(h.engine.Finish(h.ctx, a.ID, ask))
		h.held(r.ID)
	})
	t.Run("another class", func(t *testing.T) {
		h := newHarness(t, nodes.Free)
		h.source.Proc = processtest.Process(process.T1, process.T2)
		r := h.auto("a")
		a := h.stop(r.ID)
		h.must(h.engine.Finish(h.ctx, a.ID, fronted(artifacts.Specification, "class: T2")))
		if next := h.last(); next.ID == r.ID {
			t.Fatal("no new run")
		} else {
			h.paused(next.ID)
		}
	})
}
