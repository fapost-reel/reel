package nodes_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/hooks"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/nodes/nodestest"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
)

// sentCommit is the commit that the ship of these tests says it pushed.
var sentCommit = strings.Repeat("0", 40)

// collision is the conflict as it is collected for a pull request a run of these tests sent.
func collision() artifacts.ConflictContent {
	return artifacts.ConflictContent{Branch: "b", Into: "main", Commit: sentCommit, Main: newBase, Parted: thirdBase,
		Number: 1, URL: "https://example.invalid/pull/1", Files: []artifacts.ConflictFile{{Path: "a.go", Kind: "content"}},
		// Edits that hold no word: what these tests are about is not what was lost.
		Both: []artifacts.BothChanged{{Path: "a.go", Task: lineEdit("(", "(("), Main: lineEdit("(", "()")}}}
}

// resolution is a change of the tree that answers for the collision.
func resolution(tree int) executors.Result {
	return changing(tree, "## Conflicts\n- a.go | its edit | the task's edit\n")
}

// finishes ends the stages of the newest run, whose changes leave the tree, until it stands still or has ended.
func (h *harness) finishes(tree int) {
	h.Helper()
	for range 20 {
		h.onward()
		r := h.last()
		if r.Status != nodes.RunRunning {
			return
		}
		stage, _ := r.Route.Stage(h.stage())
		switch stage.Output {
		case artifacts.Change:
			if h.resolving(r) {
				h.send(resolution(tree))
			} else {
				h.send(changing(tree, ""))
			}
		case artifacts.Review:
			h.send(clean())
		case artifacts.Verification:
			h.send(proved())
		default:
			if h.resolving(r) && stage.Output == artifacts.Knowledge {
				// What this stage writes holds the change it was given.
				res := resolution(tree)
				res.Kind = artifacts.Knowledge
				h.send(res)
				continue
			}
			h.done("")
		}
	}
	h.Fatal(h.walked())
}

func (h *harness) resolving(r nodes.Run) (is bool) {
	h.Helper()
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { is, err = nodes.Resolves(tx, r); return err }))
	return is
}

// waitingMerge is an autopilot run of the class whose pull request waits to be merged by Reel.
func waitingMerge(t *testing.T, mode nodes.Switch, class process.Class, shape ...func(*process.Process)) (*harness, nodes.Run) {
	t.Helper()
	h := newHarness(t, mode)
	h.must(h.engine.SetReach(h.ctx, h.project, reach.Merge))
	depth := process.Depth("")
	if class == process.T2 {
		depth = process.Lean
	}
	r := h.started(mode, class, depth, shape...)
	h.finishes(1)
	if got := h.run(r.ID); got.Status != nodes.RunCompleted {
		t.Fatalf("%s %s at %s", got.Status, got.Need, h.stage())
	}
	return h, h.run(r.ID)
}

// tryResolve takes up the conflict of the run as the leader does.
func (h *harness) tryResolve(run string, c artifacts.ConflictContent) (nodes.Run, error) {
	seen, err := h.engine.MayResolve(h.ctx, run)
	if err != nil {
		return nodes.Run{}, err
	}
	return h.engine.Resolve(h.ctx, seen, c, "/work/trees/resolving", nodes.Begun{Level: reach.Merge})
}

func (h *harness) resolveOf(run string) nodes.Run {
	h.Helper()
	next, err := h.tryResolve(run, collision())
	h.must(err)
	return next
}

// conflicted is a completed autopilot run whose request conflicts, and the run that resolves it.
func conflicted(t *testing.T, mode nodes.Switch, class process.Class, shape ...func(*process.Process)) (*harness, nodes.Run, nodes.Run) {
	t.Helper()
	h, old := waitingMerge(t, mode, class, shape...)
	return h, old, h.resolveOf(old.ID)
}

// records is how much of anything the runs of the task have.
func (h *harness) records() (n int) {
	h.Helper()
	return len(h.runsOf("a")) + len(h.events())
}

func TestAConflictBeginsARunThatResolvesIt(t *testing.T) {
	t.Parallel()
	for _, mode := range []nodes.Switch{nodes.Stops, nodes.Free} {
		h, old, next := conflicted(t, mode, process.T1)
		if next.Status != nodes.RunReady || next.Previous != old.ID || next.BaseCommit != newBase || next.Tree != "/work/trees/resolving" ||
			!next.OwnTree || next.Class != old.Class || next.Branch != old.Branch || next.Brief != old.Brief || next.Reach != reach.Merge || next.Mode != old.Mode {
			t.Errorf("%s: %+v", mode, next)
		}
		if got := h.run(old.ID); got.Status != nodes.RunCompleted {
			t.Errorf("%s: the old run is %s", mode, got.Status)
		}
		said := h.decisions(old.ID)
		if d := said[len(said)-1]; d.Kind != "conflict" || d.By != journal.Reel || d.Reason != sentCommit+" "+newBase {
			t.Errorf("%s: %+v", mode, d)
		}
		if got := h.pullOf(old.ID); !got.Ended || !got.Left || got.Unwatched {
			t.Errorf("%s: %+v", mode, got)
		}
		left := h.said(nodes.PullLeft)
		if len(left) != 1 || left[0].Reason != "it conflicts with its base branch in a.go: a run was started that resolves it" {
			t.Errorf("%s: %+v", mode, left)
		}
		if got := h.walked(); !slices.Equal(got, []string{"implement"}) {
			t.Errorf("%s: %v", mode, got)
		}
		wrote := h.node(next.ID)
		if got, want := h.reads(), []artifacts.Kind{artifacts.Brief, artifacts.Specification, artifacts.Conflict}; !slices.Equal(got, want) {
			t.Errorf("%s: the writer is given %v, want %v", mode, got, want)
		}
		if wrote.Status != nodes.NodePending || wrote.From == "" {
			t.Errorf("%s: %+v", mode, wrote)
		}
		// Row 13: after a crash here the run starts as any ready one, and nothing is taken up twice.
		before := h.records()
		if _, err := h.tryResolve(old.ID, collision()); !refused(err) || h.records() != before {
			t.Errorf("%s: a second time: %v", mode, err)
		}
	}
}

