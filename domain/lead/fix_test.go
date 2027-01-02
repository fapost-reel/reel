package lead_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/settings"
	"github.com/fapost-reel/reel/domain/workspace"
)

// fixes gives the world the route of a small fix, whose checks Reel runs.
func (w *world) fixes() {
	route := processtest.Shipping(process.T0)
	for i, stage := range route.Stages {
		route.Stages[i].Checks = stage.Output == artifacts.Verification
	}
	w.source.Proc.Routes[process.T0] = route
}

func newFixWorld(t *testing.T) *world {
	w := newWorld(t)
	w.fixes()
	return w
}

// fixer is a leader that may start fixes: its sweep of what an earlier daemon left is done.
func (w *world) fixer() *lead.Leader {
	l := w.leader(w.store)
	l.Swept()
	return l
}

func smallFix(id string) nodes.NewTask {
	return nodes.NewTask{ID: id, Title: "A small fix", Goal: "One word changes.", Class: process.T0}
}

func (w *world) fix(id string) nodes.Run {
	w.t.Helper()
	r, err := w.fixer().StartFix(w.ctx, w.project, smallFix(id), false, nil)
	w.must(err)
	return r
}

// agentCtx is what a call of a tool carries.
func (w *world) agentCtx() context.Context {
	return nodes.As(w.ctx, journal.Who{Actor: journal.Agent, Conversation: "c", Client: "claude-code"})
}

func (w *world) queueLen() int {
	w.t.Helper()
	q, err := w.tasks.Queue(root)
	w.must(err)
	return len(q.Items)
}

// Changes in the checkout and a manual run in it are nothing to a fix, and fixes go at once.
func TestAFixStartsWhateverTheCheckoutHolds(t *testing.T) {
	w := newFixWorld(t)
	w.manual("other")
	w.trees.main = workspace.ErrBusy
	first := w.fix("a")
	second := w.fix("b")
	for _, r := range []nodes.Run{first, second} {
		if r.Mode != nodes.Manual || !r.Fix || r.Class != process.T0 || r.Status != nodes.RunRunning || r.Tree == root || r.Tree == "" {
			t.Errorf("%+v", r)
		}
		// Not the commit the person has checked out: its unpushed commits are not the fix's.
		if r.BaseCommit != base {
			t.Errorf("started from %s", r.BaseCommit)
		}
	}
	if first.Tree == second.Tree {
		t.Errorf("one tree for two fixes: %s", first.Tree)
	}
	if w.queueLen() != 0 {
		t.Errorf("queued")
	}
}

// With a forge the base is what it names in this very call.
func TestAFixStartsFromTheDefaultBranchOfTheForge(t *testing.T) {
	w := newFixWorld(t)
	l := w.fixer()
	l.Bases = &bases{commit: freshTip}
	r, err := l.StartFix(w.ctx, w.project, smallFix("a"), false, nil)
	w.must(err)
	if r.BaseCommit != freshTip {
		t.Errorf("started from %s", r.BaseCommit)
	}
	l.Bases = &bases{err: errors.New("no answer")}
	if _, err := l.StartFix(w.ctx, w.project, smallFix("b"), false, nil); !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "try again") {
		t.Errorf("%v", err)
	}
	if w.exists("b") {
		t.Error("the task was made")
	}
}

func TestARunningFixDoesNotHoldTheStartButton(t *testing.T) {
	w := newFixWorld(t)
	w.fix("a")
	w.task("b")
	if _, err := w.leader(w.store).StartManual(w.ctx, w.project, "b"); err != nil {
		t.Fatal(err)
	}
}

// The commit of the checkout holds no fix up: it works elsewhere.
func TestTheCheckoutsCommitDoesNotHoldAFix(t *testing.T) {
	w := newFixWorld(t)
	r := w.fix("a")
	if head == r.BaseCommit {
		t.Fatal("the world cannot tell the two apart")
	}
	w.must(w.leader(w.store).Stands(w.ctx, r.ID))
}

// A fix that completed leaves the checkout alone and takes its tree with it.
func TestAfterAFixItsTreeGoesAndTheCheckoutStays(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newFixWorld(t)
		w.unasked()
		w.trees.changes = []string{"mine.go"}
		r := w.fix("a")
		stop := w.daemon(w.store)
		defer stop()
		settle()
		if got := w.run(r.ID); got.Status != nodes.RunCompleted {
			t.Fatal(w.state(r.ID))
		}
		if said := w.events(r.ID, "checkout."); len(said) != 0 || len(w.trees.restored) != 0 {
			t.Errorf("the checkout was settled: %v %v", said, w.trees.restored)
		}
		if !slices.Contains(w.trees.gone(), r.Tree) {
			t.Errorf("the tree %s is left: %q", r.Tree, w.trees.gone())
		}
	})
}

