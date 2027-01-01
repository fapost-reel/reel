package lead_test

import (
	"errors"
	"slices"
	"testing"
	"testing/synctest"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
)

// jigHotfix says that Jig works on a live hotfix in the project at root, or in none with "".
func (w *world) jigHotfix(at string) {
	w.tasks.Alter(func(of string, q *nodes.Queue) {
		if of == at {
			q.Alone = append(q.Alone, "jigs-fix")
		}
	})
}

// asking makes the first attempt of each run of a task ask a question, and holds nothing else.
func (w *world) asking() {
	asked := map[string]bool{}
	w.agent.do = func(req executors.Request) turn {
		if asked[req.Run.ID] {
			return turn{}
		}
		asked[req.Run.ID] = true
		return turn{result: &executors.Result{Status: executors.Completed, Kind: artifacts.Questions, Artifact: []byte(
			`{"questions":[{"id":"q1","text":"Which store?","options":["sqlite"],"recommended":"sqlite","reason":"one machine"}]}`)}}
	}
}

func (w *world) answer(run string) {
	w.t.Helper()
	w.must(w.engine(w.store).Answer(w.ctx, run, []artifacts.Answer{{ID: "q1", Choice: "sqlite"}}))
	if got := w.run(run).Status; got != nodes.RunReady {
		w.t.Fatalf("answered, the run is %s", got)
	}
}

func TestAHotfixRunsAlone(t *testing.T) {
	t.Run("a hotfix of Jig lets nothing start", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			w.queue("a", 0)
			w.jigHotfix(root)
			w.autopilot(nodes.Free)
			stop := w.daemon(w.store)
			defer stop()
			settle()
			w.expectTaken()
			if n := len(w.trees.made()); n != 0 {
				t.Errorf("%d trees", n)
			}
			w.jigHotfix("")
			settle()
			w.expectTaken("a")
		})
	})
	t.Run("a hotfix that comes while the tree is made", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			w.queue("a", 0)
			w.trees.creating = func() { w.jigHotfix(root) }
			w.autopilot(nodes.Free)
			stop := w.daemon(w.store)
			defer stop()
			settle()
			w.expectTaken()
			if made, gone := w.trees.made(), w.trees.gone(); len(made) != 1 || !slices.Equal(made, gone) {
				t.Errorf("made %q, removed %q", made, gone)
			}
		})
	})
	t.Run("a hotfix of Reel runs alone", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			w.parallel(w.project, 3)
			w.hold()
			w.queue("fix", 0)
			w.tasks.MarkHotfix("fix")
			w.queue("a", 3)
			w.autopilot(nodes.Free)
			stop := w.daemon(w.store)
			defer stop()
			settle()
			w.expectTaken("fix")
			w.must(w.engine(w.store).Cancel(w.ctx, w.runs()[0].ID, "enough"))
			settle()
			w.expectTaken("fix", "a")
		})
	})
	// Else a hotfix that stopped would hold its project until a person came.
	t.Run("a hotfix of Reel that waits for a person holds nothing", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			w.asking()
			w.parallel(w.project, 3)
			w.auto("fix", nodes.Stops)
			w.tasks.MarkHotfix("fix")
			stop := w.daemon(w.store)
			settle()
			stop()
			w.queue("a", 3)
			w.autopilot(nodes.Free)
			stop = w.daemon(w.store)
			defer stop()
			settle()
			w.expectTaken("fix", "a")
		})
	})
	t.Run("an answered hotfix goes on while it runs alone", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			w.asking()
			r := w.auto("fix", nodes.Stops)
			stop := w.daemon(w.store)
			settle()
			stop()
			w.answer(r.ID)
			w.tasks.Alter(func(_ string, q *nodes.Queue) { q.Alone = []string{"fix"} })
			stop = w.daemon(w.store)
			defer stop()
			settle()
			if got := w.run(r.ID).Status; got != nodes.RunCompleted {
				t.Error(w.state(r.ID))
			}
		})
	})
	// Both were answered before one look: the hotfix is no live one until that look lets it go on.
	t.Run("an answered hotfix and another answered run", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			w.asking()
			w.parallel(w.project, 3)
			fix, a := w.auto("fix", nodes.Stops), w.auto("a", nodes.Stops)
			w.tasks.MarkHotfix("fix")
			stop := w.daemon(w.store)
			settle()
			stop()
			w.enqueue("fix", 0)
			w.enqueue("a", 3)
			w.answer(a.ID)
			w.answer(fix.ID)
			w.hold()
			stop = w.daemon(w.store)
			defer stop()
			settle()
			if f, o := w.run(fix.ID).Status, w.run(a.ID).Status; f != nodes.RunRunning || o != nodes.RunReady {
				t.Fatalf("the hotfix is %s, the other run %s", f, o)
			}
			w.must(w.engine(w.store).Cancel(w.ctx, fix.ID, "enough"))
			settle()
			if got := w.run(a.ID).Status; got != nodes.RunRunning {
				t.Errorf("after the hotfix the other run is %s", got)
			}
		})
	})
	// A project held by a hotfix takes no place of the machine from another, by a ready run or a new
	// task, and its held run goes on when the hotfix ends.
	t.Run("a held ready run", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			w.asking()
			r := w.auto("first", nodes.Stops)
			stop := w.daemon(w.store)
			settle()
			stop()
			w.answer(r.ID)
			other, err := w.engine(w.store).AddProject(w.ctx, "/work/other")
			w.must(err)
			w.must(w.engine(w.store).SetTrust(w.ctx, other.ID, "", true))
			w.queue("second", 1)
			w.must(w.engine(w.store).SetMachineParallel(w.ctx, 1))
			w.jigHotfix(root)
			w.must(w.engine(w.store).SetAutopilot(w.ctx, other.ID, nodes.Free))
			w.hold()
			stop = w.daemon(w.store)
			defer stop()
			settle()
			if got := w.run(r.ID).Status; got != nodes.RunReady {
				t.Errorf("the held run is %s", got)
			}
			runs := w.runs()
			if len(runs) != 2 || runs[1].Project != other.ID || runs[1].Status != nodes.RunRunning {
				t.Fatalf("the other project: %+v", runs)
			}
			w.jigHotfix("")
			w.must(w.engine(w.store).SetAutopilot(w.ctx, other.ID, nodes.Off))
			w.agent.do = nil
			w.must(w.engine(w.store).Cancel(w.ctx, runs[1].ID, "enough"))
			settle()
			if got := w.run(r.ID).Status; got != nodes.RunCompleted {
				t.Errorf("after the hotfix: %s", w.state(r.ID))
			}
		})
	})
}

