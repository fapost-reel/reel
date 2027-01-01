package lead_test

import (
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// breaking is a world whose agent ends every attempt with a fault of the kind while broken holds.
func breaking(w *world, kind executors.ErrorKind, broken *bool) {
	w.agent.do = func(req executors.Request) turn {
		if *broken && req.Executor.Runtime != executors.Reel {
			return outOfReach(kind)
		}
		return turn{}
	}
}

// when are the times of the events of a type, counted from the newest suspension.
func (w *world) when(kind string) (after []time.Duration) {
	w.t.Helper()
	w.read(func(tx nodes.Tx) error {
		all, err := tx.Events(0, 0)
		var since time.Time
		for _, e := range all {
			switch e.Type {
			case "autopilot.suspended":
				since, after = e.OccurredAt, nil
			case kind:
				after = append(after, e.OccurredAt.Sub(since).Round(time.Minute))
			}
		}
		return err
	})
	return after
}

func TestASuspensionPassesByItself(t *testing.T) {
	cases := []struct {
		name string
		// spoil breaks the world and gives what mends it.
		spoil func(w *world) (mend func())
		// stops says that the same happens to an autopilot with stops.
		stops bool
	}{
		{"a look at the queue", func(w *world) func() {
			w.outbox.refuse = fault{executors.Authentication}
			return func() { w.outbox.set(func(o *outbox) { o.refuse = nil }) }
		}, true},
		{"broken access", func(w *world) func() {
			broken := true
			breaking(w, executors.Authentication, &broken)
			return func() { broken = false }
		}, true},
		{"three failures", func(w *world) func() {
			broken := true
			breaking(w, executors.Validation, &broken)
			return func() { broken = false }
		}, false},
	}
	queued := func(t *testing.T, mode nodes.Switch) *world {
		w := newWorld(t)
		for i, id := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i"} {
			w.queue(id, i/2)
		}
		w.autopilot(mode)
		return w
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := queued(t, nodes.Free)
				mend := c.spoil(w)
				stop := w.daemon(w.store)
				defer stop()
				time.Sleep(8 * time.Hour)
				synctest.Wait()
				want := []time.Duration{30 * time.Minute, 90 * time.Minute, 210 * time.Minute, 450 * time.Minute}
				if got := w.when("autopilot.tried"); !slices.EqualFunc(got, want, func(a, b time.Duration) bool { return (a - b).Abs() <= 2*time.Minute }) {
					t.Fatalf("tried %v after the suspension %q", got, w.projectNow().Suspended)
				}
				mend()
				time.Sleep(5 * time.Hour)
				synctest.Wait()
				if p := w.projectNow(); p.Suspended != "" || p.Failures != 0 {
					t.Errorf("suspended %q after %d failures", p.Suspended, p.Failures)
				}
				last := w.runs()[len(w.runs())-1]
				if last.Status != nodes.RunCompleted {
					t.Error(w.state(last.ID))
				}
			})
		})
		if !c.stops {
			continue
		}
		t.Run(c.name+", with stops", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := queued(t, nodes.Stops)
				c.spoil(w)
				stop := w.daemon(w.store)
				defer stop()
				time.Sleep(8 * time.Hour)
				synctest.Wait()
				if p := w.projectNow(); p.Suspended == "" || w.said("autopilot.tried") != 0 {
					t.Errorf("suspended %q, tried %d times", p.Suspended, w.said("autopilot.tried"))
				}
			})
		})
	}
}

// What runs git changed: a person looks, and a person resumes.
func TestChangedFilesOfGitWaitForAPerson(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.queue("a", 0)
		broken := true
		breaking(w, executors.Authentication, &broken)
		w.autopilot(nodes.Free)
		stop := w.daemon(w.store)
		defer stop()
		time.Sleep(time.Minute)
		synctest.Wait()
		e := w.engine(w.store)
		w.must(e.HoldGit(w.ctx, root, []string{".git/config"}))
		w.must(e.Looked(w.ctx, w.project))
		broken = false
		time.Sleep(10 * time.Hour)
		synctest.Wait()
		if p := w.projectNow(); p.Suspended == "" || w.said("autopilot.tried") != 0 || w.agentStarts() != 1 {
			t.Errorf("suspended %q, tried %d times, started %d times", p.Suspended, w.said("autopilot.tried"), w.agentStarts())
		}
	})
}