// Row 11: what changed while the tree was made is refused in the transaction that would write, and
// nothing is written. Only the limit says that it is used up.
func TestAResolutionIsRefused(t *testing.T) {
	t.Parallel()
	type made struct {
		h   *harness
		run nodes.Run
		c   artifacts.ConflictContent
		// begun is the level the tree was made for.
		begun nodes.Begun
	}
	for name, change := range map[string]func(*made){
		"the level is lowered":       func(m *made) { m.h.must(m.h.engine.SetReach(m.h.ctx, m.h.project, reach.PullRequest)) },
		"the level was another":      func(m *made) { m.begun.Level = reach.PullRequest },
		"the autopilot is off":       func(m *made) { m.h.must(m.h.engine.SetAutopilot(m.h.ctx, m.h.project, nodes.Off)) },
		"the autopilot is suspended": func(m *made) { m.h.suspend() },
		"the merge is held":          func(m *made) { m.h.must(m.h.engine.HoldMerge(m.h.ctx, m.run.ID, "wait")) },
		"the merge is left open":     func(m *made) { m.h.must(m.h.engine.Pull(m.h.ctx, m.run.ID, false, "a check failed")) },
		"the pull request is merged": func(m *made) { m.h.must(m.h.engine.Landed(m.h.ctx, m.run.ID, m.h.engine.Now())) },
		"the branch was brought up":  func(m *made) { m.h.updates(m.run.ID, "c1", "c2") },
		"a conversation is open":     func(m *made) { m.h.talking(m.run.ID) },
		// As an earlier Reel let it be while the pull request waits.
		"the task was given back": func(m *made) {
			m.h.must(m.h.store.Write(m.h.ctx, func(tx nodes.Tx) error {
				return tx.AppendDecision(nodes.Decision{Scope: journal.Scope{Project: m.h.project, Task: "a", Run: m.run.ID}, Kind: "return", Choice: "again"})
			}))
		},
		"the task has a later run":     func(m *made) { m.h.later(m.run) },
		"the project is disconnected":  func(m *made) { m.h.disconnected() },
		"the run has not completed":    func(m *made) { m.h.stands(m.run, func(r *nodes.Run) { r.Status = nodes.RunRunning }) },
		"the run is a release":         func(m *made) { m.h.stands(m.run, func(r *nodes.Run) { r.Release = true }) },
		"the route reads no repairs":   func(m *made) { m.h.stands(m.run, func(r *nodes.Run) { r.Route.ReReview = process.Stage{} }) },
		"the conflict is of no commit": func(m *made) { m.c.Commit = strings.Repeat("9", 40) },
	} {
		t.Run(name, func(t *testing.T) {
			h, r := waitingMerge(t, nodes.Free, process.T1)
			seen, err := h.engine.MayResolve(h.ctx, r.ID)
			h.must(err)
			m := &made{h: h, run: r, c: collision(), begun: nodes.Begun{Level: reach.Merge}}
			change(m)
			before := h.records()
			_, err = h.engine.Resolve(h.ctx, seen, m.c, "/work/trees/resolving", m.begun)
			if err == nil || errors.Is(err, nodes.ErrResolvedOften) {
				t.Errorf("%v", err)
			}
			if h.records() != before {
				t.Errorf("something was written: %+v", h.events()[before-len(h.runsOf("a")):])
			}
		})
	}
}

// byHand is a run started by hand whose pull request waits to be merged.
func byHand(t *testing.T) (*harness, nodes.Run) {
	t.Helper()
	h, r := waitingMerge(t, nodes.Free, process.T1)
	return h, h.stands(r, func(r *nodes.Run) { r.Mode = nodes.Manual })
}

// The conflict of a run started by hand is taken up whatever the autopilot does. The run that resolves
// it is the person's too: it runs at once, in a tree of Reel's own, and takes no place of the autopilot,
// also while all are taken.
func TestAConflictOfAManualRunIsTakenUpWhateverTheAutopilotDoes(t *testing.T) {
	t.Parallel()
	for name, set := range map[string]func(*harness){
		"off":       func(h *harness) { h.must(h.engine.SetAutopilot(h.ctx, h.project, nodes.Off)) },
		"suspended": func(h *harness) { h.suspend() },
		"every place taken": func(h *harness) {
			h.must(h.engine.CreateTask(h.ctx, h.project, nodes.NewTask{ID: "b", Title: "Another", Goal: "It changes.", Class: process.T1}))
			busy := h.runsOf("a")[0]
			busy.ID, busy.Task, busy.Mode, busy.Status = "busy", "b", nodes.AutopilotFree, nodes.RunRunning
			h.must(h.store.Write(h.ctx, func(tx nodes.Tx) error { return tx.InsertRun(busy) }))
		},
	} {
		h, r := byHand(t)
		set(h)
		places := func() (n int) {
			h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { n, err = nodes.PlacesTaken(tx, h.project); return err }))
			return n
		}
		before := places()
		next, err := h.tryResolve(r.ID, collision())
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if next.Status != nodes.RunRunning || next.Mode != nodes.Manual || !next.OwnTree || next.InCheckout() || places() != before {
			t.Errorf("%s: %+v, places %d then %d", name, next, before, places())
		}
	}
}

// The yes to sending covers the resolution at the level merge alone: a level lowered in the middle has
// it shown first.
func TestAManualResolutionIsShownOnlyUnderALoweredLevel(t *testing.T) {
	t.Parallel()
	for level, shown := range map[reach.Level]bool{reach.Merge: false, reach.PullRequest: true, reach.Ask: true} {
		h, r := byHand(t)
		next := h.resolveOf(r.ID)
		h.send(resolution(2))
		h.send(clean())
		h.send(proved())
		h.done("")
		h.must(h.engine.SetReach(h.ctx, h.project, level))
		_, _, held, err := h.engine.ClaimShip(h.ctx, h.node(next.ID).ID, nodes.Previewed{})
		h.must(err)
		got := h.run(next.ID)
		if held != shown || shown && got.Need != nodes.NeedSend {
			t.Errorf("%s: held %v, %s %s %q", level, held, got.Status, got.Need, got.Reason)
		}
	}
}

