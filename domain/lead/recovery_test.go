package lead_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
	"github.com/fapost-reel/reel/domain/workspace"
)

// mortal is the store of a daemon that dies: after the given number of writes, or when kill is
// called, nothing of it reads or writes any more.
type mortal struct {
	nodes.Store
	writes, after atomic.Int64
	dead          atomic.Bool
}

var dead = errors.New("the daemon is dead")

func (m *mortal) kill() { m.dead.Store(true) }

func (m *mortal) Write(ctx context.Context, fn func(nodes.Tx) error) error {
	if m.dead.Load() {
		return dead
	}
	err := m.Store.Write(ctx, fn)
	if err == nil && m.writes.Add(1) == m.after.Load() {
		m.kill()
	}
	return err
}

func (m *mortal) Read(ctx context.Context, fn func(nodes.Tx) error) error {
	if m.dead.Load() {
		return dead
	}
	return m.Store.Read(ctx, fn)
}

// A daemon cut at any point of a step leaves a run that goes on or waits for a person: none is
// lost, and no node is started twice without somebody deciding it.
func TestACrashAtEveryPoint(t *testing.T) {
	// after cuts after so many writes, at cuts at a moment of the agent's work.
	crash := func(t *testing.T, after int, at func(w *world, kill func())) (died bool) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			w.unasked()
			r := w.manual("a")
			first := &mortal{Store: w.store}
			first.after.Store(int64(after))
			if at != nil {
				at(w, first.kill)
			}
			stop := w.daemon(first)
			settle()
			stop()
			died = first.dead.Load()
			w.agent.started, w.agent.ended = nil, nil

			stop = w.daemon(w.store)
			defer stop()
			settle()
			got := w.run(r.ID)
			switch {
			case got.Status == nodes.RunCompleted:
			case got.Status == nodes.RunWaiting && got.Need == nodes.NeedUnknown:
				w.must(w.engine(w.store).Repeat(w.ctx, r.ID))
				settle()
				if w.run(r.ID).Status != nodes.RunCompleted {
					t.Fatalf("after %d writes, repeated: %s", after, w.state(r.ID))
				}
			default:
				t.Fatalf("after %d writes: %s", after, w.state(r.ID))
			}
			// A stage started twice means that a person was asked in between.
			started := w.agent.stages()
			if once := slices.Compact(slices.Clone(started)); !slices.Equal(once, whole) || len(started) > len(whole)+1 {
				t.Errorf("after %d writes: %v", after, started)
			}
			if len(started) == len(whole)+1 && len(w.events(r.ID, "decision.retry")) != 1 {
				t.Errorf("after %d writes: %v without a person", after, started)
			}
		})
		return died
	}

	t.Run("after Start", func(t *testing.T) {
		crash(t, 0, func(w *world, kill func()) {
			w.agent.started = func(req executors.Request) {
				if req.Stage == "implement" {
					kill()
				}
			}
		})
	})
	t.Run("after Result", func(t *testing.T) {
		crash(t, 0, func(w *world, kill func()) {
			w.agent.ended = func(req executors.Request) {
				if req.Stage == "implement" {
					kill()
				}
			}
		})
	})
	// Every write of a whole run: after Claim, after Started, during events, between Finish and
	// the next Claim.
	t.Run("after every write", func(t *testing.T) {
		points := 0
		for after := 1; crash(t, after, nil); after++ {
			points++
		}
		if points < 5*len(whole) {
			t.Errorf("%d points, the run was not cut at every step", points)
		}
	})

	// Without stops, between the run that is replaced and its class.
	t.Run("a raised class", func(t *testing.T) {
		raised := &executors.Result{Status: executors.Completed, Kind: artifacts.Specification, Artifact: []byte("---\nclass: T2\n---\n# Spec\n")}
		died := true
		for after := 1; died; after++ {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.unasked()
				w.source.Proc = processtest.Process(process.T1, process.T2)
				w.agent.do = func(req executors.Request) turn {
					if req.Stage == "analyze" {
						return turn{result: raised}
					}
					return turn{}
				}
				w.auto("a", nodes.Free)
				first := &mortal{Store: w.store}
				first.after.Store(int64(after))
				stop := w.daemon(first)
				settle()
				stop()
				died = first.dead.Load()
				stop = w.daemon(w.store)
				defer stop()
				settle()
				var runs []nodes.Run
				look := func() nodes.Run {
					w.read(func(tx nodes.Tx) (err error) { runs, err = tx.Runs(nodes.RunFilter{Project: w.project}); return err })
					return runs[len(runs)-1]
				}
				// Lost before its tree was named, an attempt waits for a person.
				if last := look(); last.Status == nodes.RunWaiting && last.Need == nodes.NeedUnknown {
					w.must(w.engine(w.store).Repeat(w.ctx, last.ID))
					settle()
				}
				last := look()
				files, err := w.tasks.Read(root, "a")
				w.must(err)
				if len(runs) != 2 || files.Class != process.T2 || last.Status != nodes.RunCompleted || len(w.events(last.ID, "task.class_written")) != 1 {
					t.Fatalf("after %d writes: %d runs, class %s, %s", after, len(runs), files.Class, w.state(last.ID))
				}
			})
		}
	})
}

