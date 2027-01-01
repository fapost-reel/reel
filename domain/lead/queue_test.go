package lead_test

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
	"github.com/fapost-reel/reel/domain/reach"
)

// queue creates a task and files it in the queue.
func (w *world) queue(id string, priority int) {
	w.t.Helper()
	w.task(id)
	w.enqueue(id, priority)
}

func (w *world) enqueue(id string, priority int) {
	w.t.Helper()
	w.must(w.engine(w.store).Enqueue(w.ctx, w.project, id, priority))
}

func (w *world) autopilot(to nodes.Switch) {
	w.t.Helper()
	w.must(w.engine(w.store).SetAutopilot(w.ctx, w.project, to))
}

func (w *world) projectNow() (p nodes.Project) {
	w.t.Helper()
	w.read(func(tx nodes.Tx) (err error) { p, err = tx.Project(w.project); return err })
	return p
}

// said are the events of every project of one type.
func (w *world) said(kind string) (n int) {
	w.t.Helper()
	w.read(func(tx nodes.Tx) error {
		all, err := tx.Events(0, 0)
		for _, e := range all {
			if e.Type == kind {
				n++
			}
		}
		return err
	})
	return n
}

// taken are the tasks of the runs, in the order they were started.
func (w *world) taken() (out []string) {
	w.t.Helper()
	for _, r := range w.runs() {
		out = append(out, r.Task)
	}
	return out
}

func (w *world) expectTaken(want ...string) {
	w.t.Helper()
	if got := w.taken(); !slices.Equal(got, want) {
		w.t.Errorf("taken %q, want %q", got, want)
	}
}

// started are the tasks whose stages the agent was started for, each once.
func (w *world) startedTasks() (out []string) {
	for _, r := range w.agent.requests() {
		if !slices.Contains(out, r.Run.Task) {
			out = append(out, r.Run.Task)
		}
	}
	return out
}

func (w *world) hold() {
	w.agent.do = func(executors.Request) turn { return turn{hold: true} }
}

func TestTheMostUrgentTaskIsTaken(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.queue("low", 3)
		w.queue("urgent", 1)
		// Held back, and of a class with no route: neither holds up the others.
		w.queue("held", 0)
		w.tasks.Hold("held", "it is paused")
		w.must(w.engine(w.store).CreateTask(w.ctx, w.project, nodes.NewTask{ID: "no-route", Title: "x", Class: process.T2}))
		w.enqueue("no-route", 0)
		w.autopilot(nodes.Free)
		stop := w.daemon(w.store)
		defer stop()
		settle()

		w.expectTaken("urgent", "low")
		if got := w.startedTasks(); !slices.Equal(got, []string{"urgent", "low"}) {
			t.Errorf("worked on %q", got)
		}
		made, runs := w.trees.made(), w.runs()
		if len(made) != 2 || len(runs) != 2 {
			t.Fatalf("trees %q, %d runs", made, len(runs))
		}
		for i, r := range runs {
			if r.Tree != made[i] || r.Tree == root || r.BaseCommit != base || r.Mode != nodes.AutopilotFree || r.Status != nodes.RunCompleted {
				t.Errorf("%+v", r)
			}
		}
	})
}

func TestAReadyRunGoesBeforeTheQueue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		asked := false
		w.agent.do = func(executors.Request) turn {
			if asked {
				return turn{}
			}
			asked = true
			return turn{result: &executors.Result{Status: executors.Completed, Kind: artifacts.Questions, Artifact: []byte(
				`{"questions":[{"id":"q1","text":"Which store?","options":["sqlite"],"recommended":"sqlite","reason":"one machine"}]}`)}}
		}
		r := w.auto("first", nodes.Stops)
		stop := w.daemon(w.store)
		settle()
		stop()
		w.queue("second", 0)
		w.must(w.engine(w.store).Answer(w.ctx, r.ID, []artifacts.Answer{{ID: "q1", Choice: "sqlite"}}))
		if got := w.run(r.ID); got.Status != nodes.RunReady {
			t.Fatal(w.state(r.ID))
		}
		stop = w.daemon(w.store)
		defer stop()
		settle()

		w.expectTaken("first", "second")
		var order []string
		for _, req := range w.agent.requests() {
			order = append(order, req.Run.Task)
		}
		// The first run is carried to its end in the one slot before the new task gets one.
		if at := slices.Index(order, "second"); at < 0 || slices.Contains(order[at:], "first") {
			t.Errorf("worked on %q", order)
		}
	})
}

func TestNoMoreRunsThanTheProjectAllows(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.parallel(w.project, 2)
		w.hold()
		for i, id := range []string{"a", "b", "c"} {
			w.queue(id, i)
		}
		w.autopilot(nodes.Free)
		stop := w.daemon(w.store)
		defer stop()
		settle()
		w.expectTaken("a", "b")
		if n := len(w.trees.made()); n != 2 {
			t.Errorf("%d trees for two slots", n)
		}
		if len(w.runs()) != 2 {
			t.FailNow()
		}
		// A free place is filled.
		w.must(w.engine(w.store).Cancel(w.ctx, w.runs()[0].ID, "enough"))
		settle()
		w.expectTaken("a", "b", "c")
	})
}

func TestAnAutopilotThatIsOffOrSuspendedTakesNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.queue("a", 0)
		stop := w.daemon(w.store)
		defer stop()
		settle()
		w.expectTaken()
		w.autopilot(nodes.Stops)
		w.must(w.engine(w.store).SuspendAutopilot(w.ctx, w.project, "the login has expired"))
		settle()
		w.expectTaken()
		if len(w.trees.made()) != 0 || len(w.outbox.asked) != 0 {
			t.Errorf("trees %q, asked %q", w.trees.made(), w.outbox.asked)
		}
		w.must(w.engine(w.store).ResumeAutopilot(w.ctx, w.project))
		settle()
		w.expectTaken("a")
	})
}

func TestARefusedStartIsNotRepeatedAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.queue("bad", 0)
		w.queue("good", 3)
		w.tasks.FailRead("bad", fmt.Errorf("%w: the brief cannot be used", nodes.ErrRefused))
		w.autopilot(nodes.Free)
		l := w.leader(w.store)
		l.Aside = time.Hour
		stop := run(w, l)
		defer stop()
		time.Sleep(time.Minute)
		synctest.Wait()

		w.expectTaken("good")
		made, gone := w.trees.made(), w.trees.gone()
		if len(made) != 2 || !slices.Contains(gone, made[0]) {
			t.Errorf("made %q, removed %q: the tree of the refused start stays", made, gone)
		}
		time.Sleep(2 * time.Hour)
		synctest.Wait()
		if n := len(w.trees.made()); n != 4 {
			t.Errorf("%d trees after two hours, want one more for each hour", n)
		}
		if p := w.projectNow(); p.Suspended != "" {
			t.Errorf("suspended: %s", p.Suspended)
		}
	})
}

func TestWhatOnlyAPersonCanMendSuspends(t *testing.T) {
	cases := []struct {
		name  string
		spoil func(w *world, l *leaderFields)
		says  string
	}{
		{"a queue of another version", func(w *world, _ *leaderFields) {
			w.tasks.FailQueue(fmt.Errorf("%w: the queue is of another version", nodes.ErrUnreadable))
		}, "another version"},
		{"a process that cannot be read", func(w *world, _ *leaderFields) {
			w.source.Err = fmt.Errorf("%w: .reel/process.yaml: unknown field", process.ErrInvalid)
		}, "unknown field"},
		// The process is read where a run would start, so a fix in the checkout alone changes nothing.
		{"where the fix of a process has to be", func(w *world, _ *leaderFields) {
			w.source.Err = fmt.Errorf("%w: .reel/process.yaml: unknown field", process.ErrInvalid)
		}, "default branch of origin and fetch it into this clone"},
		{"no commit", func(_ *world, l *leaderFields) {
			l.base = func() (string, error) { return "", fmt.Errorf("%w: there is no commit", nodes.ErrNotFound) }
		}, "Commit"},
		{"no account", func(w *world, _ *leaderFields) {
			w.outbox.refuse = fmt.Errorf("ship: %w", fault{executors.Configuration})
		}, "configuration"},
		{"a login that expired", func(w *world, _ *leaderFields) { w.outbox.refuse = fault{executors.Authentication} }, "authentication"},
		// A repeat meets these again too, whatever the forge or git calls them.
		{"a forge that refuses", func(w *world, _ *leaderFields) { w.outbox.refuse = fault{executors.Validation} }, "validation"},
		{"something not allowed", func(w *world, _ *leaderFields) { w.outbox.refuse = fault{executors.Permission} }, "permission"},
		{"a failure of no known kind", func(w *world, _ *leaderFields) { w.outbox.refuse = errors.New("the index is broken") }, "index is broken"},
		{"a kind added later", func(w *world, _ *leaderFields) { w.outbox.refuse = fault{"something_new"} }, "something_new"},
		{"a tree that cannot be made", func(w *world, _ *leaderFields) { w.trees.createErr = errors.New("the disk is full") }, "disk is full"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.queue("a", 0)
				w.autopilot(nodes.Free)
				l := w.leader(w.store)
				fields := &leaderFields{base: func() (string, error) { return base, nil }}
				c.spoil(w, fields)
				l.Base = func(context.Context, string) (string, error) { return fields.base() }
				stop := run(w, l)
				defer stop()
				settle()

				p := w.projectNow()
				if !strings.Contains(p.Suspended, c.says) || !strings.Contains(p.Suspended, "resume") {
					t.Errorf("suspended with %q", p.Suspended)
				}
				if strings.Contains(p.Suspended, "ship: ") || strings.Contains(p.Suspended, nodes.ErrRefused.Error()+": ") {
					t.Errorf("the reason reads as an error of a program: %q", p.Suspended)
				}
				if w.said("autopilot.suspended") != 1 || len(w.runs()) != 0 || len(w.outbox.asked) > 1 {
					t.Errorf("%d events, %d runs, asked %d times", w.said("autopilot.suspended"), len(w.runs()), len(w.outbox.asked))
				}
			})
		})
	}
}

// leaderFields are what a case changes of the leader.
type leaderFields struct{ base func() (string, error) }

func TestAFailingNetworkIsTriedAgain(t *testing.T) {
	cases := []struct {
		name        string
		spoil, mend func(*world)
	}{
		{"GitHub cannot be reached",
			func(w *world) { w.outbox.set(func(o *outbox) { o.refuse = fault{executors.Network} }) },
			func(w *world) { w.outbox.set(func(o *outbox) { o.refuse = nil }) }},
		{"GitHub asks to wait",
			func(w *world) { w.outbox.set(func(o *outbox) { o.refuse = fault{executors.ProviderLimit} }) },
			func(w *world) { w.outbox.set(func(o *outbox) { o.refuse = nil }) }},
		{"no answer in time",
			func(w *world) { w.outbox.set(func(o *outbox) { o.refuse = fault{executors.Timeout} }) },
			func(w *world) { w.outbox.set(func(o *outbox) { o.refuse = nil }) }},
		{"the queue cannot be read",
			func(w *world) { w.tasks.FailQueue(errors.New("input/output error")) },
			func(w *world) { w.tasks.FailQueue(nil) }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.queue("a", 0)
				w.autopilot(nodes.Free)
				c.spoil(w)
				stop := w.daemon(w.store)
				defer stop()
				settle()
				if p := w.projectNow(); p.Suspended != "" || len(w.runs()) != 0 {
					t.Fatalf("suspended with %q, %d runs", p.Suspended, len(w.runs()))
				}
				// A pause between the tries, not one at every look at the queue.
				if n := len(w.outbox.asked); n > 25 {
					t.Errorf("asked %d times in ten minutes", n)
				}
				c.mend(w)
				settle()
				w.expectTaken("a")
			})
		})
	}
}

