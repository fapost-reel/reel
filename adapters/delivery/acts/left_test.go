package acts_test

import (
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
)

const (
	leftURL   = "https://example.invalid/pull/7"
	leftAgain = `Once the reason is gone, press "Check again" on the page of its run: Reel merges it while its branch holds the commit Reel sent or made. Or merge it yourself, or close it.`
	leftAlone = "Reel does not look at it again: merge it yourself, or close it."
)

func (f *fixture) record(run nodes.Run, kind, reason string) {
	f.Helper()
	f.must(f.store.Write(f.ctx, func(tx nodes.Tx) error {
		at := time.Now()
		return tx.AppendEvent(journal.Event{Scope: journal.Scope{Project: run.Project, Task: run.Task, Run: run.ID}, Type: kind,
			Actor: journal.Reel, Reason: reason, Version: "reel-test", OccurredAt: at, RecordedAt: at})
	}))
}

// sent is a run of the task whose stages are over and that sent a pull request, unless url is "".
func (f *fixture) sent(task, url string) nodes.Run { f.Helper(); return f.sentAs(task, url, "") }

// sentAs is sent by a run of the mode, "" for a manual one.
func (f *fixture) sentAs(task, url string, mode nodes.Mode) nodes.Run {
	f.Helper()
	f.file(f.ctx, task)
	_, err := f.acts.Start(f.ctx, f.project, task, acts.Way{})
	f.must(err)
	run := f.runs(task)[0]
	if mode != "" {
		run.Mode = mode
	}
	run.Status = nodes.RunCompleted
	f.must(f.store.Write(f.ctx, func(tx nodes.Tx) error { return tx.UpdateRun(run) }))
	if url != "" {
		f.record(run, nodes.PullOpened, url)
	}
	return run
}

// leftOf is the item of the run's left pull request in the list.
func (f *fixture) leftOf(run nodes.Run) (item acts.Item, there bool) {
	f.Helper()
	f.must(f.store.Read(f.ctx, func(tx nodes.Tx) error {
		l, err := acts.ForPerson(tx, f.project)
		for _, i := range l.Rest {
			if i.Run == run.ID && i.Kind == acts.ItemLeft {
				item, there = i, true
			}
		}
		return err
	}))
	return item, there
}

func (f *fixture) leave(run nodes.Run, reason string) {
	f.Helper()
	f.must(f.engine.Pull(f.ctx, run.ID, false, reason))
}

func (f *fixture) ended(run nodes.Run) (seq int64) {
	f.Helper()
	for _, e := range f.events() {
		if e.Run == run.ID && e.Type == nodes.PullLeft {
			seq = e.Seq
		}
	}
	return seq
}

// Every pull request Reel stopped leading is listed with its reason, its address and what can be done.
func TestALeftPullRequestWaits(t *testing.T) {
	f := newFixture(t)
	run := f.sent("a", leftURL)
	if item, there := f.leftOf(run); there {
		t.Fatalf("while the wait goes on: %+v", item)
	}
	f.leave(run, "the branch conflicts with main")
	item, there := f.leftOf(run)
	if !there {
		t.Fatal("not listed")
	}
	if item.Task != "a" || item.Reason != "Reel stopped waiting for its merge: the branch conflicts with main" || item.URL != leftURL || item.Do != leftAgain || item.At.IsZero() {
		t.Errorf("%+v", item)
	}
}

func TestWhatAPersonChoseDoesNotWait(t *testing.T) {
	for name, reason := range map[string]string{
		"left open": nodes.LeftChosen, "lowered": nodes.LeftLowered, "held": nodes.LeftHeld,
		"sent nearer": "the level of the project was no longer Merge when the work was sent",
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			run := f.sent("a", leftURL)
			f.leave(run, reason)
			if item, there := f.leftOf(run); there {
				t.Errorf("%+v", item)
			}
		})
	}
	t.Run("no pull request", func(t *testing.T) {
		f := newFixture(t)
		run := f.sent("a", "")
		f.leave(run, "no check ran")
		if item, there := f.leftOf(run); there {
			t.Errorf("%+v", item)
		}
	})
	// A hold that a conversation which broke off made is nobody's choice, whichever came first.
	for name, broke := range map[string]bool{"broke off before the end": true, "broke off after the end": false} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			run := f.sent("a", leftURL)
			f.record(run, "pull.hold", nodes.TalkHold)
			f.record(run, "talk.started", "t-1")
			if broke {
				f.record(run, "talk.ended", "t-1 "+string(nodes.TalkBroke))
			}
			f.leave(run, nodes.LeftHeld)
			if !broke {
				if item, there := f.leftOf(run); there {
					t.Errorf("while somebody talks: %+v", item)
				}
				f.record(run, "talk.ended", "t-1 "+string(nodes.TalkBroke))
			}
			if _, there := f.leftOf(run); !there {
				t.Error("not listed")
			}
		})
	}
}