// A process nobody has proved gone is taken for running: nothing is started beside it.
func TestUnprovenStopWaits(t *testing.T) {
	for name, damage := range map[string]func(*world){
		"the stop fails":            func(w *world) { w.box.stop = workspace.ErrAlive },
		"the sandbox does not work": func(w *world) { w.box.check = errors.New("no sandbox") },
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				damage(w)
				r := w.auto("a", nodes.Free)
				w.lost(r.ID, "as-it-was")
				stop := w.daemon(w.store)
				defer stop()
				settle()
				if got := w.run(r.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedUnknown || len(w.agent.requests()) != 0 {
					t.Error(w.state(r.ID))
				}
				if w.agent.hashed != 0 || len(w.agent.discarded) != 0 {
					t.Errorf("hashed %d, discarded %v beside a process that may run", w.agent.hashed, w.agent.discarded)
				}
			})
		})
	}

	// The scripts of Reel's own stage are stopped as any process of the sandbox, but that none is
	// left proves nothing of what it sent.
	t.Run("ship", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			w.agent.do = func(req executors.Request) turn { return turn{hold: req.Stage == "ship"} }
			r := w.auto("a", nodes.Free)
			first := &mortal{Store: w.store}
			stop := w.daemon(first)
			settle()
			first.kill()
			stop()
			stop = w.daemon(w.store)
			defer stop()
			settle()
			if got := w.run(r.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedUnknown || len(w.agent.requests()) != 5 {
				t.Error(w.state(r.ID))
			}
			ship := w.attempts(r.ID)[4].ID
			if !slices.Contains(w.box.stopped, ship) || !slices.Contains(w.agent.discarded, ship) {
				t.Errorf("stopped %v, discarded %v", w.box.stopped, w.agent.discarded)
			}
		})
	})
}

// Without stops a lost attempt is repeated only on the tree it saw: one that differs is put back to it
// after what is in it was kept, and one that was never named waits.
func TestADirtyTreeIsPutBackAndRepeated(t *testing.T) {
	for name, c := range map[string]struct {
		saw            string
		repeated, kept bool
	}{
		"as it was":  {"as-it-was", true, false},
		"changed":    {"before-the-change", true, true},
		"never seen": {"", false, false},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.agent.patch = []byte("patch of the unfinished work")
				r := w.auto("a", nodes.Free)
				a := w.lost(r.ID, c.saw)
				stop := w.daemon(w.store)
				defer stop()
				settle()
				got := w.run(r.ID)
				if c.repeated && got.Status != nodes.RunCompleted || !c.repeated && (got.Status != nodes.RunWaiting || got.Need != nodes.NeedUnknown || len(w.agent.requests()) != 0) {
					t.Error(w.state(r.ID))
				}
				if want := map[bool]int{true: 1}[c.kept]; w.agent.taken != want || w.agent.put != want || len(w.events(r.ID, nodes.LeftKept)) != want {
					t.Errorf("taken %d, put %d, kept %d times, want %d", w.agent.taken, w.agent.put, len(w.events(r.ID, nodes.LeftKept)), want)
				}
				if !slices.Contains(w.box.stopped, a.ID) || !slices.Equal(w.agent.discarded, []string{a.ID}) {
					t.Errorf("stopped %v, discarded %v", w.box.stopped, w.agent.discarded)
				}
			})
		})
	}
}

// cut runs a task to the middle of its implementation and ends the daemon there, as a power cut
// does, with the tree half written.
func (w *world) cut(r nodes.Run) {
	w.t.Helper()
	w.agent.do = func(req executors.Request) turn { return turn{hold: req.Stage == "implement"} }
	first := &mortal{Store: w.store}
	stop := w.daemon(first)
	settle()
	first.kill()
	stop()
	w.agent.do = nil
	w.half()
}

