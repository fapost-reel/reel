package lead_test

import (
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

// standsLeft is the pull request Reel stopped leading, as the page and the queue read it.
func (w *world) standsLeft(run string) (left nodes.LeftPull) {
	w.t.Helper()
	w.read(func(tx nodes.Tx) error {
		r, err := tx.Run(run)
		if err != nil {
			return err
		}
		p, err := nodes.PullOf(tx, run)
		if err != nil {
			return err
		}
		left, _, err = nodes.LeftPullOf(tx, r, p)
		return err
	})
	return left
}

// talks writes what a conversation about the run left in the journal.
func (w *world) talks(run, kind, reason string) {
	w.t.Helper()
	w.must(w.store.Write(w.ctx, func(tx nodes.Tx) error {
		return tx.AppendEvent(journal.Event{Scope: journal.Scope{Project: w.project, Task: "a", Run: run}, Type: kind,
			Actor: journal.Person, Reason: reason, Version: "t", OccurredAt: time.Now(), RecordedAt: time.Now()})
	}))
}

func (w *world) looksByReel(run string) (n int) {
	for _, e := range w.events(run, nodes.PullAgain) {
		if e.Actor == "autopilot" {
			n++
		}
	}
	return n
}

// A reason that may pass is looked at again by Reel, after a pause, and merged once it has.
func TestReelLooksAgainAtWhatItLeftForWant(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.outbox.state.Pending = 1
		r := w.auto("a", nodes.Free)
		defer w.daemon(w.store)()
		time.Sleep(35 * time.Minute)
		synctest.Wait()
		w.left(r.ID, "it could not be merged within")
		// Nobody is asked while Reel is going to look, and the run keeps no place of the queue.
		if left := w.standsLeft(r.ID); left.Waits || left.Looks.IsZero() || w.noticesOf(r.ID, "left") != 0 {
			t.Fatalf("%+v", left)
		}
		w.green()
		time.Sleep(40 * time.Minute)
		synctest.Wait()
		if w.looksByReel(r.ID) != 1 || len(w.events(r.ID, lead.PullMerged)) != 1 || !slices.Equal(w.outbox.merged, []string{sent}) {
			t.Errorf("looked %d times, %v", w.looksByReel(r.ID), w.events(r.ID, "pull."))
		}
	})
}

// Three looks and no more: then the person is waited for, and the run kept no place meanwhile.
func TestTheLooksAtALeftPullRequestEnd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.outbox.state.Pending = 1
		r := w.auto("a", nodes.Free)
		defer w.daemon(w.store)()
		time.Sleep(12 * time.Hour)
		synctest.Wait()
		if w.looksByReel(r.ID) != 3 || len(w.events(r.ID, lead.PullLeft)) != 4 || !w.standsLeft(r.ID).Waits || w.noticesOf(r.ID, "left") != 1 {
			t.Errorf("looked %d times, %v", w.looksByReel(r.ID), w.events(r.ID, "pull."))
		}
		w.read(func(tx nodes.Tx) error {
			taken, err := nodes.PlacesTaken(tx, w.project)
			if taken != 0 {
				t.Errorf("%d places", taken)
			}
			return err
		})
		// A person's press begins the count anew.
		w.again(r.ID)
		time.Sleep(12 * time.Hour)
		synctest.Wait()
		if w.looksByReel(r.ID) != 6 {
			t.Errorf("looked %d times after the press", w.looksByReel(r.ID))
		}
	})
}

// A look of Reel's own keeps no place while it lasts: nothing waits for the pull request but Reel.
func TestALookOfReelsOwnTakesNoPlace(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.outbox.state.Pending = 1
		r := w.auto("a", nodes.Free)
		defer w.daemon(w.store)()
		time.Sleep(70 * time.Minute)
		synctest.Wait()
		w.read(func(tx nodes.Tx) error {
			p, err := nodes.PullOf(tx, r.ID)
			if err != nil {
				return err
			}
			taken, err := nodes.PlacesTaken(tx, w.project)
			if p.Ended || !p.Again || taken != 0 {
				t.Errorf("%+v, %d places", p, taken)
			}
			return err
		})
	})
}

