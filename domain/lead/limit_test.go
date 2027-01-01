package lead_test

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
)

// outOfReach is how an attempt of an agent ends for a fault of the provider or of the way to it.
func outOfReach(kind executors.ErrorKind) turn {
	return turn{result: &executors.Result{Status: executors.Failed, Failure: executors.Failure{Kind: kind, Message: "no"}}}
}

// agentStarts are the attempts an agent was started for; Reel's own stages are none.
func (w *world) agentStarts() (n int) {
	for _, req := range w.agent.requests() {
		if req.Executor.Runtime != executors.Reel {
			n++
		}
	}
	return n
}

// limited is a world without stops whose agent ends every attempt as does says, nil completing it.
func limited(t *testing.T, does func() *turn, tasks ...string) *world {
	w := newWorld(t)
	for i, id := range tasks {
		w.queue(id, i)
	}
	w.agent.do = func(req executors.Request) turn {
		if req.Executor.Runtime != executors.Reel {
			if failed := does(); failed != nil {
				return *failed
			}
		}
		return turn{}
	}
	w.autopilot(nodes.Free)
	return w
}

// A limit of the subscription and a network that is down say nothing of a task: no run is closed for
// them, no task is used up, and the work goes on by itself once it can.
func TestALimitUsesUpNoTask(t *testing.T) {
	for _, kind := range []executors.ErrorKind{executors.ProviderLimit, executors.Network} {
		t.Run(string(kind), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				down := true
				w := limited(t, func() *turn {
					if down {
						failed := outOfReach(kind)
						return &failed
					}
					return nil
				}, "a", "b", "c")
				stop := w.daemon(w.store)
				defer stop()
				time.Sleep(3 * time.Hour)
				synctest.Wait()
				for _, r := range w.runs() {
					if r.Status != nodes.RunRunning {
						t.Errorf("%s: %s", r.Task, w.state(r.ID))
					}
				}
				if p := w.projectNow(); p.Suspended != "" || p.Failures != 0 {
					t.Errorf("suspended %q after %d failures", p.Suspended, p.Failures)
				}
				// A pause that grows, not one try after another.
				if n := w.agentStarts(); n < 6 || n > 14 {
					t.Errorf("started %d times in three hours", n)
				}
				down = false
				time.Sleep(2 * time.Hour)
				synctest.Wait()
				runs := w.runs()
				if len(runs) != 3 {
					t.Fatalf("%d runs", len(runs))
				}
				for _, r := range runs {
					if r.Status != nodes.RunCompleted {
						t.Errorf("%s: %s", r.Task, w.state(r.ID))
					}
				}
			})
		})
	}
}

// A fault of its own that follows a limit is the stage's first attempt, and the next one is made.
func TestALimitLeavesTheAttemptsOfAStage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		kinds := []executors.ErrorKind{executors.ProviderLimit, executors.Network, executors.Network, executors.Crash}
		w := limited(t, func() *turn {
			if len(kinds) == 0 {
				return nil
			}
			failed := outOfReach(kinds[0])
			kinds = kinds[1:]
			return &failed
		}, "a")
		stop := w.daemon(w.store)
		defer stop()
		time.Sleep(time.Hour)
		synctest.Wait()
		if r := w.runs()[0]; r.Status != nodes.RunCompleted || w.projectNow().Failures != 0 {
			t.Error(w.state(r.ID))
		}
	})
}

// resetting is a world whose first attempt meets a limit that the provider says ends after in.
func resetting(t *testing.T, in time.Duration, starts *[]time.Time) (w *world, reset time.Time) {
	reset = time.Now().Add(in)
	w = limited(t, func() *turn {
		*starts = append(*starts, time.Now())
		if !time.Now().Before(reset) {
			return nil
		}
		failed := outOfReach(executors.ProviderLimit)
		failed.result.ResetsAt = reset
		return &failed
	}, "a")
	return w, reset
}

func TestAKnownResetIsWaitedFor(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var starts []time.Time
		w, reset := resetting(t, 5*time.Hour, &starts)
		stop := w.daemon(w.store)
		defer stop()
		time.Sleep(6 * time.Hour)
		synctest.Wait()
		if len(starts) < 2 || starts[1].Before(reset) || starts[1].After(reset.Add(time.Minute)) {
			t.Fatalf("started at %v, the limit ends at %v", starts, reset)
		}
		if r := w.runs()[0]; r.Status != nodes.RunCompleted {
			t.Error(w.state(r.ID))
		}
	})
}