// Making a tree takes seconds, in which a person or a session of Jig may take the task up.
func TestATaskTakenUpWhileTheTreeWasMadeIsNotStarted(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.queue("a", 0)
		w.trees.creating = func() { w.tasks.Hold("a", "a session of Jig works on it") }
		w.autopilot(nodes.Free)
		l := w.leader(w.store)
		l.Aside = time.Hour
		stop := run(w, l)
		defer stop()
		time.Sleep(time.Minute)
		synctest.Wait()
		made := w.trees.made()
		if len(w.runs()) != 0 || len(made) != 1 || !slices.Contains(w.trees.gone(), made[0]) || w.projectNow().Suspended != "" {
			t.Fatalf("%d runs, trees %q, removed %q, %q", len(w.runs()), made, w.trees.gone(), w.projectNow().Suspended)
		}
		// It was not refused, so it is not put aside: it is taken as soon as it is free.
		w.trees.creating = nil
		w.tasks.Hold("a", "")
		time.Sleep(6 * time.Second)
		synctest.Wait()
		w.expectTaken("a")
	})
}

// What a daemon that stops meets is no failure: it writes nothing.
func TestAStoppedDaemonSuspendsNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.queue("a", 0)
		w.autopilot(nodes.Free)
		asked := 0
		l := w.leader(w.store)
		l.Base = func(ctx context.Context, _ string) (string, error) {
			asked++
			<-ctx.Done()
			return "", fmt.Errorf("%w: there is no commit", nodes.ErrNotFound)
		}
		stop := run(w, l)
		settle()
		stop()
		if p := w.projectNow(); asked != 1 || p.Suspended != "" {
			t.Errorf("asked %d times, suspended with %q", asked, p.Suspended)
		}
	})
}

func TestAReturnedTaskIsTakenAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.queue("a", 0)
		w.autopilot(nodes.Free)
		stop := w.daemon(w.store)
		defer stop()
		settle()
		w.expectTaken("a")
		w.must(w.engine(w.store).ReturnToAutopilot(w.ctx, w.project, "a", "once more"))
		settle()
		w.expectTaken("a", "a")
		settle()
		w.expectTaken("a", "a")
	})
}

// The queue is a file of Jig's: a change of it leaves no event in the journal.
func TestTheQueueChangingWithoutAnEventIsNoticed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.task("a")
		w.autopilot(nodes.Free)
		stop := w.daemon(w.store)
		defer stop()
		settle()
		w.expectTaken()
		w.must(w.tasks.Enqueue(root, "a", 0))
		time.Sleep(6 * time.Second)
		synctest.Wait()
		w.expectTaken("a")
	})
}

func TestTwoProjectsDoNotHoldEachOtherUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		other, err := w.engine(w.store).AddProject(w.ctx, "/work/other")
		w.must(err)
		w.must(w.engine(w.store).SetTrust(w.ctx, other.ID, "", true))
		w.queue("a", 0)
		w.autopilot(nodes.Free)
		w.must(w.engine(w.store).SetAutopilot(w.ctx, other.ID, nodes.Free))
		l := w.leader(w.store)
		// The first project has no commit; the fakes give both the same task folders and queue.
		l.Base = func(_ context.Context, path string) (string, error) {
			if path == root {
				return "", errors.New("the disk does not answer")
			}
			return base, nil
		}
		w.must(w.engine(w.store).Enqueue(w.ctx, other.ID, "a", 0))
		stop := run(w, l)
		defer stop()
		settle()
		if runs := w.runs(); len(runs) != 1 || runs[0].Project != other.ID {
			t.Errorf("%+v", runs)
		}
	})
}

// freshTip is what the forge holds as the default branch, past the base last fetched by the person.
const freshTip = "3333333333333333333333333333333333333333"

// copied is where the fake copy of the project lies.
const copied = "/data/bases/app"

// bases stands for Reel's copy of the default branch.
type bases struct {
	mu     sync.Mutex
	commit string
	// fetched is the tip Reel's copy holds, "" for no copy.
	fetched string
	err     error
	asked   int
	// slow holds a fetch of the project at this root until the daemon stops.
	slow string
	// during is what happens while the forge is asked.
	during func()
	// titles are those of what was merged last.
	titles    []string
	titlesErr error
	// fail is what a fetch of the project at a root fails with.
	fail map[string]error
	// lost are commits neither repository has; back says that a fetch brings them again, holdErr
	// that the repositories cannot be read.
	lost    map[string]bool
	back    bool
	holdErr error
	// mend is what Mend does and says.
	mend   func() bool
	mended int
	// since is what the copy holds that a commit does not, sinceErr how asking fails; compared counts
	// the askings and documents are what the last one asked about.
	since     forge.Since
	sinceErr  error
	compared  int
	documents map[string]string
}

func (b *bases) Since(_ context.Context, _, _ string, documents map[string]string) (forge.Since, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.compared++
	b.documents = documents
	return b.since, b.sinceErr
}

func (b *bases) Fresh(ctx context.Context, root, _ string) (string, error) {
	b.mu.Lock()
	b.asked++
	if b.back && b.err == nil {
		clear(b.lost)
	}
	slow, commit, err := b.slow == root, b.commit, cmp.Or(b.fail[root], b.err)
	during := b.during
	b.mu.Unlock()
	if during != nil {
		during()
	}
	if slow {
		<-ctx.Done()
		return "", ctx.Err()
	}
	if err != nil {
		return "", err
	}
	return commit, nil
}

func (b *bases) Titles(context.Context, string, string) ([]string, error) {
	return b.titles, b.titlesErr
}

func (b *bases) Fetched(context.Context, string) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.fetched, nil
}

func (b *bases) Mend(context.Context, string, string) (bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.mended++
	return b.mend != nil && b.mend(), nil
}

func (b *bases) Holding(_ context.Context, root, commit string) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.holdErr != nil {
		return "", b.holdErr
	}
	if b.lost[commit] {
		return "", fmt.Errorf("%w: there is no commit %s", nodes.ErrNotFound, commit)
	}
	if commit == freshTip {
		return copied, nil
	}
	return root, nil
}

func (b *bases) times() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.asked
}

func (b *bases) set(err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.err = err
}

// withBases runs the daemon with a copy of the default branch.
func (w *world) withBases(b *bases) (stop func()) {
	l := w.leader(w.store)
	l.Bases = b
	return run(w, l)
}

