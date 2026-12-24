package lead_test

import (
	"errors"
	"slices"
	"testing"
	"testing/synctest"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// classless creates a task with no class.
func (w *world) classless(id string) {
	w.t.Helper()
	w.must(w.engine(w.store).CreateTask(w.ctx, w.project, nodes.NewTask{ID: id, Title: id}))
}

// AC-02: the autopilot takes a task with no class in either of its modes, and goes on along the
// route of the class found.
func TestTheAutopilotTakesATaskWithNoClass(t *testing.T) {
	for _, mode := range []nodes.Switch{nodes.Stops, nodes.Free} {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			w.classless("a")
			w.enqueue("a", 3)
			w.autopilot(mode)
			defer w.daemon(w.store)()
			settle()
			runs := w.runs()
			if len(runs) != 2 || runs[0].Class != "" || runs[0].Status != nodes.RunSuperseded || runs[1].Class != process.T1 || runs[1].Status != nodes.RunCompleted {
				t.Fatalf("%s: %+v", mode, runs)
			}
			want := []string{"classify", "analyze", "implement", "verify", "consolidate", "ship"}
			if got := w.agent.stages(); !slices.Equal(got, want) {
				t.Errorf("%s: stages %q", mode, got)
			}
			if len(w.outbox.asked) == 0 {
				t.Errorf("%s: nobody asked whether the work could be sent", mode)
			}
		})
	}
}

// Whichever class it turns out to be, work that could not be sent is refused before any token.
func TestATaskWithNoClassSpendsNothingWhenTheWorkCouldNotBeSent(t *testing.T) {
	t.Run("queued", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			w.outbox.refuse = errors.New("the account cannot push")
			w.classless("a")
			w.enqueue("a", 3)
			w.autopilot(nodes.Free)
			defer w.daemon(w.store)()
			settle()
			if p := w.projectNow(); p.Suspended == "" || len(w.runs()) != 0 || len(w.agent.requests()) != 0 {
				t.Errorf("suspended %q, %d runs, %d attempts", p.Suspended, len(w.runs()), len(w.agent.requests()))
			}
		})
	})
	t.Run("by hand", func(t *testing.T) {
		w := newWorld(t)
		w.outbox.refuse = errors.New("the account cannot push")
		w.classless("a")
		if _, err := w.leader(w.store).StartManual(w.ctx, w.project, "a"); !errors.Is(err, nodes.ErrRefused) || len(w.runs()) != 0 {
			t.Errorf("%v, %d runs", err, len(w.runs()))
		}
		if _, err := w.leader(w.store).StartNew(w.ctx, w.project, nodes.NewTask{ID: "b", Title: "b"}); !errors.Is(err, nodes.ErrRefused) {
			t.Errorf("%v", err)
		}
		if _, err := w.tasks.Read(root, "b"); !errors.Is(err, nodes.ErrNotFound) {
			t.Errorf("the refused task was made: %v", err)
		}
	})
}

func TestATaskWithNoClassStartsByHand(t *testing.T) {
	w := newWorld(t)
	run, err := w.leader(w.store).StartNew(w.ctx, w.project, nodes.NewTask{ID: "a", Title: "a"})
	w.must(err)
	if run.Class != "" || w.nodesOf(run.ID)[0].Stage != process.Classify || len(w.outbox.asked) != 1 {
		t.Errorf("%q at %s, asked %d times", run.Class, w.nodesOf(run.ID)[0].Stage, len(w.outbox.asked))
	}
}
