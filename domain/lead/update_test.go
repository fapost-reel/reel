package lead_test

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

var tip = strings.Repeat("7", 40)

// updated is the commit the fake's update makes of the sent one.
var updated = joined(sent, tip, "")

// behindRun is a world whose autopilot run sent its pull request, which then fell behind with a
// green check, and a daemon over it.
func behindRun(t *testing.T, set func(*world, *outbox)) (*world, nodes.Run, func()) {
	t.Helper()
	w := newWorld(t)
	w.outbox.set(func(o *outbox) {
		o.state.Passed, o.state.Behind = 1, true
		if set != nil {
			set(w, o)
		}
	})
	r := w.auto("a", nodes.Free)
	return w, r, w.daemon(w.store)
}

// until lets the daemon go on to the first moment at which the outside stands so.
func (w *world) until(what string, so func(*outbox) bool) {
	w.t.Helper()
	for range 40 * 60 {
		time.Sleep(time.Second)
		synctest.Wait()
		ok := false
		w.outbox.set(func(o *outbox) { ok = so(o) })
		if ok {
			return
		}
	}
	w.t.Fatal("never " + what)
}

func pushed(commit string) func(*outbox) bool {
	return func(o *outbox) bool { return o.state.Head == commit }
}

func (w *world) green() {
	w.outbox.set(func(o *outbox) { o.state.Passed, o.state.Pending = 1, 0 })
}

func (w *world) left(run, why string) {
	w.t.Helper()
	got := w.events(run, lead.PullLeft)
	if len(got) != 1 || !strings.Contains(got[0].Reason, why) || len(w.outbox.merged) != 0 {
		w.t.Errorf("want left with %q: %v, merged %v", why, w.events(run, "pull."), w.outbox.merged)
	}
}

func TestABranchThatFellBehindIsUpdatedAndWaitedFor(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w, r, stop := behindRun(t, nil)
		defer stop()
		w.until("updated", pushed(updated))
		// Looks at a commit with no check end nothing before the check has had its time to show.
		time.Sleep(time.Minute)
		synctest.Wait()
		if len(w.outbox.merged)+len(w.events(r.ID, lead.PullLeft)) != 0 {
			t.Fatalf("on the green of the commit before: %v %v", w.outbox.merged, w.events(r.ID, "pull."))
		}
		w.green()
		time.Sleep(10 * time.Second)
		synctest.Wait()
		// The leader may merge later: what it merged so far is read as the fake writes it.
		w.outbox.mu.Lock()
		early := len(w.outbox.merged)
		w.outbox.mu.Unlock()
		if early != 0 {
			t.Fatal("merged at the first green look of the new commit")
		}
		settle()
		if !slices.Equal(w.outbox.merged, []string{updated}) || len(w.events(r.ID, lead.PullMerged)) != 1 || len(w.events(r.ID, nodes.PullUpdated)) != 1 {
			t.Errorf("merged %v, %v", w.outbox.merged, w.events(r.ID, "pull."))
		}
		if !slices.Equal(w.outbox.updates, []string{sent + " "}) {
			t.Errorf("updated %q", w.outbox.updates)
		}
	})
}

// "No check ran" is counted from the update, not from when the pull request was sent.
func TestTheNewCommitHasItsOwnTimeForAFirstCheck(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w, r, stop := behindRun(t, func(_ *world, o *outbox) { o.state.Passed, o.state.Pending, o.state.Behind = 0, 1, false })
		defer stop()
		time.Sleep(10 * time.Minute)
		w.outbox.set(func(o *outbox) { o.state.Behind = true })
		// A check of the commit before that runs holds no update: a long one would else never finish
		// in time twice.
		w.until("updated", pushed(updated))
		time.Sleep(90 * time.Second)
		synctest.Wait()
		if len(w.events(r.ID, lead.PullLeft)) != 0 {
			t.Fatalf("%v", w.events(r.ID, "pull."))
		}
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		w.left(r.ID, "no check ran")
	})
}

func TestOneLookBehindUpdatesNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w, _, stop := behindRun(t, func(_ *world, o *outbox) {
			o.state.Behind = false
			o.states = []forge.State{{Head: sent, Pending: 1}, {Head: sent, Pending: 1, Behind: true}}
		})
		defer stop()
		settle()
		if len(w.outbox.updates) != 0 {
			t.Errorf("%q", w.outbox.updates)
		}
	})
}

func TestBehindSeenOnlyAtTheMergeIsUpdated(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w, r, stop := behindRun(t, func(w *world, o *outbox) {
			o.state.Behind = false
			o.mergeErrs = []error{fault{"network"}}
		})
		defer stop()
		w.until("asked to merge", func(o *outbox) bool { return len(o.merged) == 1 })
		w.outbox.set(func(o *outbox) { o.state.Behind = true })
		w.until("updated", pushed(updated))
		w.green()
		settle()
		if !slices.Equal(w.outbox.merged, []string{sent, updated}) || len(w.events(r.ID, lead.PullMerged)) != 1 {
			t.Errorf("merged %v, %v", w.outbox.merged, w.events(r.ID, "pull."))
		}
	})
}

// A yes was for the commit that was shown: the one that was updated is shown and asked about anew.
func TestAnUpdatedCommitIsAskedAboutAnew(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.outbox.state.Passed = 1
		r := w.manual("a")
		w.must(w.engine(w.store).SetReach(w.ctx, w.project, reach.Merge))
		stop := w.daemon(w.store)
		defer stop()
		settle()
		w.waitsToSend(r.ID)
		w.send(r.ID, digest)
		settle()
		w.asks(r.ID)
		w.outbox.set(func(o *outbox) { o.state.Behind = true })
		w.allow(r.ID)
		w.until("updated", pushed(updated))
		w.green()
		settle()
		ready := w.events(r.ID, nodes.PullReady)
		if len(ready) != 2 || ready[1].Reason != updated || len(w.outbox.merged) != 0 {
			t.Fatalf("not asked anew: %v, merged %v", w.events(r.ID, "pull."), w.outbox.merged)
		}
		if err := w.engine(w.store).AllowMerge(w.ctx, r.ID, sent); err == nil {
			t.Error("a yes to the commit before")
		}
		w.must(w.engine(w.store).AllowMerge(w.ctx, r.ID, updated))
		settle()
		if !slices.Equal(w.outbox.merged, []string{updated}) {
			t.Errorf("merged %v", w.outbox.merged)
		}
	})
}

// The autopilot merges no release by itself, one that only the updated commit is or may be too.
func TestAnUpdatedReleaseWaitsForAPerson(t *testing.T) {
	for name, c := range map[string]struct {
		sent   artifacts.VersionChange
		raises bool
		commit string
	}{
		"the sent commit raises": {artifacts.VersionChange{Known: true, File: "VERSION", Old: "1.0.0", New: "1.1.0"}, false, release},
		"the update may raise":   {artifacts.VersionChange{Known: true}, true, release},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.outbox.state = forge.State{Head: release, Passed: 1, Behind: true}
				w.outbox.raises = c.raises
				w.raises("a", c.sent)
				r := w.auto("a", nodes.Free)
				stop := w.daemon(w.store)
				defer stop()
				now := joined(c.commit, tip, "")
				w.until("updated", pushed(now))
				w.green()
				settle()
				ready := w.events(r.ID, nodes.PullReady)
				if len(ready) != 1 || ready[0].Reason != now || len(w.outbox.merged) != 0 {
					t.Fatalf("not asked: %v, merged %v", w.events(r.ID, "pull."), w.outbox.merged)
				}
			})
		})
	}
}

// A default branch that never rests ends the wait after three updates.
func TestUpdatesAreBounded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w, r, stop := behindRun(t, nil)
		defer stop()
		// Each update joins another commit of the default branch, which has moved on again.
		commit, base := sent, tip
		for i := range nodes.MaxPullUpdates {
			commit = joined(commit, base, "")
			w.until("updated", pushed(commit))
			base = strings.Repeat(strconv.Itoa(i+1), 40)
			w.outbox.set(func(o *outbox) { o.tip, o.state.Pending, o.state.Behind = base, 1, true })
		}
		settle()
		w.left(r.ID, "behind its base branch")
		if len(w.outbox.updates) != nodes.MaxPullUpdates || len(w.events(r.ID, nodes.PullUpdated)) != nodes.MaxPullUpdates {
			t.Errorf("%q", w.outbox.updates)
		}
	})
}