// A refused fix is a word to the conversation: nothing is queued, the autopilot goes on, no tree
// is left and, before the task is made, no folder.
func TestARefusedFixLeavesNothing(t *testing.T) {
	disk := errors.New("the disk is full")
	for name, damage := range map[string]func(*world){
		"no route":        func(w *world) { delete(w.source.Proc.Routes, process.T0) },
		"an account":      func(w *world) { w.outbox.refuse = errors.New("no account") },
		"a team rule":     func(w *world) { w.source.Settings = settings.Team{Flow: "staging"} },
		"no tree":         func(w *world) { w.trees.createErr = disk },
		"a tree not full": func(w *world) { w.trees.fillErr = disk },
		"a task of Jig":   func(w *world) { w.tasks.RefuseStart("a", nodes.ErrRefused) },
		"the folder":      func(w *world) { w.tasks.FailCreate("a", disk) },
	} {
		t.Run(name, func(t *testing.T) {
			w := newFixWorld(t)
			w.autopilot(nodes.Free)
			damage(w)
			_, err := w.fixer().StartFix(w.ctx, w.project, smallFix("a"), false, nil)
			if err == nil || errors.Is(err, nodes.ErrTaskSaved) {
				t.Fatalf("%v", err)
			}
			if w.exists("a") || len(w.runs()) != 0 || w.queueLen() != 0 {
				t.Errorf("something was made: %v", err)
			}
			if p := w.projectNow(); p.Suspended != "" {
				t.Errorf("suspended: %s", p.Suspended)
			}
			if made, gone := w.trees.made(), w.trees.gone(); len(made) != len(gone) {
				t.Errorf("trees %q, removed %q", made, gone)
			}
		})
	}
}

// Before anything is fetched or made: files git runs that a check changed, a gate that is shut, the
// other line holding the project, and a sweep that would take a tree with no run yet.
func TestAFixIsRefusedBeforeAnythingIsFetched(t *testing.T) {
	for name, damage := range map[string]func(*testing.T, *world, *lead.Leader){
		"git is held": func(t *testing.T, w *world, _ *lead.Leader) {
			w.must(w.engine(w.store).HoldGit(w.ctx, root, []string{".git/config"}))
			t.Cleanup(func() { workspace.ReleaseGit(root) })
		},
		"the gate is shut": func(_ *testing.T, _ *world, l *lead.Leader) { l.Engine.Drain(switching) },
		"the other line": func(_ *testing.T, _ *world, l *lead.Leader) {
			l.Engine.MayDrive = func(context.Context, string) error { return nodes.ErrElsewhere }
		},
		"not swept": nil,
	} {
		t.Run(name, func(t *testing.T) {
			w := newFixWorld(t)
			l := w.fixer()
			if damage == nil {
				l = w.leader(w.store)
			} else {
				damage(t, w, l)
			}
			b := &bases{commit: freshTip}
			l.Bases = b
			if _, err := l.StartFix(w.ctx, w.project, smallFix("a"), false, nil); err == nil {
				t.Fatal("started")
			}
			if b.times() != 0 || len(w.trees.made()) != 0 || w.exists("a") || len(w.runs()) != 0 {
				t.Errorf("fetched %d times, trees %q", b.times(), w.trees.made())
			}
		})
	}
}

// What fails once the folder is there says so, leaves no tree and can be taken up again.
func TestAFixThatFailedAfterItsTaskWasMadeStartsAsExisting(t *testing.T) {
	w := newFixWorld(t)
	instructions := w.source.Proc.Instructions
	w.source.Proc.Instructions = nil
	l := w.fixer()
	_, err := l.StartFix(w.agentCtx(), w.project, smallFix("a"), false, nil)
	if !errors.Is(err, nodes.ErrTaskSaved) || !w.exists("a") || len(w.runs()) != 0 || w.queueLen() != 0 {
		t.Fatalf("%v", err)
	}
	if made, gone := w.trees.made(), w.trees.gone(); len(made) != 1 || len(gone) != 1 {
		t.Errorf("trees %q, removed %q", made, gone)
	}
	w.source.Proc.Instructions = instructions
	r, err := l.StartFix(w.agentCtx(), w.project, nodes.NewTask{ID: "a"}, true, nil)
	w.must(err)
	if !r.Fix || r.Task != "a" {
		t.Errorf("%+v", r)
	}
	// It has a run now, and no second one is made of it.
	if _, err := l.StartFix(w.agentCtx(), w.project, nodes.NewTask{ID: "a"}, true, nil); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("again: %v", err)
	}
}

