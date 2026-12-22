package lead_test

import (
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
)

var digest = strings.Repeat("a", 64)

func (w *world) reach(level reach.Level) {
	w.t.Helper()
	w.must(w.engine(w.store).SetReach(w.ctx, w.project, level))
}

// shipped are the requests the ship stage was started with.
func (w *world) shipped() (out []executors.Request) {
	for _, r := range w.agent.requests() {
		if r.Stage == process.Ship {
			out = append(out, r)
		}
	}
	return out
}

// Whatever the level was when a run started and whatever it is when the run gets to its end, the
// run goes to the nearer of the two and no further, and is shown first when either says so.
func TestReachIsNeverPassed(t *testing.T) {
	for _, began := range reach.Levels() {
		for _, now := range reach.Levels() {
			t.Run(fmt.Sprintf("%s then %s", began, now), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					w := newWorld(t)
					w.outbox.state.Passed = 1
					w.reach(began)
					r := w.manual("a")
					w.reach(now)
					// Raising the level is for new runs: what is sent under a nearer one stays at it.
					w.agent.started = func(req executors.Request) {
						if req.Stage == process.Ship {
							w.reach(reach.Merge)
						}
					}
					stop := w.daemon(w.store)
					defer stop()
					settle()

					to, show := reach.Effective(began, now)
					shown := ""
					if show {
						shown = digest
						if got := w.run(r.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedSend {
							t.Fatalf("not waiting to be seen: %s", w.state(r.ID))
						}
						if n := len(w.shipped()); n != 0 || len(w.attempts(r.ID)) != 4 {
							t.Fatalf("sent before the yes: %s", w.state(r.ID))
						}
						if len(w.outbox.merged) != 0 {
							t.Fatal("merged before the yes")
						}
						w.must(w.engine(w.store).Send(w.ctx, r.ID, digest))
						settle()
					}
					sent := w.shipped()
					if len(sent) != 1 || w.run(r.ID).Status != nodes.RunCompleted {
						t.Fatalf("not sent once: %s", w.state(r.ID))
					}
					if got := sent[0].Run; got.Reach != to || got.Shown != shown {
						t.Errorf("sent as far as %q with the yes %q, want %q and %q", got.Reach, got.Shown, to, shown)
					}
					want := 0
					if to == reach.Merge {
						want = 1
					}
					if len(w.outbox.merged) != want {
						t.Errorf("merged %d times, want %d", len(w.outbox.merged), want)
					}
					// A run that was to be merged says how that ended, and is not looked at any more.
					if n := len(w.events(r.ID, lead.PullMerged)) + len(w.events(r.ID, lead.PullLeft)); (n == 1) != (began == reach.Merge) || n > 1 {
						t.Errorf("%d events of the pull request", n)
					}
				})
			})
		}
	}
}