// half leaves the tree as an agent that was writing would.
func (w *world) half() {
	w.agent.mu.Lock()
	defer w.agent.mu.Unlock()
	w.agent.tree, w.agent.patch = "half-written", []byte("patch of the unfinished work")
}

func (w *world) tree() string {
	w.agent.mu.Lock()
	defer w.agent.mu.Unlock()
	return w.agent.tree
}

// repeatedOnce is a run that went on by itself to its end, with the unfinished change kept once.
func (w *world) repeatedOnce(run, when string) {
	w.t.Helper()
	if w.run(run).Status != nodes.RunCompleted || len(w.events(run, "decision.retry")) != 1 || len(w.events(run, nodes.LeftKept)) != 1 || w.tree() != "as-it-was" {
		w.t.Errorf("%s: retries %d, kept %d, tree %s: %s", when, len(w.events(run, "decision.retry")), len(w.events(run, nodes.LeftKept)), w.tree(), w.state(run))
	}
}

func TestAPowerCutInTheMiddleOfTheCodeGoesOn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.unasked()
		r := w.auto("a", nodes.Free)
		w.cut(r)
		stop := w.daemon(w.store)
		defer stop()
		settle()
		w.repeatedOnce(r.ID, "after the cut")
		kept := w.events(r.ID, nodes.LeftKept)
		if len(kept) != 1 {
			t.FailNow()
		}
		k, ok := nodes.ParseKept(kept[0].Reason)
		if !ok || k.Tree != "half-written" {
			t.Fatalf("%q", kept[0].Reason)
		}
		if patch, err := w.content.Get(w.ctx, k.Digest); err != nil || string(patch) != "patch of the unfinished work" {
			t.Errorf("%q %v", patch, err)
		}
		// The new attempt is told nothing of it.
		for _, req := range w.agent.requests() {
			for _, in := range req.Inputs {
				if strings.Contains(string(in.Content), "unfinished work") {
					t.Errorf("%s is given the unfinished change", req.Stage)
				}
			}
		}
	})
}

// A repeat is one: the second cut of a stage waits for a person, with the files as they are.
func TestACutBeyondTheAttemptsWaits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.unasked()
		r := w.auto("a", nodes.Free)
		w.cut(r)
		// Both repeats are cut too: the first cut was one over the limit, and the next one had an attempt left.
		for range 2 {
			w.agent.do = func(req executors.Request) turn { return turn{hold: req.Stage == "implement"} }
			next := &mortal{Store: w.store}
			stop := w.daemon(next)
			settle()
			next.kill()
			stop()
			w.half()
		}
		stop := w.daemon(w.store)
		defer stop()
		settle()
		// With no attempt left and the tree not put back, closing the run would lose the unfinished change.
		if got := w.run(r.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedUnknown || w.agent.taken != 2 || w.agent.put != 2 || w.tree() != "half-written" {
			t.Errorf("taken %d, put %d, tree %s: %s", w.agent.taken, w.agent.put, w.tree(), w.state(r.ID))
		}
	})
}

// The same cuts of a stage that wrote nothing close the run: nothing would be lost.
func TestACutBeyondTheAttemptsOfACleanTreeClosesTheRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.unasked()
		w.agent.do = func(req executors.Request) turn { return turn{hold: req.Stage == "implement"} }
		r := w.auto("a", nodes.Free)
		for range 3 {
			next := &mortal{Store: w.store}
			stop := w.daemon(next)
			settle()
			next.kill()
			stop()
		}
		stop := w.daemon(w.store)
		defer stop()
		settle()
		if got := w.run(r.ID); got.Status != nodes.RunFailed {
			t.Error(w.state(r.ID))
		}
	})
}