// A no to the project refuses the start and pauses a run that is under way.
func TestANoHoldsAManualResolution(t *testing.T) {
	t.Parallel()
	h, r := byHand(t)
	seen, err := h.engine.MayResolve(h.ctx, r.ID)
	h.must(err)
	h.must(h.engine.SetTrust(h.ctx, h.project, "", false))
	if _, err := h.engine.Resolve(h.ctx, seen, collision(), "/work/trees/resolving", nodes.Begun{Level: reach.Merge}); err == nil || len(h.runsOf("a")) != 1 {
		t.Errorf("it began after the no: %v", err)
	}

	h, r = byHand(t)
	next := h.resolveOf(r.ID)
	attempt := h.claim(next.ID)
	h.must(h.engine.SetTrust(h.ctx, h.project, "", false))
	h.must(h.engine.Finish(h.ctx, attempt.ID, resolution(2)))
	_, _ = h.engine.Claim(h.ctx, h.node(next.ID).ID)
	if got := h.run(next.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedPaused {
		t.Errorf("%s %s", got.Status, got.Need)
	}
}

// A cancelled resolution of a run by hand leaves the pull request to the run before it.
func TestACancelledManualResolutionLeavesTheRunBefore(t *testing.T) {
	t.Parallel()
	h, r := byHand(t)
	next := h.resolveOf(r.ID)
	h.must(h.engine.Cancel(h.ctx, next.ID, "no"))
	var last nodes.Run
	runs := h.runsOf("a")
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { last, err = nodes.LastCounted(tx, runs); return err }))
	if got := h.leftOf(r.ID); h.run(next.ID).Status != nodes.RunCancelled || last.ID != r.ID || !got.Waits || h.pullOf(r.ID).Unwatched {
		t.Errorf("%s, last %s, %+v", h.run(next.ID).Status, last.ID, got)
	}
}

// The message about the merge of a resolution names the conflict.
func TestTheQuestionAboutAResolutionNamesTheConflict(t *testing.T) {
	t.Parallel()
	h, r := byHand(t)
	next := h.resolveOf(r.ID)
	h.finishes(2)
	h.must(h.engine.AskMerge(h.ctx, next.ID, "c1"))
	got := h.heard(nodes.ChannelMac)
	if len(got) == 0 || !strings.Contains(got[len(got)-1], "after a conflict with the default branch was resolved") {
		t.Errorf("%q", got)
	}
}

// The yes to sending a small fix that resolves a conflict names no merge: the question that tells of the
// conflict follows.
func TestAResolvingSmallFixNamesNoMergeWithItsYes(t *testing.T) {
	t.Parallel()
	h, r := waitingMerge(t, nodes.Free, process.T0)
	r = h.stands(r, func(r *nodes.Run) { r.Mode, r.Fix = nodes.Manual, true })
	next := h.resolveOf(r.ID)
	h.finishes(2)
	h.wrote(next, "checks.ran", "all")
	if merges, err := h.engine.MergesOnYes(h.ctx, next.ID); err != nil || merges {
		t.Errorf("merges %v, %v", merges, err)
	}
}

// failing is a store whose writes fail where the first node of a run would be added.
type failing struct{ nodes.Store }

type failingTx struct{ nodes.Tx }

var errFull = errors.New("the disk is full")

func (failingTx) InsertNode(nodes.Node) error { return errFull }

func (s failing) Write(ctx context.Context, fn func(nodes.Tx) error) error {
	return s.Store.Write(ctx, func(tx nodes.Tx) error { return fn(failingTx{tx}) })
}

// Row 12: it is one transaction.
func TestAResolutionThatCannotBeWrittenLeavesNothing(t *testing.T) {
	t.Parallel()
	h, r := waitingMerge(t, nodes.Free, process.T1)
	before := h.records()
	h.engine.Store = failing{h.store}
	if _, err := h.tryResolve(r.ID, collision()); !errors.Is(err, errFull) {
		t.Fatal(err)
	}
	if h.records() != before || h.pullOf(r.ID).Ended {
		t.Errorf("%d records, %d before", h.records(), before)
	}
}

// Rows 18 and 27: whatever the class, the resolution is read in its own run, its reader and its ship
// are given the conflict, and what is sent makes the request its own.
func TestAResolutionIsReadAndTakesThePullRequestOver(t *testing.T) {
	t.Parallel()
	for _, class := range []process.Class{process.T0, process.T1, process.T2} {
		h, old, next := conflicted(t, nodes.Free, class)
		h.onward()
		h.send(resolution(2))
		h.goTo(process.ReReview)
		if got := h.given(artifacts.Conflict); len(got) != 1 {
			t.Errorf("%s: the reader is given %d conflicts", class, len(got))
		}
		if got := h.given(artifacts.Change); len(got) != 1 {
			t.Errorf("%s: the reader is given %d changes", class, len(got))
		}
		h.send(clean())
		h.goTo("verify")
		h.send(proved())
		h.goTo("consolidate")
		h.done("")
		h.goTo("ship")
		if got := h.given(artifacts.Conflict); len(got) != 1 {
			t.Errorf("%s: ship is given %d conflicts", class, len(got))
		}
		h.done("")
		if got := h.run(next.ID); got.Status != nodes.RunCompleted {
			t.Fatalf("%s: %s at %s", class, got.Status, h.stage())
		}
		// The end of the old watch comes before the request is said to be opened anew.
		unwatched, opened := h.said(nodes.PullUnwatched), h.said(nodes.PullOpened)
		if len(unwatched) != 1 || unwatched[0].Run != old.ID || unwatched[0].Reason != "its work goes on in the next run" ||
			len(opened) != 2 || opened[1].Run != next.ID || opened[1].Seq < unwatched[0].Seq {
			t.Errorf("%s: %+v then %+v", class, unwatched, opened)
		}
		// Row 35: a look at the old run that ends late records nothing.
		before := h.records()
		h.must(h.engine.Landed(h.ctx, old.ID, h.engine.Now()))
		h.must(h.engine.Unwatch(h.ctx, old.ID, "it was closed"))
		if h.records() != before {
			t.Errorf("%s: a late look wrote %+v", class, h.events()[before-len(h.runsOf("a")):])
		}
		h.must(h.engine.Landed(h.ctx, next.ID, h.engine.Now()))
		if merged := h.said(nodes.PullMerged); len(merged) != 1 || merged[0].Run != next.ID {
			t.Errorf("%s: %+v", class, merged)
		}
	}
}

