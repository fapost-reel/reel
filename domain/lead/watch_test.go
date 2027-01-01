package lead_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
)

// byHand is a person's merge on the forge.
func byHand(o *outbox) { o.state.Merged = true }

// opened is a finished run at the level Pull request.
func (w *world) opened(task string) nodes.Run {
	w.t.Helper()
	w.reach(reach.PullRequest)
	r := w.auto(task, nodes.Free)
	stop := w.daemon(w.store)
	defer stop()
	time.Sleep(time.Minute)
	synctest.Wait()
	if got := w.run(r.ID); got.Status != nodes.RunCompleted {
		w.t.Fatal(w.state(r.ID))
	}
	return r
}

// watched lets a daemon look at what waits, for longer than the pause between two looks at one.
func (w *world) watched() {
	w.t.Helper()
	stop := w.daemon(w.store)
	defer stop()
	settle()
}

func (w *world) endings() (n int) {
	w.outbox.set(func(o *outbox) { n = o.endings })
	return n
}

// ended fails unless the run is merged once, or else was given up for the reason.
func (w *world) ended(run, reason string) {
	w.t.Helper()
	merged, gone := w.events(run, lead.PullMerged), w.events(run, nodes.PullUnwatched)
	if reason == "" && (len(merged) != 1 || len(gone) != 0) ||
		reason != "" && (len(merged) != 0 || len(gone) != 1 || !strings.Contains(gone[0].Reason, reason)) {
		w.t.Fatalf("want %q: %+v", reason, w.events(run, "pull."))
	}
}

// A person's merge is recorded once, whatever Reel had come to: at the level Pull request, after it left
// the pull request open, after "Do not merge" and while it asks about the merge.
func TestAMergeByAPersonIsRecorded(t *testing.T) {
	for name, before := range map[string]func(w *world) nodes.Run{
		"at the level Pull request": func(w *world) nodes.Run { return w.opened("a") },
		"left open": func(w *world) nodes.Run {
			r := w.sentAndPending()
			w.outbox.set(func(o *outbox) { o.state.Pending, o.state.Failed = 0, 1 })
			w.watched()
			return r
		},
		"after Do not merge": func(w *world) nodes.Run {
			r := w.sentAndPending()
			w.must(w.engine(w.store).HoldMerge(w.ctx, r.ID, "not today"))
			w.watched()
			w.leftHeld(r.ID)
			return r
		},
		"while it asks": func(w *world) nodes.Run {
			r := w.sentAndPending()
			w.must(w.engine(w.store).AskMerge(w.ctx, r.ID, sent))
			w.watched()
			w.asks(r.ID)
			return r
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				r := before(w)
				if got := w.events(r.ID, lead.PullMerged); len(got) != 0 {
					t.Fatalf("merged already: %+v", got)
				}
				w.outbox.set(byHand)
				w.watched()
				// And not again after a restart.
				w.watched()
				w.ended(r.ID, "")
				if len(w.outbox.merged) != 0 {
					t.Errorf("asked to merge: %v", w.outbox.merged)
				}
				if err := w.engine(w.store).AllowMerge(w.ctx, r.ID, sent); !errors.Is(err, nodes.ErrRefused) {
					t.Errorf("a late yes: %v", err)
				}
			})
		})
	}
}

// What was merged without the commit the run sent is never taken for the run's work: not by the watch,
// not by the wait for the merge, not by a held one.
func TestAMergeThatIsNotProvedIsNotRecorded(t *testing.T) {
	forced := func(o *outbox) { o.state.Merged, o.commits = true, []string{strings.Repeat("f", 40)} }
	for name, c := range map[string]struct {
		run    func(w *world) nodes.Run
		merged func(*outbox)
		kind   string
	}{
		"the watch": {run: func(w *world) nodes.Run { return w.opened("a") }, merged: forced, kind: nodes.PullUnwatched},
		"the wait":  {run: (*world).sentAndPending, merged: forced, kind: lead.PullLeft},
		"a held one": {run: func(w *world) nodes.Run {
			r := w.sentAndPending()
			w.must(w.engine(w.store).HoldMerge(w.ctx, r.ID, ""))
			return r
		}, merged: forced, kind: lead.PullLeft},
		"into another branch": {run: (*world).sentAndPending, merged: func(o *outbox) { o.state.Merged, o.state.Base = true, "release" }, kind: lead.PullLeft},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				r := c.run(w)
				w.outbox.set(c.merged)
				w.watched()
				said := w.events(r.ID, c.kind)
				if len(w.events(r.ID, lead.PullMerged)) != 0 || len(said) != 1 || !strings.HasPrefix(said[0].Reason, "it may have been merged: ") {
					t.Errorf("%+v", w.events(r.ID, "pull."))
				}
			})
		})
	}
}

