package lead_test

import (
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

func (w *world) trust(yes bool) {
	w.t.Helper()
	w.must(w.engine(w.store).SetTrust(w.ctx, w.project, "", yes))
}

func (w *world) untrusted(what string, err error) {
	w.t.Helper()
	if !errors.Is(err, nodes.ErrUntrusted) {
		w.t.Errorf("%s: %v", what, err)
	}
}

// AC-05: a no switches the autopilot off, so that a later yes starts nothing by itself.
func TestANoSwitchesTheAutopilotOff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.queue("a", 0)
		w.autopilot(nodes.Free)
		w.trust(false)
		stop := w.daemon(w.store)
		defer stop()
		settle()
		w.trust(true)
		settle()
		w.expectTaken()
		w.read(func(tx nodes.Tx) error {
			p, err := tx.Project(w.project)
			if p.Autopilot != nodes.Off || p.Suspended != "" || p.Failures != 0 {
				t.Errorf("%s, %q, %d failures", p.Autopilot, p.Suspended, p.Failures)
			}
			return err
		})
	})
}

// AC-05: a no closes the conversations that are open, and no new one begins.
func TestANoClosesConversationsAndOpensNone(t *testing.T) {
	t.Run("about the project and about a new task", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			d, l, _ := newConversations(t)
			stop := run(d.world, l)
			defer stop()
			settle()
			about, _ := d.converse(l, "")
			task, err := d.talk(l)
			d.must(err)
			d.must(l.Engine.SetTrust(d.ctx, d.project, "", false))
			synctest.Wait()
			for name, c := range map[string]interface{ Done() <-chan struct{} }{"about the project": about, "about a task": task} {
				select {
				case <-c.Done():
				default:
					t.Errorf("the conversation %s is open", name)
				}
			}
			_, err = d.talk(l)
			d.untrusted("a task", err)
			_, err = l.Converse(d.ctx, d.project, "dialog-again", "", false)
			d.untrusted("the project", err)
		})
	})
	t.Run("about a step of a run", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			d, l := newTalks(t)
			d.reach(reach.Merge)
			d.outbox.set(func(o *outbox) { o.state.Pending = 1 })
			r := d.auto("a", nodes.Free)
			stop := run(d.world, l)
			defer stop()
			time.Sleep(time.Minute)
			synctest.Wait()
			about, _ := d.discuss(l, r.ID, "implement")
			d.must(l.Engine.SetTrust(d.ctx, d.project, "", false))
			synctest.Wait()
			select {
			case <-about.Done():
			default:
				t.Error("the conversation about a step is open")
			}
		})
	})
	t.Run("of a folder being connected", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			r := newReadings(t)
			stop := run(r.world, r.l)
			defer stop()
			settle()
			reading := r.started()
			r.must(r.l.Engine.SetTrust(r.ctx, "", r.path, false))
			synctest.Wait()
			select {
			case <-reading.Done():
			default:
				t.Error("the folder is still read")
			}
			_, err := r.start()
			r.untrusted("a reading", err)
		})
	})
}

// AC-05: nothing is merged for a project with a no, the pull request stays open, and a later yes does not
// merge it by itself.
func TestANoMergesNothingAndAYesResumesNoMerge(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		r := w.sentAndPending()
		w.trust(false)
		w.outbox.set(green)
		stop := w.daemon(w.store)
		defer stop()
		settle()
		w.trust(true)
		settle()
		if len(w.outbox.merged) != 0 {
			t.Errorf("merged %v", w.outbox.merged)
		}
		// It is left as a merge the person held: "Check again" is how they take it up.
		for _, e := range w.events(r.ID, "pull.merged") {
			t.Errorf("merged: %+v", e)
		}
	})
}

// A script after a merge is held by a no, whether its list was made by then or not, and a later yes does
// not start it, nor does a restart.
func TestANoHoldsTheScriptAfterAMerge(t *testing.T) {
	for _, name := range []string{"listed", "not listed yet", "seen after the yes"} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a := newAfter(t)
				stop := a.serve()
				settle()
				stop()
				var r nodes.Run
				if name == "seen after the yes" {
					r = a.manual("a")
					a.must(a.store.Write(a.ctx, func(tx nodes.Tx) error {
						r.Status = nodes.RunCompleted
						return tx.UpdateRun(r)
					}))
				} else {
					r = a.landed("a")
				}
				merged := time.Now()
				time.Sleep(time.Minute)
				if name == "listed" {
					a.must(a.engine(a.store).PlanScripts(a.ctx, r.ID, nodes.ScriptPlan{Digest: "d1", Scripts: []nodes.ScriptEntry{{Run: announce}}}))
				}
				a.trust(false)
				a.trust(true)
				a.must(a.engine(a.store).Landed(a.ctx, r.ID, merged))
				stop = a.serve()
				defer stop()
				settle()
				if got := a.runner.starts(); len(got) != 0 {
					t.Errorf("started: %+v", got)
				}
				if got := a.script(r.ID); got.State != nodes.ScriptHeld || got.Held != nodes.HeldUntrusted {
					t.Errorf("%s %q", got.State, got.Held)
				}
			})
		})
	}
}