// A later run of the task speaks for it. One that was called off does not, but "Check again" is refused after it.
func TestALaterRunSpeaksForTheLeftPullRequest(t *testing.T) {
	f := newFixture(t)
	run := f.sent("a", leftURL)
	f.leave(run, "a check failed")
	later, err := f.engine.StartManual(f.ctx, f.project, "a", "abc")
	f.must(err)
	if item, there := f.leftOf(run); there {
		t.Errorf("beside a run that goes on: %+v", item)
	}
	f.must(f.engine.Cancel(f.ctx, later.ID, "no"))
	item, there := f.leftOf(run)
	if !there || item.Do != leftAlone {
		t.Errorf("after it was called off: %v %+v", there, item)
	}
}

// What the person is told to do is what Reel will take.
func TestTheAdviceOfALeftPullRequest(t *testing.T) {
	f := newFixture(t)
	run := f.sent("a", leftURL)
	f.leave(run, "GitHub"+nodes.LeftStillMerging)
	if item, _ := f.leftOf(run); item.Do != "See first whether it was merged. "+leftAgain {
		t.Errorf("may be merged: %q", item.Do)
	}
	f.must(f.engine.SetReach(f.ctx, f.project, reach.PullRequest))
	item, there := f.leftOf(run)
	if !there || item.Do != "See first whether it was merged. "+leftAlone {
		t.Errorf("a lowered level: %v %q", there, item.Do)
	}
	if err := f.engine.CheckAgain(f.ctx, run.ID, f.ended(run)); err == nil || !strings.Contains(err.Error(), "level") {
		t.Errorf("the press: %v", err)
	}
}

// A release whose notes fell behind is helped by new notes alone: no other look and no merge by hand.
func TestTheAdviceOfALeftRelease(t *testing.T) {
	f := newFixture(t)
	run := f.sent("a", leftURL)
	f.leave(run, nodes.LeftMoved)
	if item, there := f.leftOf(run); !there || item.Do != `Press "Add them to the notes" on the page of the release.` {
		t.Errorf("%v %q", there, item.Do)
	}
}

// It goes by itself: looked at again, merged or closed.
func TestALeftPullRequestGoesByItself(t *testing.T) {
	f := newFixture(t)
	run := f.sent("a", leftURL)
	f.leave(run, "a check failed")
	if _, there := f.leftOf(run); !there {
		t.Fatal("not listed")
	}
	f.must(f.engine.CheckAgain(f.ctx, run.ID, f.ended(run)))
	if item, there := f.leftOf(run); there {
		t.Errorf("looked at again: %+v", item)
	}
	f.leave(run, "the checks did not end in time")
	if item, there := f.leftOf(run); !there || !strings.HasSuffix(item.Reason, ": the checks did not end in time") {
		t.Fatalf("left again: %v %+v", there, item)
	}
	f.must(f.engine.Landed(f.ctx, run.ID, time.Time{}))
	if item, there := f.leftOf(run); there {
		t.Errorf("merged: %+v", item)
	}

	closed := f.sent("b", leftURL+"8")
	f.leave(closed, "the pull request was closed")
	if _, there := f.leftOf(closed); !there {
		t.Fatal("closed, not yet seen by the watch")
	}
	f.must(f.engine.Unwatch(f.ctx, closed.ID, "the pull request was closed"))
	if item, there := f.leftOf(closed); there {
		t.Errorf("closed: %+v", item)
	}
}