// Rows 18 and 19: a repair of a P1 or of a red check is read again, and the writer keeps the conflict.
func TestARepairOfAResolutionIsReadAgain(t *testing.T) {
	t.Parallel()
	for name, sendBack := range map[string]func(*harness){
		"a P1": func(h *harness) { h.send(reviewed([]string{"P1 | a.go:1 | an edit is lost"})) },
		"a red check": func(h *harness) {
			h.send(clean())
			h.goTo("verify")
			h.send(ownRed())
		},
	} {
		t.Run(name, func(t *testing.T) {
			h, _, _ := conflicted(t, nodes.Free, process.T1)
			h.onward()
			h.send(resolution(2))
			h.goTo(process.ReReview)
			sendBack(h)
			h.onward()
			h.goTo("implement")
			if got := h.given(artifacts.Conflict); len(got) != 1 {
				t.Errorf("the repair is given %d conflicts", len(got))
			}
			h.send(resolution(3))
			h.goTo(process.ReReview)
			if got := h.given(artifacts.Conflict); len(got) != 1 {
				t.Errorf("the reader of the repair is given %d conflicts", len(got))
			}
		})
	}
}

// The readiness lock: a resolution that nobody read in its run is sent to be read, in T0 and T1 too.
func TestAnUnreadResolutionIsNotReady(t *testing.T) {
	t.Parallel()
	h, _, next := conflicted(t, nodes.Free, process.T1)
	h.onward()
	h.send(resolution(2))
	h.goTo(process.ReReview)
	// Past the reader without a review, as a record that was lost would leave it.
	h.must(h.store.Write(h.ctx, func(tx nodes.Tx) error {
		list, err := tx.Nodes(next.ID)
		n := list[len(list)-1]
		n.Status, n.Stage = nodes.NodeCompleted, "verify"
		if err == nil {
			err = tx.UpdateNode(n)
		}
		if err == nil {
			n.ID, n.Status = "again", nodes.NodePending
			err = tx.InsertNode(n)
		}
		return err
	}))
	h.send(proved())
	if got := h.last(); got.Status != nodes.RunWaiting || !strings.Contains(got.Reason, "was not reviewed") {
		t.Errorf("%s %s %q at %s", got.Status, got.Need, got.Reason, h.stage())
	}
}

// Row 15: a report that does not answer for each file, or holds a marker, is a failed attempt.
func TestAReportThatResolvesNothingIsRefused(t *testing.T) {
	t.Parallel()
	marker := resolution(2)
	marker.Artifact, _ = artifacts.EncodeChange(artifacts.ChangeContent{Summary: "report\n## Conflicts\n- a.go | x | y\n",
		Base: sentCommit, Tree: sentCommit, Patch: "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1 +1 @@\n+<<<<<<< " + sentCommit + "\n"})
	for name, c := range map[string]struct {
		res executors.Result
		why string
	}{
		"no section": {changing(2, ""), "no section"},
		"a marker":   {marker, "conflict marker"},
	} {
		t.Run(name, func(t *testing.T) {
			h, _, next := conflicted(t, nodes.Free, process.T1)
			h.onward()
			node := h.node(next.ID)
			h.send(c.res)
			tried := h.attemptsOf(node.ID)
			if len(tried) != 1 || tried[0].Failure.Kind != executors.Validation || !strings.Contains(tried[0].Failure.Message, c.why) {
				t.Fatalf("%+v", tried)
			}
			if got := h.node(next.ID); got.ID != node.ID || got.Status != nodes.NodeRunning {
				t.Errorf("%+v", got)
			}
		})
	}
}

// Row 17: a class is not raised by another run, which would lose the request.
func TestAResolvingRunIsOfTheClassItWas(t *testing.T) {
	t.Parallel()
	for _, mode := range []nodes.Switch{nodes.Stops, nodes.Free} {
		h, _, next := conflicted(t, mode, process.T1)
		h.onward()
		res := resolution(2)
		res.Artifact, _ = artifacts.EncodeChange(artifacts.ChangeContent{Base: sentCommit, Tree: sentCommit, Patch: "p",
			Summary: "---\nclass: T2\nclass_reason: it crosses two components\n---\n## Conflicts\n- a.go | x | y\n"})
		h.send(res)
		got := h.run(next.ID)
		if got.Status != nodes.RunWaiting || got.Need != nodes.NeedClass || len(h.runsOf("a")) != 2 {
			t.Fatalf("%s: %s %s, %d runs", mode, got.Status, got.Need, len(h.runsOf("a")))
		}
		if err := h.engine.ConfirmClass(h.ctx, next.ID, true); !refused(err) || !strings.Contains(err.Error(), "Check again") || len(h.runsOf("a")) != 2 {
			t.Errorf("%s: %v", mode, err)
		}
		h.must(h.engine.ConfirmClass(h.ctx, next.ID, false))
		h.onward()
		h.goTo(process.ReReview)
	}
}

