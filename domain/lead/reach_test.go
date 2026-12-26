package lead_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/settings"
)

var digest = strings.Repeat("a", 64)

func (w *world) reach(level reach.Level) {
	w.t.Helper()
	w.must(w.engine(w.store).SetReach(w.ctx, w.project, level))
}

// sent is the commit the fakes' ship stage sends.
var sent = strings.Repeat("0", 40)

// allow is the person's yes to the merge.
func (w *world) allow(run string) {
	w.t.Helper()
	w.must(w.engine(w.store).AllowMerge(w.ctx, run, sent))
}

// asks checks that a person is asked about the merge of the run, and about the commit it sent.
func (w *world) asks(run string) {
	w.t.Helper()
	ready := w.events(run, nodes.PullReady)
	if len(ready) != 1 || ready[0].Reason != sent || len(w.events(run, lead.PullMerged))+len(w.events(run, lead.PullLeft)) != 0 || len(w.outbox.merged) != 0 {
		w.t.Fatalf("not asked: %v, merged %d, %s", w.events(run, "pull."), len(w.outbox.merged), w.state(run))
	}
}

// unasked sets the level at which a manual run has nothing to ask, for tests of how a run is led:
// what stays on the machine needs no yes.
func (w *world) unasked() {
	w.t.Helper()
	w.reach(reach.Commit)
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

// A manual run in the checkout is asked twice: its yes to sending names no merge.
func TestAManualRunsYesToSendNamesNoMerge(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.outbox.state.Passed = 1
		r := w.manual("a")
		stop := w.daemon(w.store)
		defer stop()
		settle()
		if err := w.engine(w.store).Send(w.ctx, r.ID, digest, true); !errors.Is(err, nodes.ErrRefused) {
			t.Fatalf("%v", err)
		}
		w.must(w.engine(w.store).Send(w.ctx, r.ID, digest, false))
		settle()
		w.asks(r.ID)
	})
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
					// A manual run is shown at every level that sends anything.
					show = show || to != reach.Commit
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
						w.must(w.engine(w.store).Send(w.ctx, r.ID, digest, false))
						settle()
					}
					if to == reach.Merge {
						w.asks(r.ID)
						w.allow(r.ID)
						settle()
					}
					requests := w.shipped()
					if len(requests) != 1 || w.run(r.ID).Status != nodes.RunCompleted {
						t.Fatalf("not sent once: %s", w.state(r.ID))
					}
					if got := requests[0].Run; got.Reach != to || got.Shown != shown {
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
		r := w.auto("a", nodes.Free)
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

// A run a person started is theirs to send and to merge: it is shown before anything leaves the
// machine, and asked about once more when the checks passed. An autopilot run asks neither.
func TestAManualRunAsksBeforeItSendsAndMerges(t *testing.T) {
	passing := func(t *testing.T) *world {
		w := newWorld(t)
		w.outbox.state.Passed = 1
		return w
	}
	for _, level := range []reach.Level{reach.Commit, reach.Branch, reach.PullRequest} {
		t.Run(string(level), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := passing(t)
				w.reach(level)
				r := w.manual("a")
				stop := w.daemon(w.store)
				defer stop()
				settle()
				// A commit stays on the machine, so there is nothing to say yes to.
				if level != reach.Commit {
					w.waitsToSend(r.ID)
					if len(w.shipped()) != 0 {
						t.Fatalf("sent before the yes: %s", w.state(r.ID))
					}
					w.send(r.ID, digest)
					settle()
				}
				if w.run(r.ID).Status != nodes.RunCompleted || len(w.shipped()) != 1 || len(w.events(r.ID, "pull.")) != 0 {
					t.Fatalf("%v, %s", w.events(r.ID, "pull."), w.state(r.ID))
				}
			})
		})
	}
	// sendsIt takes a manual run of the level merge to where it is asked about.
	sendsIt := func(w *world) (nodes.Run, func()) {
		r := w.manual("a")
		stop := sync.OnceFunc(w.daemon(w.store))
		// A failed check leaves the test without stopping it, and the bubble would not end.
		w.t.Cleanup(stop)
		settle()
		w.waitsToSend(r.ID)
		if len(w.shipped()) != 0 {
			w.t.Fatalf("sent before the yes: %s", w.state(r.ID))
		}
		w.send(r.ID, digest)
		settle()
		w.asks(r.ID)
		if got := w.run(r.ID); got.Status != nodes.RunCompleted {
			w.t.Fatalf("it holds on: %s", w.state(r.ID))
		}
		return r, stop
	}
	t.Run("merged after the yes", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := passing(t)
			r, stop := sendsIt(w)
			defer stop()
			w.allow(r.ID)
			settle()
			if len(w.outbox.merged) != 1 || w.outbox.merged[0] != sent || len(w.events(r.ID, lead.PullMerged)) != 1 {
				t.Errorf("merged %v, %v", w.outbox.merged, w.events(r.ID, "pull."))
			}
		})
	})
	t.Run("left open after a no", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := passing(t)
			r, stop := sendsIt(w)
			defer stop()
			w.must(w.engine(w.store).LeaveOpen(w.ctx, r.ID, sent))
			settle()
			left := w.events(r.ID, lead.PullLeft)
			if len(left) != 1 || left[0].Actor != journal.Person || !strings.Contains(left[0].Reason, "left open") || len(w.outbox.merged) != 0 {
				t.Errorf("merged %v, %+v", w.outbox.merged, w.events(r.ID, "pull."))
			}
		})
	})
	t.Run("asked and answered across restarts", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := passing(t)
			r, stop := sendsIt(w)
			stop()
			stop = w.daemon(w.store)
			settle()
			stop()
			w.asks(r.ID)
			w.allow(r.ID)
			stop = sync.OnceFunc(w.daemon(w.store))
			defer stop()
			settle()
			if len(w.outbox.merged) != 1 || len(w.events(r.ID, lead.PullMerged)) != 1 {
				t.Errorf("merged %v, %v", w.outbox.merged, w.events(r.ID, "pull."))
			}
		})
	})
	t.Run("the autopilot asks neither", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := passing(t)
			r := w.auto("a", nodes.Free)
			stop := w.daemon(w.store)
			defer stop()
			settle()
			if got := w.shipped(); len(got) != 1 || got[0].Run.Reach != reach.Merge || len(w.outbox.merged) != 1 || len(w.events(r.ID, nodes.PullReady)) != 0 {
				t.Fatalf("sent %d, merged %d: %s", len(got), len(w.outbox.merged), w.state(r.ID))
			}
		})
	})
}