func TestNoRunStartsOnAnOldBase(t *testing.T) {
	t.Run("without the forge it waits and then starts", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			w.queue("a", 0)
			w.autopilot(nodes.Free)
			b := &bases{commit: freshTip, err: fault{executors.Network}}
			stop := w.withBases(b)
			defer stop()
			settle()
			if p := w.projectNow(); p.Suspended != "" || len(w.runs()) != 0 || len(w.trees.made()) != 0 {
				t.Fatalf("suspended with %q, %d runs, trees %q", p.Suspended, len(w.runs()), w.trees.made())
			}
			// A pause between the tries.
			if n := b.times(); n < 2 || n > 25 {
				t.Errorf("asked %d times in ten minutes", n)
			}
			b.set(nil)
			settle()

			w.expectTaken("a")
			if r := w.runs(); len(r) != 1 || r[0].BaseCommit != freshTip {
				t.Errorf("%+v", r)
			}
			if !slices.Equal(w.trees.repos, []string{copied}) || !slices.Equal(w.trees.from, []string{freshTip}) ||
				!slices.Equal(w.trees.carriedFrom, []string{root}) {
				t.Errorf("trees made from %q at %q", w.trees.repos, w.trees.from)
			}
			if len(w.outbox.asked) == 0 || !strings.HasSuffix(w.outbox.asked[0], " "+freshTip) {
				t.Errorf("ready asked %q", w.outbox.asked)
			}
		})
	})
	for _, kind := range []executors.ErrorKind{executors.Authentication, executors.Configuration, executors.Validation} {
		t.Run("a lasting failure suspends: "+string(kind), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.queue("a", 0)
				w.autopilot(nodes.Free)
				b := &bases{commit: freshTip, err: fmt.Errorf("ship: %w", fault{kind})}
				stop := w.withBases(b)
				defer stop()
				settle()
				p := w.projectNow()
				if !strings.Contains(p.Suspended, string(kind)) || !strings.Contains(p.Suspended, "resume") || strings.Contains(p.Suspended, "ship: ") {
					t.Errorf("suspended with %q", p.Suspended)
				}
				if len(w.runs()) != 0 || len(w.trees.made()) != 0 || b.times() != 1 {
					t.Errorf("%d runs, trees %q, asked %d times", len(w.runs()), w.trees.made(), b.times())
				}
			})
		})
	}
	t.Run("at the level commit the forge is not asked", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			w.queue("a", 0)
			w.must(w.engine(w.store).SetReach(w.ctx, w.project, reach.Commit))
			w.autopilot(nodes.Free)
			b := &bases{commit: freshTip, err: fault{executors.Network}}
			stop := w.withBases(b)
			defer stop()
			settle()
			w.expectTaken("a")
			if r := w.runs(); b.times() != 0 || len(r) != 1 || r[0].BaseCommit != base {
				t.Errorf("asked %d times, %+v", b.times(), r)
			}
		})
	})
	t.Run("the fix of a process has to be on the forge", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			w.queue("a", 0)
			w.source.Err = fmt.Errorf("%w: .reel/process.yaml: unknown field", process.ErrInvalid)
			w.autopilot(nodes.Free)
			stop := w.withBases(&bases{commit: freshTip})
			defer stop()
			settle()
			if p := w.projectNow(); !strings.Contains(p.Suspended, "default branch on GitHub") {
				t.Errorf("suspended with %q", p.Suspended)
			}
		})
	})
}

func TestTheForgeIsNotAskedForNothing(t *testing.T) {
	t.Run("no task", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			w.autopilot(nodes.Free)
			b := &bases{commit: freshTip}
			stop := w.withBases(b)
			defer stop()
			settle()
			if n := b.times(); n != 0 {
				t.Errorf("asked %d times", n)
			}
		})
	})
	t.Run("no free slot", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			w.hold()
			w.queue("a", 0)
			w.queue("b", 1)
			w.autopilot(nodes.Free)
			b := &bases{commit: freshTip}
			stop := w.withBases(b)
			defer stop()
			settle()
			settle()
			w.expectTaken("a")
			if n := b.times(); n != 1 {
				t.Errorf("asked %d times", n)
			}
		})
	})
	t.Run("no route", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			w.must(w.engine(w.store).CreateTask(w.ctx, w.project, nodes.NewTask{ID: "no-route", Title: "x", Class: process.T2}))
			w.enqueue("no-route", 0)
			w.autopilot(nodes.Free)
			b := &bases{commit: freshTip}
			stop := w.withBases(b)
			defer stop()
			settle()
			if n := b.times(); n < 2 || n > 11 {
				t.Errorf("asked %d times in ten minutes", n)
			}
			// A change of the open tasks is looked at without the wait.
			before := b.times()
			w.queue("a", 1)
			time.Sleep(6 * time.Second)
			synctest.Wait()
			w.expectTaken("a")
			if n := b.times() - before; n != 1 {
				t.Errorf("asked %d times for the new task", n)
			}
		})
	})
}

// A first download takes minutes and holds up its own project only.
func TestALongFetchStopsNoOtherProject(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		second, err := w.engine(w.store).AddProject(w.ctx, "/work/other")
		w.must(err)
		w.must(w.engine(w.store).SetTrust(w.ctx, second.ID, "", true))
		w.must(w.engine(w.store).SetAccount(w.ctx, second.ID, "octocat"))
		w.queue("a", 0)
		w.autopilot(nodes.Free)
		w.must(w.engine(w.store).SetAutopilot(w.ctx, second.ID, nodes.Free))
		stop := w.withBases(&bases{commit: freshTip, slow: root})
		defer stop()
		settle()
		runs := w.runs()
		if len(runs) != 1 || runs[0].Project != second.ID {
			t.Errorf("%+v", runs)
		}
	})
}