// What a person chose, and what another look would not change, is left as it is.
func TestReelDoesNotLookAgainWhereItMayNot(t *testing.T) {
	for name, c := range map[string]struct {
		mode nodes.Switch
		// before is said while the checks are pending, after once the run is left.
		before, after func(w *world, run string)
	}{
		"a check failed":      {mode: nodes.Free, before: func(w *world, _ string) { w.outbox.set(func(o *outbox) { o.state.Failed = 1 }) }},
		"held":                {mode: nodes.Free, before: func(w *world, r string) { w.must(w.engine(w.store).HoldMerge(w.ctx, r, "no")) }},
		"lowered":             {mode: nodes.Free, before: func(w *world, _ string) { w.reach(reach.PullRequest) }},
		"lowered after":       {mode: nodes.Free, after: func(w *world, _ string) { w.reach(reach.PullRequest) }},
		"trust taken back":    {mode: nodes.Free, after: func(w *world, _ string) { w.trust(false) }},
		"autopilot off":       {mode: nodes.Free, after: func(w *world, _ string) { w.autopilot(nodes.Off) }},
		"autopilot stops":     {mode: nodes.Free, after: func(w *world, _ string) { w.autopilot(nodes.Stops) }},
		"lowered for a while": {mode: nodes.Free, after: func(w *world, _ string) { w.reach(reach.PullRequest); w.reach(reach.Merge) }},
		"off for a while":     {mode: nodes.Free, after: func(w *world, _ string) { w.autopilot(nodes.Off); w.autopilot(nodes.Free) }},
		"a talk that broke off": {mode: nodes.Free, after: func(w *world, r string) {
			w.talks(r, "talk.started", "t-1")
			w.talks(r, "talk.ended", "t-1 "+string(nodes.TalkBroke))
		}},
		"a talk after one that broke off": {mode: nodes.Free, after: func(w *world, r string) {
			for _, end := range []string{"t-1 " + string(nodes.TalkBroke), "t-2 " + string(nodes.TalkDone)} {
				w.talks(r, "talk.started", end[:3])
				w.talks(r, "talk.ended", end)
			}
		}},
		"files of git were looked at": {mode: nodes.Free, after: func(w *world, _ string) {
			var path string
			w.read(func(tx nodes.Tx) error { p, err := tx.Project(w.project); path = p.Path; return err })
			w.must(w.engine(w.store).HoldGit(w.ctx, path, []string{".git/config"}))
			w.must(w.engine(w.store).Looked(w.ctx, w.project))
		}},
		"held after": {mode: nodes.Free, after: func(w *world, r string) { w.must(w.engine(w.store).HoldMerge(w.ctx, r, "no")) }},
		"a later run": {mode: nodes.Free, after: func(w *world, _ string) {
			w.agent.mu.Lock()
			w.agent.do = func(executors.Request) turn { return turn{hold: true} }
			w.agent.mu.Unlock()
			w.must(w.engine(w.store).ReturnToAutopilot(w.ctx, w.project, "a", "again"))
			_, err := w.engine(w.store).StartAutopilot(w.ctx, w.project, "a", head, "/work/trees/a")
			w.must(err)
		}},
		"taken out and back": {mode: nodes.Free, after: func(w *world, _ string) {
			var path string
			w.read(func(tx nodes.Tx) error { p, err := tx.Project(w.project); path = p.Path; return err })
			w.must(w.engine(w.store).DisconnectProject(w.ctx, w.project))
			_, err := w.engine(w.store).AddProject(w.ctx, path)
			w.must(err)
			w.trust(true)
			w.autopilot(nodes.Free)
		}},
		"a run with stops":  {mode: nodes.Stops},
		"a run of a person": {mode: nodes.Off},
	} {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			w.outbox.state.Pending = 1
			var r nodes.Run
			if c.mode == nodes.Off {
				w.reach(reach.Merge)
				r = w.manual("a")
			} else {
				r = w.auto("a", c.mode)
			}
			defer w.daemon(w.store)()
			settle()
			if c.mode == nodes.Off {
				w.send(r.ID, digest)
				settle()
			}
			if c.before != nil {
				c.before(w, r.ID)
			}
			time.Sleep(25 * time.Minute)
			synctest.Wait()
			if c.after != nil && w.standsLeft(r.ID).Looks.IsZero() {
				t.Fatalf("%s: %+v", name, w.standsLeft(r.ID))
			}
			if c.after != nil {
				c.after(w, r.ID)
			}
			// Nothing but the rule keeps it open from here.
			if c.before == nil {
				w.green()
			}
			time.Sleep(12 * time.Hour)
			synctest.Wait()
			if w.looksByReel(r.ID) != 0 || len(w.outbox.merged) != 0 {
				t.Errorf("%s: looked %d times, %v", name, w.looksByReel(r.ID), w.events(r.ID, "pull."))
			}
			if left := w.standsLeft(r.ID); name == "held after" && (left.Waits || left.Reason != nodes.LeftChosen) {
				t.Errorf("held: %+v", left)
			}
		})
	}
}