// Row 31, and rows 22 and 23: two resolutions, then a person; their "Check again" counts anew.
func TestAConflictIsResolvedTwice(t *testing.T) {
	t.Parallel()
	h, first, second := conflicted(t, nodes.Free, process.T1)
	h.finishes(2)
	third := h.resolveOf(second.ID)
	// Row 30: the conflict of the resolution before does not go along.
	if got := h.given(artifacts.Conflict); len(got) != 1 {
		t.Errorf("%d conflicts", len(got))
	}
	h.finishes(3)
	before := h.records()
	if _, err := h.tryResolve(third.ID, collision()); !errors.Is(err, nodes.ErrResolvedOften) || !refused(err) || h.records() != before {
		t.Fatalf("a third: %v", err)
	}
	// Every run before the last one is handed over.
	if got := h.said(nodes.PullUnwatched); len(got) != 2 || got[0].Run != first.ID || got[1].Run != second.ID {
		t.Errorf("%+v", got)
	}
	h.must(h.engine.Pull(h.ctx, third.ID, false, nodes.LeftResolvedOften([]string{"a.go", "b.go", "c.go", "d.go"})))
	if got := h.said(nodes.PullLeft); got[len(got)-1].Reason != "it conflicts with its base branch again in a.go, b.go, c.go (and 1 more), after 2 resolutions" {
		t.Errorf("%q", got[len(got)-1].Reason)
	}
	h.must(h.engine.CheckAgain(h.ctx, third.ID, h.pullOf(third.ID).End))
	h.resolveOf(third.ID)
}

// A commit that only joins the branch with its base answers no review of the team.
func TestAResolutionIsNoAnswerToAReview(t *testing.T) {
	t.Parallel()
	h, old := waitingMerge(t, nodes.Free, process.T1)
	joined := func(run string) []string {
		got, err := h.engine.JoinedCommits(h.ctx, run)
		h.must(err)
		return got
	}
	h.must(h.engine.UpdatePull(h.ctx, old.ID, sentCommit, "u1", "m1", false))
	if got := joined(old.ID); !slices.Equal(got, []string{"u1"}) {
		t.Errorf("before: %q", got)
	}
	next := h.resolveOf(old.ID)
	h.finishes(2)
	if got := joined(next.ID); !slices.Equal(got, []string{sentCommit, "u1"}) {
		t.Errorf("after: %q", got)
	}
}

// Rows 22, 23 and 39: a resolution that ended with nothing sent leaves the request to the run before,
// which is looked at again as it was.
func TestAResolutionThatSentNothingLeavesTheRunBefore(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		end  func(*harness, nodes.Run)
		want nodes.RunStatus
	}{
		"cancelled": {func(h *harness, r nodes.Run) { h.must(h.engine.Cancel(h.ctx, r.ID, "no")) }, nodes.RunCancelled},
		"failed": {func(h *harness, r nodes.Run) {
			h.onward()
			h.send(changing(2, ""))
			h.send(changing(2, ""))
		}, nodes.RunFailed},
	} {
		t.Run(name, func(t *testing.T) {
			h, old, next := conflicted(t, nodes.Free, process.T1)
			if got := h.leftOf(old.ID); got.Waits {
				t.Errorf("a person is waited for while it is resolved: %+v", got)
			}
			if err := h.engine.CheckAgain(h.ctx, old.ID, h.pullOf(old.ID).End); !refused(err) {
				t.Errorf("while it is resolved: %v", err)
			}
			c.end(h, next)
			if got := h.run(next.ID); got.Status != c.want {
				t.Fatalf("%s at %s", got.Status, h.stage())
			}
			if got := h.leftOf(old.ID); !got.Waits || h.pullOf(old.ID).Unwatched {
				t.Errorf("%+v", got)
			}
			h.must(h.engine.CheckAgain(h.ctx, old.ID, h.pullOf(old.ID).End))
			third := h.resolveOf(old.ID)
			if third.Previous != old.ID {
				t.Errorf("%+v", third)
			}
		})
	}
}

// Rows 32 to 34: merged or closed by hand while it is resolved, the resolution is cancelled and the
// request stays the old run's.
func TestAPullRequestEndedByHandCancelsItsResolution(t *testing.T) {
	t.Parallel()
	for name, reach := range map[string]func(*harness, nodes.Run){
		"ready":   func(*harness, nodes.Run) {},
		"running": func(h *harness, r nodes.Run) { h.onward(); h.claim(r.ID) },
		"waiting": func(h *harness, r nodes.Run) { h.onward(); h.send(ask) },
	} {
		for end, look := range map[string]func(*harness, string){
			"merged": func(h *harness, run string) { h.must(h.engine.Landed(h.ctx, run, h.engine.Now())) },
			"closed": func(h *harness, run string) { h.must(h.engine.Unwatch(h.ctx, run, "it was closed")) },
		} {
			t.Run(name+", "+end, func(t *testing.T) {
				h, old, next := conflicted(t, nodes.Stops, process.T1)
				reach(h, next)
				look(h, old.ID)
				asked := h.decisions(next.ID)
				if len(asked) == 0 || asked[len(asked)-1].Kind != "cancel" || asked[len(asked)-1].By != journal.Reel {
					t.Fatalf("%+v", asked)
				}
				got := h.run(next.ID)
				if name == "running" {
					// An active attempt is the leader's to stop.
					if got.Status != nodes.RunRunning {
						t.Errorf("%s", got.Status)
					}
				} else if got.Status != nodes.RunCancelled {
					t.Errorf("%s", got.Status)
				}
				if merged := h.said(nodes.PullMerged); end == "merged" && (len(merged) != 1 || merged[0].Run != old.ID) {
					t.Errorf("%+v", merged)
				}
			})
		}
	}
}

// Row 29: a cancel that came too late to stop ship closes the run, which takes over nothing.
func TestACancelledResolutionThatWasSentTakesNothingOver(t *testing.T) {
	t.Parallel()
	h, old, next := conflicted(t, nodes.Free, process.T1)
	h.onward()
	h.send(resolution(2))
	h.send(clean())
	h.send(proved())
	h.done("")
	h.goTo("ship")
	a := h.claim(next.ID)
	h.must(h.engine.Cancel(h.ctx, next.ID, "no"))
	h.must(h.engine.Finish(h.ctx, a.ID, output(artifacts.PullRequest)))
	if got := h.run(next.ID); got.Status != nodes.RunCancelled {
		t.Fatalf("%s", got.Status)
	}
	if p := h.pullOf(old.ID); p.Unwatched || len(h.said(nodes.PullUnwatched)) != 0 {
		t.Errorf("%+v", p)
	}
}