// The recovery may be cut as well, at any write of it and between the record and the files.
func TestACutOfTheRecovery(t *testing.T) {
	died := true
	for after := 1; died; after++ {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			w.unasked()
			r := w.auto("a", nodes.Free)
			w.cut(r)
			second := &mortal{Store: w.store}
			second.after.Store(int64(after))
			stop := w.daemon(second)
			settle()
			stop()
			died = second.dead.Load()
			stop = w.daemon(w.store)
			defer stop()
			settle()
			// A cut after the repeat began is the second one of the stage, which is a person's.
			if got := w.run(r.ID); got.Status == nodes.RunWaiting && got.Need == nodes.NeedUnknown && len(w.events(r.ID, "decision.retry")) == 1 {
				w.must(w.engine(w.store).Repeat(w.ctx, r.ID))
				settle()
			}
			// A cut later in the run loses another stage, which has a repeat of its own.
			if len(w.events(r.ID, "decision.retry")) > 1 && w.run(r.ID).Status == nodes.RunCompleted {
				return
			}
			w.repeatedOnce(r.ID, fmt.Sprintf("cut after %d writes", after))
		})
	}

	t.Run("between the record and the files", func(t *testing.T) {
		for name, c := range map[string]struct {
			stop error
			want nodes.RunStatus
		}{
			"the next start finishes": {nil, nodes.RunCompleted},
			"the process is not gone": {workspace.ErrAlive, nodes.RunWaiting},
		} {
			t.Run(name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					w := newWorld(t)
					w.unasked()
					r := w.auto("a", nodes.Free)
					w.cut(r)
					second := &mortal{Store: w.store}
					w.agent.putting, w.agent.putErr = second.kill, dead
					stop := w.daemon(second)
					settle()
					stop()
					// Half of the files are back: that is not the change any more.
					w.agent.putting, w.agent.putErr, w.agent.tree = nil, nil, "half-put-back"
					w.box.stop = c.stop
					stop = w.daemon(w.store)
					defer stop()
					settle()
					if w.agent.taken != 1 {
						t.Errorf("the change was taken %d times", w.agent.taken)
					}
					if c.want == nodes.RunCompleted {
						w.repeatedOnce(r.ID, "the second start")
						return
					}
					if got := w.run(r.ID); got.Status != c.want || !strings.Contains(got.Reason, "mixture") || w.agent.put != 1 || w.tree() != "half-put-back" {
						t.Errorf("put %d, tree %s: %s", w.agent.put, w.tree(), w.state(r.ID))
					}
				})
			})
		}
	})
}

// What cannot be kept or put back waits for a person, who is told why, and nothing is repeated.
func TestAChangeThatCannotBeKeptIsLeft(t *testing.T) {
	// Put together here, so that no file of the repository holds a key.
	key := "ghp_" + strings.Repeat("A1b2", 9)
	for name, c := range map[string]struct {
		damage func(*world)
		why    string
		kept   int
	}{
		"the patch cannot be taken": {func(w *world) { w.agent.unfinishedErr = errors.New("the patch is over 10 MB") }, "could not be kept", 0},
		"the disk is full": {func(w *world) {
			w.content.noPut = func(b []byte) bool { return strings.Contains(string(b), "unfinished work") }
		}, "could not be kept", 0},
		"a secret": {func(w *world) { w.agent.patch = []byte("+token = " + key) }, "could not be kept", 0},
		// An error of git may quote what it read.
		"a secret in an error of keeping":   {func(w *world) { w.agent.unfinishedErr = errors.New("git: bad line " + key) }, "could not be kept", 0},
		"a secret in an error of the files": {func(w *world) { w.agent.putErr = errors.New("git: bad line " + key) }, "could not be put back", 1},
		"the files do not go back":          {func(w *world) { w.agent.putErr = errors.New("git cannot write") }, "is kept, but the files could not be put back", 1},
		"the files stay half way": {func(w *world) {
			w.agent.putErr = errors.New("git cannot write")
			w.agent.putting = func() {
				w.agent.mu.Lock()
				defer w.agent.mu.Unlock()
				w.agent.tree = "half back"
			}
		}, "may be a mixture", 1},
		"a tree Reel did not make":   {func(w *world) { w.trees.list = nil }, "did not make", 0},
		"the trees cannot be listed": {func(w *world) { w.trees.listErr = errors.New("no such disk") }, "could not check", 0},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.unasked()
				r := w.auto("a", nodes.Free)
				w.cut(r)
				c.damage(w)
				started := len(w.agent.requests())
				stop := w.daemon(w.store)
				settle()
				stop()
				got := w.run(r.ID)
				if got.Status != nodes.RunWaiting || got.Need != nodes.NeedUnknown || !strings.Contains(got.Reason, c.why) || len(w.agent.requests()) != started {
					t.Error(w.state(r.ID))
				}
				left := "half-written"
				if name == "the files stay half way" {
					left = "half back"
				}
				if len(w.events(r.ID, nodes.LeftKept)) != c.kept || c.kept == 0 && w.agent.put != 0 || w.tree() != left {
					t.Errorf("kept %d, put %d, tree %s", len(w.events(r.ID, nodes.LeftKept)), w.agent.put, w.tree())
				}
				if strings.Contains(got.Reason, key) || strings.Contains(w.logged.String(), key) {
					t.Error("the reason or the log holds the key")
				}
				for _, e := range w.events(r.ID, "") {
					if strings.Contains(e.Reason, key) {
						t.Errorf("%s holds the key", e.Type)
					}
				}
			})
		})
	}

	// The record itself may be what fails.
	t.Run("the database", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			w.unasked()
			r := w.auto("a", nodes.Free)
			w.cut(r)
			store := &full{Store: w.store}
			store.writes.Store(1)
			stop := w.daemon(store)
			defer stop()
			settle()
			if got := w.run(r.ID); got.Status != nodes.RunWaiting || !strings.Contains(got.Reason, "could not be kept") || w.agent.put != 0 {
				t.Error(w.state(r.ID))
			}
		})
	})
}