// After three failures one new task is tried, however many places there are.
func TestAfterThreeFailuresOneTaskIsTried(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		for i, id := range []string{"a", "b", "c", "d", "e", "f"} {
			w.queue(id, i/2)
		}
		w.must(w.engine(w.store).SetParallel(w.ctx, w.project, 2))
		held := false
		w.agent.do = func(executors.Request) turn {
			if held {
				return turn{hold: true}
			}
			return outOfReach(executors.Validation)
		}
		w.autopilot(nodes.Free)
		stop := w.daemon(w.store)
		defer stop()
		time.Sleep(time.Minute)
		synctest.Wait()
		had := len(w.runs())
		if w.projectNow().Suspended == "" || had > 4 {
			t.Fatalf("suspended %q with %d runs", w.projectNow().Suspended, had)
		}
		held = true
		time.Sleep(6 * time.Hour)
		synctest.Wait()
		if got := len(w.runs()); got != had+1 {
			t.Errorf("%d runs after %d", got, had)
		}
	})
}

// A login that is broken is tried with the run that met it: no task is taken or closed, the person is
// told once, and what works again goes on, with an empty queue too.
func TestBrokenAccessTriesTheSameRun(t *testing.T) {
	for name, tasks := range map[string][]string{"more in the queue": {"a", "b"}, "an empty queue": {"a"}} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w, p := telling(t)
				for i, id := range tasks {
					w.queue(id, i)
				}
				broken := true
				breaking(w, executors.Authentication, &broken)
				w.autopilot(nodes.Free)
				stop := run(w, w.teller(w.store, p))
				defer stop()
				time.Sleep(10 * time.Minute)
				synctest.Wait()
				told := len(p.messages())
				time.Sleep(8 * time.Hour)
				synctest.Wait()
				runs := w.runs()
				if len(runs) != 1 || runs[0].Status != nodes.RunWaiting || runs[0].Need != nodes.NeedAccess || w.agentStarts() != 5 {
					t.Fatalf("%d runs, started %d times: %s", len(runs), w.agentStarts(), w.state(runs[0].ID))
				}
				if got := p.messages(); told == 0 || len(got) != told {
					t.Errorf("told %d times and then: %q", told, got)
				}
				broken = false
				time.Sleep(5 * time.Hour)
				synctest.Wait()
				if runs = w.runs(); len(runs) != len(tasks) {
					t.Fatalf("%d runs", len(runs))
				}
				for _, r := range runs {
					if r.Status != nodes.RunCompleted {
						t.Error(w.state(r.ID))
					}
				}
				if s := w.projectNow().Suspended; s != "" {
					t.Errorf("suspended %q", s)
				}
			})
		})
	}
}

// One run is tried at a time, and what works again lets the others follow.
func TestTheOtherRunsFollowATryThatWorked(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.must(w.engine(w.store).SetParallel(w.ctx, w.project, 2))
		a, b := w.auto("a", nodes.Free), w.auto("b", nodes.Free)
		broken := true
		breaking(w, executors.Authentication, &broken)
		stop := w.daemon(w.store)
		defer stop()
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		broken = false
		time.Sleep(25 * time.Minute)
		synctest.Wait()
		for _, id := range []string{a.ID, b.ID} {
			if got := w.run(id); got.Status != nodes.RunCompleted {
				t.Error(w.state(id))
			}
		}
		if n := w.said("autopilot.tried"); n != 2 || w.projectNow().Suspended != "" {
			t.Errorf("tried %d times, suspended %q", n, w.projectNow().Suspended)
		}
	})
}

// refusedAtShip is a world whose ship is refused for the configuration while broken holds.
func refusedAtShip(w *world, broken *bool) {
	w.agent.do = func(req executors.Request) turn {
		if req.Stage != process.Ship || !*broken {
			return turn{}
		}
		return turn{result: &executors.Result{Status: executors.Failed, Failure: executors.Failure{Kind: executors.Configuration, Message: "nothing was sent: git has no user.name"}}}
	}
}