// A finished autopilot run keeps its place until its pull request was merged or left, so that the
// next task starts with its work.
func TestAPlaceIsHeldUntilTheMerge(t *testing.T) {
	waiting := forge.State{Head: strings.Repeat("0", 40), Pending: 1}
	// held is a world whose first task was taken and whose pull request waits for its checks.
	held := func(t *testing.T) *world {
		t.Helper()
		w := newWorld(t)
		w.outbox.set(func(o *outbox) { o.state = waiting })
		w.queue("a", 0)
		w.queue("b", 1)
		w.autopilot(nodes.Free)
		return w
	}
	wait := func() {
		time.Sleep(5 * time.Minute)
		synctest.Wait()
	}
	for name, end := range map[string]func(*outbox){
		"merged": func(o *outbox) { o.state.Merged = true },
		"left":   func(o *outbox) { o.state.Closed = true },
	} {
		t.Run("freed when "+name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := held(t)
				stop := w.daemon(w.store)
				defer stop()
				wait()
				w.expectTaken("a")
				w.outbox.set(end)
				time.Sleep(time.Minute)
				synctest.Wait()
				w.expectTaken("a", "b")
			})
		})
	}
	t.Run("freed when the checks take too long", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := held(t)
			stop := w.daemon(w.store)
			defer stop()
			wait()
			w.expectTaken("a")
			time.Sleep(30 * time.Minute)
			synctest.Wait()
			w.expectTaken("a", "b")
		})
	})
	// The level is lowered while the merge is waited for.
	t.Run("freed when the level is lowered", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := held(t)
			stop := w.daemon(w.store)
			defer stop()
			wait()
			w.expectTaken("a")
			w.must(w.engine(w.store).SetReach(w.ctx, w.project, reach.PullRequest))
			time.Sleep(time.Minute)
			synctest.Wait()
			w.expectTaken("a", "b")
		})
	})
	// Blocked and green by turns never comes to two looks of either.
	t.Run("freed when the pull request flips for too long", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := held(t)
			w.outbox.set(func(o *outbox) { o.state, o.flips = forge.State{Head: waiting.Head, Passed: 1}, true })
			stop := w.daemon(w.store)
			defer stop()
			wait()
			w.expectTaken("a")
			time.Sleep(30 * time.Minute)
			synctest.Wait()
			w.expectTaken("a", "b")
		})
	})
	t.Run("the transaction refuses too", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := held(t)
			stop := w.daemon(w.store)
			wait()
			stop()
			w.expectTaken("a")
			_, err := w.engine(w.store).StartAutopilot(w.ctx, w.project, "b", head, "/work/trees/b")
			if !errors.Is(err, nodes.ErrNoSlot) {
				t.Errorf("%v", err)
			}
			w.parallel(w.project, 2)
			if _, err := w.engine(w.store).StartAutopilot(w.ctx, w.project, "b", head, "/work/trees/b"); err != nil {
				t.Errorf("with a place left: %v", err)
			}
		})
	})
	t.Run("one waiting merge leaves one of two places", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := held(t)
			w.parallel(w.project, 2)
			w.queue("c", 2)
			w.agent.do = func(req executors.Request) turn { return turn{hold: req.Run.Task != "a"} }
			stop := w.daemon(w.store)
			defer stop()
			wait()
			w.expectTaken("a", "b")
		})
	})
	t.Run("a manual run holds none", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			w.outbox.set(func(o *outbox) { o.state = waiting })
			r := w.manual("m")
			stop := w.daemon(w.store)
			defer stop()
			wait()
			w.must(w.engine(w.store).Send(w.ctx, r.ID, w.outbox.digest, false))
			wait()
			if got := w.run(r.ID); got.Status != nodes.RunCompleted || got.Reach != reach.Merge {
				t.Fatal(w.state(r.ID))
			}
			w.queue("a", 0)
			w.autopilot(nodes.Free)
			wait()
			w.expectTaken("m", "a")
		})
	})
	t.Run("nothing is held below the level merge", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := held(t)
			w.must(w.engine(w.store).SetReach(w.ctx, w.project, reach.PullRequest))
			stop := w.daemon(w.store)
			defer stop()
			wait()
			w.expectTaken("a", "b")
		})
	})
	t.Run("a ready run goes on all the same", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			w.outbox.set(func(o *outbox) { o.state = waiting })
			asked := false
			w.agent.do = func(req executors.Request) turn {
				if asked || req.Run.Task != "asks" {
					return turn{}
				}
				asked = true
				return turn{result: &executors.Result{Status: executors.Completed, Kind: artifacts.Questions, Artifact: []byte(
					`{"questions":[{"id":"q1","text":"Which store?","options":["sqlite"],"recommended":"sqlite","reason":"one machine"}]}`)}}
			}
			r := w.auto("asks", nodes.Stops)
			w.queue("a", 0)
			stop := w.daemon(w.store)
			defer stop()
			wait()
			w.expectTaken("asks", "a")
			w.must(w.engine(w.store).Answer(w.ctx, r.ID, []artifacts.Answer{{ID: "q1", Choice: "sqlite"}}))
			wait()
			if got := w.run(r.ID); got.Status != nodes.RunCompleted {
				t.Error(w.state(r.ID))
			}
		})
	})
	// A ship that opened no pull request leaves nothing to merge.
	t.Run("no pull request, no wait", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := held(t)
			branched, err := artifacts.EncodePullRequest(artifacts.PullRequestContent{Branch: "b", Commit: strings.Repeat("0", 40)})
			w.must(err)
			w.agent.do = func(req executors.Request) turn {
				if req.Output != artifacts.PullRequest {
					return turn{}
				}
				return turn{result: &executors.Result{Status: executors.Completed, Kind: req.Output, Artifact: branched}}
			}
			stop := w.daemon(w.store)
			defer stop()
			wait()
			w.expectTaken("a", "b")
			first := w.runs()[0]
			if len(w.events(first.ID, lead.PullLeft)) != 1 || len(w.events(first.ID, lead.PullMerged)) != 0 {
				t.Errorf("%+v", w.events(first.ID, "pull."))
			}
		})
	})
}