// What an update joined to the branch still holds the run's commit.
func TestAMergeAfterAnUpdateCounts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		r := w.sentAndPending()
		w.outbox.set(func(o *outbox) { o.state.Behind = true })
		w.watched()
		if len(w.outbox.updates) != 1 {
			t.Fatalf("%v", w.outbox.updates)
		}
		w.outbox.set(byHand)
		w.watched()
		w.ended(r.ID, "")
	})
}

// A forge that cannot say what was merged is asked again: nothing is written meanwhile.
func TestAMergeThatCannotBeProvedYetWaits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		r := w.sentAndPending()
		w.outbox.set(func(o *outbox) { o.state.Merged, o.state.Passed, o.endErr = true, 1, errors.New("no network") })
		stop := w.daemon(w.store)
		defer stop()
		time.Sleep(5 * time.Minute)
		synctest.Wait()
		if got := w.events(r.ID, lead.PullMerged); len(got) != 0 || len(w.events(r.ID, lead.PullLeft)) != 0 {
			t.Fatalf("%+v", w.events(r.ID, "pull."))
		}
		w.outbox.set(func(o *outbox) { o.endErr = nil })
		settle()
		w.ended(r.ID, "")
	})
}

func TestAClosedPullRequestEndsTheWatch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := newAfter(t)
		r := a.opened("a")
		a.outbox.set(func(o *outbox) { o.closed = true })
		l := a.scripting()
		stop := run(a.world, l)
		settle()
		stop()
		a.ended(r.ID, "closed")
		asked := a.endings()
		a.watched()
		if a.endings() != asked {
			t.Error("asked about after a restart")
		}
		// The run opened its pull request and nothing was declared to run then: nothing started.
		if starts := a.runner.starts(); len(starts) != 0 {
			t.Errorf("%+v", starts)
		}
	})
}

// Asking is rare: one pull request at a time, the newest first, and one that was asked about comes
// again the later, the older it is.
func TestOldPullRequestsAreAskedRarely(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		older := w.opened("a")
		time.Sleep(time.Hour)
		newer := w.opened("b")
		w.outbox.set(byHand)
		before := w.endings()
		stop := w.daemon(w.store)
		time.Sleep(time.Second)
		synctest.Wait()
		if w.endings() != before+1 || len(w.events(newer.ID, lead.PullMerged)) != 1 || len(w.events(older.ID, lead.PullMerged)) != 0 {
			t.Errorf("asked %d times: %+v %+v", w.endings()-before, w.events(older.ID, "pull."), w.events(newer.ID, "pull."))
		}
		time.Sleep(30 * time.Second)
		synctest.Wait()
		w.ended(older.ID, "")
		stop()
		// Open ones: none is asked again within five minutes of the look at it.
		w.outbox.set(func(o *outbox) { o.state.Merged = false })
		w.opened("c")
		// looks counts what a daemon that looks every minute asks within the time.
		serve := func() (looks func(time.Duration) int, stop func()) {
			l := w.leader(w.store)
			l.Poll, l.MergePoll, l.WatchPoll, l.QueuePoll = time.Minute, time.Hour, time.Minute, time.Hour
			asked := w.endings()
			stop = run(w, l)
			return func(d time.Duration) int {
				time.Sleep(d)
				synctest.Wait()
				n := w.endings() - asked
				asked += n
				return n
			}, stop
		}
		looks, stop := serve()
		if n := looks(time.Second); n != 1 {
			t.Fatalf("%d looks at the start", n)
		}
		if n := looks(4 * time.Minute); n != 0 {
			t.Errorf("asked again within five minutes: %d", n)
		}
		if n := looks(2 * time.Minute); n != 1 {
			t.Errorf("asked %d times after six minutes", n)
		}
		stop()
		// Ten days old, it comes again after a fiftieth of that, and one of a year after a day. In this
		// order, since the clock goes on from one to the next.
		for _, c := range []struct{ age, again time.Duration }{{10 * 24 * time.Hour, 5 * time.Hour}, {365 * 24 * time.Hour, 24 * time.Hour}} {
			age, again := c.age, c.again
			time.Sleep(age)
			looks, stop := serve()
			looks(time.Second)
			if n := looks(again - time.Hour); n != 0 {
				t.Errorf("at %v asked %d times before %v", age, n, again)
			}
			if n := looks(2 * time.Hour); n != 1 {
				t.Errorf("at %v asked %d times after %v", age, n, again)
			}
			stop()
		}
	})
}