func (w *world) promisesATry() (tries bool) {
	w.t.Helper()
	p := w.projectNow()
	w.read(func(tx nodes.Tx) (err error) { _, tries, err = nodes.NextTry(tx, p); return err })
	return tries
}

// A refused sending is not repeated blind: while the look does not show that nothing is in the way it
// waits, no other task is worked up to the same refusal, and the looks end.
func TestARefusedSendingIsNotRepeatedBlind(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		for i, id := range []string{"a", "b", "c", "d"} {
			w.queue(id, i)
		}
		broken := true
		refusedAtShip(w, &broken)
		w.autopilot(nodes.Free)
		stop := w.daemon(w.store)
		defer stop()
		time.Sleep(72 * time.Hour)
		synctest.Wait()
		if len(w.runs()) != 1 || w.sends() != 1 || w.projectNow().Suspended == "" || w.looksAtForge() != 10 {
			t.Fatalf("%d runs, sent %d times, looked %d times, suspended %q", len(w.runs()), w.sends(), w.looksAtForge(), w.projectNow().Suspended)
		}
		if w.promisesATry() {
			t.Error("the page promises a try that never comes")
		}
		// With the run gone nothing stands in the way of a new task.
		broken = false
		w.must(w.engine(w.store).Cancel(w.ctx, w.runs()[0].ID, "no"))
		time.Sleep(time.Hour)
		synctest.Wait()
		if len(w.runs()) != 4 || w.projectNow().Suspended != "" {
			t.Errorf("%d runs, suspended %q", len(w.runs()), w.projectNow().Suspended)
		}
	})
}

// A refused sending of which the forge shows nothing is made again once the pause is over, and what
// completes lifts the suspension. It takes no task with it.
func TestARefusedSendingIsMadeAgainAfterALook(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.queue("a", 0)
		w.queue("b", 1)
		broken := true
		refusedAtShip(w, &broken)
		w.outbox.sent = outThere(forge.HeldNone, forge.PullNone)
		w.autopilot(nodes.Free)
		stop := w.daemon(w.store)
		defer stop()
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		if w.sends() != 1 || w.looksAtForge() != 0 {
			t.Fatalf("sent %d times, looked %d times before the pause was over", w.sends(), w.looksAtForge())
		}
		broken = false
		time.Sleep(25 * time.Minute)
		synctest.Wait()
		for _, r := range w.runs() {
			if r.Status != nodes.RunCompleted {
				t.Error(w.state(r.ID))
			}
		}
		// The second send of the first task, and the only one of the second.
		if len(w.runs()) != 2 || w.sends() != 3 || w.looksAtForge() != 1 || w.said("autopilot.tried") != 2 || w.projectNow().Suspended != "" {
			t.Errorf("%d runs, sent %d times, looked %d times, suspended %q", len(w.runs()), w.sends(), w.looksAtForge(), w.projectNow().Suspended)
		}
	})
}

// A try of another refused run that works does not leave the refused sending behind.
func TestARefusedSendingFollowsAnotherTryThatWorked(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.must(w.engine(w.store).SetParallel(w.ctx, w.project, 2))
		broken := true
		w.agent.do = func(req executors.Request) turn {
			switch {
			case broken && req.Run.Task == "a" && req.Stage == process.Ship, broken && req.Run.Task == "b" && req.Executor.Runtime != executors.Reel:
				return outOfReach(executors.Authentication)
			}
			return turn{}
		}
		w.outbox.sent = outThere(forge.HeldNone, forge.PullNone)
		a, b := w.auto("a", nodes.Free), w.auto("b", nodes.Free)
		stop := w.daemon(w.store)
		defer stop()
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		broken = false
		time.Sleep(12 * time.Hour)
		synctest.Wait()
		for _, id := range []string{a.ID, b.ID} {
			if got := w.run(id); got.Status != nodes.RunCompleted {
				t.Error(w.state(id))
			}
		}
		if s := w.projectNow().Suspended; s != "" {
			t.Errorf("suspended %q", s)
		}
	})
}

