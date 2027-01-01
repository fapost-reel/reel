package lead_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/knowledge"
	"github.com/fapost-reel/reel/domain/nodes"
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
				!req.Run.StartedAt.Equal(r.CreatedAt) || req.Tree != r.Tree || req.BaseCommit != head || len(req.Inputs) == 0 || req.Language != nil {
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

// A run that started has its route, so it goes on after an answer also when git does not give the
// project's process.
func TestAReadyRunNeedsNoProcessToGoOn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		r, stop := w.readyRun(func() func() {
			stop := w.daemon(w.store)
			settle()
			w.source.Err = errors.New("git does not answer")
			return stop
		})
		defer stop()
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

// unwritten refuses the first write that holds how the checks ended.
type unwritten struct {
	nodes.Store
	failed atomic.Bool
}

type noting struct {
	nodes.Tx
	seen bool
}

func (c *noting) AppendCheckResult(r journal.CheckResult) error {
	c.seen = true
	return c.Tx.AppendCheckResult(r)
}

func (u *unwritten) Write(ctx context.Context, fn func(nodes.Tx) error) error {
	return u.Store.Write(ctx, func(tx nodes.Tx) error {
		c := &noting{Tx: tx}
		if err := fn(c); err != nil || !c.seen || !u.failed.CompareAndSwap(false, true) {
			return err
		}
		return errors.New("the disk is full")
	})
}

// A result that cannot be written leaves the attempt unknown, with how its checks ended all the same.
func TestTheChecksOfAResultThatCannotBeWrittenAreKept(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		res := &executors.Result{Status: executors.Failed, Failure: executors.Failure{Kind: executors.Timeout}, CheckResults: []journal.CheckEnd{
			{Profile: "go", Check: "tests", State: "incomplete", Availability: journal.NotApplicable, Source: "checks", MethodVersion: "1"}}}
		w.agent.do = func(executors.Request) turn { return turn{result: res} }
		r := w.manual("a")
		stop := w.daemon(&unwritten{Store: w.store})
		defer stop()
		settle()
		var kept []journal.CheckResult
		w.must(w.store.Read(w.ctx, func(tx nodes.Tx) (err error) { kept, err = tx.CheckResults(r.ID); return err }))
		if !slices.Equal(w.statuses(r.ID), []nodes.AttemptStatus{nodes.AttemptUnknown}) || len(kept) != 1 {
			t.Error(w.state(r.ID), kept)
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

// knows gives a world's source a commit with the global documents and one more.
func knows(more string) knowledge.Base {
	b := knowledge.Base{Docs: map[string][]byte{}, Tree: map[string]knowledge.File{}}
	for i, name := range []string{"GLOSSARY", "ARCHITECTURE", "RULES", "always"} {
		path := ".ai/knowledge/" + name + ".md"
		content := name + "\n"
		if name == "always" {
			content = "---\nid: always\nstatus: active\nload: always\n" + more + "---\n"
		}
		b.Docs[path] = []byte(content)
		b.Tree[path] = knowledge.File{Object: strings.Repeat(strconv.Itoa(i), 40), Regular: true}
	}
	return b
}

func TestWhatAnAttemptIsGivenIsRecordedBeforeItStarts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.unasked()
		w.source.Knows = knows("")
		var mu sync.Mutex
		recorded := map[string]int{}
		w.agent.started = func(req executors.Request) {
			mu.Lock()
			defer mu.Unlock()
			recorded[req.Attempt] = len(w.events(req.Run.ID, "knowledge.given"))
		}
		r := w.manual("a")
		stop := w.daemon(w.store)
		defer stop()
		settle()
		if w.run(r.ID).Status != nodes.RunCompleted {
			t.Fatal(w.state(r.ID))
		}
		events := w.events(r.ID, "knowledge.given")
		// Reel's own stage is told nothing.
		if len(events) != 4 {
			t.Fatalf("%+v", events)
		}
		reqs := w.agent.requests()
		for i, ev := range events {
			if ev.Actor != journal.Reel || ev.Attempt != reqs[i].Attempt || ev.Task != "a" || recorded[ev.Attempt] != i+1 {
				t.Errorf("%+v", ev)
			}
		}
		want := "stage: implement; files: none; domains: none\n" +
			strings.Repeat("0", 40) + "\t.ai/knowledge/GLOSSARY.md\tglobal\n" +
			strings.Repeat("1", 40) + "\t.ai/knowledge/ARCHITECTURE.md\tglobal\n" +
			strings.Repeat("2", 40) + "\t.ai/knowledge/RULES.md\tglobal\n" +
			strings.Repeat("3", 40) + "\t.ai/knowledge/always.md\tload: always"
		if events[1].Reason != want {
			t.Errorf("%q", events[1].Reason)
		}
		if !strings.Contains(string(reqs[1].Knowledge), "## File: .ai/knowledge/always.md") {
			t.Errorf("%s", reqs[1].Knowledge)
		}
	})
}

// Knowledge that cannot be chosen from waits for the person, and no agent works without it.
func TestBrokenKnowledgeStartsNoAgent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.source.Knows = knows("requires: [absent]\n")
		r := w.manual("a")
		stop := w.daemon(w.store)
		defer stop()
		settle()
		got := w.run(r.ID)
		if got.Status != nodes.RunWaiting || got.Need == nodes.NeedUnknown || !slices.Equal(w.statuses(r.ID), []nodes.AttemptStatus{nodes.AttemptFailed}) {
			t.Fatal(w.state(r.ID))
		}
		if len(w.agent.requests()) != 0 || len(w.events(r.ID, "knowledge.given")) != 0 {
			t.Errorf("an agent was started: %s", w.state(r.ID))
		}
		a := w.attempts(r.ID)[0]
		want := "context: .ai/knowledge/always.md requires unknown or inactive document: absent; run: jig knowledge check"
		if a.Failure.Kind != executors.Configuration || a.Failure.Message != want {
			t.Errorf("%+v", a.Failure)
		}
	})
}