// Where no repeat is due the tree is neither read nor written.
func TestTheFilesOfOthersAreLeftAlone(t *testing.T) {
	for name, before := range map[string]func(w *world, r nodes.Run, lost nodes.Attempt){
		"cancelled": func(w *world, r nodes.Run, _ nodes.Attempt) { w.must(w.engine(w.store).Cancel(w.ctx, r.ID, "no")) },
		"stopped":   func(w *world, r nodes.Run, a nodes.Attempt) { w.must(w.engine(w.store).Stop(w.ctx, r.ID, a.ID, "no")) },
		"with stops": func(w *world, r nodes.Run, _ nodes.Attempt) {
			w.must(w.engine(w.store).SetRunMode(w.ctx, r.ID, nodes.AutopilotStop))
		},
		"manual":       nil,
		"acts outside": nil,
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				if name == "acts outside" {
					w.source.Proc.Routes[process.T1].Stages[0].ActsOutside = true
				}
				var r nodes.Run
				if name == "manual" {
					r = w.manual("a")
				} else {
					r = w.auto("a", nodes.Free)
				}
				a := w.lost(r.ID, "as-it-was")
				w.half()
				if before != nil {
					before(w, r, a)
				}
				stop := w.daemon(w.store)
				defer stop()
				settle()
				if w.agent.taken != 0 || w.agent.put != 0 || w.agent.hashed != 0 || w.tree() != "half-written" || len(w.agent.requests()) != 0 {
					t.Errorf("taken %d, put %d, read %d, tree %s: %s", w.agent.taken, w.agent.put, w.agent.hashed, w.tree(), w.state(r.ID))
				}
			})
		})
	}
}

// A person may stop, cancel or change the mode while Reel is at work on the files: before the record
// they stay, after it they are put back, and nothing is repeated either way.
func TestAPersonWhileReelKeepsTheChange(t *testing.T) {
	acts := map[string]func(w *world, run, attempt string){
		"cancel": func(w *world, run, _ string) { w.must(w.engine(w.store).Cancel(w.ctx, run, "no")) },
		"stop":   func(w *world, run, attempt string) { w.must(w.engine(w.store).Stop(w.ctx, run, attempt, "no")) },
		"mode": func(w *world, run, _ string) {
			w.must(w.engine(w.store).SetRunMode(w.ctx, run, nodes.AutopilotStop))
		},
	}
	for name, act := range acts {
		for moment, want := range map[string]struct {
			put, kept int
			tree      string
		}{"while it is taken": {0, 0, "half-written"}, "while the files go back": {1, 1, "as-it-was"}} {
			t.Run(name+" "+moment, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					w := newWorld(t)
					w.unasked()
					r := w.auto("a", nodes.Free)
					w.cut(r)
					list := w.attempts(r.ID)
					hook := func() { act(w, r.ID, list[len(list)-1].ID) }
					if want.put == 0 {
						w.agent.taking = hook
					} else {
						w.agent.putting = hook
					}
					started := len(w.agent.requests())
					stop := w.daemon(w.store)
					defer stop()
					settle()
					if w.agent.put != want.put || len(w.events(r.ID, nodes.LeftKept)) != want.kept || w.tree() != want.tree ||
						len(w.events(r.ID, "decision.retry")) != 0 || len(w.agent.requests()) != started {
						t.Errorf("put %d, kept %d, tree %s: %s", w.agent.put, len(w.events(r.ID, nodes.LeftKept)), w.tree(), w.state(r.ID))
					}
				})
			})
		}
	}
}