// Only a task a tool made and never queued is taken up again.
func TestExistingTakesOnlyWhatAToolLeft(t *testing.T) {
	w := newFixWorld(t)
	l := w.fixer()
	w.must(w.engine(w.store).CreateTask(w.ctx, w.project, smallFix("persons")))
	w.must(w.engine(w.store).FileTask(w.agentCtx(), w.project, smallFix("queued"), 3))
	for _, id := range []string{"persons", "queued", "missing"} {
		if _, err := l.StartFix(w.agentCtx(), w.project, nodes.NewTask{ID: id}, true, nil); err == nil {
			t.Errorf("%s was started", id)
		}
	}
	if len(w.runs()) != 0 {
		t.Error("a run was made")
	}
}

// asked records whether the forge was asked about names while the task's folder was there.
type askedForge struct {
	mu     sync.Mutex
	w      *world
	late   []string
	called int
}

func (f *askedForge) BranchTipsOnForge(context.Context, string, string, string) ([]nodes.Tip, error) {
	return nil, nil
}

func (f *askedForge) BranchOnForge(_ context.Context, _, _, name string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.called++
	if f.w.exists("a") {
		f.late = append(f.late, name)
	}
	return false, nil
}

// The forge is asked before the folder is made, never between it and the run.
func TestTheForgeIsAskedBeforeTheFixsFolderIsMade(t *testing.T) {
	w := newFixWorld(t)
	f := &askedForge{w: w}
	l := w.fixer()
	l.Engine.Forge = f
	_, err := l.StartFix(w.ctx, w.project, smallFix("a"), false, nil)
	w.must(err)
	if f.called == 0 || len(f.late) != 0 {
		t.Errorf("asked %d times, after the folder for %q", f.called, f.late)
	}
}

// The lock of the starts is held around the task and the run alone, not around the network.
func TestTheStartLockOfAFixHoldsNoNetwork(t *testing.T) {
	w := newFixWorld(t)
	var held bool
	var order []string
	l := w.fixer()
	w.trees.creating = func() { order = append(order, map[bool]string{false: "tree", true: "tree under the lock"}[held]) }
	_, err := l.StartFix(w.ctx, w.project, smallFix("a"), false, func() func() {
		held = true
		order = append(order, "lock")
		return func() { held = false; order = append(order, "unlock") }
	})
	w.must(err)
	if want := []string{"tree", "lock", "unlock"}; !slices.Equal(order, want) {
		t.Errorf("%q, want %q", order, want)
	}
}

// The base was chosen for a level: under another one the start is refused.
func TestALevelMovedWhileAFixWasPreparedRefusesIt(t *testing.T) {
	w := newFixWorld(t)
	w.reach(reach.Commit)
	w.trees.filling = func(context.Context) { w.reach(reach.Merge) }
	_, err := w.fixer().StartFix(w.ctx, w.project, smallFix("a"), false, nil)
	if !errors.Is(err, nodes.ErrLevelMoved) || len(w.runs()) != 0 {
		t.Fatalf("%v", err)
	}
	if len(w.trees.gone()) != 1 {
		t.Errorf("the tree is left")
	}
}

// waitingToSend runs a fix up to the question before its send.
func (w *world) waitingToSend(r nodes.Run) {
	w.t.Helper()
	settle()
	if got := w.run(r.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedSend {
		w.t.Fatalf("not waiting to be seen: %s", w.state(r.ID))
	}
}

func (w *world) mergesOnYes(run string) bool {
	w.t.Helper()
	yes, err := w.engine(w.store).MergesOnYes(w.ctx, run)
	w.must(err)
	return yes
}

// mergedUnasked checks that the pull request was merged with no question after the yes.
func (w *world) mergedUnasked(run string) {
	w.t.Helper()
	if len(w.events(run, nodes.PullReady)) != 0 || len(w.events(run, lead.PullMerged)) != 1 {
		w.t.Fatalf("asked %v, merged %v: %s", w.events(run, nodes.PullReady), w.outbox.merged, w.state(run))
	}
}

// One yes to what was shown is the yes to its merge: the commit is the same, so there is no
// second question.
func TestOneYesSendsAndMergesAFix(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newFixWorld(t)
		w.outbox.state.Passed = 1
		r := w.fix("a")
		stop := w.daemon(w.store)
		defer stop()
		w.waitingToSend(r)
		if !w.mergesOnYes(r.ID) {
			t.Fatal("the yes would not name the merge")
		}
		// The page showed no merge: it is not what a yes would do.
		if err := w.engine(w.store).Send(w.ctx, r.ID, digest, false); !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "look again") {
			t.Fatalf("%v", err)
		}
		w.must(w.engine(w.store).Send(w.ctx, r.ID, digest, true))
		settle()
		w.mergedUnasked(r.ID)
	})
}