// Row 24: below the pull request nothing of a resolution is sent, and raised again it is.
func TestAResolutionIsNotSentBelowThePullRequest(t *testing.T) {
	t.Parallel()
	for _, level := range []reach.Level{reach.Commit, reach.Branch, reach.PullRequest} {
		h, _, next := conflicted(t, nodes.Free, process.T1)
		h.onward()
		h.send(resolution(2))
		h.send(clean())
		h.send(proved())
		h.done("")
		h.must(h.engine.SetReach(h.ctx, h.project, level))
		_, sent, held, err := h.engine.ClaimShip(h.ctx, h.node(next.ID).ID, nodes.Previewed{})
		h.must(err)
		if level == reach.PullRequest {
			// It goes to the request, and a person merges it.
			if held || sent.To != level || h.pullOf(next.ID).Ended != true {
				t.Errorf("%s: held %v, %+v", level, held, h.pullOf(next.ID))
			}
			continue
		}
		got := h.run(next.ID)
		if !held || got.Status != nodes.RunWaiting || got.Need != nodes.NeedVerification || !strings.Contains(got.Reason, "not sent") || h.pullOf(next.ID).Ended {
			t.Fatalf("%s: held %v, %s %s %q", level, held, got.Status, got.Need, got.Reason)
		}
		h.must(h.engine.SetReach(h.ctx, h.project, reach.Merge))
		h.must(h.engine.Repeat(h.ctx, next.ID))
		h.finishes(3)
		if got := h.run(next.ID); got.Status != nodes.RunCompleted || h.pullOf(next.ID).Ended {
			t.Errorf("%s: %s", level, got.Status)
		}
	}
}

// Row 37: the pause that a person had lifted with "Check again" does not stop the resolution.
func TestAResolutionIsNotBornPaused(t *testing.T) {
	t.Parallel()
	h, r := waitingMerge(t, nodes.Free, process.T1)
	h.must(h.store.Write(h.ctx, func(tx nodes.Tx) error {
		return tx.AppendDecision(nodes.Decision{Scope: journal.Scope{Project: r.Project, Task: r.Task, Run: r.ID}, Kind: "pause", Choice: "pause", By: journal.Person})
	}))
	next := h.resolveOf(r.ID)
	h.onward()
	h.send(resolution(2))
	if got := h.run(next.ID); got.Status != nodes.RunRunning {
		t.Errorf("%s %s", got.Status, got.Need)
	}
}

// Row 27: what waits outside for the old run ends with no next stage, and the new one waits anew. The
// request is not opened twice for a script.
func TestAResolutionEndsTheOutsideWaitsOfTheRunBefore(t *testing.T) {
	t.Parallel()
	outside := func(p *process.Process) {
		for class, route := range p.Routes {
			route.External = []external.Stage{{Name: "team-review", Signal: external.Person}, {Name: "qa", Signal: external.Person}}
			p.Routes[class] = route
		}
	}
	h, old, next := conflicted(t, nodes.Free, process.T1, outside)
	h.must(h.engine.AllowScripts(h.ctx, h.project, "d1"))
	h.finishes(2)
	if w := h.waits(old.ID); w[0].Open() || w[1].Seq != 0 {
		t.Errorf("the old run: %+v", w)
	}
	if w := h.waits(next.ID); !w[0].Open() {
		t.Errorf("the new run: %+v", w)
	}
	// A merge counts for a script, an opening of the resolution does not.
	list, err := h.engine.UnplannedScripts(h.ctx)
	h.must(err)
	for _, m := range list {
		if m.Run == next.ID {
			t.Errorf("planned %+v", m)
		}
	}
	// Asked to plan one all the same, it writes none.
	h.must(h.engine.PlanScripts(h.ctx, next.ID, nodes.ScriptPlan{Moment: hooks.Opened, Digest: "d1", Commit: sentCommit,
		Scripts: []nodes.ScriptEntry{{Run: "opened.sh"}}}))
	if got := h.saidOf(next.ID, nodes.ScriptPlanned); len(got) != 0 {
		t.Errorf("planned %q", got)
	}
}

// Rows 32 and 34, the task: it is closed once what was merged is the only word left of it.
func TestTheTaskOfAResolvedConflictIsClosed(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		then func(h *harness, old, next nodes.Run)
		// by says whether the old run's merge or the new one's closes the task.
		old bool
	}{
		"merged by hand while it waits": {func(h *harness, old, next nodes.Run) { h.must(h.engine.Landed(h.ctx, old.ID, h.engine.Now())) }, true},
		"merged by hand after it failed": {func(h *harness, old, next nodes.Run) {
			h.onward()
			h.send(changing(2, ""))
			h.send(changing(2, ""))
			h.must(h.engine.Landed(h.ctx, old.ID, h.engine.Now()))
		}, true},
		"sent and merged": {func(h *harness, old, next nodes.Run) {
			h.finishes(2)
			h.merged(next.ID)
		}, false},
	} {
		for _, mode := range []nodes.Switch{nodes.Free, nodes.Off} {
			t.Run(name+" "+string(mode), func(t *testing.T) {
				h, old, next := conflicted(t, mode, process.T1)
				c.then(h, old, next)
				h.closing()
				want := next.ID
				if c.old {
					want = old.ID
				}
				closed := h.said(nodes.TaskClosed)
				if h.files["a"].Status != "consolidated" || len(closed) != 1 || closed[0].Run != want {
					t.Errorf("%s, %+v, left %+v", h.files["a"].Status, closed, h.said(nodes.TaskLeftOpen))
				}
			})
		}
	}
}