// AC-01: a tracker, a board, a script and the like ask nothing of a project without a yes.
func TestNoTrackerIsAskedWithoutAYes(t *testing.T) {
	b := newOverHTTP(t)
	setup := b.text.at[base]
	b.over.keys.put(tracked, tokenOlena)
	b.trust(false)
	l := b.boarding()
	b.untrusted("a saved token", l.SaveTracker(b.ctx, b.project, setup.Digest, []byte(tokenOlena)))
	_, err := l.AskTracker(b.ctx, b.project)
	b.untrusted("asking whose", err)
	s := newSettingFolder(t)
	s.must(s.engine(s.store).SetTrust(s.ctx, "", s.folder, false))
	_, err = s.setting().StartBoard(s.ctx, s.in())
	s.untrusted("a setup of a folder", err)
}

// No run of the level merge goes on for a project with a no: the start of one is refused too.
func TestNoManualStartWithoutAYes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.reach(reach.Commit)
		w.task("a")
		w.trust(false)
		_, err := w.leader(w.store).StartManual(w.ctx, w.project, "a")
		w.untrusted("a manual start", err)
	})
}

// AC-05: a merge held for a conversation is not let go by the no that closes the conversation.
func TestANoKeepsTheMergeOfARunInATalk(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, l := newTalks(t)
		d.reach(reach.Merge)
		d.outbox.set(func(o *outbox) { o.state.Pending = 1 })
		r := d.auto("a", nodes.Free)
		stop := run(d.world, l)
		defer stop()
		time.Sleep(time.Minute)
		synctest.Wait()
		d.discuss(l, r.ID, "implement")
		d.must(l.Engine.SetTrust(d.ctx, d.project, "", false))
		d.outbox.set(green)
		settle()
		d.must(l.Engine.SetTrust(d.ctx, d.project, "", true))
		settle()
		d.outbox.set(func(o *outbox) {
			if len(o.merged) != 0 {
				t.Errorf("merged %v", o.merged)
			}
		})
	})
}

// AC-01, AC-03: the looks for review requests, the channel and the board ask nothing of a project without
// a yes. The same daemon with a yes does ask, so that silence is not for want of something to ask.
func TestTheDaemonAsksNothingAboutAnUntrustedProject(t *testing.T) {
	t.Run("review requests and the channel", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			r := newRequested(t)
			r.opened("a")
			r.trust(false)
			stop := run(r.world, r.Leader)
			defer stop()
			r.asks(7)
			r.waits(20 * time.Minute)
			looks := func() (n int) {
				r.desk.set(func(d *desk) { n = len(d.asked) + len(d.read) })
				r.room.set(func(c *room) { n += c.calls + len(c.reads) + len(c.sent) })
				return n
			}
			if n := looks(); n != 0 {
				t.Errorf("%d calls about a project with a no", n)
			}
			r.trust(true)
			r.waits(20 * time.Minute)
			if looks() == 0 {
				t.Error("nothing is asked with a yes either")
			}
		})
	})
	t.Run("the board", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			b := newBoarded(t)
			b.opened("FP-1-a")
			b.trust(false)
			b.served(20 * time.Minute)
			// The sweep takes back what an earlier daemon of Reel left, whatever the project.
			if got := b.board.take(); got != "" && got != "sweep" {
				t.Errorf("asked of the tracker with a no: %s", got)
			}
			b.trust(true)
			b.served(time.Minute)
			if got := b.board.take(); got == "" || got == "sweep" {
				t.Error("nothing is asked with a yes either")
			}
		})
	})
}

// A press made during a no would be done at the next yes.
func TestNoMergeIsAskedForWithoutAYes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		r := w.sentAndPending()
		w.trust(false)
		w.untrusted("check again", w.engine(w.store).CheckAgain(w.ctx, r.ID, 0))
	})
}