// What a look of Reel's own finds is judged as at any look: another commit is not merged, and a change
// that raises the version is asked about.
func TestALookOfReelsOwnMergesOnlyWhatMayBe(t *testing.T) {
	for name, c := range map[string]struct {
		raise bool
		found func(o *outbox)
		want  func(w *world, run string) bool
	}{
		"another commit": {found: func(o *outbox) { o.state.Head = strings.Repeat("b", 40) },
			want: func(w *world, run string) bool {
				left := w.events(run, lead.PullLeft)
				return strings.Contains(left[len(left)-1].Reason, "another commit") && w.standsLeft(run).Waits
			}},
		"a red check": {found: func(o *outbox) { o.state.Failed = 1 },
			want: func(w *world, run string) bool { return w.standsLeft(run).Waits }},
		"a raised version": {raise: true, found: func(*outbox) {},
			want: func(w *world, run string) bool { return len(w.events(run, nodes.PullReady)) == 1 }},
	} {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			if c.raise {
				w.raises("a", artifacts.VersionChange{Known: true, File: "VERSION", Old: "1.0.0", New: "1.1.0"})
				w.outbox.state.Head = release
			}
			w.outbox.state.Pending = 1
			r := w.auto("a", nodes.Free)
			defer w.daemon(w.store)()
			time.Sleep(35 * time.Minute)
			synctest.Wait()
			w.green()
			w.outbox.set(c.found)
			time.Sleep(3 * time.Hour)
			synctest.Wait()
			if w.looksByReel(r.ID) != 1 || len(w.outbox.merged) != 0 || !c.want(w, r.ID) {
				t.Errorf("%s: looked %d times, %v", name, w.looksByReel(r.ID), w.events(r.ID, "pull."))
			}
		})
	}
}

// An end of before Reel looked again by itself stays the person's, who was told so.
func TestReelDoesNotLookAtWhatAnEarlierReelLeft(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.outbox.state.Pending = 1
		r := w.auto("a", nodes.Free)
		stop := w.daemon(w.store)
		settle()
		w.must(w.store.Write(w.ctx, func(tx nodes.Tx) error {
			return tx.AppendEvent(journal.Event{Scope: journal.Scope{Project: w.project, Task: r.Task, Run: r.ID}, Type: nodes.PullLeft,
				Actor: journal.Reel, Reason: nodes.LeftTooLate + "30 min", Version: "t", OccurredAt: time.Now(), RecordedAt: time.Now()})
		}))
		w.green()
		time.Sleep(12 * time.Hour)
		synctest.Wait()
		stop()
		if w.looksByReel(r.ID) != 0 || !w.standsLeft(r.ID).Waits {
			t.Errorf("looked %d times, %v", w.looksByReel(r.ID), w.events(r.ID, "pull."))
		}
	})
}