// A person's pause on the refused run holds the try, and no new task goes past it.
func TestAPausedRunIsNotTried(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.queue("a", 0)
		w.queue("b", 1)
		broken := true
		breaking(w, executors.Authentication, &broken)
		w.autopilot(nodes.Free)
		stop := w.daemon(w.store)
		defer stop()
		time.Sleep(time.Minute)
		synctest.Wait()
		w.must(w.engine(w.store).Pause(w.ctx, w.runs()[0].ID, ""))
		time.Sleep(8 * time.Hour)
		synctest.Wait()
		if r := w.runs()[0]; len(w.runs()) != 1 || r.Need != nodes.NeedAccess || w.agentStarts() != 1 {
			t.Errorf("%d runs, started %d times: %s", len(w.runs()), w.agentStarts(), w.state(r.ID))
		}
	})
}

// Runs refused access beside three that failed follow too, once one of them went through.
func TestRefusedRunsFollowAfterThreeFailures(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.must(w.engine(w.store).SetParallel(w.ctx, w.project, 5))
		broken := true
		w.agent.do = func(req executors.Request) turn {
			if !broken {
				return turn{}
			}
			if req.Run.Task == "a" || req.Run.Task == "b" {
				return outOfReach(executors.Authentication)
			}
			return outOfReach(executors.Validation)
		}
		for _, id := range []string{"a", "b", "c", "d", "e"} {
			w.auto(id, nodes.Free)
		}
		stop := w.daemon(w.store)
		defer stop()
		time.Sleep(20 * time.Minute)
		synctest.Wait()
		if w.projectNow().Failures != 3 {
			t.Fatalf("%d failures", w.projectNow().Failures)
		}
		broken = false
		time.Sleep(3 * time.Hour)
		synctest.Wait()
		for _, r := range w.runs() {
			if (r.Task == "a" || r.Task == "b") && r.Status != nodes.RunCompleted {
				t.Errorf("%s: %s", r.Task, w.state(r.ID))
			}
		}
		if s := w.projectNow().Suspended; s != "" {
			t.Errorf("suspended %q", s)
		}
	})
}

// Another run that completes answers the failures, and not the refusal: the run that was refused is
// still tried again, and is not left waiting in a project that looks mended.
func TestARefusedRunIsNotForgottenWhenAnotherCompletes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.must(w.engine(w.store).SetParallel(w.ctx, w.project, 5))
		broken := true
		w.agent.do = func(req executors.Request) turn {
			switch {
			case req.Run.Task == "slow" || !broken:
				return turn{}
			case req.Run.Task == "refused":
				return outOfReach(executors.Authentication)
			}
			return outOfReach(executors.Validation)
		}
		w.agent.started = func(req executors.Request) {
			if req.Run.Task == "slow" {
				time.Sleep(time.Minute)
			}
		}
		for _, id := range []string{"refused", "b", "c", "d", "slow"} {
			w.auto(id, nodes.Free)
		}
		stop := w.daemon(w.store)
		defer stop()
		time.Sleep(20 * time.Minute)
		synctest.Wait()
		if p := w.projectNow(); p.Failures != 0 || p.Suspended == "" {
			t.Fatalf("%d failures, suspended %q", p.Failures, p.Suspended)
		}
		broken = false
		time.Sleep(3 * time.Hour)
		synctest.Wait()
		for _, r := range w.runs() {
			if r.Task == "refused" && r.Status != nodes.RunCompleted {
				t.Error(w.state(r.ID))
			}
		}
		if s := w.projectNow().Suspended; s != "" {
			t.Errorf("suspended %q", s)
		}
	})
}

func TestARestartKeepsTheDeadlineOfATry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.queue("a", 0)
		broken := true
		breaking(w, executors.Authentication, &broken)
		w.autopilot(nodes.Free)
		stop := w.daemon(w.store)
		time.Sleep(20 * time.Minute)
		stop()
		stop = w.daemon(w.store)
		defer stop()
		time.Sleep(12 * time.Minute)
		synctest.Wait()
		if got := w.when("autopilot.tried"); len(got) != 1 {
			t.Errorf("tried %v", got)
		}
	})
}