// asked is a manual run that waits for the answer about its merge, with the daemon that leads it.
func (w *world) asked() (nodes.Run, func()) {
	w.t.Helper()
	w.outbox.set(func(o *outbox) { o.state.Passed = 1 })
	r := w.manual("a")
	stop := sync.OnceFunc(w.daemon(w.store))
	w.t.Cleanup(stop)
	settle()
	w.send(r.ID, digest)
	settle()
	w.asks(r.ID)
	return r, stop
}

// A yes is for the commit that was seen, once, while it is asked; after it the checks are looked at
// anew, and what would have ended the wait before ends it now.
func TestAYesToAMergeIsForWhatWasSeen(t *testing.T) {
	refused := func(t *testing.T, what string, err error) {
		t.Helper()
		if !errors.Is(err, nodes.ErrRefused) {
			t.Errorf("%s was taken: %v", what, err)
		}
	}
	t.Run("refused", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			w.outbox.state.Pending = 1
			r := w.manual("a")
			stop := w.daemon(w.store)
			defer stop()
			settle()
			w.send(r.ID, digest)
			time.Sleep(time.Minute)
			synctest.Wait()
			e := w.engine(w.store)
			refused(t, "a yes before the checks passed", e.AllowMerge(w.ctx, r.ID, sent))
			refused(t, "a no before the checks passed", e.LeaveOpen(w.ctx, r.ID, sent))
			w.outbox.set(func(o *outbox) { o.state.Pending, o.state.Passed = 0, 1 })
			settle()
			w.asks(r.ID)
			refused(t, "a yes to another commit", e.AllowMerge(w.ctx, r.ID, strings.Repeat("9", 40)))
			refused(t, "a yes to nothing", e.AllowMerge(w.ctx, r.ID, ""))
			w.outbox.set(func(o *outbox) { o.state.Pending = 1 })
			w.allow(r.ID)
			refused(t, "a second yes", e.AllowMerge(w.ctx, r.ID, sent))
			refused(t, "a no after the yes", e.LeaveOpen(w.ctx, r.ID, sent))
			w.outbox.set(func(o *outbox) { o.state.Pending, o.state.Failed = 0, 1 })
			settle()
			refused(t, "a yes after the wait ended", e.AllowMerge(w.ctx, r.ID, sent))
			if left := w.events(r.ID, lead.PullLeft); len(left) != 1 || len(w.outbox.merged) != 0 {
				t.Errorf("merged %v, %+v", w.outbox.merged, left)
			}
		})
	})
	t.Run("green twice after the yes", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			r, stop := w.asked()
			defer stop()
			// However long the person thought, the wait for the merge counts from the yes.
			time.Sleep(2 * time.Hour)
			w.allow(r.ID)
			time.Sleep(29 * time.Second)
			synctest.Wait()
			// Read under the lock: the daemon merges later, and nothing else orders the two.
			merged := 0
			w.outbox.set(func(o *outbox) { merged = len(o.merged) })
			if merged != 0 {
				t.Fatalf("merged at the first look: %v", w.events(r.ID, "pull."))
			}
			settle()
			if len(w.outbox.merged) != 1 || len(w.events(r.ID, lead.PullMerged)) != 1 {
				t.Errorf("merged %v, %+v", w.outbox.merged, w.events(r.ID, "pull."))
			}
		})
	})
	for name, c := range map[string]struct {
		change func(*outbox)
		want   string
	}{
		"red":      {func(o *outbox) { o.state.Failed = 1 }, "a check failed"},
		"other":    {func(o *outbox) { o.state.Head = strings.Repeat("9", 40) }, "another commit"},
		"conflict": {func(o *outbox) { o.state.Conflict = true }, "conflicts"},
		"closed":   {func(o *outbox) { o.state.Closed = true }, "closed"},
		"pending":  {func(o *outbox) { o.state.Pending = 1 }, "within 30 minutes"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				r, stop := w.asked()
				defer stop()
				time.Sleep(2 * time.Hour)
				w.outbox.set(c.change)
				w.allow(r.ID)
				said := time.Now()
				time.Sleep(31 * time.Minute)
				synctest.Wait()
				left := w.events(r.ID, lead.PullLeft)
				if len(left) != 1 || !strings.Contains(left[0].Reason, c.want) || len(w.outbox.merged) != 0 {
					t.Fatalf("merged %v, %+v", w.outbox.merged, w.events(r.ID, "pull."))
				}
				if after := left[0].RecordedAt.Sub(said); c.want == "within 30 minutes" && after < 30*time.Minute {
					t.Errorf("given up %s after the yes", after)
				}
			})
		})
	}
}