// A reviewed task whose resolution failed after its reading is closed on the run that was merged: the
// receipt of that run is not lost with the failure.
func TestAReviewedTaskIsClosedAfterAFailedResolution(t *testing.T) {
	t.Parallel()
	for _, mode := range []nodes.Switch{nodes.Free, nodes.Off} {
		t.Run(string(mode), func(t *testing.T) {
			h, f := mirrored(t, mode)
			h.must(h.engine.SetReach(h.ctx, h.project, reach.Merge))
			h.started(mode, process.T2, process.Lean)
			h.finishes(1)
			old := h.last()
			next := h.resolveOf(old.ID)
			h.onward()
			h.send(resolution(2))
			h.send(clean())
			h.goTo("verify")
			h.must(h.engine.Cancel(h.ctx, next.ID, "no"))
			h.must(h.engine.Landed(h.ctx, old.ID, h.engine.Now()))
			h.closing()
			if closed := h.said(nodes.TaskClosed); len(closed) != 1 || closed[0].Run != old.ID {
				t.Errorf("%+v, left %+v, receipt %q", closed, h.said(nodes.TaskLeftOpen), f.receipt())
			}
		})
	}
}

// Rows 32 and 33: merged by hand while its resolution still runs, the task is left for a later turn.
func TestATaskIsNotClosedWhileItsResolutionRuns(t *testing.T) {
	t.Parallel()
	for _, mode := range []nodes.Switch{nodes.Free, nodes.Off} {
		t.Run(string(mode), func(t *testing.T) {
			h, old, next := conflicted(t, mode, process.T1)
			h.onward()
			a := h.claim(next.ID)
			h.must(h.engine.Landed(h.ctx, old.ID, h.engine.Now()))
			before := h.records()
			h.closing()
			if h.records() != before || h.files["a"].Status == "consolidated" {
				t.Fatalf("%s, %+v", h.files["a"].Status, h.said(nodes.TaskLeftOpen))
			}
			h.must(h.engine.Finish(h.ctx, a.ID, failure(executors.Cancelled)))
			h.closing()
			if h.run(next.ID).Status != nodes.RunCancelled || h.files["a"].Status != "consolidated" {
				t.Errorf("%s %s", h.run(next.ID).Status, h.files["a"].Status)
			}
		})
	}
}

// Rows 9 and 22, the task's file: "ready" stands while a resolution may still be merged, and is taken
// back when none will be.
func TestTheReadyTaskOfAConflictIsTakenBackWhenNothingWillBeMerged(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		then func(h *harness, old, next nodes.Run)
		want string
	}{
		"resolving": {func(*harness, nodes.Run, nodes.Run) {}, "ready"},
		"sent":      {func(h *harness, _, _ nodes.Run) { h.finishes(2) }, "ready"},
		"cancelled": {func(h *harness, _, next nodes.Run) { h.must(h.engine.Cancel(h.ctx, next.ID, "no")) }, "active"},
		"sent and left": {func(h *harness, _, next nodes.Run) {
			h.finishes(2)
			h.must(h.engine.Pull(h.ctx, next.ID, false, "a check failed"))
		}, "active"},
	} {
		t.Run(name, func(t *testing.T) {
			h, old, next := conflicted(t, nodes.Free, process.T1)
			c.then(h, old, next)
			h.reopening()
			if h.files["a"].Status != c.want || len(h.said("task.not_ready")) != 0 {
				t.Errorf("%s, want %s; %+v", h.files["a"].Status, c.want, h.said("task.not_ready"))
			}
			for _, e := range h.said("task.reopened") {
				if e.Reason != "" || e.Run != old.ID {
					t.Errorf("%+v", e)
				}
			}
		})
	}
}

// What a person accepted of the change before is not accepted of the resolution. A document they left out
// stays out, and a test explained as not seen red stays explained.
func TestWhatGoesAlongWithAResolution(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Free)
	h.must(h.engine.SetReach(h.ctx, h.project, reach.Merge))
	old := h.started(nodes.Free, process.T2, process.Lean)
	h.until("implement")
	h.send(changing(1, "## Tests not seen red first\n- a_test.go | it was there\n- b_test.go | old words\n"))
	h.finishes(1)
	h.must(h.store.Write(h.ctx, func(tx nodes.Tx) error {
		return tx.AppendDecision(nodes.Decision{Scope: journal.Scope{Project: old.Project, Task: old.Task, Run: old.ID}, Kind: "criterion",
			Choice: "the look", Reason: "artifact words", By: journal.Person})
	}))
	told := h.latest(old.ID, "analyze").Output
	h.must(h.store.Write(h.ctx, func(tx nodes.Tx) error {
		return tx.AppendDecision(nodes.Decision{Scope: journal.Scope{Project: old.Project, Task: old.Task, Run: old.ID}, Kind: "leave_out",
			Choice: ".ai/knowledge/a.md", Reason: told, By: journal.Person})
	}))
	next := h.resolveOf(old.ID)
	h.onward()
	if notes, err := h.engine.Notes(h.ctx, next.ID); err != nil || !slices.Contains(notes, "Left out by the person, so not in this work: .ai/knowledge/a.md.") {
		t.Errorf("left out: %q %v", notes, err)
	}
	h.send(changing(2, "## Conflicts\n- a.go | x | y\n## Tests not seen red first\n- b_test.go | new words\n"))
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) error {
		presses, err := nodes.AcceptedOf(tx, next)
		if len(presses) != 0 {
			t.Errorf("accepted: %+v", presses)
		}
		return err
	}))
	got := h.evidenceOf(next.ID)
	want := []artifacts.Skip{{Path: "b_test.go", Reason: "new words"}, {Path: "a_test.go", Reason: "it was there"}}
	if !slices.Equal(got.Skips, want) {
		t.Errorf("%+v", got.Skips)
	}
}

