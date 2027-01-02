package lead_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/workspace"
)

// onForge is a leader whose copies start from freshTip, which the forge names in the same call.
func (w *world) onForge() *lead.Leader {
	l := w.fixer()
	l.Bases = &bases{commit: freshTip}
	return l
}

// copied starts the task, one that is there, by hand in a copy.
func (w *world) copied(l *lead.Leader, id string) (nodes.Run, error) {
	return l.StartAside(w.ctx, w.project, lead.Aside{Task: nodes.NewTask{ID: id}, Existing: true})
}

// leftBehind is a run by hand that ended and left what it changed in the checkout.
func (w *world) leftBehind(id string) {
	r := w.manual(id)
	w.must(w.engine(w.store).Cancel(w.ctx, r.ID, ""))
	w.must(w.engine(w.store).Checkout(w.ctx, r.ID, false, "the run is cancelled"))
}

// busyBy are the reasons for which the checkout takes no run, and what a person is told of each. hold
// gives the run that is in the way, "" for none.
var busyBy = map[nodes.BusyKind]struct {
	hold func(*world) string
	says string
}{
	nodes.BusyRun: {func(w *world) string { return w.manual("other").ID }, "the run of other works in your checkout"},
	nodes.BusyHeld: {func(w *world) string {
		r := w.manual("other")
		w.must(w.engine(w.store).Pause(w.ctx, r.ID, ""))
		_, err := w.engine(w.store).Claim(w.ctx, w.nodesOf(r.ID)[0].ID)
		if got := w.run(r.ID); got.Status != nodes.RunWaiting {
			w.t.Fatalf("%s: %v", w.state(r.ID), err)
		}
		return r.ID
	}, "the run of other holds your checkout until you finish or cancel it"},
	nodes.BusySession: {func(w *world) string {
		w.tasks.TakeCheckout("theirs")
		return ""
	}, "a session of Jig works in your checkout on theirs"},
	nodes.BusyChanges: {func(w *world) string {
		w.trees.main = &workspace.Changed{Files: []string{"a.go", "b.go", "c.go", "d.go"}, Err: workspace.ErrBusy}
		return ""
	}, "your checkout has changes that are not committed: a.go, b.go and 2 more"},
	nodes.BusyLeft: {func(w *world) string {
		w.leftBehind("before")
		w.trees.main = &workspace.Changed{Files: []string{"a.go"}, Err: workspace.ErrBusy}
		return ""
	}, "your checkout has changes that are not committed: a.go. The run of before left changes here when it ended"},
	nodes.BusyAhead: {func(w *world) string {
		w.outbox.refuseOf = map[string]error{head: fmt.Errorf("%w: fetch", forge.ErrUnpushed)}
		return ""
	}, "your checkout has commits that are not on main, so it cannot be brought up to date"},
}

// A checkout that is busy is no dead end: the press and the look before it name what is in the way and
// say that a copy would start, and it does, from the newest main and not from the checkout's commit.
func TestABusyCheckoutOffersACopyThatStarts(t *testing.T) {
	for kind, c := range busyBy {
		t.Run(string(kind), func(t *testing.T) {
			w := newWorld(t)
			w.task("a")
			holds := c.hold(w)
			l := w.onForge()
			look := w.starts(l, "a", "")
			_, press := l.StartManual(w.ctx, w.project, "a")
			_, fresher := l.StartNew(w.ctx, w.project, fresh("new"))
			for name, err := range map[string]error{"the press": press, "a new task": fresher, "the look": look[0].Err, "the look of a new task": look[1].Err} {
				var busy *nodes.CheckoutBusy
				if !errors.As(err, &busy) || !errors.Is(err, nodes.ErrRefused) || busy.Kind != kind || busy.Why() != c.says || busy.Run != holds || !busy.Copy {
					t.Errorf("%s: %v %+v", name, err, busy)
				}
			}
			if w.exists("new") {
				t.Error("the new task was made")
			}
			old, err := w.copied(l, "a")
			w.must(err)
			made, err := l.StartAside(w.ctx, w.project, lead.Aside{Task: fresh("new")})
			w.must(err)
			for _, r := range []nodes.Run{old, made} {
				// No small fix, whose one yes would merge it too.
				if r.Mode != nodes.Manual || r.Fix || !r.OwnTree || r.InCheckout() || r.Tree == root || r.BaseCommit != freshTip {
					t.Errorf("%+v", r)
				}
				if one, err := w.engine(w.store).MergesOnYes(w.ctx, r.ID); err != nil || one {
					t.Errorf("one yes merges: %v %v", one, err)
				}
			}
			if w.queueLen() != 0 {
				t.Error("queued")
			}
		})
	}
}