// A level raised while the tree was made leaves a base that was chosen for another one: nothing is
// started from it.
func TestABaseIsOfTheLevelItWasChosenFor(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.queue("a", 0)
		w.must(w.engine(w.store).SetReach(w.ctx, w.project, reach.Commit))
		w.trees.creating = func() {
			w.trees.creating = nil
			w.must(w.engine(w.store).SetReach(w.ctx, w.project, reach.Merge))
		}
		w.autopilot(nodes.Free)
		b := &bases{commit: freshTip}
		l := w.leader(w.store)
		l.Bases, l.Aside = b, time.Hour
		stop := run(w, l)
		defer stop()
		time.Sleep(time.Minute)
		synctest.Wait()

		made, gone := w.trees.made(), w.trees.gone()
		if len(made) != 2 || !slices.Contains(gone, made[0]) {
			t.Fatalf("made %q, removed %q", made, gone)
		}
		// Not put aside: taken at the next look, from a fetched base.
		if r := w.runs(); len(r) != 1 || r[0].BaseCommit != freshTip || r[0].Reach != reach.Merge || b.times() == 0 {
			t.Errorf("asked %d times, %+v", b.times(), r)
		}
		if p := w.projectNow(); p.Suspended != "" {
			t.Errorf("suspended: %s", p.Suspended)
		}
	})
}

// A copy that does not give its commit is given up once and made anew; what it then still does not
// give suspends the autopilot.
func TestADamagedCopyIsMadeAnewOnce(t *testing.T) {
	broken := errors.New("apfs: pack-objects: unable to read a blob")
	for name, c := range map[string]struct {
		mends, helps bool
	}{"remade": {mends: true, helps: true}, "not damaged": {}, "still failing": {mends: true}} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.queue("a", 0)
				w.trees.createErr = broken
				w.autopilot(nodes.Free)
				b := &bases{commit: freshTip}
				b.mend = func() bool {
					if c.helps {
						w.trees.mu.Lock()
						w.trees.createErr = nil
						w.trees.mu.Unlock()
					}
					return c.mends
				}
				stop := w.withBases(b)
				defer stop()
				settle()
				p := w.projectNow()
				if c.helps {
					w.expectTaken("a")
					if p.Suspended != "" || b.mended != 1 {
						t.Errorf("suspended with %q, mended %d times", p.Suspended, b.mended)
					}
					return
				}
				if !strings.Contains(p.Suspended, "unable to read a blob") || len(w.runs()) != 0 || b.mended != 1 {
					t.Errorf("suspended with %q, %d runs, mended %d times", p.Suspended, len(w.runs()), b.mended)
				}
			})
		})
	}
}

// lostSource cannot read the process at a commit that no repository has.
type lostSource struct {
	nodes.Source
	bases *bases
}

func (s lostSource) Process(ctx context.Context, root, commit string) (process.Process, error) {
	if _, err := s.bases.Holding(ctx, root, commit); err != nil {
		return process.Process{}, err
	}
	return s.Source.Process(ctx, root, commit)
}

func TestAReadyRunWhoseBaseIsLostStopsNoProject(t *testing.T) {
	// answered is a world with a run that is ready to go on and a task behind it.
	answered := func(t *testing.T) (*world, nodes.Run) {
		t.Helper()
		w := newWorld(t)
		asked := false
		w.agent.do = func(req executors.Request) turn {
			if asked {
				return turn{}
			}
			asked = true
			return turn{result: &executors.Result{Status: executors.Completed, Kind: artifacts.Questions, Artifact: []byte(
				`{"questions":[{"id":"q1","text":"Which store?","options":["sqlite"],"recommended":"sqlite","reason":"one machine"}]}`)}}
		}
		r := w.auto("first", nodes.Stops)
		stop := w.daemon(w.store)
		settle()
		stop()
		w.queue("second", 0)
		w.must(w.engine(w.store).Answer(w.ctx, r.ID, []artifacts.Answer{{ID: "q1", Choice: "sqlite"}}))
		if got := w.run(r.ID); got.Status != nodes.RunReady {
			t.Fatal(w.state(r.ID))
		}
		return w, r
	}
	lead := func(w *world, b *bases) (stop func()) {
		l := w.leader(w.store)
		l.Bases = b
		l.Engine.Source = lostSource{w.source, b}
		return run(w, l)
	}
	t.Run("brought back by a fetch", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w, r := answered(t)
			stop := lead(w, &bases{commit: freshTip, lost: map[string]bool{head: true}, back: true})
			defer stop()
			settle()
			if got := w.run(r.ID); got.Status != nodes.RunCompleted {
				t.Error(w.state(r.ID))
			}
		})
	})
	t.Run("gone for good", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w, r := answered(t)
			stop := lead(w, &bases{commit: freshTip, lost: map[string]bool{head: true}})
			defer stop()
			settle()
			got := w.run(r.ID)
			if got.Status != nodes.RunCancelled || !strings.Contains(got.Reason, head[:12]) || !strings.Contains(got.Reason, "copy") {
				t.Errorf("%s: %q", got.Status, got.Reason)
			}
			w.expectTaken("first", "second")
		})
	})
	t.Run("a read that fails ends nothing", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w, r := answered(t)
			b := &bases{commit: freshTip, holdErr: errors.New("too many open files")}
			stop := lead(w, b)
			defer stop()
			settle()
			if got := w.run(r.ID); got.Status != nodes.RunReady {
				t.Error(w.state(r.ID))
			}
		})
	})
	// What a person can put right closes nothing, with nobody to suspend either.
	t.Run("signed out with the autopilot off", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w, r := answered(t)
			w.autopilot(nodes.Off)
			b := &bases{commit: freshTip, lost: map[string]bool{head: true}, err: fault{executors.Authentication}}
			stop := lead(w, b)
			defer stop()
			settle()
			if got := w.run(r.ID); got.Status != nodes.RunReady {
				t.Error(w.state(r.ID))
			}
			// Not at every look at the queue.
			if n := b.times(); n < 1 || n > 11 {
				t.Errorf("asked %d times in ten minutes", n)
			}
		})
	})
	t.Run("brought back at the level commit", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w, r := answered(t)
			w.must(w.engine(w.store).SetReach(w.ctx, w.project, reach.Commit))
			stop := lead(w, &bases{commit: freshTip, lost: map[string]bool{head: true}, back: true})
			defer stop()
			settle()
			if got := w.run(r.ID); got.Status != nodes.RunCompleted {
				t.Error(w.state(r.ID))
			}
		})
	})
	t.Run("closed only at the second look", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w, r := answered(t)
			b := &bases{commit: freshTip, lost: map[string]bool{head: true}}
			l := w.leader(w.store)
			l.Bases, l.Pause = b, time.Hour
			l.Engine.Source = lostSource{w.source, b}
			stop := run(w, l)
			defer stop()
			time.Sleep(50 * time.Minute)
			synctest.Wait()
			if got := w.run(r.ID); got.Status != nodes.RunReady || b.times() != 1 {
				t.Fatalf("%s after one look, asked %d times", got.Status, b.times())
			}
			time.Sleep(20 * time.Minute)
			synctest.Wait()
			got := w.run(r.ID)
			if got.Status != nodes.RunCancelled || !strings.Contains(got.Reason, head[:12]) || len(w.events(r.ID, "run.cancelled")) != 1 {
				t.Errorf("%s: %q", got.Status, got.Reason)
			}
		})
	})
	t.Run("without the forge it waits", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w, r := answered(t)
			b := &bases{commit: freshTip, lost: map[string]bool{head: true}, err: fault{executors.Network}}
			stop := lead(w, b)
			defer stop()
			settle()
			if got := w.run(r.ID); got.Status != nodes.RunReady {
				t.Error(w.state(r.ID))
			}
		})
	})
}