// The wait that began with ship is not made longer by an update.
func TestNoUpdateAfterTheLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w, r, stop := behindRun(t, func(_ *world, o *outbox) { o.state.Behind, o.state.Pending = false, 1 })
		defer stop()
		time.Sleep(29*time.Minute + 45*time.Second)
		w.outbox.set(func(o *outbox) { o.state.Behind = true })
		settle()
		w.left(r.ID, "within 30 minutes")
		if len(w.outbox.updates) != 0 {
			t.Errorf("%q", w.outbox.updates)
		}
	})
}

func TestAnUpdateThatEndsTheWait(t *testing.T) {
	for name, c := range map[string]struct {
		set  func(*world, *outbox)
		says string
	}{
		"a conflict":               {func(_ *world, o *outbox) { o.conflict = true }, "conflicts"},
		"a push the forge refuses": {func(_ *world, o *outbox) { o.updateErr = fault{executors.Validation} }, "could not be brought up to date: validation"},
		"another base":             {func(_ *world, o *outbox) { o.state.Base = "release" }, "default branch"},
		"somebody's commit": {func(_ *world, o *outbox) {
			o.states = []forge.State{{Head: sent, Behind: true, Passed: 1}, {Head: head, Passed: 1}}
		}, "another commit"},
		"a level lowered before the push": {func(w *world, o *outbox) {
			o.beforeRecord = func() { w.reach(reach.PullRequest) }
		}, "level of the project"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w, r, stop := behindRun(t, c.set)
				defer stop()
				settle()
				w.left(r.ID, c.says)
				if len(w.events(r.ID, nodes.PullUpdated)) != 0 {
					t.Errorf("recorded %v", w.events(r.ID, "pull."))
				}
				if w.outbox.state.Head != sent {
					t.Errorf("the branch holds %s", w.outbox.state.Head)
				}
			})
		})
	}
}

// A daemon that stops between the record and the push does it again, with the recorded base, and
// makes one commit and one record.
func TestARecordedUpdateIsPushedAfterARestart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w, r, stop := behindRun(t, func(_ *world, o *outbox) { o.lose = 1 })
		w.until("recorded", func(o *outbox) bool { return len(o.updates) == 1 })
		stop()
		if w.outbox.state.Head != sent || len(w.events(r.ID, nodes.PullUpdated)) != 1 {
			t.Fatalf("%v", w.events(r.ID, "pull."))
		}
		// The default branch has moved on meanwhile: the recorded base is the one.
		w.outbox.set(func(o *outbox) { o.tip, o.state.Behind = strings.Repeat("8", 40), false })
		stop = w.daemon(w.store)
		defer stop()
		w.until("updated", pushed(updated))
		w.green()
		settle()
		if !slices.Equal(w.outbox.updates, []string{sent + " ", sent + " " + tip}) || !slices.Equal(w.outbox.merged, []string{updated}) ||
			len(w.events(r.ID, nodes.PullUpdated)) != 1 {
			t.Errorf("updated %q, merged %v, %v", w.outbox.updates, w.outbox.merged, w.events(r.ID, "pull."))
		}
	})
}

func TestARecordedUpdateThatCannotBeBuiltAgainIsLeft(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w, r, stop := behindRun(t, func(_ *world, o *outbox) { o.lose = 1 })
		defer stop()
		w.until("recorded", func(o *outbox) bool { return len(o.updates) == 1 })
		w.outbox.set(func(o *outbox) { o.identity = "somebody else" })
		settle()
		w.left(r.ID, "as it was recorded")
		if w.outbox.state.Head != sent {
			t.Errorf("the branch holds %s", w.outbox.state.Head)
		}
	})
}
