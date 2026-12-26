package nodes_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/nodes/nodestest"
	"github.com/fapost-reel/reel/domain/reach"
)

// held is a queued task held for a reason, with its waits.
func held(id string, hold nodes.Hold, waits ...nodes.Dependency) nodes.Queued {
	return nodes.Queued{ID: id, Hold: hold, Waits: waits}
}

func on(id, target, state string, stop nodes.Hold) nodes.Dependency {
	return nodes.Dependency{Ref: "task:" + id, On: "task:" + target, State: state, Stop: stop}
}

// The reason there is no task to take, in the order `jig queue next` gives it.
func TestTheReasonForNoAdvice(t *testing.T) {
	stopped := on("behind", "stopped-elsewhere", nodes.DepWaiting, nodes.HoldStopped)
	finished := on("behind", "done", nodes.DepFinished, "")
	all := []nodes.Queued{
		held("waits", nodes.HoldWaiting, on("waits", "x", nodes.DepOpen, ""), on("waits", "done", nodes.DepFinished, "")),
		held("taken", nodes.HoldTaken),
		held("going", nodes.HoldInProgress),
		held("behind", nodes.HoldBehind, stopped, finished),
		held("stop", nodes.HoldStopped), held("left", nodes.HoldNotMerged), held("stub", nodes.HoldStub), held("release", nodes.HoldVersion),
		held("paused", nodes.HoldPaused),
		held("closed", nodes.HoldClosed), held("gone", nodes.HoldGone), held("answered", nodes.HoldAnswered),
		held("epic", nodes.HoldEpic), held("had-run", nodes.HoldHadRun),
	}
	without := func(holds ...nodes.Hold) nodes.Queue {
		var q nodes.Queue
		for _, i := range all {
			if !slices.Contains(holds, i.Hold) {
				q.Items = append(q.Items, i)
			}
		}
		return q
	}
	blocking := []nodes.Hold{nodes.HoldBehind, nodes.HoldStopped, nodes.HoldNotMerged, nodes.HoldStub, nodes.HoldVersion}
	var gone []nodes.Hold
	for _, want := range []struct {
		reason string
		drop   []nodes.Hold
	}{
		{"waiting", nil},
		{"taken", []nodes.Hold{nodes.HoldWaiting}},
		{"in_progress", []nodes.Hold{nodes.HoldTaken}},
		{"blocked", []nodes.Hold{nodes.HoldInProgress}},
		{"paused", blocking},
		{"empty", []nodes.Hold{nodes.HoldPaused}},
	} {
		gone = append(gone, want.drop...)
		if a := without(gone...).Next(); a.Next != nil || a.Reason != want.reason {
			t.Errorf("%+v, want %s", a, want.reason)
		}
	}
	a := without().Next()
	blocked := []nodes.Blocked{
		{ID: "stopped-elsewhere", Kind: nodes.HoldStopped}, {ID: "stop", Kind: nodes.HoldStopped},
		{ID: "left", Kind: nodes.HoldNotMerged}, {ID: "stub", Kind: nodes.HoldStub}, {ID: "release", Kind: nodes.HoldVersion},
	}
	if !slices.Equal(a.Blocked, blocked) {
		t.Errorf("blocked %+v, want %+v", a.Blocked, blocked)
	}
	// What is finished is no wait; a task behind a stop names its wait all the same.
	if want := []nodes.Dependency{on("waits", "x", nodes.DepOpen, ""), stopped}; !slices.Equal(a.Waiting, want) {
		t.Errorf("waiting %+v", a.Waiting)
	}
	if len(a.Taken) != 1 || len(a.InProgress) != 1 || a.Taken[0].ID != "taken" || a.InProgress[0].ID != "going" {
		t.Errorf("%+v", a)
	}
	// The first one nothing holds is the next.
	q := without()
	q.Items = append(q.Items, held("free", ""), held("later", ""))
	if a := q.Next(); a.Next == nil || a.Next.ID != "free" || a.Reason != "" {
		t.Errorf("%+v", a)
	}
	if a := (nodes.Queue{}).Next(); a.Reason != "empty" {
		t.Errorf("%+v", a)
	}
	for name, c := range map[string]struct {
		waits []nodes.Dependency
		want  nodes.Hold
	}{
		"none":            {nil, ""},
		"all finished":    {[]nodes.Dependency{finished}, ""},
		"a stop alone":    {[]nodes.Dependency{stopped, finished}, nodes.HoldBehind},
		"a stop and more": {[]nodes.Dependency{stopped, on("behind", "x", nodes.DepOpen, "")}, nodes.HoldWaiting},
	} {
		if got, _ := nodes.Waiting(c.waits); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// filedAll creates tasks and files each at priority 3.
func filedAll(h *harness, files *nodestest.Tasks, ids ...string) {
	h.Helper()
	for _, id := range ids {
		h.must(h.engine.FileTask(h.ctx, h.project, newTask(id), 3))
	}
}

// Reel's own runs stand over what Jig's files say: Jig does not see them.
func TestReelsRunsInTheQueue(t *testing.T) {
	h := newHarness(t, nodes.Stops)
	files := &nodestest.Tasks{}
	h.engine.Tasks = files
	h.must(h.engine.SetParallel(h.ctx, h.project, 8))
	filedAll(h, files, "running", "asks", "answered", "done", "back", "on-epic", "paused", "closed", "fix",
		"after-running", "after-asks", "after-answered", "after-merged", "after-nothing", "behind-and-done",
		"sent", "left", "sent-again", "after-sent", "after-left", "after-sent-again", "after-sent-stopped", "after-sent-dropped",
		"sent-then-left", "sent-back", "after-sent-then-left", "after-sent-back", "after-live-finished", "after-live-stopped",
		"by-hand", "after-by-hand")
	start := func(id string) nodes.Run {
		r, err := h.engine.StartAutopilot(h.ctx, h.project, id, "abc", "/work/trees/"+id)
		h.must(err)
		return r
	}
	start("running")
	start("fix")
	files.MarkHotfix("fix")
	for _, id := range []string{"asks", "answered"} {
		h.end(start(id).ID, ask)
	}
	for _, id := range []string{"done", "back", "closed"} {
		h.must(h.engine.Cancel(h.ctx, start(id).ID, "no"))
	}
	h.must(h.engine.ReturnToAutopilot(h.ctx, h.project, "back", "again"))
	// How the pull request of a run ended.
	for id, merged := range map[string]bool{"sent": true, "left": false, "sent-again": true} {
		r := start(id)
		h.must(h.engine.Cancel(h.ctx, r.ID, "ended"))
		h.must(h.engine.Pull(h.ctx, r.ID, merged, ""))
	}
	// Left open by Reel and merged by a person since.
	hand := start("by-hand")
	h.must(h.engine.Cancel(h.ctx, hand.ID, "ended"))
	h.must(h.engine.Pull(h.ctx, hand.ID, false, "a check failed"))
	h.must(h.engine.Landed(h.ctx, hand.ID, time.Time{}))
	for _, id := range []string{"sent-then-left", "sent-back"} {
		r := start(id)
		h.must(h.engine.Cancel(h.ctx, r.ID, "ended"))
		h.must(h.engine.Pull(h.ctx, r.ID, true, ""))
	}
	for _, id := range []string{"sent-again", "sent-then-left", "sent-back"} {
		h.must(h.engine.ReturnToAutopilot(h.ctx, h.project, id, "again"))
	}
	start("sent-again")
	left := start("sent-then-left")
	h.must(h.engine.Cancel(h.ctx, left.ID, "ended"))
	h.must(h.engine.Pull(h.ctx, left.ID, false, ""))
	// Last: a ready run goes before a new one.
	h.must(h.engine.Answer(h.ctx, h.runsOf("answered")[0].ID, []artifacts.Answer{{ID: "q1", Choice: "sqlite"}}))

	// What the adapter says of the files.
	wait := func(q *nodes.Queued, target, state string) {
		q.Waits = append(q.Waits, nodes.Dependency{Ref: "task:" + q.ID, On: "task:" + target, State: state})
		q.Hold, q.Why = nodes.Waiting(q.Waits)
	}
	// behind is a wait that the files put behind a stop, such as a queued release.
	behind := func(q *nodes.Queued, target, state string) {
		wait(q, target, state)
		q.Waits[len(q.Waits)-1].Stop = nodes.HoldVersion
		q.Hold, q.Why = nodes.Waiting(q.Waits)
	}
	files.Alter(func(_ string, q *nodes.Queue) {
		for n := range q.Items {
			i := &q.Items[n]
			switch i.ID {
			case "on-epic":
				i.Level = "epic:s"
			case "paused":
				i.Hold = nodes.HoldPaused
			case "closed":
				i.Hold = nodes.HoldClosed
			case "after-running":
				behind(i, "running", nodes.DepNotStarted)
			case "after-asks":
				wait(i, "asks", nodes.DepNotStarted)
			case "after-answered":
				behind(i, "answered", nodes.DepUnknown)
			case "after-merged":
				wait(i, "elsewhere", nodes.DepFinished)
			case "after-sent":
				wait(i, "sent", nodes.DepNotStarted)
			case "after-by-hand":
				wait(i, "by-hand", nodes.DepNotStarted)
			case "after-left":
				wait(i, "left", nodes.DepNotStarted)
			case "after-sent-again":
				wait(i, "sent-again", nodes.DepNotStarted)
			case "after-sent-stopped":
				behind(i, "sent", nodes.DepWaiting)
			case "after-sent-dropped":
				wait(i, "sent", nodes.DepBroken)
			case "after-sent-then-left":
				wait(i, "sent-then-left", nodes.DepNotStarted)
			case "after-sent-back":
				wait(i, "sent-back", nodes.DepNotStarted)
			case "after-live-finished":
				wait(i, "running", nodes.DepFinished)
			case "after-live-stopped":
				behind(i, "running", nodes.DepWaiting)
			case "after-nothing":
				wait(i, "nobody", nodes.DepBroken)
			case "behind-and-done":
				wait(i, "done", nodes.DepNotStarted)
			}
		}
	})
	got, err := h.engine.Queue(h.ctx, h.project)
	h.must(err)
	said := map[string]string{}
	for _, i := range got.Items {
		s := string(i.Hold)
		for _, d := range i.Waits {
			s += " " + d.State + " " + string(d.Stop)
		}
		said[i.ID] = strings.TrimSpace(s)
		if (i.Hold == "") != (i.Why == "") && i.ID != "paused" && i.ID != "closed" {
			t.Errorf("%s is held by %q and says %q", i.ID, i.Hold, i.Why)
		}
	}
	want := map[string]string{
		"running": "in_progress", "asks": "stopped", "answered": "answered", "done": "had_run", "back": "",
		"on-epic": "epic", "paused": "paused", "closed": "closed", "fix": "in_progress",
		"after-running": "waiting open", "after-asks": "behind waiting stopped", "after-answered": "waiting open",
		"after-merged": "finished", "after-nothing": "waiting broken",
		"behind-and-done": "waiting not_started",
		"sent":            "had_run", "left": "had_run", "sent-again": "in_progress",
		// A merge by Reel ends the wait, unless the task is worked on again or was given up in Jig.
		"after-sent": "finished", "after-left": "waiting not_started", "after-sent-again": "waiting open",
		"after-sent-stopped": "finished", "after-sent-dropped": "waiting broken",
		// The last run says whether the work is in, and a task given back has none yet.
		"sent-then-left": "had_run", "sent-back": "", "after-sent-then-left": "waiting not_started", "after-sent-back": "waiting not_started",
		"after-live-finished": "waiting open", "after-live-stopped": "waiting open",
		"by-hand": "had_run", "after-by-hand": "finished",
	}
	if w, g := fmt.Sprint(want), fmt.Sprint(said); w != g {
		t.Errorf("held:\n%s, want\n%s", g, w)
	}
	// At the level commit nothing is fetched, so a base may lack what Reel merged; Jig's files know of a
	// merge only once it is fetched.
	h.must(h.engine.SetReach(h.ctx, h.project, reach.Commit))
	local, err := h.engine.Queue(h.ctx, h.project)
	h.must(err)
	for _, i := range local.Items {
		if want := map[string]nodes.Hold{"after-sent": nodes.HoldWaiting, "after-merged": ""}; i.ID == "after-sent" || i.ID == "after-merged" {
			if i.Hold != want[i.ID] {
				t.Errorf("at the level commit %s is held by %q", i.ID, i.Hold)
			}
		}
	}
	// A hotfix that Reel works on runs alone.
	if !slices.Equal(got.Alone, []string{"fix"}) {
		t.Errorf("alone %q", got.Alone)
	}
	if a := got.Next(); a.Next == nil || a.Next.ID != "back" {
		t.Errorf("next %+v", a)
	}
}

func TestAPersonChangesTheQueue(t *testing.T) {
	h := newHarness(t, nodes.Off)
	files := &nodestest.Tasks{}
	h.engine.Tasks = files
	filedAll(h, files, "a", "b")
	ctx := context.Background()
	manual, err := h.engine.StartManual(ctx, h.project, "a", "abc")
	h.must(err)
	for _, ref := range []string{"a", "task:a"} {
		err := h.engine.ChangeQueue(ctx, h.project, nodes.QueueChange{Op: "request", Ref: ref})
		if !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "pause the run on its page") {
			t.Errorf("a pause of a run of Reel: %v", err)
		}
	}
	h.end(manual.ID, executors.Result{Status: executors.Failed, Failure: executors.Failure{Kind: executors.Authentication}})
	if err := h.engine.ChangeQueue(ctx, h.project, nodes.QueueChange{Op: "request", Ref: "a"}); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("a pause of a run that waits: %v", err)
	}
	// The fake refuses what the adapter refuses.
	h.must(files.ChangeQueue("", nodes.QueueChange{Op: "depend", Ref: "a", On: "b"}))
	for name, c := range map[string]struct {
		change nodes.QueueChange
		is     error
	}{
		"no such edit":   {nodes.QueueChange{Op: "absorb", Ref: "a"}, nodes.ErrRefused},
		"no such wait":   {nodes.QueueChange{Op: "undepend", Ref: "b", On: "a"}, nodes.ErrNotFound},
		"on itself":      {nodes.QueueChange{Op: "depend", Ref: "a", On: "task:a"}, nodes.ErrRefused},
		"around a cycle": {nodes.QueueChange{Op: "depend", Ref: "b", On: "a"}, nodes.ErrRefused},
	} {
		if err := h.engine.ChangeQueue(ctx, h.project, c.change); !errors.Is(err, c.is) {
			t.Errorf("%s: %v, want %v", name, err, c.is)
		}
	}
	h.must(files.ChangeQueue("", nodes.QueueChange{Op: "undepend", Ref: "task:a", On: "task:b"}))
	h.must(h.engine.ChangeQueue(ctx, h.project, nodes.QueueChange{Op: "request", Ref: "b"}))
	paused, err := h.engine.Queue(ctx, h.project)
	h.must(err)
	for _, i := range paused.Items {
		if i.ID == "b" && i.Hold != nodes.HoldPaused {
			t.Errorf("a task asked to pause: %q", i.Hold)
		}
	}
	h.must(h.engine.ChangeQueue(ctx, h.project, nodes.QueueChange{Op: "cancel", Ref: "b"}))
	h.must(h.engine.ChangeQueue(ctx, h.project, nodes.QueueChange{Op: "remove", Ref: "b"}))
	if err := h.engine.ChangeQueue(ctx, h.project, nodes.QueueChange{Op: "remove", Ref: "b"}); !errors.Is(err, nodes.ErrNotFound) {
		t.Errorf("removed twice: %v", err)
	}
	h.must(h.engine.Enqueue(ctx, h.project, "b", nodes.NoPriority))
	if err := h.engine.Enqueue(ctx, h.project, "b", -2); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("-2: %v", err)
	}
	q, err := h.engine.Queue(ctx, h.project)
	h.must(err)
	stale := q.Revision - 1
	if _, err := h.engine.PruneQueue(ctx, h.project, false, &stale); !errors.Is(err, nodes.ErrFileChanged) {
		t.Errorf("a stale prune: %v", err)
	}
	files.SetStatus("b", "consolidated")
	// The run of a waits, so its line stays: the fake keeps what the adapter keeps.
	files.SetStatus("a", "consolidated")
	for _, dry := range []bool{true, false} {
		got, err := h.engine.PruneQueue(ctx, h.project, dry, &q.Revision)
		h.must(err)
		if len(got.Removed) != 1 || got.Removed[0].Ref != "task:b" {
			t.Errorf("%+v", got)
		}
	}
	h.must(h.store.Read(ctx, func(tx nodes.Tx) error {
		events, err := tx.Events(0, 0)
		said := map[string]int{}
		for _, e := range events {
			said[e.Type]++
		}
		// The three changes and the prune that wrote, and nothing for a refusal or a dry run.
		if said["queue.changed"] != 3 || said["queue.pruned"] != 1 {
			t.Errorf("%v", said)
		}
		return err
	}))
}

// A task whose state cannot be read needs a person: the advice does not call the queue empty.
func TestNextNamesAnUnreadableTask(t *testing.T) {
	t.Parallel()
	got := nodes.Queue{Items: []nodes.Queued{{ID: "a", Hold: "unreadable"}}}.Next()
	want := []nodes.Blocked{{ID: "a", Kind: "unreadable"}}
	if got.Reason != "blocked" || !slices.Equal(got.Blocked, want) {
		t.Errorf("%q %+v", got.Reason, got.Blocked)
	}
}