// "Check again" has the conflict of a manual run resolved and sent, so that is what the advice says.
func TestTheAdviceOfAConflictSaysWhatCheckAgainDoes(t *testing.T) {
	const resolves = `Press "Check again": Reel has an agent resolve the conflict, sends the result into the same pull request and asks you before the merge. Or resolve and merge it yourself, or close it.`
	const plain = `Once the reason is gone, press "Check again": Reel merges it while its branch holds the commit Reel sent or made. Or merge it yourself, or close it.`
	f := newFixture(t)
	for name, c := range map[string]struct{ reason, reader, want string }{
		"used":      {nodes.LeftResolvedOften([]string{"a.go"}), process.ReReview, resolves},
		"taken":     {nodes.LeftConflict([]string{"a.go"}), process.ReReview, resolves},
		"before":    {nodes.ConflictIn(nil), process.ReReview, resolves},
		"no-reader": {nodes.ConflictIn(nil), "", plain},
		// No run could begin: that is to be mended first.
		"refused": {nodes.ConflictIn([]string{"a.go"}) + ": the account may not push", process.ReReview, plain},
	} {
		run := f.sent(name, leftURL)
		f.leave(run, c.reason)
		f.must(f.store.Read(f.ctx, func(tx nodes.Tx) error {
			r, err := tx.Run(run.ID)
			if err != nil {
				return err
			}
			r.Route.ReReview.Name = c.reader
			p, err := nodes.PullOf(tx, r.ID)
			if err != nil {
				return err
			}
			left, err := acts.ReadLeft(tx, r, p)
			if err == nil && left.Here != c.want {
				t.Errorf("%s: %q", name, left.Here)
			}
			return err
		}))
	}
}

// The run's page is not sent to itself. The lists, which lead to it, say what they said.
func TestTheAdviceOnTheRunsOwnPage(t *testing.T) {
	const here = `Once the reason is gone, press "Check again": Reel merges it while its branch holds the commit Reel sent or made. Or merge it yourself, or close it.`
	const moved = `Press "Add them to the notes" on the page of the release.`
	const seeFirst = "See first whether it was merged. "
	for name, c := range map[string]struct {
		reason   string
		lowered  bool
		do, here string
	}{
		"checked again":     {reason: "a check failed", do: leftAgain, here: here},
		"may be merged":     {reason: "GitHub" + nodes.LeftStillMerging, do: seeFirst + leftAgain, here: seeFirst + here},
		"no check again":    {reason: "a check failed", lowered: true, do: leftAlone, here: leftAlone},
		"notes left behind": {reason: nodes.LeftMoved, do: moved, here: moved},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			run := f.sent("a", leftURL)
			f.leave(run, c.reason)
			if c.lowered {
				f.must(f.engine.SetReach(f.ctx, f.project, reach.PullRequest))
			}
			f.must(f.store.Read(f.ctx, func(tx nodes.Tx) error {
				r, err := tx.Run(run.ID)
				if err != nil {
					return err
				}
				p, err := nodes.PullOf(tx, r.ID)
				if err != nil {
					return err
				}
				left, err := acts.ReadLeft(tx, r, p)
				if err == nil && (left == nil || left.Do != c.do || left.Here != c.here) {
					t.Errorf("%+v", left)
				}
				return err
			}))
		})
	}
}

// Without stops Reel looks again by itself: nobody is waited for, and the page says when.
func TestReelSaysThatItLooksAgainByItself(t *testing.T) {
	f := newFixture(t)
	f.must(f.engine.SetReach(f.ctx, f.project, reach.Merge))
	f.must(f.engine.SetAutopilot(f.ctx, f.project, nodes.Free))
	run := f.sentAs("a", leftURL, nodes.AutopilotFree)
	read := func() (left *acts.Left) {
		f.must(f.store.Read(f.ctx, func(tx nodes.Tx) error {
			p, err := nodes.PullOf(tx, run.ID)
			if err != nil {
				return err
			}
			left, err = acts.ReadLeft(tx, run, p)
			return err
		}))
		return left
	}
	f.leave(run, nodes.LeftTooLate+"30 min")
	if _, there := f.leftOf(run); there {
		t.Error("the person is waited for")
	}
	if left := read(); !left.Looks || !strings.HasPrefix(left.Do, "Reel looks at it again by itself after ") ||
		!strings.HasPrefix(left.Here, "Reel looks at it again by itself after ") || strings.Contains(left.Here, "page of its run") {
		t.Errorf("%+v", left)
	}
}
