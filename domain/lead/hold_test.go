package lead_test

import (
	"context"
	"errors"
	"strings"
	"sync"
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

// sentAndPending is a completed run at the level merge whose checks still run.
func (w *world) sentAndPending() nodes.Run {
	w.t.Helper()
	w.reach(reach.Merge)
	w.outbox.set(func(o *outbox) { o.state.Pending = 1 })
	r := w.auto("a", nodes.Free)
	stop := w.daemon(w.store)
	time.Sleep(time.Minute)
	synctest.Wait()
	stop()
	if got := w.run(r.ID); got.Status != nodes.RunCompleted {
		w.t.Fatal(w.state(r.ID))
	}
	return r
}

func green(o *outbox) { o.state.Pending, o.state.Passed = 0, 2 }

// left fails unless the pull request was left open because it was held, and nothing was merged.
func (w *world) leftHeld(run string) {
	w.t.Helper()
	left := w.events(run, lead.PullLeft)
	if len(left) != 1 || left[0].Reason != "you held it" || len(w.events(run, lead.PullMerged)) != 0 || len(w.outbox.merged) != 0 {
		w.t.Fatalf("merged %v, events %+v", w.outbox.merged, w.events(run, "pull."))
	}
}

func TestAHeldPullRequestIsNotMerged(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		r := w.sentAndPending()
		w.must(w.engine(w.store).HoldMerge(w.ctx, r.ID, "not today"))
		w.outbox.set(green)
		stop := w.daemon(w.store)
		defer stop()
		settle()
		w.leftHeld(r.ID)
		// Looked at again, it is merged by the same rules.
		w.must(w.engine(w.store).CheckAgain(w.ctx, r.ID, w.events(r.ID, lead.PullLeft)[0].Seq))
		settle()
		if len(w.events(r.ID, lead.PullMerged)) != 1 {
			t.Error(w.events(r.ID, "pull."))
		}
	})
}

// A pause during the last stage holds the merge, and so does a stop that came after the push.
func TestAPauseOrALateStopHoldsTheMerge(t *testing.T) {
	ends := map[string]func(w *world, req executors.Request){
		"pause": func(w *world, req executors.Request) { w.must(w.engine(w.store).Pause(w.ctx, req.Run.ID, "")) },
		"stop": func(w *world, req executors.Request) {
			w.must(w.engine(w.store).Stop(w.ctx, req.Run.ID, req.Attempt, ""))
		},
	}
	for name, ask := range ends {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.reach(reach.Merge)
				w.outbox.set(green)
				// The push has happened: the stage ends with its pull request whatever is asked.
				w.agent.ended = func(req executors.Request) {
					if req.Stage == "ship" {
						ask(w, req)
					}
				}
				r := w.auto("a", nodes.Free)
				stop := w.daemon(w.store)
				defer stop()
				settle()
				if w.run(r.ID).Status != nodes.RunCompleted {
					t.Fatal(w.state(r.ID))
				}
				w.leftHeld(r.ID)
			})
		})
	}
}

// What the forge says is asked before the end is written: an answer that was lost may have merged it.
func TestAHeldMergeThatHadHappened(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		r := w.sentAndPending()
		w.outbox.set(func(o *outbox) {
			green(o)
			o.mergeErrs = []error{forge.ErrUnknown}
		})
		stop := w.daemon(w.store)
		defer stop()
		time.Sleep(50 * time.Second)
		w.outbox.set(func(o *outbox) {
			o.state.Merged = true
			o.stateErrs = []error{errors.New("no network"), errors.New("no network")}
		})
		w.must(w.engine(w.store).HoldMerge(w.ctx, r.ID, ""))
		time.Sleep(20 * time.Second)
		synctest.Wait()
		if len(w.events(r.ID, lead.PullLeft)) != 0 {
			t.Error("left was written with no answer of the forge")
		}
		settle()
		if len(w.events(r.ID, lead.PullMerged)) != 1 || len(w.events(r.ID, lead.PullLeft)) != 0 {
			t.Error(w.events(r.ID, "pull."))
		}
	})
}

// A hold that comes while the forge is being asked is read once more before the merge.
func TestAHoldDuringTheLook(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		r := w.sentAndPending()
		w.outbox.set(green)
		l := w.leader(w.store)
		looks := 0
		l.Outbox = &holdingOutbox{outbox: w.outbox, hold: func() {
			// The second green look is the one that would merge.
			if looks++; looks == 2 {
				w.must(w.engine(w.store).HoldMerge(w.ctx, r.ID, ""))
			}
		}}
		stop := run(w, l)
		defer stop()
		settle()
		w.leftHeld(r.ID)
	})
}

func TestWhatAHoldRefuses(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		running := w.manual("m")
		if err := w.engine(w.store).HoldMerge(w.ctx, running.ID, ""); !errors.Is(err, nodes.ErrRefused) {
			t.Errorf("a run under way: %v", err)
		}
	})
}