func TestARaisedLimitIsSeenAtTheLevelCommit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.hold()
		w.queue("a", 0)
		w.queue("b", 1)
		w.must(w.engine(w.store).SetReach(w.ctx, w.project, reach.Commit))
		w.autopilot(nodes.Free)
		stop := w.daemon(w.store)
		defer stop()
		settle()
		w.expectTaken("a")
		// The limit is raised with the one place still taken, and no commit moves.
		w.parallel(w.project, 2)
		settle()
		w.expectTaken("a", "b")
	})
}

// A task whose route would write a change nobody said yes to is passed over like one with no route.
func TestATaskWhoseRouteCannotStartHoldsNoOther(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		classes := processtest.Classes()
		classes.Routes[process.T1] = w.source.Proc.Routes[process.T1]
		w.source.Proc = classes
		w.must(w.engine(w.store).CreateTask(w.ctx, w.project, nodes.NewTask{ID: "ungated", Title: "x", Class: process.T3}))
		w.enqueue("ungated", 0)
		w.queue("low", 3)
		w.autopilot(nodes.Free)
		stop := w.daemon(w.store)
		defer stop()
		settle()
		if got := w.startedTasks(); !slices.Equal(got, []string{"low"}) {
			t.Errorf("worked on %q", got)
		}
		if w.projectNow().Suspended != "" {
			t.Error("the autopilot is suspended")
		}
	})
}

// While Reel waits to switch, the autopilot makes no tree and fetches nothing, and a refusal by the
// gate sets no task aside: it is taken as soon as the gate is open.
func TestTheQueueWaitsAtAShutGate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.queue("a", 0)
		w.autopilot(nodes.Free)
		l := w.leader(w.store)
		l.Aside = time.Hour
		l.Engine.Drain(switching)
		stop := run(w, l)
		defer stop()
		time.Sleep(time.Minute)
		synctest.Wait()
		if n := len(w.trees.made()); n != 0 || len(w.runs()) != 0 || w.projectNow().Suspended != "" {
			t.Fatalf("%d trees, %d runs, %q", n, len(w.runs()), w.projectNow().Suspended)
		}
		l.Engine.Reopen()
		time.Sleep(6 * time.Second)
		synctest.Wait()
		w.expectTaken("a")
	})
	// The gate shuts between the tree and its run: the tree goes, and the task is not put aside.
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.queue("a", 0)
		w.autopilot(nodes.Free)
		l := w.leader(w.store)
		l.Aside = time.Hour
		w.trees.creating = func() { l.Engine.Drain(switching) }
		stop := run(w, l)
		defer stop()
		time.Sleep(time.Minute)
		synctest.Wait()
		made := w.trees.made()
		if len(w.runs()) != 0 || len(made) != 1 || !slices.Contains(w.trees.gone(), made[0]) || w.projectNow().Suspended != "" {
			t.Fatalf("%d runs, trees %q, removed %q, %q", len(w.runs()), made, w.trees.gone(), w.projectNow().Suspended)
		}
		w.trees.creating = nil
		l.Engine.Reopen()
		time.Sleep(6 * time.Second)
		synctest.Wait()
		w.expectTaken("a")
	})
}

// A run answered while a switch waits goes on once the switch is given up, with nothing else happening.
func TestAnAnsweredRunGoesOnWhenTheGateOpens(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.asking()
		r := w.auto("first", nodes.Stops)
		l := w.leader(w.store)
		stop := run(w, l)
		defer stop()
		settle()
		l.Engine.Drain(switching)
		w.answer(r.ID)
		settle()
		if got := w.run(r.ID).Status; got != nodes.RunReady {
			t.Fatalf("while the gate is shut: %s", got)
		}
		l.Engine.Reopen()
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		if got := w.run(r.ID).Status; got == nodes.RunReady {
			t.Error("it stands still")
		}
	})
}

// Where the other Reel of the Mac keeps the project from this one, the autopilot makes no tree, and
// that sets no task aside and suspends nothing: it passes by itself.
func TestTheQueueWaitsForTheOtherLine(t *testing.T) {
	for name, late := range map[string]bool{"before the tree": false, "between the tree and its run": true} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.queue("a", 0)
				w.autopilot(nodes.Free)
				l := w.leader(w.store)
				l.Aside = time.Hour
				var away atomic.Bool
				away.Store(!late)
				l.Engine.MayDrive = func(context.Context, string) error {
					if away.Load() {
						return nodes.Elsewhere("Stable does not answer.")
					}
					return nil
				}
				if late {
					w.trees.creating = func() { away.Store(true) }
				}
				stop := run(w, l)
				defer stop()
				time.Sleep(time.Minute)
				synctest.Wait()
				made := w.trees.made()
				if late && (len(made) == 0 || !slices.Contains(w.trees.gone(), made[0])) || !late && len(made) != 0 {
					t.Fatalf("trees %q, removed %q", made, w.trees.gone())
				}
				if len(w.runs()) != 0 || w.projectNow().Suspended != "" {
					t.Fatalf("%d runs, %q", len(w.runs()), w.projectNow().Suspended)
				}
				// The same leader goes on: what it put aside it would still remember.
				w.trees.creating = nil
				away.Store(false)
				time.Sleep(6 * time.Second)
				synctest.Wait()
				w.expectTaken("a")
			})
		})
	}
}

