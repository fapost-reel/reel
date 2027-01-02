package lead_test

import (
	"cmp"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

const freeMerge = "free merge"

// pressNow presses "Run now" for a task that is there, as the page that showed seen does.
func (w *world) pressNow(l *lead.Leader, id, seen string) (nodes.Run, error) {
	return l.StartAside(w.ctx, w.project, lead.Aside{Task: nodes.NewTask{ID: id}, Existing: true, Now: true, Seen: seen})
}

// wait makes a queued task wait for another.
func (w *world) wait(id, on string) {
	w.must(w.tasks.EnqueueAll(root, []nodes.Queueing{{ID: id, Priority: 1, After: []nodes.After{{Task: on, Reason: "x"}}}}))
}

// A press starts a run of the autopilot although its places are taken and an answered run waits, and the
// autopilot itself then takes nothing until there is a place again.
func TestRunNowStartsPastThePlaces(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.hold()
		w.must(w.engine(w.store).SetParallel(w.ctx, w.project, 1))
		w.queue("first", 0)
		w.queue("next", 1)
		w.queue("pressed", 2)
		w.autopilot(nodes.Free)
		l := w.onForge()
		stop := run(w, l)
		defer stop()
		time.Sleep(time.Minute)
		synctest.Wait()
		w.expectTaken("first")
		r, err := w.pressNow(l, "pressed", freeMerge)
		w.must(err)
		if r.Mode != nodes.AutopilotFree || r.Fix || r.OwnTree || r.Tree == root || r.BaseCommit != freshTip || r.Reach != reach.Merge || r.Status != nodes.RunRunning {
			t.Errorf("%+v", r)
		}
		if said := w.events(r.ID, "run.started"); len(said) != 1 || said[0].Actor != journal.Person {
			t.Errorf("%+v", said)
		}
		w.must(w.engine(w.store).Cancel(w.ctx, w.newest("first").ID, ""))
		time.Sleep(time.Minute)
		synctest.Wait()
		w.expectTaken("first", "pressed")
		w.must(w.engine(w.store).Cancel(w.ctx, r.ID, ""))
		time.Sleep(time.Minute)
		synctest.Wait()
		w.expectTaken("first", "pressed", "next")
	})
}

// unready are what refuses "Run now" beside the switch: each is met before anything is fetched, and as
// well where it came while the copy was made.
var unready = map[string]struct {
	change func(*world)
	says   string
}{
	"off":           {func(w *world) { w.autopilot(nodes.Off) }, "the autopilot of the project is off"},
	"with stops":    {func(w *world) { w.autopilot(nodes.Stops) }, "the autopilot was changed since this was shown"},
	"another level": {func(w *world) { w.reach(reach.PullRequest) }, "the autopilot was changed since this was shown"},
	"suspended":     {func(w *world) { w.suspended() }, "the autopilot is suspended: the login has expired"},
	"waits":         {func(w *world) { w.wait("a", "b") }, "it waits for b"},
	"a hotfix":      {func(w *world) { w.jigHotfix(root) }, "is a hotfix and runs alone"},
	"held in Jig":   {func(w *world) { w.tasks.Hold("a", "a pause was asked for") }, "a pause was asked for"},
	"has a run": {func(w *world) {
		_, err := w.engine(w.store).StartManual(w.ctx, w.project, "a", head)
		w.must(err)
	}, "a has a run that is not finished"},
}

func (w *world) suspended() {
	w.must(w.engine(w.store).SuspendAutopilot(w.ctx, w.project, "the login has expired"))
}

// A refusal is a word to whoever pressed: it makes nothing, suspends nothing and is no try of a suspension.
func TestRunNowIsRefused(t *testing.T) {
	for name, c := range unready {
		for when, meanwhile := range map[string]bool{"before": false, "while the copy is made": true} {
			t.Run(name+" "+when, func(t *testing.T) {
				w := newWorld(t)
				w.queue("b", 1)
				w.queue("a", 1)
				w.autopilot(nodes.Free)
				l := w.onForge()
				if meanwhile {
					w.trees.creating = func() { c.change(w) }
				} else {
					c.change(w)
					if look := w.starts(l, "a")[0]; name != "with stops" && name != "another level" && (look.Now == nil || !strings.Contains(look.Now.Error(), c.says)) {
						t.Errorf("the look: %v", look.Now)
					}
				}
				_, err := w.pressNow(l, "a", freeMerge)
				if !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), c.says) || errors.Is(err, nodes.ErrTaskSaved) {
					t.Errorf("%v", err)
				}
				for _, r := range w.runs() {
					if r.Mode != nodes.Manual {
						t.Errorf("%+v", r)
					}
				}
				made, suspended := len(w.trees.made()), w.projectNow().Suspended != ""
				if made != len(w.trees.gone()) || made > 0 != meanwhile || suspended != (name == "suspended") || w.said("autopilot.tried") != 0 {
					t.Errorf("made %q, removed %q, suspended %v", w.trees.made(), w.trees.gone(), suspended)
				}
			})
		}
	}
}

