package lead_test

import (
	"errors"
	"os"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
)

func mending(id string) nodes.NewTask {
	return nodes.NewTask{ID: id, Title: "Mend the red check", Goal: "A check is red.", Depth: process.Hotfix}
}

// brokenHeld is a world whose run "other" waits at a red check with its change in the checkout, and a leader
// that may file the task of it.
func brokenHeld(t *testing.T) (*world, *lead.Leader, nodes.Run) {
	w := newWorld(t)
	w.brokenOnce()
	w.fixes()
	w.manual("other")
	stop := w.daemon(w.store)
	settle()
	stop()
	r := w.newest("other")
	if r.Status != nodes.RunWaiting || r.Need != nodes.NeedVerification {
		t.Fatal(w.state(r.ID))
	}
	return w, w.fixer(), r
}

// filledIn is what a form of the breakage filled in now is for.
func (w *world) filledIn(run string) nodes.BreakageAt {
	w.t.Helper()
	at, _, err := w.engine(w.store).MayNameBreakage(w.ctx, w.project, run)
	w.must(err)
	return at
}

// waitsFor is the task the run that waits is said to wait for, "" for none.
func (w *world) waitsFor(at nodes.BreakageAt) (task string) {
	w.t.Helper()
	w.read(func(tx nodes.Tx) error {
		r, err := tx.Run(at.Run)
		if err != nil {
			return err
		}
		b, err := nodes.BreakageOf(tx, r, at.Node)
		if b != nil {
			task = b.Task
		}
		return err
	})
	return task
}

// The run that mends a breakage does not wait for the checkout, which the run it helps may hold: it works in a tree of
// its own from the default branch, and asks and is merged as a run by hand.
func TestABreakageIsMendedBesideARunThatHoldsTheCheckout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w, l, waits := brokenHeld(t)
		at := w.filledIn(waits.ID)
		w.trees.main = errors.New("the checkout is not asked")
		l.Bases = &bases{commit: freshTip}
		r, err := l.StartBreakage(w.ctx, w.project, mending("mend"), at, nil)
		w.must(err)
		if r.Mode != nodes.Manual || r.Fix || !r.OwnTree || r.InCheckout() || r.Tree == root || r.Tree == "" {
			t.Errorf("%+v", r)
		}
		if r.BaseCommit != freshTip || r.Class != "" || r.Route.Depth != process.Hotfix {
			t.Errorf("from %s, class %q, depth %q", r.BaseCommit, r.Class, r.Route.Depth)
		}
		if w.queueLen() != 0 {
			t.Error("queued")
		}
		if merges, err := w.engine(w.store).MergesOnYes(w.ctx, r.ID); err != nil || merges {
			t.Errorf("one yes merges: %v %v", merges, err)
		}
		if got := w.waitsFor(at); got != "mend" {
			t.Errorf("waits for %q", got)
		}
	})
}

// A task named between the press and the lock stops the start: nothing is made, and the tree is removed.
func TestATaskNamedMeanwhileStopsTheStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w, l, waits := brokenHeld(t)
		at := w.filledIn(waits.ID)
		removed := len(w.trees.gone())
		_, err := l.StartBreakage(w.ctx, w.project, mending("second"), at, func() func() {
			w.must(w.engine(w.store).NameBreakage(w.ctx, at, "first"))
			return func() {}
		})
		if !errors.Is(err, nodes.ErrRefused) || errors.Is(err, nodes.ErrTaskSaved) || !strings.Contains(err.Error(), "first") {
			t.Fatalf("%v", err)
		}
		if _, err := w.tasks.Read(root, "second"); err == nil {
			t.Error("the task was made")
		}
		if w.newest("second").ID != "" || len(w.trees.gone()) != removed+1 {
			t.Errorf("run %q, removed %q", w.newest("second").ID, w.trees.gone())
		}
		if got := w.waitsFor(at); got != "first" {
			t.Errorf("waits for %q", got)
		}
	})
}

// A task whose folder is made and whose run did not start is the one the run waits for all the same.
func TestATaskSavedWithoutARunIsStillWaitedFor(t *testing.T) {
	for name, fails := range map[string]func(w *world) func() func(){
		"the run is refused": func(w *world) func() func() {
			return func() func() { w.reach(reach.Commit); return func() {} }
		},
		"the task is half made": func(w *world) func() func() {
			w.tasks.FailRead("second", os.ErrPermission)
			return nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w, l, waits := brokenHeld(t)
				at := w.filledIn(waits.ID)
				removed := len(w.trees.gone())
				_, err := l.StartBreakage(w.ctx, w.project, mending("second"), at, fails(w))
				if !errors.Is(err, nodes.ErrTaskSaved) {
					t.Fatalf("%v", err)
				}
				if w.newest("second").ID != "" || len(w.trees.gone()) != removed+1 {
					t.Errorf("run %q, removed %q", w.newest("second").ID, w.trees.gone())
				}
				if got := w.waitsFor(at); got != "second" {
					t.Errorf("waits for %q", got)
				}
			})
		})
	}
}