// A run that resolves is not continued on a newer commit: the conflict names the one it stands on.
func TestAResolvingRunIsNotContinued(t *testing.T) {
	t.Parallel()
	h, _, next := conflicted(t, nodes.Stops, process.T1)
	h.onward()
	h.send(resolution(2))
	h.send(clean())
	h.send(redElsewhere())
	if _, err := h.engine.MayContinue(h.ctx, next.ID); !refused(err) || !strings.Contains(err.Error(), "resolves a conflict") {
		t.Errorf("%v at %s", err, h.stage())
	}
}

// The failure of a resolution is its own: the run before it did its work.
func TestAFailedResolutionCounts(t *testing.T) {
	t.Parallel()
	h, old, _ := conflicted(t, nodes.Free, process.T1)
	h.must(h.store.Write(h.ctx, func(tx nodes.Tx) error {
		return tx.AppendEvent(journal.Event{Scope: journal.Scope{Project: old.Project, Task: old.Task, Run: old.ID}, Type: "run.failure_counted",
			Actor: journal.Reel, OccurredAt: h.engine.Now(), RecordedAt: h.engine.Now()})
	}))
	h.onward()
	h.send(changing(2, ""))
	h.send(changing(2, ""))
	if got := h.projectNow().Failures; got != 1 {
		t.Errorf("%d failures", got)
	}
}

// A failed resolution is no later run for the tasks that wait, the roadmap and the board.
func TestAFailedResolutionReleasesWhatTheMergeReleases(t *testing.T) {
	t.Parallel()
	h, old, next := conflicted(t, nodes.Free, process.T1)
	h.must(h.engine.Cancel(h.ctx, next.ID, "no"))
	h.must(h.engine.Landed(h.ctx, old.ID, h.engine.Now()))
	if _, got := h.lines("## Phase 1\n- [ ] `a` — A\n", nil); !slices.Equal(got, []string{`A wave -1 "" run "" done true`}) {
		t.Errorf("the roadmap says %q", got)
	}
	files := &nodestest.Tasks{}
	h.engine.Tasks = files
	filedAll(h, files, "b")
	files.Alter(func(_ string, q *nodes.Queue) {
		q.Items[0].Waits = []nodes.Dependency{{Ref: "task:b", On: "task:a", State: nodes.DepNotStarted}}
		q.Items[0].Hold, q.Items[0].Why = nodes.Waiting(q.Items[0].Waits)
	})
	queue, err := h.engine.Queue(h.ctx, h.project)
	h.must(err)
	if got := queue.Items[0]; got.Hold != "" {
		t.Errorf("b is held by %q: %+v", got.Hold, got.Waits)
	}
}

func (h *harness) leftOf(run string) (left nodes.LeftPull) {
	h.Helper()
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) error {
		r, err := tx.Run(run)
		if err != nil {
			return err
		}
		p, err := nodes.PullOf(tx, run)
		if err != nil {
			return err
		}
		var ok bool
		left, ok, err = nodes.LeftPullOf(tx, r, p)
		if !ok {
			h.Errorf("%s is no pull request left open: %+v", run, p)
		}
		return err
	}))
	return left
}

// suspend stops the autopilot of the project, as a failure of access does.
func (h *harness) suspend() {
	h.Helper()
	h.must(h.store.Write(h.ctx, func(tx nodes.Tx) error {
		p, err := tx.Project(h.project)
		if err != nil {
			return err
		}
		p.Suspended = "no access"
		return tx.UpdateProject(p)
	}))
}

// updates records two updates of the branch, so that the commit sent is none it may hold.
func (h *harness) updates(run, first, second string) {
	h.Helper()
	h.must(h.engine.UpdatePull(h.ctx, run, sentCommit, first, "m1", false))
	h.must(h.engine.UpdatePull(h.ctx, run, first, second, "m2", false))
}

// talking leaves a draft of a conversation about the run.
func (h *harness) talking(run string) {
	h.Helper()
	h.must(h.store.Write(h.ctx, func(tx nodes.Tx) error {
		r, err := tx.Run(run)
		if err != nil {
			return err
		}
		return tx.AppendEvent(journal.Event{Scope: journal.Scope{Project: r.Project, Task: r.Task, Run: r.ID}, Type: "talk.drafted",
			Actor: journal.Person, Reason: "x d", OccurredAt: h.engine.Now(), RecordedAt: h.engine.Now()})
	}))
}

// later adds a run of the task after r.
func (h *harness) later(r nodes.Run) {
	h.Helper()
	h.must(h.store.Write(h.ctx, func(tx nodes.Tx) error {
		r.ID, r.Previous = "later", ""
		return tx.InsertRun(r)
	}))
}

// disconnected takes the project out of Reel, past the rule that holds it while a request waits.
func (h *harness) disconnected() {
	h.Helper()
	h.must(h.store.Write(h.ctx, func(tx nodes.Tx) error {
		p, err := tx.Project(h.project)
		if err != nil {
			return err
		}
		p.Disconnected = true
		return tx.UpdateProject(p)
	}))
}

// A look that Reel takes by itself begins no new count of resolutions: only a person's press does.
func TestOnlyAPersonsCheckAgainCountsResolutionsAnew(t *testing.T) {
	for actor, want := range map[journal.Actor]int{journal.Person: 0, journal.Autopilot: 1} {
		h := newHarness(t, nodes.Free)
		r := h.auto("a")
		h.must(h.store.Write(h.ctx, func(tx nodes.Tx) error {
			for _, e := range []journal.Event{{Type: "decision.conflict", Actor: journal.Reel}, {Type: nodes.PullAgain, Actor: actor}} {
				e.Scope = journal.Scope{Project: h.project, Task: r.Task, Run: r.ID}
				if err := tx.AppendEvent(e); err != nil {
					return err
				}
			}
			return nil
		}))
		run := h.run(r.ID)
		h.must(h.store.Read(h.ctx, func(tx nodes.Tx) error {
			got, err := nodes.Resolutions(tx, run)
			if got != want {
				t.Errorf("%s: %d, want %d", actor, got, want)
			}
			return err
		}))
	}
}