// Where a copy would be refused too none is offered, and the task's own run is named before the
// run in the checkout.
func TestNoCopyIsOfferedThatWouldNotStart(t *testing.T) {
	w := newWorld(t)
	w.task("a")
	w.manual("other")
	w.tasks.RefuseStart("a", fmt.Errorf("%w: a is paused in Jig", nodes.ErrRefused))
	var busy *nodes.CheckoutBusy
	l := w.onForge()
	if _, err := l.StartManual(w.ctx, w.project, "a"); !errors.As(err, &busy) || busy.Copy {
		t.Errorf("%v %+v", err, busy)
	}
	w.tasks.RefuseStart("a", nil)
	own, err := w.copied(l, "a")
	w.must(err)
	got := w.starts(l, "a")[0]
	if errors.As(got.Err, &busy) || got.Run != own.ID || !strings.Contains(got.Err.Error(), "a has a run that is not finished") {
		t.Errorf("%+v", got)
	}
}

// What can refuse a copy is asked first, and what failed after the tree was made leaves no tree. That a
// task is saved is said only of one this press made.
func TestARefusedCopyLeavesNothing(t *testing.T) {
	refused := func(name string, existing bool, spoil func(*world, *lead.Leader, *lead.Aside), saved bool, says string) {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			l := w.onForge()
			a := lead.Aside{Task: fresh("a"), Existing: existing}
			if existing {
				w.task("a")
			}
			spoil(w, l, &a)
			_, err := l.StartAside(w.ctx, w.project, a)
			if err == nil || !strings.Contains(err.Error(), says) || errors.Is(err, nodes.ErrTaskSaved) != saved {
				t.Errorf("%v", err)
			}
			if strings.Contains(fmt.Sprint(err), "constraint") || !slices.Equal(w.trees.made(), w.trees.gone()) || slices.ContainsFunc(w.runs(), func(r nodes.Run) bool { return r.OwnTree }) {
				t.Errorf("made %q, removed %q, %d runs: %v", w.trees.made(), w.trees.gone(), len(w.runs()), err)
			}
			if !existing && w.exists("a") != saved {
				t.Errorf("the task is there: %v", !saved)
			}
		})
	}
	// Never from the commit that was fetched before.
	silent := func(_ *world, l *lead.Leader, _ *lead.Aside) { l.Bases = &bases{err: errors.New("no answer")} }
	refused("the forge does not answer", true, silent, false, "could not be fetched")
	refused("the forge does not answer for a new task", false, silent, false, "could not be fetched")
	refused("its specification builds on an epic", false, func(w *world, _ *lead.Leader, _ *lead.Aside) {
		w.tasks.RefuseStart("a", fmt.Errorf("%w: it builds on an epic", nodes.ErrRefused))
	}, false, "builds on an epic")
	refused("closed in Jig meanwhile", true, func(w *world, _ *lead.Leader, _ *lead.Aside) {
		w.trees.creating = func() { w.tasks.RefuseStart("a", fmt.Errorf("%w: a is closed", nodes.ErrRefused)) }
	}, false, "a is closed")
	refused("the level moved", true, func(w *world, _ *lead.Leader, _ *lead.Aside) {
		w.trees.creating = func() { w.reach(reach.Commit) }
	}, false, "the level of the project was changed")
	refused("the level moved for a new task", false, func(w *world, _ *lead.Leader, a *lead.Aside) {
		a.Hold = func() func() { w.reach(reach.Commit); return func() {} }
	}, true, "the level of the project was changed")
	refused("a second press", true, func(w *world, _ *lead.Leader, _ *lead.Aside) {
		w.trees.creating = func() {
			_, err := w.engine(w.store).StartManual(w.ctx, w.project, "a", head)
			w.must(err)
		}
	}, false, "a has a run that is not finished")
	refused("what the form is for has changed", false, func(_ *world, _ *lead.Leader, a *lead.Aside) {
		asked := 0
		a.May = func(context.Context) error {
			if asked++; asked == 2 {
				return fmt.Errorf("%w: another task was named", nodes.ErrRefused)
			}
			return nil
		}
	}, false, "another task was named")
}

// The run that waits is told of its task before a run of that task starts, also when none does.
func TestANewTaskIsNamedBeforeItsRun(t *testing.T) {
	w := newWorld(t)
	named := 0
	a := lead.Aside{Task: fresh("a"), Made: func(context.Context) { named++; w.expectTaken() }}
	r, err := w.onForge().StartAside(w.agentCtx(), w.project, a)
	w.must(err)
	if said := w.events(r.ID, "run.started"); named != 1 || len(said) != 1 || said[0].Actor != journal.Agent {
		t.Errorf("named %d times, %+v", named, said)
	}
}