// Ctrl-C while Reel keeps the change or puts the files back leaves the attempt for the next start,
// which spends the repeat.
func TestReelStoppedWhileItKeepsTheChange(t *testing.T) {
	for _, moment := range []string{"taking", "putting"} {
		t.Run(moment, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.unasked()
				r := w.auto("a", nodes.Free)
				w.cut(r)
				ctx, cancel := context.WithCancel(w.ctx)
				if moment == "taking" {
					w.agent.taking = cancel
				} else {
					w.agent.putting = cancel
				}
				ended := make(chan error, 1)
				go func() { ended <- w.leader(w.store).Run(ctx) }()
				select {
				case <-ended:
				case <-time.After(time.Hour):
					cancel()
					<-ended
					t.Error("nothing stopped the daemon: the change was never taken or put back")
					return
				}
				list := w.attempts(r.ID)
				if last := list[len(list)-1]; last.Status.Finished() || len(w.events(r.ID, "decision.retry")) != 0 || len(w.agent.discarded) != 0 {
					t.Fatalf("discarded %v: %s", w.agent.discarded, w.state(r.ID))
				}
				w.agent.taking, w.agent.putting = nil, nil
				stop := w.daemon(w.store)
				defer stop()
				settle()
				w.repeatedOnce(r.ID, "the next start")
			})
		})
	}
}

// Ctrl-C is no crash: Reel stops the agent, keeps what it spent and goes on after the next start.
func TestAStoppedDaemonGoesOn(t *testing.T) {
	for _, mode := range []nodes.Switch{nodes.Off, nodes.Free} {
		t.Run(string(mode), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.unasked()
				hold := func(req executors.Request) turn { return turn{hold: req.Stage == "implement"} }
				w.agent.do = hold
				var r nodes.Run
				if mode == nodes.Off {
					r = w.manual("a")
				} else {
					r = w.auto("a", mode)
				}
				stop := w.daemon(w.store)
				settle()
				stop()
				if got := w.statuses(r.ID); !slices.Equal(got, []nodes.AttemptStatus{nodes.AttemptCompleted, nodes.AttemptCancelled}) || w.run(r.ID).Status != nodes.RunRunning {
					t.Fatal(w.state(r.ID))
				}
				var spent int
				w.read(func(tx nodes.Tx) error {
					seen, err := tx.Observations(r.ID)
					spent = len(seen)
					return err
				})
				if spent != 2 {
					t.Errorf("%d measurements, want the stopped attempt's too", spent)
				}

				// Stopped again, it has no attempt left and waits, whoever leads it. Without stops the first
				// break-off is one over the limit, so that takes a third.
				rounds := 1
				if mode == nodes.Free {
					rounds = 2
				}
				for range rounds {
					stop = w.daemon(w.store)
					settle()
					stop()
				}
				if got := w.run(r.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedAttempts {
					t.Fatal(w.state(r.ID))
				}
				w.agent.do = nil
				w.must(w.engine(w.store).Repeat(w.ctx, r.ID))
				stop = w.daemon(w.store)
				defer stop()
				settle()
				if got := w.run(r.ID); got.Status != nodes.RunCompleted {
					t.Error(w.state(r.ID))
				}
			})
		})
	}

	// What does not end in time is left as it is for the recovery of the next start.
	for name, c := range map[string]struct {
		stage string
		grace time.Duration
	}{"an agent": {"implement", 15 * time.Second}, "ship": {"ship", 30 * time.Second}} {
		t.Run("deaf "+name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.unasked()
				w.agent.do = func(req executors.Request) turn { return turn{deaf: req.Stage == c.stage} }
				r := w.manual("a")
				stop := w.daemon(w.store)
				settle()
				began := time.Now()
				stop()
				if waited := time.Since(began); waited != c.grace {
					t.Errorf("waited %s, want %s", waited, c.grace)
				}
				got := w.statuses(r.ID)
				if got[len(got)-1] != nodes.AttemptRunning {
					t.Error(w.state(r.ID))
				}
			})
		})
	}
}

// finish carries a run to its end with no daemon, as one that died right after the last result
// would leave it.
func (w *world) finish(run string) {
	w.t.Helper()
	e := w.engine(w.store)
	for w.run(run).Status == nodes.RunRunning {
		r, list := w.run(run), w.nodesOf(run)
		stage, _ := r.Route.Stage(list[len(list)-1].Stage)
		a, err := e.Claim(w.ctx, list[len(list)-1].ID)
		w.must(err)
		w.must(e.Finish(w.ctx, a.ID, executors.Result{Status: executors.Completed, Kind: stage.Output, Artifact: content(stage.Output)}))
	}
}

