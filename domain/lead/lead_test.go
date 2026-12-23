package lead_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

var whole = []string{"analyze", "implement", "verify", "consolidate", "ship"}

// One step at a time of a run, however many events wake the leader.
func TestARunIsLedOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.unasked()
		r := w.manual("a")
		stop := w.daemon(w.store)
		defer stop()
		settle()
		if w.run(r.ID).Status != nodes.RunCompleted || !slices.Equal(w.agent.stages(), whole) {
			t.Fatal(w.state(r.ID))
		}
		// What each stage is told: its instruction and knowledge, but for Reel's own.
		for _, req := range w.agent.requests() {
			reel := req.Executor.Runtime == executors.Reel
			if reel != (len(req.Instruction) == 0 && req.InstructionVersion == "" && len(req.Knowledge) == 0) ||
				req.Run.ID != r.ID || req.Run.Task != "a" || req.Run.Repository != root || req.Run.Account != "octocat" ||
				!req.Run.StartedAt.Equal(r.CreatedAt) || req.Tree != r.Tree || req.BaseCommit != head || len(req.Inputs) == 0 {
				t.Errorf("%s: %+v", req.Stage, req)
			}
		}
		if got := w.events(r.ID, "executor.note"); len(got) != 5 {
			t.Errorf("%d events of the executor, want one of each attempt", len(got))
		}

		// Held in a stage while other runs' events keep waking the leader, it is started once.
		w.agent.do = func(req executors.Request) turn { return turn{hold: req.Run.Task == "b"} }
		b := w.manual("b")
		settle()
		for _, id := range []string{"c", "d"} {
			w.task(id)
			time.Sleep(time.Second)
		}
		settle()
		if got := w.statuses(b.ID); !slices.Equal(got, []nodes.AttemptStatus{nodes.AttemptRunning}) || len(w.agent.requests()) != 6 {
			t.Errorf("held: %s", w.state(b.ID))
		}
	})
}

// What goes wrong inside Reel is not tried again: each try would cost tokens and end the same.
func TestAnInternalErrorIsNotRepeated(t *testing.T) {
	spec := content(artifacts.Specification)
	for name, c := range map[string]struct {
		damage  func(*world)
		started []string
	}{
		"the request cannot be built": {func(w *world) {
			w.content.noGet = func(b []byte) bool { return bytes.Equal(b, spec) }
		}, []string{"analyze"}},
		"the result cannot be kept": {func(w *world) {
			w.content.noPut = func(b []byte) bool { return bytes.Equal(b, content(artifacts.Change)) }
		}, []string{"analyze", "implement"}},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				r := w.manual("a")
				c.damage(w)
				stop := w.daemon(w.store)
				defer stop()
				settle()
				got := w.run(r.ID)
				attempts := w.statuses(r.ID)
				if got.Status != nodes.RunWaiting || got.Need != nodes.NeedUnknown || len(attempts) != 2 || attempts[1] != nodes.AttemptUnknown || !slices.Equal(w.agent.stages(), c.started) {
					t.Error(w.state(r.ID))
				}
			})
		})
	}

	// Where even that cannot be written, the run is left as it is and not led again.
	t.Run("nothing can be written", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			r := w.manual("a")
			store := &full{Store: w.store}
			w.agent.ended = func(executors.Request) { store.full.Store(true) }
			stop := w.daemon(store)
			defer stop()
			settle()
			store.full.Store(false)
			w.task("b")
			settle()
			if got := w.statuses(r.ID); !slices.Equal(got, []nodes.AttemptStatus{nodes.AttemptRunning}) || len(w.agent.requests()) != 1 {
				t.Error(w.state(r.ID))
			}
		})
	})

	// A start that says what is wrong is an ordinary result of the attempt.
	t.Run("a start that fails", func(t *testing.T) {
		for name, c := range map[string]struct {
			err  error
			need nodes.Need
			runs int
			slow time.Duration
		}{
			"nobody knows":   {errors.New("broken"), nodes.NeedUnknown, 1, 0},
			"network":        {fault{executors.Network}, nodes.NeedAttempts, 2, 30 * time.Second},
			"provider limit": {fault{executors.ProviderLimit}, nodes.NeedAttempts, 2, 30 * time.Second},
			"timeout":        {fault{executors.Timeout}, nodes.NeedAttempts, 2, 0},
			"configuration":  {fault{executors.Configuration}, nodes.NeedAccess, 1, 0},
		} {
			t.Run(name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					w := newWorld(t)
					var at []time.Time
					w.agent.do = func(executors.Request) turn {
						at = append(at, time.Now())
						return turn{startErr: c.err}
					}
					r := w.manual("a")
					stop := w.daemon(w.store)
					defer stop()
					settle()
					if got := w.run(r.ID); got.Status != nodes.RunWaiting || got.Need != c.need || len(at) != c.runs {
						t.Fatal(w.state(r.ID))
					}
					if c.runs == 2 {
						if waited := at[1].Sub(at[0]); waited < c.slow || waited > c.slow+time.Second {
							t.Errorf("the next attempt came after %s, want %s", waited, c.slow)
						}
					}
				})
			})
		}
	})

	t.Run("no such runtime", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			r := w.manual("a")
			l := w.leader(w.store)
			delete(l.Runtimes, "claude-code")
			stop := run(w, l)
			defer stop()
			settle()
			if got := w.run(r.ID); got.Need != nodes.NeedAccess {
				t.Error(w.state(r.ID))
			}
		})
	})
}