// While it is a person who is waited for, the forge is not asked, and a lowered level ends the
// wait without it.
func TestAWaitingMergeAsksNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		r, stop := w.asked()
		looks := w.outbox.looked()
		time.Sleep(2 * time.Hour)
		synctest.Wait()
		stop()
		stop = w.daemon(w.store)
		defer stop()
		settle()
		if got := w.outbox.looked(); got != looks || len(w.events(r.ID, "pull.")) != 1 {
			t.Fatalf("asked %d times more, %v", got-looks, w.events(r.ID, "pull."))
		}
		w.reach(reach.PullRequest)
		settle()
		left := w.events(r.ID, lead.PullLeft)
		if len(left) != 1 || !strings.Contains(left[0].Reason, "no longer Merge") || w.outbox.looked() != looks {
			t.Errorf("asked %d times more, %+v", w.outbox.looked()-looks, w.events(r.ID, "pull."))
		}
	})
}

// The limit is for what does not come: checks that stay pending and a merge that does not settle. A
// daemon stopped or a machine asleep past it loses neither the question nor the yes of a pull
// request whose checks passed.
func TestTheLimitNeverBeatsAGreenPullRequest(t *testing.T) {
	passed := func(o *outbox) { o.state.Pending, o.state.Passed = 0, 1 }
	look := func() {
		time.Sleep(2 * time.Minute)
		synctest.Wait()
	}
	// slept is a run of the mode whose checks passed while no daemon looked, for longer than the
	// limit, with what was done in the meantime.
	slept := func(w *world, manual, allowed bool, meanwhile func(*outbox)) (nodes.Run, func()) {
		w.outbox.set(func(o *outbox) { o.state.Pending = 1 })
		var r nodes.Run
		if manual {
			r = w.manual("a")
		} else {
			r = w.auto("a", nodes.Free)
		}
		stop := w.daemon(w.store)
		look()
		if manual {
			w.send(r.ID, digest)
			look()
		}
		if allowed {
			w.outbox.set(passed)
			look()
			w.asks(r.ID)
		}
		stop()
		if allowed {
			w.allow(r.ID)
		}
		w.outbox.set(meanwhile)
		time.Sleep(31 * time.Minute)
		stop = w.daemon(w.store)
		look()
		return r, stop
	}
	t.Run("before the question", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			r, stop := slept(w, true, false, passed)
			defer stop()
			w.asks(r.ID)
		})
	})
	for name, manual := range map[string]bool{"after the yes": true, "of the autopilot": false} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				r, stop := slept(w, manual, manual, passed)
				defer stop()
				if len(w.outbox.merged) != 1 || len(w.events(r.ID, lead.PullMerged)) != 1 {
					t.Errorf("merged %v, %+v", w.outbox.merged, w.events(r.ID, "pull."))
				}
			})
		})
	}
	t.Run("with no network at the first look", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			w.outbox.set(func(o *outbox) { o.state.Pending = 1 })
			r := w.auto("a", nodes.Free)
			stop := w.daemon(w.store)
			look()
			stop()
			w.outbox.set(func(o *outbox) { passed(o); o.stateErr = errors.New("no network") })
			time.Sleep(31 * time.Minute)
			stop = w.daemon(w.store)
			defer stop()
			time.Sleep(time.Second)
			synctest.Wait()
			w.outbox.set(func(o *outbox) { o.stateErr = nil })
			look()
			if len(w.events(r.ID, lead.PullMerged)) != 1 {
				t.Errorf("%+v", w.events(r.ID, "pull."))
			}
		})
	})
	for name, c := range map[string]struct {
		change func(*outbox)
		merges int
	}{
		"checks still pending": {func(*outbox) {}, 0},
		"a merge that never answers": {func(o *outbox) {
			passed(o)
			o.mergeErrs = slices.Repeat([]error{forge.ErrUnknown}, 1000)
		}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				r, stop := slept(w, false, false, c.change)
				defer stop()
				left := w.events(r.ID, lead.PullLeft)
				if len(left) != 1 || !strings.Contains(left[0].Reason, "within 30 minutes") || len(w.outbox.merged) != c.merges {
					t.Errorf("asked to merge %d times, %+v", len(w.outbox.merged), w.events(r.ID, "pull."))
				}
			})
		})
	}
}