// A task that had a run may be started again by a press, but not one that waits for another as well:
// that it had a run is said of it first.
func TestRunNowTakesATaskThatHadARun(t *testing.T) {
	w := newWorld(t)
	w.queue("b", 1)
	r := w.auto("a", nodes.Free)
	w.must(w.engine(w.store).Cancel(w.ctx, r.ID, ""))
	w.wait("a", "b")
	l := w.onForge()
	if _, err := w.pressNow(l, "a", freeMerge); err == nil || !strings.Contains(err.Error(), "it waits for b") {
		t.Errorf("%v", err)
	}
	r = w.auto("d", nodes.Free)
	w.must(w.engine(w.store).Cancel(w.ctx, r.ID, ""))
	w.enqueue("d", 1)
	if _, err := w.pressNow(l, "d", freeMerge); err != nil {
		t.Errorf("%v", err)
	}
}

// Of two starts of one task one gets a run, and the copy of the other goes. The autopilot that came second
// takes the next task and is not suspended.
func TestTwoStartsOfOneTaskMakeOneRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.hold()
		w.queue("a", 0)
		w.queue("b", 1)
		w.autopilot(nodes.Free)
		l := w.onForge()
		pressing := false
		w.trees.creating = func() {
			if pressing {
				return
			}
			pressing = true
			// The press comes while the autopilot makes its copy, and is done before it.
			w.trees.mu.Unlock()
			defer w.trees.mu.Lock()
			if _, err := w.pressNow(l, "a", freeMerge); err != nil {
				t.Error(err)
			}
			if _, err := w.pressNow(l, "a", freeMerge); err == nil || !strings.Contains(err.Error(), "not finished") {
				t.Errorf("the second press: %v", err)
			}
		}
		stop := run(w, l)
		defer stop()
		time.Sleep(time.Minute)
		synctest.Wait()
		w.expectTaken("a")
		if len(w.trees.made()) != 2 || len(w.trees.gone()) != 1 || w.projectNow().Suspended != "" {
			t.Errorf("made %q, removed %q, suspended %q", w.trees.made(), w.trees.gone(), w.projectNow().Suspended)
		}
		w.must(w.engine(w.store).Cancel(w.ctx, w.newest("a").ID, ""))
		time.Sleep(time.Minute)
		synctest.Wait()
		w.expectTaken("a", "b")
	})
}

// Two pull requests of one task would both be merged, so while Reel leads the one of an earlier run the
// autopilot gets the task neither by a press nor from the queue. One that a person left open holds nothing.
func TestAnEarlierPullRequestHoldsTheAutopilotOff(t *testing.T) {
	for name, c := range map[string]struct {
		mode  nodes.Switch
		level reach.Level
		held  bool
		end   func(*world, nodes.Run)
	}{
		"waits for its checks": {mode: nodes.Free, held: true},
		"of a run by hand":     {held: true},
		"is looked at again by Reel": {mode: nodes.Free, held: true, end: func(w *world, _ nodes.Run) {
			time.Sleep(25 * time.Minute)
			synctest.Wait()
		}},
		"left open by a person": {mode: nodes.Free, end: func(w *world, r nodes.Run) {
			w.must(w.engine(w.store).HoldMerge(w.ctx, r.ID, ""))
			time.Sleep(time.Minute)
			synctest.Wait()
		}},
		"is not Reel's to merge": {mode: nodes.Free, level: reach.PullRequest},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.reach(cmp.Or(c.level, reach.Merge))
				w.outbox.set(func(o *outbox) { o.state = forge.State{Head: strings.Repeat("0", 40), Pending: 1} })
				var r nodes.Run
				if c.mode == "" {
					r = w.manual("a")
				} else {
					r = w.auto("a", c.mode)
				}
				l := w.onForge()
				stop := run(w, l)
				defer stop()
				time.Sleep(5 * time.Minute)
				synctest.Wait()
				if c.mode == "" {
					w.must(w.engine(w.store).Send(w.ctx, r.ID, digest, false))
					time.Sleep(time.Minute)
					synctest.Wait()
				}
				if got := w.run(r.ID); got.Status != nodes.RunCompleted {
					t.Fatal(w.state(r.ID))
				}
				if c.end != nil {
					c.end(w, r)
				}
				w.autopilot(nodes.Free)
				e := w.engine(w.store)
				_, press := w.pressNow(l, "a", "free "+string(cmp.Or(c.level, reach.Merge)))
				if c.held {
					queued := e.QueueAgain(w.ctx, w.project, "a")
					for _, err := range []error{press, queued} {
						if !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "an earlier run of a still has a pull request to merge") {
							t.Errorf("%v", err)
						}
					}
					if w.queueLen() != 0 || len(w.runs()) != 1 {
						t.Errorf("%d queued, %d runs", w.queueLen(), len(w.runs()))
					}
					// By hand the merge is asked about.
					if _, err := w.copied(l, "a"); err != nil {
						t.Error(err)
					}
				} else if press != nil {
					t.Error(press)
				}
			})
		})
	}
}