// A reset that has passed says nothing of when to try: the pause grows as without one.
func TestAResetInThePastIsNoPause(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := limited(t, func() *turn {
			failed := outOfReach(executors.ProviderLimit)
			failed.result.ResetsAt = time.Now().Add(-time.Hour)
			return &failed
		}, "a")
		stop := w.daemon(w.store)
		defer stop()
		time.Sleep(time.Hour)
		synctest.Wait()
		if n := w.agentStarts(); n < 5 || n > 9 {
			t.Errorf("started %d times in an hour", n)
		}
		if r := w.runs()[0]; r.Status != nodes.RunRunning {
			t.Error(w.state(r.ID))
		}
	})
}

// The deadline stands in the journal, so a new daemon starts nothing early.
func TestARestartKeepsTheWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var starts []time.Time
		w, _ := resetting(t, 2*time.Hour, &starts)
		stop := w.daemon(w.store)
		time.Sleep(10 * time.Minute)
		stop()
		stop = w.daemon(w.store)
		defer stop()
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		if len(starts) != 1 {
			t.Fatalf("started at %v", starts)
		}
		time.Sleep(2 * time.Hour)
		synctest.Wait()
		if r := w.runs()[0]; len(starts) < 2 || r.Status != nodes.RunCompleted {
			t.Errorf("started %d times: %s", len(starts), w.state(r.ID))
		}
	})
}

// A person's word does not wait for the provider.
func TestAPersonDoesNotWaitForALimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var starts []time.Time
		w, _ := resetting(t, 24*time.Hour, &starts)
		stop := w.daemon(w.store)
		defer stop()
		time.Sleep(5 * time.Minute)
		synctest.Wait()
		r := w.runs()[0]
		e := w.engine(w.store)
		w.must(e.Pause(w.ctx, r.ID, ""))
		time.Sleep(time.Minute)
		synctest.Wait()
		if got := w.run(r.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedPaused || len(starts) != 1 {
			t.Fatalf("after a pause: %s", w.state(r.ID))
		}
		w.must(e.Resume(w.ctx, r.ID, ""))
		time.Sleep(time.Minute)
		synctest.Wait()
		if len(starts) != 1 {
			t.Fatalf("a resumed run is tried before the reset: %s", w.state(r.ID))
		}
		// "Try now" on the page.
		w.must(e.ResumeAutopilot(w.ctx, w.project))
		time.Sleep(time.Minute)
		synctest.Wait()
		if len(starts) < 2 {
			t.Errorf("not tried: %s", w.state(r.ID))
		}
	})
}

// Work that is cut after the provider answered costs tokens each time, so only so much of it is let pass.
func TestWorkCutAgainAndAgainEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := limited(t, func() *turn {
			failed := outOfReach(executors.Network)
			failed.result.Model = "opus"
			return &failed
		}, "a")
		stop := w.daemon(w.store)
		defer stop()
		time.Sleep(12 * time.Hour)
		synctest.Wait()
		// Five are forgiven, and then the two attempts of the node.
		if r := w.runs()[0]; r.Status != nodes.RunFailed || w.agentStarts() != 7 {
			t.Errorf("started %d times: %s", w.agentStarts(), w.state(r.ID))
		}
	})
}

// A run or a project switched to stops while it waits goes on, and then asks as with stops.
func TestAWaitSwitchedToStopsDoesNotHang(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := limited(t, func() *turn {
			failed := outOfReach(executors.Network)
			return &failed
		}, "a")
		stop := w.daemon(w.store)
		defer stop()
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		r := w.runs()[0]
		w.must(w.engine(w.store).SetRunMode(w.ctx, r.ID, nodes.AutopilotStop))
		w.autopilot(nodes.Stops)
		time.Sleep(2 * time.Hour)
		synctest.Wait()
		if got := w.run(r.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedAttempts {
			t.Error(w.state(r.ID))
		}
	})
}

// A run a person started is tried twice and then asks, as before.
func TestAManualRunStopsAtALimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.agent.do = func(executors.Request) turn { return outOfReach(executors.ProviderLimit) }
		r := w.manual("a")
		stop := w.daemon(w.store)
		defer stop()
		settle()
		if got := w.run(r.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedAttempts || w.agentStarts() != 2 {
			t.Error(w.state(r.ID))
		}
	})
}
