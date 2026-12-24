package lead_test

import (
	"errors"
	"slices"
	"testing"
	"testing/synctest"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
)

// holding keeps every attempt of the stage at work until it is stopped.
func holding(stage string) func(executors.Request) turn {
	return func(req executors.Request) turn { return turn{hold: req.Stage == stage} }
}

// stopLast asks to stop the newest attempt of a run.
func (w *world) stopLast(run string) string {
	w.t.Helper()
	list := w.attempts(run)
	a := list[len(list)-1].ID
	w.must(w.engine(w.store).Stop(w.ctx, run, a, ""))
	return a
}

func TestAStopEndsItsProcess(t *testing.T) {
	for _, stage := range []string{"implement", "ship"} {
		t.Run(stage, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.unasked()
				w.agent.do = holding(stage)
				asked := false
				w.agent.cancelled = func(executors.Request) { asked = true }
				r := w.manual("a")
				stop := w.daemon(w.store)
				defer stop()
				settle()
				w.stopLast(r.ID)
				settle()
				got := w.statuses(r.ID)
				if !asked || w.run(r.ID).Need != nodes.NeedStopped || got[len(got)-1] != nodes.AttemptCancelled {
					t.Fatal(w.state(r.ID))
				}
				if n := len(w.agent.requests()); n != len(got) {
					t.Errorf("%d started for %d attempts", n, len(got))
				}
			})
		})
	}
}

// A process that does not end is not called stopped.
func TestAStopThatDoesNotEndIsNotStopped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.unasked()
		w.agent.do = func(req executors.Request) turn { return turn{deaf: req.Stage == "implement"} }
		asked := false
		w.agent.cancelled = func(executors.Request) { asked = true }
		r := w.manual("a")
		stop := w.daemon(w.store)
		defer stop()
		settle()
		w.stopLast(r.ID)
		settle()
		if got := w.run(r.ID); !asked || got.Status != nodes.RunRunning {
			t.Fatal(asked, w.state(r.ID))
		}
	})
}

func TestAStopOfOneRunLeavesTheOther(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.unasked()
		w.must(w.engine(w.store).SetParallel(w.ctx, w.project, 2))
		w.must(w.engine(w.store).SetMachineParallel(w.ctx, 2))
		w.agent.do = holding("implement")
		a, b := w.auto("a", nodes.Stops), w.auto("b", nodes.Stops)
		stop := w.daemon(w.store)
		defer stop()
		settle()
		w.stopLast(a.ID)
		settle()
		if w.run(a.ID).Need != nodes.NeedStopped || w.run(b.ID).Status != nodes.RunRunning {
			t.Fatal(w.state(a.ID), w.state(b.ID))
		}
		if got := w.statuses(b.ID); got[len(got)-1] != nodes.AttemptRunning {
			t.Error(got)
		}
	})
}

// A request for the attempt before the one at work stops nothing.
func TestAStopOfTheAttemptBefore(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.unasked()
		tries := 0
		w.agent.do = func(req executors.Request) turn {
			if req.Stage != "implement" {
				return turn{}
			}
			if tries++; tries == 1 {
				return turn{result: &executors.Result{Status: executors.Failed, Failure: executors.Failure{Kind: executors.Network}}}
			}
			return turn{hold: true}
		}
		var cancelled []string
		w.agent.cancelled = func(req executors.Request) { cancelled = append(cancelled, req.Attempt) }
		r := w.manual("a")
		stop := w.daemon(w.store)
		defer stop()
		settle()
		list := w.attempts(r.ID)
		first, second := list[1].ID, list[2].ID
		if err := w.engine(w.store).Stop(w.ctx, r.ID, first, ""); !errors.Is(err, nodes.ErrRefused) {
			t.Fatal(err)
		}
		settle()
		if len(cancelled) != 0 || w.run(r.ID).Status != nodes.RunRunning {
			t.Fatal(cancelled, w.state(r.ID))
		}
		w.stopLast(r.ID)
		settle()
		if !slices.Equal(cancelled, []string{second}) {
			t.Error(cancelled)
		}
	})
}