// The wait for the checks is no work of a process: a daemon that stops in it takes it up again, and
// one merge and one event come of it, however often it starts again.
func TestAMergeSurvivesARestart(t *testing.T) {
	completed := func(w *world) nodes.Run {
		w.reach(reach.Merge)
		w.outbox.set(func(o *outbox) { o.state.Pending = 1 })
		r := w.manual("a")
		stop := w.daemon(w.store)
		time.Sleep(time.Minute)
		synctest.Wait()
		stop()
		if got := w.run(r.ID); got.Status != nodes.RunCompleted {
			w.t.Fatalf("not completed: %s", w.state(r.ID))
		}
		if len(w.events(r.ID, lead.PullMerged))+len(w.events(r.ID, lead.PullLeft))+len(w.outbox.merged) != 0 {
			w.t.Fatal("decided while the checks were pending")
		}
		return r
	}
	green := func(o *outbox) { o.state.Pending, o.state.Passed = 0, 2 }
	again := func(w *world) {
		stop := w.daemon(w.store)
		settle()
		stop()
	}

	t.Run("green after a restart", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			r := completed(w)
			w.outbox.set(green)
			again(w)
			again(w)
			merged, left := w.events(r.ID, lead.PullMerged), w.events(r.ID, lead.PullLeft)
			if len(merged) != 1 || len(left) != 0 || len(w.outbox.merged) != 1 || w.outbox.merged[0] != strings.Repeat("0", 40) {
				t.Errorf("merged %d, events %d and %d: %+v", len(w.outbox.merged), len(merged), len(left), left)
			}
		})
	})

	t.Run("the answer to the merge was lost", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			r := completed(w)
			w.outbox.set(func(o *outbox) {
				green(o)
				o.mergeErrs = []error{forge.ErrUnknown}
			})
			stop := w.daemon(w.store)
			time.Sleep(50 * time.Second)
			// The merge took effect although nobody heard so.
			w.outbox.set(func(o *outbox) { o.state.Merged = true })
			settle()
			stop()
			if len(w.events(r.ID, lead.PullMerged)) != 1 || len(w.outbox.merged) != 1 {
				t.Errorf("asked to merge %d times, events %v", len(w.outbox.merged), w.events(r.ID, "pull."))
			}
		})
	})

	t.Run("the time counts from the end of ship", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			r := completed(w)
			time.Sleep(31 * time.Minute)
			stop := w.daemon(w.store)
			time.Sleep(time.Minute)
			synctest.Wait()
			stop()
			left := w.events(r.ID, lead.PullLeft)
			if len(left) != 1 || !strings.Contains(left[0].Reason, "30 minutes") || len(w.outbox.merged) != 0 {
				t.Errorf("events %+v", w.events(r.ID, "pull."))
			}
		})
	})

	t.Run("the event could not be written", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			r := completed(w)
			w.outbox.set(green)
			store := &full{Store: w.store}
			// The first write is the recovery's own, the second the one that says how the merge ended.
			store.writes.Store(2)
			stop := w.daemon(store)
			settle()
			stop()
			if len(w.events(r.ID, lead.PullMerged)) != 1 || len(w.outbox.merged) != 1 {
				t.Errorf("asked to merge %d times, events %v", len(w.outbox.merged), w.events(r.ID, "pull."))
			}
		})
	})

	t.Run("blocked until a required check is listed", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			r := completed(w)
			w.outbox.set(func(o *outbox) {
				green(o)
				o.state.Blocked = true
			})
			stop := w.daemon(w.store)
			defer stop()
			time.Sleep(10 * time.Second)
			w.outbox.set(func(o *outbox) { o.state.Pending, o.state.Blocked = 1, true })
			time.Sleep(30 * time.Second)
			w.outbox.set(func(o *outbox) { o.state.Pending, o.state.Blocked = 0, false })
			settle()
			if len(w.outbox.merged) != 1 || len(w.events(r.ID, lead.PullLeft)) != 0 {
				t.Errorf("merged %d times, left %v", len(w.outbox.merged), w.events(r.ID, lead.PullLeft))
			}
		})
	})

	t.Run("blocked by a rule", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			r := completed(w)
			w.outbox.set(func(o *outbox) {
				green(o)
				o.state.Blocked = true
			})
			stop := w.daemon(w.store)
			time.Sleep(2 * time.Minute)
			synctest.Wait()
			stop()
			if len(w.outbox.merged) != 0 || len(w.events(r.ID, lead.PullLeft)) != 1 {
				t.Errorf("merged %d times, left %v", len(w.outbox.merged), w.events(r.ID, lead.PullLeft))
			}
		})
	})

	t.Run("a check that comes after the first green look", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			r := completed(w)
			w.outbox.set(green)
			stop := w.daemon(w.store)
			defer stop()
			time.Sleep(10 * time.Second)
			synctest.Wait()
			if len(w.outbox.merged) != 0 {
				t.Fatal("merged at the first green look")
			}
			w.outbox.set(func(o *outbox) { o.state.Pending = 1 })
			time.Sleep(30 * time.Second)
			w.outbox.set(func(o *outbox) { o.state.Pending, o.state.Failed = 0, 1 })
			settle()
			if len(w.outbox.merged) != 0 || len(w.events(r.ID, lead.PullLeft)) != 1 {
				t.Errorf("merged %d times, events %v", len(w.outbox.merged), w.events(r.ID, "pull."))
			}
		})
	})
}