// A conversation only holds the looks. "Do not merge" is taken during it as at any time before a look.
func TestALookWaitsForAConversation(t *testing.T) {
	for name, held := range map[string]bool{"it ends": false, "held meanwhile": true} {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			w.outbox.state.Pending = 1
			r := w.auto("a", nodes.Free)
			defer w.daemon(w.store)()
			time.Sleep(35 * time.Minute)
			synctest.Wait()
			w.talks(r.ID, "talk.started", "t-1")
			w.green()
			if held {
				w.must(w.engine(w.store).HoldMerge(w.ctx, r.ID, "no"))
			}
			time.Sleep(3 * time.Hour)
			synctest.Wait()
			during := w.looksByReel(r.ID)
			w.talks(r.ID, "talk.ended", "t-1 "+string(nodes.TalkDone))
			time.Sleep(12 * time.Hour)
			synctest.Wait()
			if merged := len(w.events(r.ID, lead.PullMerged)) == 1; during != 0 || merged == held {
				t.Errorf("%s: looked %d times, %v", name, during, w.events(r.ID, "pull."))
			}
		})
	}
}

// Once the looks are used up only "Check again" begins new ones, and no other word of the person's.
func TestNoOtherWordBeginsNewLooks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.outbox.state.Pending = 1
		r := w.auto("a", nodes.Free)
		defer w.daemon(w.store)()
		time.Sleep(12 * time.Hour)
		synctest.Wait()
		w.green()
		w.talks(r.ID, "talk.started", "t-1")
		w.talks(r.ID, "talk.ended", "t-1 "+string(nodes.TalkDone))
		time.Sleep(12 * time.Hour)
		synctest.Wait()
		// The journal promises no look after the last one.
		if w.looksByReel(r.ID) != 3 || len(w.events(r.ID, "pull.looks")) != 3 || len(w.outbox.merged) != 0 {
			t.Errorf("looked %d times, %v", w.looksByReel(r.ID), w.events(r.ID, "pull."))
		}
	})
}

// What nobody was told because Reel was to look again is told once that is over.
func TestAnEndInThePauseIsTold(t *testing.T) {
	for name, c := range map[string]struct {
		merging bool
		end     func(w *world, run string)
		kind    string
	}{
		"a conversation broke off": {kind: "left", end: func(w *world, run string) {
			w.talks(run, "talk.started", "t-1")
			w.talks(run, "talk.ended", "t-1 "+string(nodes.TalkBroke))
		}},
		"found merged": {merging: true, kind: "merged", end: func(w *world, _ string) {
			w.outbox.set(func(o *outbox) { o.stateErr, o.state.Merged = nil, true })
		}},
		"files of git changed": {kind: "left", end: func(w *world, _ string) {
			var path string
			w.read(func(tx nodes.Tx) error { p, err := tx.Project(w.project); path = p.Path; return err })
			w.must(w.engine(w.store).HoldGit(w.ctx, path, []string{".git/config"}))
			w.must(w.engine(w.store).Looked(w.ctx, w.project))
		}},
		"held in doubt": {merging: true, kind: "maybe_merged", end: func(w *world, run string) { w.must(w.engine(w.store).HoldMerge(w.ctx, run, "no")) }},
	} {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			w.must(w.engine(w.store).SetChat(w.ctx, "1", "me"))
			w.outbox.state.Pending = 1
			r := w.auto("a", nodes.Free)
			defer w.daemon(w.store)()
			time.Sleep(20 * time.Minute)
			if c.merging {
				w.outbox.set(func(o *outbox) { o.stateErr = forge.ErrMerging })
			}
			for w.standsLeft(r.ID).Looks.IsZero() {
				time.Sleep(10 * time.Second)
				synctest.Wait()
			}
			// What went well is told in the bot alone.
			told := func(kinds ...string) (n int) {
				w.noticesOf(r.ID, "")
				w.read(func(tx nodes.Tx) error {
					list, err := tx.Notices(nodes.NoticeFilter{Channel: nodes.ChannelTelegram})
					for _, notice := range list {
						if notice.Run == r.ID && slices.Contains(kinds, notice.Kind) {
							n++
						}
					}
					return err
				})
				return n
			}
			early := told("left", "maybe_merged", "merged")
			c.end(w, r.ID)
			time.Sleep(20 * time.Minute)
			synctest.Wait()
			if early != 0 || told(c.kind) != 1 || told("left", "maybe_merged", "merged") != 1 || w.looksByReel(r.ID) != 0 {
				t.Errorf("%s: told %d early, then %d, %v", name, early, told(c.kind), w.events(r.ID, "pull."))
			}
		})
	}
}