// A forge that does not answer holds the watch alone, and not for good; one that fails is asked again.
func TestASilentForgeHoldsNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		r := w.opened("a")
		w.outbox.set(func(o *outbox) { o.ending = func(ctx context.Context) { <-ctx.Done() } })
		w.reach(reach.Merge)
		w.outbox.set(green)
		b := w.auto("b", nodes.Free)
		before := w.endings()
		stop := w.daemon(w.store)
		defer stop()
		time.Sleep(time.Minute + 30*time.Second)
		synctest.Wait()
		if got := w.events(b.ID, lead.PullMerged); len(got) != 1 {
			t.Fatalf("the merge was held back: %s", w.state(b.ID))
		}
		settle()
		if got := w.endings(); got < before+2 {
			t.Errorf("a look that hangs was not ended: %d", got-before)
		}
		w.outbox.set(func(o *outbox) { o.ending, o.endErr = nil, errors.New("no network") })
		time.Sleep(time.Hour)
		w.outbox.set(func(o *outbox) { o.endErr, o.state.Merged = nil, true })
		settle()
		w.ended(r.ID, "")
	})
}

// A merge made long ago that the wait for it finds after the daemon was down is dated when it was made:
// its scripts wait for a person.
func TestAMergeFoundAfterADowntimeIsDatedWhenItWasMade(t *testing.T) {
	for name, c := range map[string]struct {
		ago      time.Duration
		timeless bool
		state    nodes.ScriptState
		planned  bool
	}{
		"a day and more":    {ago: 47 * time.Hour, planned: true, state: nodes.ScriptHeld},
		"just now":          {ago: time.Minute, planned: true, state: nodes.ScriptDone},
		"before the yes":    {ago: 100 * time.Hour},
		"the forge is mute": {timeless: true, planned: true, state: nodes.ScriptHeld},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a := newAfter(t)
				r := a.sentAndPending()
				time.Sleep(48 * time.Hour)
				a.outbox.set(func(o *outbox) {
					o.state.Merged, o.timeless = true, c.timeless
					if !c.timeless {
						o.mergedAt = time.Now().Add(-c.ago)
					}
				})
				stop := a.serve()
				defer stop()
				settle()
				if len(a.events(r.ID, lead.PullMerged)) != 1 {
					t.Fatalf("%+v", a.events(r.ID, "pull."))
				}
				got := a.script(r.ID)
				if c.planned && got.State != c.state || !c.planned && got.Path != "" {
					t.Errorf("%+v", got)
				}
			})
		})
	}
}

// A run that sent no pull request takes no look away from one that did.
func TestARunWithNoPullRequestTakesNoLook(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		sentOne := w.opened("a")
		time.Sleep(time.Hour)
		branch, err := artifacts.EncodePullRequest(artifacts.PullRequestContent{Branch: "b", Commit: sent})
		w.must(err)
		w.agent.do = func(req executors.Request) turn {
			if req.Stage != process.Ship {
				return turn{}
			}
			return turn{result: &executors.Result{Status: executors.Completed, Kind: artifacts.PullRequest, Artifact: branch, Usage: usage}}
		}
		w.opened("b")
		w.outbox.set(byHand)
		stop := w.daemon(w.store)
		defer stop()
		time.Sleep(time.Second)
		synctest.Wait()
		if got := w.events(sentOne.ID, lead.PullMerged); len(got) != 1 {
			t.Errorf("not asked at the first look: %+v", w.events(sentOne.ID, "pull."))
		}
	})
}

// Many old pull requests are asked about for the first time after an upgrade: one opened since keeps its turn.
func TestANewPullRequestIsNotHeldUpByOldOnes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		for i := range 30 {
			w.opened(fmt.Sprintf("old%d", i))
		}
		time.Sleep(100 * 24 * time.Hour)
		r := w.opened("new")
		stop := w.daemon(w.store)
		defer stop()
		time.Sleep(time.Second)
		synctest.Wait()
		w.outbox.set(byHand)
		time.Sleep(6 * time.Minute)
		synctest.Wait()
		if len(w.events(r.ID, lead.PullMerged)) != 1 {
			t.Errorf("not seen within its five minutes: %+v", w.events(r.ID, "pull."))
		}
	})
}

// Nothing of a disconnected project is looked at, and it is looked at again once it is back.
func TestADisconnectedProjectIsNotWatched(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		r := w.opened("a")
		e := w.engine(w.store)
		w.must(e.DisconnectProject(w.ctx, w.project))
		w.outbox.set(byHand)
		w.watched()
		if got := w.events(r.ID, lead.PullMerged); len(got) != 0 {
			t.Fatalf("%+v", got)
		}
		back, err := e.AddProject(w.ctx, root)
		w.must(err)
		w.must(e.SetTrust(w.ctx, back.ID, "", true))
		w.watched()
		w.ended(r.ID, "")
	})
}