// What a daemon did not come to clean, the next one does.
func TestCleaningAfterACrash(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.trees.changes = []string{"a.go"}
		r := w.manual("a")
		w.finish(r.ID)
		done := w.auto("b", nodes.Free)
		w.finish(done.ID)
		// Its wait for the merge is over, or it would keep the one place.
		w.must(w.engine(w.store).Pull(w.ctx, done.ID, false, "left"))
		waiting := w.auto("c", nodes.Stops)
		w.lost(waiting.ID, "")
		w.trees.list = append(w.trees.list, workspace.Tree{Run: "orphan", Path: "/work/trees/orphan"})

		stop := w.daemon(w.store)
		settle()
		stop()
		if got := w.events(r.ID, "checkout.restored"); len(got) != 1 || !slices.Equal(w.trees.restored, []string{"patch of knowledge"}) {
			t.Error(got, w.trees.restored)
		}
		// The tree of the completed run and that of no run go; the one of a run to look at stays.
		gone := w.trees.gone()
		slices.Sort(gone)
		if !slices.Equal(gone, []string{done.Tree, "/work/trees/orphan"}) {
			t.Errorf("removed %v", gone)
		}

		// Once: a person's later edits are not laid on the run.
		w.trees.changes = []string{"mine.go"}
		stop = w.daemon(w.store)
		defer stop()
		settle()
		if got := w.events(r.ID, "checkout."); len(got) != 1 {
			t.Error(got)
		}
	})
}

// A patch taken out of another commit would undo what is in the history by then.
func TestACheckoutOnAnotherCommitIsNotTouched(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.trees.changes = []string{"a.go"}
		r := w.manual("a")
		w.finish(r.ID)
		l := w.leader(w.store)
		l.Head = func(context.Context, string) (string, error) { return strings.Repeat("2", 40), nil }
		stop := run(w, l)
		defer stop()
		settle()
		if got := w.events(r.ID, "checkout.left"); len(got) != 1 || len(w.trees.restored) != 0 {
			t.Error(got, w.trees.restored)
		}
	})
}

// A daemon cut at any point after a stop was asked never starts the stopped stage by itself, though
// without stops an unknown outcome would be repeated.
func TestACrashDuringAStop(t *testing.T) {
	died := true
	for after := 1; died; after++ {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			w.unasked()
			w.agent.do = holding("implement")
			r := w.auto("a", nodes.Free)
			first := &mortal{Store: w.store}
			stop := w.daemon(first)
			settle()
			first.after.Store(first.writes.Load() + int64(after))
			list := w.attempts(r.ID)
			w.must(w.engine(first).Stop(w.ctx, r.ID, list[len(list)-1].ID, ""))
			settle()
			stop()
			died = first.dead.Load()
			stop = w.daemon(w.store)
			defer stop()
			settle()
			if got := w.run(r.ID); got.Need != nodes.NeedStopped || !slices.Equal(w.agent.stages(), whole[:2]) {
				t.Fatalf("after %d writes: %s", after, w.state(r.ID))
			}
		})
	}
}

// A pause asked before a crash is neither lost nor lets a stage be started twice.
func TestACrashDuringAPause(t *testing.T) {
	died := true
	for after := 1; died; after++ {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			w.unasked()
			r := w.manual("a")
			first := &mortal{Store: w.store}
			w.agent.started = func(req executors.Request) {
				if req.Stage == "implement" {
					w.must(w.engine(first).Pause(w.ctx, req.Run.ID, ""))
					first.after.Store(first.writes.Load() + int64(after))
				}
			}
			stop := w.daemon(first)
			settle()
			stop()
			died = first.dead.Load()
			w.agent.started = nil
			stop = w.daemon(w.store)
			defer stop()
			settle()
			if w.run(r.ID).Need == nodes.NeedUnknown {
				w.must(w.engine(w.store).Repeat(w.ctx, r.ID))
				settle()
			}
			if got := w.run(r.ID); got.Need != nodes.NeedPaused || slices.Contains(w.agent.stages(), "verify") {
				t.Fatalf("after %d writes: %s", after, w.state(r.ID))
			}
			w.must(w.engine(w.store).Resume(w.ctx, r.ID, ""))
			settle()
			if w.run(r.ID).Status != nodes.RunCompleted {
				t.Fatalf("after %d writes, resumed: %s", after, w.state(r.ID))
			}
		})
	}
}