// A conflict that a look of Reel's own meets is a run's to resolve. While that one has not ended, as when it
// waits because an edit was lost, Reel neither looks at the pull request again nor merges it.
func TestAConflictInResolutionIsNotLookedAtAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newResolving(t)
		r, stop := p.sent()
		defer stop()
		time.Sleep(35 * time.Minute)
		synctest.Wait()
		if p.standsLeft(r.ID).Looks.IsZero() {
			t.Fatalf("no look is to come: %v", p.events(r.ID, "pull."))
		}
		p.holds = true
		p.conflicts()
		time.Sleep(40 * time.Minute)
		synctest.Wait()
		next := p.resolving(r)
		p.must(p.engine(p.store).Pause(p.ctx, next.ID, ""))
		// The forge would let it through now.
		p.outbox.set(func(o *outbox) { o.conflict, o.state.Conflict = false, false })
		time.Sleep(48 * time.Hour)
		synctest.Wait()
		if p.looksByReel(r.ID) != 1 || !p.standsLeft(r.ID).Looks.IsZero() || len(p.outbox.merged) != 0 {
			t.Errorf("looked %d times, merged %v, %v, next %s", p.looksByReel(r.ID), p.outbox.merged, p.events(r.ID, "pull."), p.state(next.ID))
		}
	})
}

// The end of a conversation that held the merge is no press: what else made the pull request the person's
// meanwhile stands, without stops. With stops it is as it was.
func TestTheEndOfAConversationIsNoPress(t *testing.T) {
	level := func(d *dialogs) { d.reach(reach.PullRequest); settle(); d.reach(reach.Merge) }
	for name, c := range map[string]struct {
		mode      nodes.Switch
		meanwhile func(d *dialogs)
		merged    int
	}{
		"nothing happened": {mode: nodes.Free, meanwhile: func(*dialogs) {}, merged: 1},
		"level":            {mode: nodes.Free, meanwhile: level},
		"level with stops": {mode: nodes.Stops, meanwhile: level, merged: 1},
		"files of git": {mode: nodes.Free, meanwhile: func(d *dialogs) {
			d.must(d.engine(d.store).HoldGit(d.ctx, d.projectNow().Path, []string{".git/config"}))
			settle()
			d.must(d.engine(d.store).Looked(d.ctx, d.project))
		}},
		"autopilot": {mode: nodes.Free, meanwhile: func(d *dialogs) { d.autopilot(nodes.Off); settle(); d.autopilot(nodes.Free) }},
	} {
		synctest.Test(t, func(t *testing.T) {
			d, l := newTalks(t)
			d.reach(reach.Merge)
			d.outbox.set(func(o *outbox) { o.state.Pending = 1 })
			r := d.auto("a", c.mode)
			defer run(d.world, l)()
			time.Sleep(time.Minute)
			synctest.Wait()
			_, talk := d.discuss(l, r.ID, "implement")
			d.outbox.set(green)
			settle()
			c.meanwhile(d)
			settle()
			d.must(l.EndTalk(d.ctx, r.ID, talk))
			time.Sleep(12 * time.Hour)
			synctest.Wait()
			if len(d.outbox.merged) != c.merged || (l.TalkNote(r.ID) != "") != (c.merged == 0) {
				t.Errorf("%s: merged %v, says %q, %v", name, d.outbox.merged, l.TalkNote(r.ID), d.events(r.ID, "pull."))
			}
		})
	}
}