// A person's answer, a confirmation or a repeat makes the run go on, without anybody calling the
// leader.
func TestAnAnsweredRunGoesOn(t *testing.T) {
	question := &executors.Result{Status: executors.Completed, Kind: artifacts.Questions, Artifact: []byte(
		`{"questions":[{"id":"q1","text":"Which store?","options":["sqlite","postgres"],"recommended":"sqlite","reason":"one machine"}]}`)}
	for _, mode := range []nodes.Switch{nodes.Off, nodes.Stops} {
		t.Run(string(mode), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.unasked()
				asked := false
				w.agent.do = func(executors.Request) turn {
					if asked {
						return turn{}
					}
					asked = true
					return turn{result: question}
				}
				var r nodes.Run
				if mode == nodes.Off {
					r = w.manual("a")
				} else {
					r = w.auto("a", mode)
				}
				stop := w.daemon(w.store)
				defer stop()
				settle()
				if got := w.run(r.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedAnswer {
					t.Fatal(w.state(r.ID))
				}
				w.must(w.engine(w.store).Answer(w.ctx, r.ID, []artifacts.Answer{{ID: "q1", Choice: "sqlite"}}))
				time.Sleep(time.Second)
				synctest.Wait()
				if got := w.run(r.ID); got.Status != nodes.RunCompleted {
					t.Error(w.state(r.ID))
				}
			})
		})
	}
}

// The tree of an autopilot run that completed is removed, one that is left to look at is not.
func TestTheTreeOfACompletedRunGoes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		done := w.auto("a", nodes.Free)
		stop := w.daemon(w.store)
		defer stop()
		settle()
		w.agent.do = func(executors.Request) turn {
			return turn{startErr: fault{executors.Timeout}}
		}
		failed := w.auto("b", nodes.Free)
		settle()
		if w.run(done.ID).Status != nodes.RunCompleted || w.run(failed.ID).Status != nodes.RunWaiting && w.run(failed.ID).Status != nodes.RunFailed {
			t.Fatal(w.state(done.ID), w.state(failed.ID))
		}
		if got := w.trees.gone(); !slices.Equal(got, []string{done.Tree}) {
			t.Errorf("removed %v", got)
		}
	})
}

// One read or write that fails, as with a locked database, leaves no run idle, whatever the leader
// was about to do for it.
// readyRun is an autopilot run that a person answered and that waits for a slot.
func (w *world) readyRun(daemon func() (stop func())) (r nodes.Run, stop func()) {
	w.t.Helper()
	asked := false
	w.agent.do = func(executors.Request) turn {
		if asked {
			return turn{}
		}
		asked = true
		return turn{result: &executors.Result{Status: executors.Completed, Kind: artifacts.Questions, Artifact: []byte(
			`{"questions":[{"id":"q1","text":"Which store?","options":["sqlite","postgres"],"recommended":"sqlite","reason":"one machine"}]}`)}}
	}
	r = w.auto("a", nodes.Stops)
	stop = daemon()
	settle()
	w.must(w.engine(w.store).Answer(w.ctx, r.ID, []artifacts.Answer{{ID: "q1", Choice: "sqlite"}}))
	return r, stop
}