// A check that failed stops the merge; the same commit found green after "Check again" is merged
// without a second question.
func TestRedChecksStopTheMergeOfAFix(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newFixWorld(t)
		w.outbox.state.Failed = 1
		r := w.fix("a")
		stop := w.daemon(w.store)
		defer stop()
		w.waitingToSend(r)
		w.must(w.engine(w.store).Send(w.ctx, r.ID, digest, true))
		settle()
		left := w.events(r.ID, lead.PullLeft)
		if len(left) != 1 || len(w.outbox.merged) != 0 {
			t.Fatalf("%v %v", left, w.outbox.merged)
		}
		w.outbox.set(func(o *outbox) { o.state.Failed = 0 })
		w.green()
		w.must(w.engine(w.store).CheckAgain(w.ctx, r.ID, left[0].Seq))
		settle()
		w.mergedUnasked(r.ID)
	})
}

// A branch brought up to date holds another commit than the one that was seen: it is asked about.
func TestAnUpdatedFixIsAskedAbout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newFixWorld(t)
		w.outbox.state.Passed, w.outbox.state.Behind = 1, true
		r := w.fix("a")
		stop := w.daemon(w.store)
		defer stop()
		w.waitingToSend(r)
		w.must(w.engine(w.store).Send(w.ctx, r.ID, digest, true))
		w.until("updated", func(o *outbox) bool { return len(o.updates) > 0 && o.state.Head != sent })
		w.green()
		settle()
		if ready := w.events(r.ID, nodes.PullReady); len(ready) != 1 || ready[0].Reason == sent || len(w.outbox.merged) != 0 {
			t.Fatalf("%v, merged %v: %s", ready, w.outbox.merged, w.state(r.ID))
		}
	})
}

// What today asks a person anyway still does: a version that is raised.
func TestAFixThatRaisesTheVersionIsAskedAbout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newFixWorld(t)
		w.outbox.state.Passed, w.outbox.state.Head = 1, release
		w.raises("a", artifacts.VersionChange{Known: true, File: "VERSION", Old: "1.0.0", New: "1.1.0"})
		r := w.fix("a")
		stop := w.daemon(w.store)
		defer stop()
		w.waitingToSend(r)
		w.must(w.engine(w.store).Send(w.ctx, r.ID, digest, true))
		settle()
		w.waitsForTheRelease(r.ID)
	})
}

// Where Reel did not check the work itself the yes names no merge, and the merge is asked about.
func TestAYesThatNamedNoMergeGivesNone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newFixWorld(t)
		for i := range w.source.Proc.Routes[process.T0].Stages {
			w.source.Proc.Routes[process.T0].Stages[i].Checks = false
		}
		w.outbox.state.Passed = 1
		r := w.fix("a")
		stop := w.daemon(w.store)
		defer stop()
		w.waitingToSend(r)
		if w.mergesOnYes(r.ID) {
			t.Fatal("the yes would name the merge")
		}
		if err := w.engine(w.store).Send(w.ctx, r.ID, digest, true); !errors.Is(err, nodes.ErrRefused) {
			t.Fatalf("%v", err)
		}
		w.must(w.engine(w.store).Send(w.ctx, r.ID, digest, false))
		settle()
		w.asks(r.ID)
	})
}

// A level lowered before the yes and raised after it: the yes said nothing of a merge.
func TestALaterPlainYesTakesBackTheMergeOfAnEarlierOne(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newFixWorld(t)
		w.outbox.state.Passed = 1
		r := w.fix("a")
		stop := w.daemon(w.store)
		defer stop()
		w.waitingToSend(r)
		// What would be sent has changed by the time it goes, so the first yes is used up.
		w.outbox.mu.Lock()
		w.outbox.digest = strings.Repeat("b", 64)
		w.outbox.mu.Unlock()
		w.must(w.engine(w.store).Send(w.ctx, r.ID, digest, true))
		w.waitingToSend(r)
		w.reach(reach.PullRequest)
		w.must(w.engine(w.store).Send(w.ctx, r.ID, strings.Repeat("b", 64), false))
		w.reach(reach.Merge)
		settle()
		w.asks(r.ID)
	})
}

// A fix of a class above T0 is asked twice, as any manual run.
func TestAFixAboveT0IsAskedTwice(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newFixWorld(t)
		w.task("a")
		e := w.engine(w.store)
		chosen, err := e.PrepareFix(w.ctx, w.project, "a", base)
		w.must(err)
		r, err := e.StartFix(w.ctx, w.project, "a", chosen, "/work/trees/a", nodes.Begun{Level: reach.Merge})
		w.must(err)
		w.outbox.state.Passed = 1
		stop := w.daemon(w.store)
		defer stop()
		w.waitingToSend(r)
		if w.mergesOnYes(r.ID) {
			t.Fatal("the yes would name the merge")
		}
		w.must(w.engine(w.store).Send(w.ctx, r.ID, digest, false))
		settle()
		w.asks(r.ID)
	})
}
