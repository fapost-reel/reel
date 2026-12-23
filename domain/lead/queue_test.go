package lead_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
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

func TestNoMoreRunsThanTheProcessAllows(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.source.Proc.Parallel = 2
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