// holdingOutbox does something while the forge is asked how a pull request stands.
type holdingOutbox struct {
	*outbox
	hold func()
}

func (o *holdingOutbox) State(ctx context.Context, root, account string, pull artifacts.PullRequestContent, required []string) (forge.State, error) {
	state, err := o.outbox.State(ctx, root, account, pull, required)
	o.hold()
	return state, err
}

// A fault of the setup does not go by itself: without an end the run would keep its place for good.
func TestAHeldMergeThatCannotBeAskedAbout(t *testing.T) {
	cases := map[string]struct {
		err  error
		ends bool
		why  string
	}{
		"origin is another repository": {fault{executors.Configuration}, true, "it may have been merged: "},
		"the forge does not merge":     {forge.ErrRefused, true, "you held it"},
		"no network":                   {fault{executors.Network}, false, ""},
		"an answer nobody knows":       {errors.New("nobody knows"), false, ""},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				r := w.sentAndPending()
				w.must(w.engine(w.store).HoldMerge(w.ctx, r.ID, ""))
				w.outbox.set(func(o *outbox) { o.stateErr = tc.err })
				stop := w.daemon(w.store)
				defer stop()
				settle()
				left := w.events(r.ID, lead.PullLeft)
				if tc.ends != (len(left) == 1) || tc.ends && !strings.HasPrefix(left[0].Reason, tc.why) {
					t.Fatalf("%+v", w.events(r.ID, "pull."))
				}
				// The level is a way out that is always there.
				w.reach(reach.PullRequest)
				settle()
				if left = w.events(r.ID, lead.PullLeft); len(left) != 1 || len(w.outbox.merged) != 0 {
					t.Fatalf("%+v", w.events(r.ID, "pull."))
				}
			})
		})
	}
}

const switching = "Reel is switching to another build"

// shut closes the gate of a leader's engine for all, as the press of the button does.
func (w *world) shut(e *nodes.Engine) {
	w.t.Helper()
	in, err := e.CloseIfIdle(w.ctx, switching)
	if err != nil || len(in) != 0 {
		w.t.Fatalf("%+v %v", in, err)
	}
}