// Without stops Reel takes a question about a merge back by itself and merges: a no holds such a merge.
func TestANoHoldsAQuestionThatWouldBeTakenBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.reach(reach.Merge)
		w.outbox.set(func(o *outbox) { o.state.Pending = 1 })
		r := w.auto("a", nodes.Free)
		stop := w.daemon(w.store)
		time.Sleep(time.Minute)
		synctest.Wait()
		stop()
		w.must(w.engine(w.store).AskMerge(w.ctx, r.ID, sent))
		w.trust(false)
		w.trust(true)
		w.outbox.set(green)
		stop = w.daemon(w.store)
		defer stop()
		settle()
		if got := w.merges(); len(got) != 0 {
			t.Errorf("merged %v", got)
		}
	})
}

// What a person presses during a no is refused, so that it is not done at the next yes.
func TestAPressWithoutAYesIsRefused(t *testing.T) {
	t.Run("the yes to a merge", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			r := w.sentAndPending()
			w.must(w.engine(w.store).AskMerge(w.ctx, r.ID, sent))
			w.trust(false)
			w.untrusted("allow the merge", w.engine(w.store).AllowMerge(w.ctx, r.ID, sent))
		})
	})
	t.Run("the yes to a merge that the no held, after a later yes", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			r := w.sentAndPending()
			w.must(w.engine(w.store).AskMerge(w.ctx, r.ID, sent))
			w.trust(false)
			w.trust(true)
			if err := w.engine(w.store).AllowMerge(w.ctx, r.ID, sent); !errors.Is(err, nodes.ErrRefused) {
				t.Errorf("a yes that would be lost: %v", err)
			}
		})
	})
	t.Run("a script", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			a := newAfter(t)
			r := a.landed("a")
			plan := nodes.ScriptPlan{Digest: "d1", Scripts: []nodes.ScriptEntry{{Run: announce}}}
			a.must(a.engine(a.store).PlanScripts(a.ctx, r.ID, plan))
			a.trust(false)
			a.untrusted("run it", a.engine(a.store).AskScript(a.ctx, r.ID, announce, a.script(r.ID).Seq, plan))
		})
	})
	t.Run("a change of files", func(t *testing.T) {
		w := newWorld(t)
		w.trust(false)
		w.untrusted("record it", w.engine(w.store).RecordFileChange(w.ctx,
			nodes.FileChange{ID: "c1", Project: w.project, Kind: nodes.TeamSettings, State: nodes.ChangeSending}, nodes.Anew{}))
	})
}

// A no that comes after the work was let in, right before it pushes, still stops the push.
func TestANoBetweenTheWayInAndThePush(t *testing.T) {
	t.Run("a change of the team's file", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newPublishing(t)
			w.pub.before = func(step string) {
				if step == "push" {
					w.trust(false)
				}
			}
			stop := w.daemon()
			defer stop()
			_, err := w.send()
			w.must(err)
			settle()
			w.pub.mu.Lock()
			defer w.pub.mu.Unlock()
			if len(w.pub.did) != 0 {
				t.Errorf("did %v", w.pub.did)
			}
		})
	})
	t.Run("the branch of a connection", func(t *testing.T) {
		w := newConnecting(t)
		w.c.before = func() { w.must(w.engine(w.store).SetTrust(w.ctx, w.project, "", false)) }
		_, err := w.l.SendConnection(w.ctx, root, "", connection)
		w.untrusted("send", err)
		if len(w.c.pushes) != 0 || len(w.pub.opened) != 0 {
			t.Errorf("it went out: %v %v", w.c.pushes, w.pub.opened)
		}
	})
	t.Run("a branch brought up to date", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w, r, stop := behindRun(t, func(w *world, o *outbox) { o.beforeRecord = func() { w.trust(false) } })
			defer stop()
			settle()
			if n := len(w.events(r.ID, nodes.PullUpdated)); n != 0 || w.outbox.state.Head != sent {
				t.Errorf("%d recorded, the branch holds %s", n, w.outbox.state.Head)
			}
		})
	})
}

// A conflict that a pull request meets during a no is taken up by nobody, and not by the later yes.
func TestANoStartsNoRunForAConflict(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newResolving(t)
		_, stop := p.sent()
		defer stop()
		p.trust(false)
		p.conflicts()
		settle()
		p.trust(true)
		settle()
		p.one()
	})
}