// Without stops a question about the merge holds no place: the next task is taken while a person is asked.
// With stops it does.
func TestAQuestionAboutTheMergeHoldsNoPlaceWithoutStops(t *testing.T) {
	for _, mode := range []nodes.Switch{nodes.Free, nodes.Stops} {
		t.Run(string(mode), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.outbox.state.Passed, w.outbox.state.Head = 1, release
				w.raises("a", artifacts.VersionChange{Known: true, File: "VERSION", Old: "1.0.0", New: "1.1.0"})
				w.queue("a", 0)
				w.queue("b", 1)
				w.autopilot(mode)
				stop := w.daemon(w.store)
				defer stop()
				settle()
				asked := 0
				for _, r := range w.runs() {
					if r.Task == "a" {
						asked = len(w.events(r.ID, nodes.PullReady))
					}
				}
				if asked != 1 || len(w.outbox.merged) != 0 {
					t.Fatalf("asked %d times, merged %v", asked, w.outbox.merged)
				}
				if mode == nodes.Free {
					w.expectTaken("a", "b")
				} else {
					w.expectTaken("a")
				}
			})
		})
	}
}

// Without stops a run that was answered and cannot go on holds no new task. With stops it does.
func TestARunThatCannotGoOnHoldsNoNewTaskWithoutStops(t *testing.T) {
	for _, mode := range []nodes.Switch{nodes.Free, nodes.Stops} {
		t.Run(string(mode), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				asked := false
				w.agent.do = func(req executors.Request) turn {
					if asked {
						return turn{}
					}
					asked = true
					return turn{result: &executors.Result{Status: executors.Completed, Kind: artifacts.Questions, Artifact: []byte(
						`{"questions":[{"id":"q1","text":"Which store?","options":["sqlite"],"recommended":"sqlite","reason":"one machine"}]}`)}}
				}
				r := w.auto("first", nodes.Stops)
				stop := w.daemon(w.store)
				settle()
				stop()
				w.queue("second", 0)
				w.must(w.engine(w.store).Answer(w.ctx, r.ID, []artifacts.Answer{{ID: "q1", Choice: "sqlite"}}))
				w.autopilot(mode)
				stop = w.daemon(recordless{w.store, func(e journal.Event) bool {
					return e.Run == r.ID && e.Type == "run."+string(nodes.RunRunning)
				}})
				defer stop()
				settle()
				if got := w.run(r.ID); got.Status != nodes.RunReady {
					t.Fatal(w.state(r.ID))
				}
				if mode == nodes.Free {
					w.expectTaken("first", "second")
				} else {
					w.expectTaken("first")
				}
			})
		})
	}
}

// Without stops a ready run whose base cannot be had holds no other ready run of its project. With stops
// those behind it wait with it.
func TestARunWhoseBaseIsLostHoldsNoOtherWithoutStops(t *testing.T) {
	for _, mode := range []nodes.Switch{nodes.Free, nodes.Stops} {
		t.Run(string(mode), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				asked := map[string]bool{}
				w.agent.do = func(req executors.Request) turn {
					if asked[req.Run.ID] {
						return turn{}
					}
					asked[req.Run.ID] = true
					return turn{result: &executors.Result{Status: executors.Completed, Kind: artifacts.Questions, Artifact: []byte(
						`{"questions":[{"id":"q1","text":"Which store?","options":["sqlite"],"recommended":"sqlite","reason":"one machine"}]}`)}}
				}
				first := w.auto("first", nodes.Stops)
				stop := w.daemon(w.store)
				settle()
				stop()
				w.task("second")
				second, err := w.engine(w.store).StartAutopilot(w.ctx, w.project, "second", freshTip, "/work/trees/first")
				w.must(err)
				stop = w.daemon(w.store)
				settle()
				stop()
				for _, r := range []string{first.ID, second.ID} {
					w.must(w.engine(w.store).Answer(w.ctx, r, []artifacts.Answer{{ID: "q1", Choice: "sqlite"}}))
				}
				w.autopilot(mode)
				l := w.leader(w.store)
				l.Bases = &bases{commit: freshTip, lost: map[string]bool{head: true}, fail: map[string]error{root: fault{executors.Network}}}
				stop = run(w, l)
				defer stop()
				settle()
				if got := w.run(first.ID); got.Status != nodes.RunReady {
					t.Fatal(w.state(first.ID))
				}
				if went := w.run(second.ID).Status != nodes.RunReady; went != (mode == nodes.Free) {
					t.Error(w.state(second.ID))
				}
			})
		})
	}
}

// An answered run that can go on again goes before a new task in every mode: once its base is fetched back,
// and once the hotfix that held it is over.
func TestAnAnsweredRunThatCanGoOnAgainGoesFirst(t *testing.T) {
	for _, mode := range []nodes.Switch{nodes.Free, nodes.Stops} {
		for _, held := range []string{"base", "hotfix"} {
			t.Run(string(mode)+" "+held, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					w := newWorld(t)
					w.asking()
					r := w.auto("first", nodes.Stops)
					stop := w.daemon(w.store)
					settle()
					stop()
					w.answer(r.ID)
					w.queue("second", 0)
					w.autopilot(mode)
					l := w.leader(w.store)
					if held == "base" {
						l.Bases = &bases{commit: freshTip, lost: map[string]bool{head: true}, back: true}
					} else {
						w.jigHotfix(root)
					}
					stop = run(w, l)
					defer stop()
					settle()
					// Off the beat of the leader's pause: nothing tells it that the hotfix ended.
					time.Sleep(7 * time.Second)
					w.jigHotfix("")
					settle()
					went, began := int64(0), int64(0)
					for _, e := range w.events(r.ID, "run."+string(nodes.RunRunning)) {
						went = e.Seq
					}
					for _, other := range w.runs() {
						if other.Task == "second" {
							began = w.events(other.ID, "run.")[0].Seq
						}
					}
					if went == 0 || began == 0 || began < went {
						t.Errorf("the answered run went on at %d, the new task began at %d; %s", went, began, w.state(r.ID))
					}
				})
			})
		}
	}
}
