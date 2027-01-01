package lead_test

import (
	"errors"
	"testing"
	"testing/synctest"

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

// AC-01, AC-03: the autopilot passes a project without a yes over in silence.
func TestTheAutopilotPassesAnUntrustedProjectOver(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.queue("a", 0)
		w.autopilot(nodes.Free)
		w.trust(false)
		stop := w.daemon(w.store)
		defer stop()
		settle()
		w.expectTaken()
		w.read(func(tx nodes.Tx) error {
			p, err := tx.Project(w.project)
			if p.Suspended != "" || p.Failures != 0 {
				t.Errorf("%q, %d failures", p.Suspended, p.Failures)
			}
			return err
		})
		if n := len(w.trees.made()); n != 0 {
			t.Errorf("%d trees", n)
		}
		w.trust(true)
		settle()
		w.expectTaken("a")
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

// A script after a merge is held by a no, and a later yes does not start it.
func TestANoHoldsTheScriptAfterAMerge(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := newAfter(t)
		stop := a.serve()
		settle()
		stop()
		a.landed("a")
		stop = a.serve()
		defer stop()
		a.trust(false)
		settle()
		a.trust(true)
		settle()
		if got := a.runner.starts(); len(got) != 0 {
			t.Errorf("started: %+v", got)
		}
	})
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