// Answered runs take the free place by the priority of their task, then the earlier stop.
func TestAnsweredRunsGoByPriority(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.asking()
		w.parallel(w.project, 4)
		var runs []string
		for _, id := range []string{"unqueued", "late"} {
			r := w.auto(id, nodes.Stops)
			stop := w.daemon(w.store)
			settle()
			stop()
			runs = append(runs, r.ID)
		}
		// Of the two urgent ones, the run that started first and goes first by name stops second.
		ask, gate := w.agent.do, make(chan struct{})
		w.agent.do = func(req executors.Request) turn {
			if req.Run.Task == "a-urgent" {
				<-gate
			}
			return ask(req)
		}
		for _, id := range []string{"a-urgent", "b-urgent"} {
			runs = append(runs, w.auto(id, nodes.Stops).ID)
		}
		stop := w.daemon(w.store)
		settle()
		close(gate)
		settle()
		stop()
		w.agent.do = ask
		w.enqueue("late", 3)
		w.enqueue("a-urgent", 1)
		w.enqueue("b-urgent", 1)
		for _, n := range []int{3, 0, 1, 2} {
			w.answer(runs[n])
		}
		w.parallel(w.project, 1)
		asked := len(w.agent.requests())
		stop = w.daemon(w.store)
		defer stop()
		settle()
		var order []string
		for _, req := range w.agent.requests()[asked:] {
			if !slices.Contains(order, req.Run.Task) {
				order = append(order, req.Run.Task)
			}
		}
		if want := []string{"b-urgent", "a-urgent", "late", "unqueued"}; !slices.Equal(order, want) {
			t.Errorf("went on in the order %q, want %q", order, want)
		}
	})
}

// A queue that cannot be read holds no answered run: the priorities count as equal.
func TestAnAnsweredRunGoesOnWithoutAQueue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.asking()
		r := w.auto("a", nodes.Stops)
		stop := w.daemon(w.store)
		settle()
		stop()
		w.answer(r.ID)
		w.tasks.FailQueue(errors.New("the disk does not answer"))
		stop = w.daemon(w.store)
		defer stop()
		settle()
		if got := w.run(r.ID).Status; got != nodes.RunCompleted {
			t.Error(w.state(r.ID))
		}
	})
}