// A look the forge did not answer says nothing of the pull request, so one blocked look after it is
// no second one, past the limit neither.
func TestOneBlockedLookAfterASilentOneEndsNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		green := forge.State{Head: strings.Repeat("0", 40), Passed: 1}
		blocked := green
		blocked.Blocked = true
		w.outbox.set(func(o *outbox) {
			o.state, o.states = green, []forge.State{blocked}
			o.stateErrs = []error{errors.New("no network yet")}
		})
		r := w.auto("a", nodes.Free)
		l := w.leader(w.store)
		l.MergeWithin = time.Nanosecond
		stop := run(w, l)
		defer stop()
		settle()
		if len(w.events(r.ID, lead.PullMerged)) != 1 || len(w.events(r.ID, lead.PullLeft)) != 0 {
			t.Errorf("%+v", w.events(r.ID, "pull."))
		}
	})
}

// Where nobody waits for CI, work with a check left to it is not sent by itself: a level lowered
// after the verification has the person asked first.
func TestALeftCheckIsNotSentWithoutCI(t *testing.T) {
	for _, lowered := range []reach.Level{reach.Commit, reach.Branch, reach.PullRequest} {
		t.Run(string(lowered), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.accessed()
				w.source.Settings = settings.Team{Profiles: []string{"go"}}
				w.leaves()
				w.reach(reach.Merge)
				w.agent.started = func(req executors.Request) {
					if req.Stage == "consolidate" {
						w.reach(lowered)
					}
				}
				r := w.auto("a", nodes.Free)
				stop := w.daemon(w.store)
				defer stop()
				settle()
				// CI runs on a pull request.
				if lowered == reach.PullRequest {
					if got := w.run(r.ID); got.Status != nodes.RunCompleted || len(w.shipped()) != 1 {
						t.Fatal(w.state(r.ID))
					}
					return
				}
				w.waitsToSend(r.ID)
				if n := len(w.shipped()); n != 0 {
					t.Fatalf("sent %d times before the yes: %s", n, w.state(r.ID))
				}
				w.send(r.ID, digest)
				settle()
				if got := w.run(r.ID); got.Status != nodes.RunCompleted || len(w.shipped()) != 1 {
					t.Fatal(w.state(r.ID))
				}
			})
		})
	}
}