// Reading a process starts git, so while it cannot be read it is asked for now and then, however
// much happens beside it, and the run goes on by itself once it can be.
func TestAnUnreadableProcessIsAskedForNowAndThen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		var reads atomic.Int32
		// Loaded comes right before Err is read, so the lock orders the two.
		var mu sync.Mutex
		fail := func(err error) {
			mu.Lock()
			defer mu.Unlock()
			w.source.Err = err
		}
		w.source.Loaded = func(string, string) {
			mu.Lock()
			defer mu.Unlock()
			reads.Add(1)
		}
		r, stop := w.readyRun(func() func() {
			stop := w.daemon(w.store)
			settle()
			fail(errors.New("git does not answer"))
			return stop
		})
		defer stop()
		for n := range 20 {
			time.Sleep(time.Second)
			w.reach([]reach.Level{reach.Branch, reach.PullRequest}[n%2])
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		reads.Store(0)
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		if n := reads.Load(); n < 10 || n > 21 {
			t.Errorf("read %d times in ten minutes", n)
		}
		fail(nil)
		settle()
		if w.run(r.ID).Status != nodes.RunCompleted {
			t.Error(w.state(r.ID))
		}
	})
}

// undone is a store that takes a change and then fails to keep it, for as long as it is told to.
type undone struct {
	nodes.Store
	failing atomic.Bool
	failed  atomic.Int32
}

func (u *undone) Write(ctx context.Context, fn func(nodes.Tx) error) error {
	return u.Store.Write(ctx, func(tx nodes.Tx) error {
		if err := fn(tx); err != nil || !u.failing.Load() {
			return err
		}
		if u.failed.Add(1) > 1000 {
			u.failing.Store(false)
		}
		return errors.New("the disk is full")
	})
}

// A slot that cannot be written is tried again at the next look, not at once and for ever.
func TestAStoreThatKeepsNothingIsNotSpunOn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		store := &undone{Store: w.store}
		r, stop := w.readyRun(func() func() {
			stop := w.daemon(store)
			settle()
			store.failing.Store(true)
			return stop
		})
		defer stop()
		time.Sleep(10 * time.Second)
		synctest.Wait()
		if n := store.failed.Load(); n < 2 || n > 200 {
			t.Errorf("tried %d times in ten seconds", n)
		}
		store.failing.Store(false)
		settle()
		if w.run(r.ID).Status != nodes.RunCompleted {
			t.Error(w.state(r.ID))
		}
	})
}

func TestAPassingErrorLeavesNoRunIdle(t *testing.T) {
	question := &executors.Result{Status: executors.Completed, Kind: artifacts.Questions, Artifact: []byte(
		`{"questions":[{"id":"q1","text":"Which store?","options":["sqlite","postgres"],"recommended":"sqlite","reason":"one machine"}]}`)}
	first := func(once turn) func(executors.Request) turn {
		done := false
		return func(executors.Request) turn {
			if done {
				return turn{}
			}
			done = true
			return once
		}
	}
	for name, begin := range map[string]func(*world) (nodes.Run, func()){
		"a start": func(w *world) (nodes.Run, func()) { return w.manual("a"), func() {} },
		"an answer to an autopilot run": func(w *world) (nodes.Run, func()) {
			w.agent.do = first(turn{result: question})
			r := w.auto("a", nodes.Stops)
			settle()
			return r, func() {
				w.must(w.engine(w.store).Answer(w.ctx, r.ID, []artifacts.Answer{{ID: "q1", Choice: "sqlite"}}))
			}
		},
		"a cancel": func(w *world) (nodes.Run, func()) {
			w.agent.do = first(turn{hold: true})
			r := w.manual("a")
			settle()
			return r, func() { w.must(w.engine(w.store).Cancel(w.ctx, r.ID, "enough")) }
		},
	} {
		for _, kind := range []string{"read", "write"} {
			// The number says at which step of the look the error falls.
			for n := int32(1); n <= 8; n++ {
				t.Run(fmt.Sprintf("%s, %s %d", name, kind, n), func(t *testing.T) {
					synctest.Test(t, func(t *testing.T) {
						w := newWorld(t)
						store := &full{Store: w.store}
						stop := w.daemon(store)
						defer stop()
						settle()
						r, act := begin(w)
						if kind == "read" {
							store.reads.Store(n)
						} else {
							store.writes.Store(n)
						}
						act()
						settle()
						// An attempt that broke inside Reel waits for a person; nothing may just stand still.
						if got := w.run(r.ID).Status; got == nodes.RunRunning || got == nodes.RunReady {
							t.Fatal(w.state(r.ID))
						}
					})
				})
			}
		}
	}
}