// Nothing that begins work starts once the gate was shut: not a merge, an update of a branch, a
// script after a merge, the sending of a team change or a dialog.
func TestNoWorkBeginsAfterTheGateShut(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		r := w.sentAndPending()
		w.outbox.set(green)
		l := w.leader(w.store)
		w.shut(l.Engine)
		stop := run(w, l)
		defer stop()
		// Shorter than the wait for the merge, which a closed gate does not outlast: it is closed only
		// for as long as a switch takes.
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		if len(w.outbox.merged) != 0 || len(w.events(r.ID, lead.PullLeft)) != 0 {
			t.Fatalf("merged %v, events %+v", w.outbox.merged, w.events(r.ID, "pull."))
		}
		// Open again, the next look merges.
		l.Engine.Reopen()
		time.Sleep(5 * time.Minute)
		synctest.Wait()
		if len(w.events(r.ID, lead.PullMerged)) != 1 {
			t.Fatal(w.events(r.ID, "pull."))
		}
	})
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.sentAndPending()
		w.outbox.set(func(o *outbox) { o.state.Pending, o.state.Passed, o.state.Behind = 0, 1, true })
		l := w.leader(w.store)
		s := w.overheard(l)
		l.Engine.Drain(switching)
		stop := run(w, l)
		defer stop()
		// Drained, what is under way goes on: the branch of the finished run is brought up to date.
		w.until("updated", pushed(updated))
		settle()
		if len(s.of("update")) != 1 {
			t.Fatalf("%+v", s.of("update"))
		}
	})
	synctest.Test(t, func(t *testing.T) {
		a := newAfter(t)
		a.runner.hold = true
		l := a.scripting()
		a.landed("a")
		a.shut(l.Engine)
		stop := run(a.world, l)
		defer stop()
		time.Sleep(time.Hour)
		synctest.Wait()
		a.runner.mu.Lock()
		started := len(a.runner.procs)
		a.runner.mu.Unlock()
		if started != 0 {
			t.Fatalf("%d scripts started", started)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		w := newPublishing(t)
		w.reach(reach.Merge)
		l := w.publisherLeader()
		s := w.overheard(l)
		l.Publisher = watchedPublisher{l.Publisher, s}
		w.shut(l.Engine)
		stop := run(w.world, l)
		defer stop()
		_, err := w.send()
		w.must(err)
		time.Sleep(time.Hour)
		synctest.Wait()
		if len(s.of("push")) != 0 {
			t.Fatal("it was sent")
		}
	})
	synctest.Test(t, func(t *testing.T) {
		d, l := newDialogs(t)
		defer run(d.world, l)()
		settle()
		l.Engine.Drain(switching)
		if _, err := d.talk(l); !errors.Is(err, nodes.ErrShut) || !strings.Contains(err.Error(), switching) {
			t.Fatal(err)
		}
		if n := len(d.inTheWay(l.Engine)); n != 0 {
			t.Errorf("%d in the way", n)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		d, l := newTalks(t)
		release := d.gate("analyze")
		r := d.auto("a", nodes.Free)
		defer run(d.world, l)()
		defer release()
		settle()
		l.Engine.Drain(switching)
		if _, err := l.Discuss(d.ctx, r.ID, d.node(r.ID, "analyze").ID, "dialog-none", false); !errors.Is(err, nodes.ErrShut) {
			t.Fatal(err)
		}
		if len(d.events(r.ID, "talk.")) != 0 {
			t.Error("the run was held for it")
		}
	})
}

// holding keeps the agent of a stage at work until it is released.
func (w *world) holding(stage string) (release func()) {
	let := make(chan struct{})
	release = sync.OnceFunc(func() { close(let) })
	w.agent.ended = func(req executors.Request) {
		if req.Stage == stage {
			<-let
		}
	}
	w.agent.cancelled = func(executors.Request) { release() }
	return release
}

// waiting is a run whose first stage ended while Reel waits to switch.
func (w *world) waiting() (r nodes.Run, l *lead.Leader, stop func()) {
	w.t.Helper()
	release := w.holding("analyze")
	r = w.auto("a", nodes.Free)
	l = w.leader(w.store)
	stop = sync.OnceFunc(run(w, l))
	settle()
	l.Engine.Drain(switching)
	release()
	settle()
	return r, l, stop
}

// once fails unless the run went to its end with one attempt of each of its stages.
func (w *world) once(run string) {
	w.t.Helper()
	made, tried := w.nodesOf(run), w.attempts(run)
	if w.run(run).Status != nodes.RunCompleted || len(made) < 2 || len(tried) != len(made) {
		w.t.Fatalf("%d attempts of %d nodes: %s", len(tried), len(made), w.state(run))
	}
	for _, a := range tried {
		if a.Number != 1 {
			w.t.Errorf("attempt %d", a.Number)
		}
	}
}

// between fails unless the run stands between its first stage and the next, in the way of nothing.
func (w *world) between(run string, e *nodes.Engine) {
	w.t.Helper()
	made := w.nodesOf(run)
	if w.run(run).Status != nodes.RunRunning || len(made) != 2 || made[0].Status != nodes.NodeCompleted ||
		made[1].Status != nodes.NodePending || len(w.attempts(run)) != 1 {
		w.t.Fatalf("%d attempts of %d nodes: %s", len(w.attempts(run)), len(made), w.state(run))
	}
	if got := w.inTheWay(e); len(got) != 0 {
		w.t.Errorf("in the way: %+v", got)
	}
}

// The stage under way ends and the next does not begin. A gate that opens again writes no event, and
// the run goes on by itself, also where the switch had closed the gate.
func TestARunWaitsBetweenStagesWhileReelWaitsToSwitch(t *testing.T) {
	for name, closed := range map[string]bool{"draining": false, "closed": true} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				r, l, stop := w.waiting()
				defer stop()
				w.between(r.ID, l.Engine)
				if closed {
					w.shut(l.Engine)
					settle()
					w.between(r.ID, l.Engine)
				}
				l.Engine.Reopen()
				settle()
				w.once(r.ID)
			})
		})
	}
}

// What a switch, or a power cut, leaves is a run with no unfinished attempt: the next build goes on
// with its next stage.
func TestARunHeldForASwitchGoesOnAfterARestart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		r, l, stop := w.waiting()
		defer func() { stop() }()
		w.between(r.ID, l.Engine)
		stop()
		stop = w.daemon(w.store)
		settle()
		w.once(r.ID)
	})
}

func TestACancelOrAPauseOfAHeldRunTakesEffect(t *testing.T) {
	for name, c := range map[string]struct {
		press  func(w *world, run string) error
		status nodes.RunStatus
		need   nodes.Need
	}{
		"cancel": {func(w *world, run string) error { return w.engine(w.store).Cancel(w.ctx, run, "") }, nodes.RunCancelled, ""},
		"pause":  {func(w *world, run string) error { return w.engine(w.store).Pause(w.ctx, run, "") }, nodes.RunWaiting, nodes.NeedPaused},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				r, l, stop := w.waiting()
				defer stop()
				w.between(r.ID, l.Engine)
				w.must(c.press(w, r.ID))
				settle()
				if got := w.run(r.ID); got.Status != c.status || got.Need != c.need {
					t.Fatal(w.state(r.ID))
				}
				l.Engine.Reopen()
				settle()
				if got := w.run(r.ID); got.Status != c.status || len(w.attempts(r.ID)) != 1 {
					t.Error(w.state(r.ID))
				}
			})
		})
	}
}