// Nothing is started beside a lost process that cannot be proved gone, by a repeat or by a new run in
// the folder of a closed one.
func TestNothingStartsBesideALostProcess(t *testing.T) {
	broken := map[string]func(*box){
		"the stop fails":            func(b *box) { b.stop = workspace.ErrAlive },
		"the sandbox does not work": func(b *box) { b.check = errors.New("no sandbox") },
	}
	mend := func(w *world) { w.box.mu.Lock(); defer w.box.mu.Unlock(); w.box.stop, w.box.check = nil, nil }
	stillRuns := func(w *world, run string, started int) {
		w.t.Helper()
		if got := w.run(run); got.Need != nodes.NeedUnknown || got.Reason != nodes.StillRuns || len(w.agent.requests()) != started {
			w.t.Fatal(w.state(run))
		}
	}
	for name, damage := range broken {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.unasked()
				damage(w.box)
				r := w.manual("a")
				w.lost(r.ID, "as-it-was")
				stop := w.daemon(w.store)
				defer stop()
				settle()
				w.must(w.engine(w.store).Repeat(w.ctx, r.ID))
				settle()
				stillRuns(w, r.ID, 0)
				// Closing is never refused, or the folder would be locked for good.
				w.must(w.engine(w.store).Cancel(w.ctx, r.ID, ""))
				settle()
				if w.run(r.ID).Status != nodes.RunCancelled {
					t.Fatal(w.state(r.ID))
				}
				next := w.manual("b")
				settle()
				stillRuns(w, next.ID, 0)
				mend(w)
				w.must(w.engine(w.store).Repeat(w.ctx, next.ID))
				settle()
				if w.run(next.ID).Status != nodes.RunCompleted || len(w.events(r.ID, "attempt.gone")) != 1 {
					t.Fatal(w.state(next.ID))
				}
			})
		})
	}
	// The scripts of ship are stopped, which proves nothing of what it sent, and a repeat is safe by
	// what ship finds: it starts once they are gone.
	t.Run("ship", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			w.unasked()
			w.agent.do = holding("ship")
			r := w.auto("a", nodes.Free)
			first := &mortal{Store: w.store}
			stop := w.daemon(first)
			settle()
			first.kill()
			stop()
			w.box.stop = workspace.ErrAlive
			stop = w.daemon(w.store)
			defer stop()
			settle()
			w.must(w.engine(w.store).Repeat(w.ctx, r.ID))
			settle()
			stillRuns(w, r.ID, 5)
			mend(w)
			w.agent.do = nil
			w.must(w.engine(w.store).Repeat(w.ctx, r.ID))
			settle()
			if w.run(r.ID).Status != nodes.RunCompleted {
				t.Fatal(w.state(r.ID))
			}
		})
	})
}

// blind is a store that cannot say once which processes are lost.
type blind struct {
	nodes.Store
	asked atomic.Int32
}

type blindTx struct {
	nodes.Tx
	*blind
}

func (b *blind) Read(ctx context.Context, fn func(nodes.Tx) error) error {
	return b.Store.Read(ctx, func(tx nodes.Tx) error { return fn(blindTx{tx, b}) })
}

func (b blindTx) UnknownAttempts(project, tree string) ([]nodes.Attempt, error) {
	if b.asked.Add(1) == 1 {
		return nil, errors.New("the database is locked")
	}
	return b.Tx.UnknownAttempts(project, tree)
}

// A database that does not answer says nothing of a process: Reel looks again and asks nobody.
func TestABusyDatabaseIsNoLostProcess(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.unasked()
		r := w.manual("a")
		stop := w.daemon(&blind{Store: w.store})
		defer stop()
		settle()
		if w.run(r.ID).Status != nodes.RunCompleted || len(w.events(r.ID, "run.waiting")) != 0 {
			t.Fatal(w.state(r.ID))
		}
	})
}

// guarding is a runtime that wrote down what its lost checks may have changed: it keeps which attempts
// had their processes stopped when it was asked to compare.
type guarding struct {
	*agent
	box     *box
	stopped [][]string
}

func (g *guarding) CompareGuards(context.Context) error {
	g.box.mu.Lock()
	defer g.box.mu.Unlock()
	g.stopped = append(g.stopped, slices.Clone(g.box.stopped))
	return nil
}

// What a check of a lost attempt changed is compared at the next start, once its processes were
// stopped, and before anything of the run goes on.
func TestALostCheckIsComparedOnceItsProcessesStopped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		r := w.auto("a", nodes.Free)
		a := w.lost(r.ID, "as-it-was")
		leader := w.leader(w.store)
		g := &guarding{agent: w.agent, box: w.box}
		leader.Runtimes["claude-code"] = g
		stop := run(w, leader)
		defer stop()
		settle()
		if len(g.stopped) == 0 || !slices.Contains(g.stopped[0], a.ID) {
			t.Errorf("compared after %v", g.stopped)
		}
	})
}
