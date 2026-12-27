package frame_test

import (
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

type row struct {
	ID, Task, Status              string
	Finished, AsksMerge, CardAsks bool
}

// records makes runs as they stand, without leading each of them there.
type records struct {
	*reeltest.Env
	like nodes.Run
	made int
}

func newRecords(t *testing.T) *records {
	e := &records{Env: reeltest.New(t)}
	e.like = e.Start("first")
	e.Must(e.Engine.Cancel(e.Ctx, e.like.ID, "not needed"))
	e.Serve(e.Deps())
	return e
}

// run records a run of a task, newer than those before it.
func (e *records) run(task string, status nodes.RunStatus, set ...func(*nodes.Run)) nodes.Run {
	e.Helper()
	e.made++
	r := e.like
	r.ID, r.Task, r.Tree = "run-"+strconv.Itoa(e.made), task, "/work/trees/"+strconv.Itoa(e.made)
	r.CreatedAt = e.like.CreatedAt.Add(time.Duration(e.made) * time.Minute)
	r.Status, r.Need, r.Reason = nodes.RunReady, nodes.NeedNothing, ""
	for _, s := range set {
		s(&r)
	}
	e.Must(e.Store.Write(e.Ctx, func(tx nodes.Tx) error {
		if _, err := tx.Task(e.Project.ID, task); err != nil {
			of, err := tx.Task(e.Project.ID, "first")
			if err != nil {
				return err
			}
			of.ID = task
			if err := tx.InsertTask(of); err != nil {
				return err
			}
		}
		if err := tx.InsertRun(r); err != nil {
			return err
		}
		r.Status = status
		return tx.UpdateRun(r)
	}))
	return r
}

func (e *records) event(r nodes.Run, kind, reason string) {
	e.Helper()
	e.Must(e.Store.Write(e.Ctx, func(tx nodes.Tx) error {
		now := e.Engine.Now()
		return tx.AppendEvent(journal.Event{Scope: journal.Scope{Project: r.Project, Task: r.Task, Run: r.ID}, Type: kind,
			Actor: journal.Reel, Reason: reason, Version: "reel-test", OccurredAt: now, RecordedAt: now})
	}))
}

func (e *records) sent(r nodes.Run) {
	e.event(r, nodes.PullOpened, "https://example.invalid/pull/1")
}

// scripts records one script of a merged run, and returns it as it stands.
func (e *records) scripts(r nodes.Run, ask bool) nodes.Script {
	e.Helper()
	e.sent(r)
	e.Must(e.Engine.AllowScripts(e.Ctx, e.Project.ID, "d1"))
	e.Must(e.Engine.Pull(e.Ctx, r.ID, true, ""))
	e.Must(e.Engine.PlanScripts(e.Ctx, r.ID, nodes.ScriptPlan{Commit: "c", Digest: "d1",
		Scripts: []nodes.ScriptEntry{{Run: ".reel/hooks/a.sh", Timeout: time.Minute, Ask: ask}}}))
	var s nodes.Scripts
	e.Must(e.Store.Read(e.Ctx, func(tx nodes.Tx) (err error) {
		s, err = nodes.ScriptsOf(tx, r.ID, nodes.ScriptMoments[1])
		return err
	}))
	return s.List[0]
}

// ended starts the script and records how it ended.
func (e *records) ended(r nodes.Run, outcome nodes.ScriptState) {
	e.Helper()
	one := e.scripts(r, false)
	_, ok, err := e.Engine.StartScript(e.Ctx, r.ID, one.Path, one.Seq, "start-"+r.ID)
	e.Must(err)
	if !ok {
		e.Fatal("the script did not start")
	}
	if outcome != nodes.ScriptRunning {
		e.Must(e.Engine.EndScript(e.Ctx, r.ID, one.Path, "start-"+r.ID, nodes.ScriptEnd{Outcome: outcome}))
	}
}

func (e *records) list() (list []row) {
	e.Helper()
	e.Get("/projects/"+e.Project.ID+"/runs/"+e.like.ID).Prop(e.T, "runs", &list)
	return list
}

func (e *records) rowsOf(task string) (ids []string) {
	e.Helper()
	for _, one := range e.list() {
		if one.Task == task {
			ids = append(ids, one.ID)
		}
	}
	return ids
}

// What the list keeps on top is what somebody still waits for, and only that.
func TestWhenARunIsFinished(t *testing.T) {
	t.Parallel()
	e := newRecords(t)
	waitsOutside := func(r *nodes.Run) {
		r.Route.External = []external.Stage{{Name: "qa", Signal: external.Person}}
	}
	e.Must(e.Engine.AllowBoard(e.Ctx, e.Project.ID, external.Setup{Digest: "d1"}))
	carded := func(r nodes.Run) {
		e.event(r, external.CardAsks, `{"schema":1,"issue":"`+r.Issue+`","column":"Open","to":"Done","for":1,"why":"back"}`)
	}
	cases := []struct {
		name     string
		status   nodes.RunStatus
		set      func(*nodes.Run)
		then     func(nodes.Run)
		finished bool
		asks     bool
		card     bool
	}{
		{name: "ready", status: nodes.RunReady},
		{name: "running", status: nodes.RunRunning},
		{name: "waiting", status: nodes.RunWaiting},
		{name: "paused", status: nodes.RunWaiting, set: func(r *nodes.Run) { r.Need = nodes.NeedPaused }},
		{name: "cancelled", status: nodes.RunCancelled, finished: true},
		{name: "failed", status: nodes.RunFailed, finished: true},
		{name: "superseded", status: nodes.RunSuperseded, finished: true},
		{name: "nothing sent", status: nodes.RunCompleted, finished: true},
		{name: "left with no pull request", status: nodes.RunCompleted, finished: true, then: func(r nodes.Run) {
			e.Must(e.Engine.Pull(e.Ctx, r.ID, false, "no pull request was opened"))
		}},
		{name: "checks still run", status: nodes.RunCompleted, then: e.sent},
		{name: "asks about the merge", status: nodes.RunCompleted, asks: true, then: func(r nodes.Run) {
			e.sent(r)
			e.Must(e.Engine.AskMerge(e.Ctx, r.ID, "one"))
		}},
		{name: "yes, not merged yet", status: nodes.RunCompleted, then: func(r nodes.Run) {
			e.sent(r)
			e.Must(e.Engine.AskMerge(e.Ctx, r.ID, "one"))
			e.Must(e.Engine.AllowMerge(e.Ctx, r.ID, "one"))
		}},
		{name: "merge held", status: nodes.RunCompleted, then: func(r nodes.Run) {
			e.sent(r)
			e.event(r, "pull.hold", "")
		}},
		{name: "left open by choice", status: nodes.RunCompleted, then: func(r nodes.Run) {
			e.sent(r)
			e.Must(e.Engine.AskMerge(e.Ctx, r.ID, "one"))
			e.Must(e.Engine.LeaveOpen(e.Ctx, r.ID, "one"))
		}},
		{name: "may have been merged", status: nodes.RunCompleted, then: func(r nodes.Run) {
			e.sent(r)
			e.Must(e.Engine.Pull(e.Ctx, r.ID, false, "it may have been merged: you held it, and GitHub could not be asked"))
		}},
		{name: "below Merge", status: nodes.RunCompleted, set: func(r *nodes.Run) { r.Reach = reach.PullRequest }, then: e.sent},
		{name: "merged", status: nodes.RunCompleted, finished: true, then: func(r nodes.Run) {
			e.sent(r)
			e.Must(e.Engine.Pull(e.Ctx, r.ID, true, ""))
		}},
		{name: "closed", status: nodes.RunCompleted, finished: true, set: func(r *nodes.Run) { r.Reach = reach.PullRequest }, then: func(r nodes.Run) {
			e.sent(r)
			e.Must(e.Engine.Unwatch(e.Ctx, r.ID, "the pull request was closed"))
		}},
		{name: "not watched any more", status: nodes.RunCompleted, finished: true, then: func(r nodes.Run) {
			e.sent(r)
			e.Must(e.Engine.Pull(e.Ctx, r.ID, false, "a check failed"))
			e.Must(e.Engine.Unwatch(e.Ctx, r.ID, "it was merged without the commit Reel sent"))
		}},
		{name: "waits outside", status: nodes.RunCompleted, set: waitsOutside, then: func(r nodes.Run) {
			e.event(r, external.Waiting, "qa")
		}},
		{name: "outside is over", status: nodes.RunCompleted, set: waitsOutside, finished: true, then: func(r nodes.Run) {
			e.event(r, external.Waiting, "qa")
			e.event(r, external.Ended, "qa")
		}},
		{name: "its card asks", status: nodes.RunCompleted, card: true, set: func(r *nodes.Run) { r.Issue = "FP-1" }, then: carded},
		{name: "the card of a cancelled run asks", status: nodes.RunCancelled, card: true, set: func(r *nodes.Run) { r.Issue = "FP-2" }, then: carded},
		{name: "a script is held", status: nodes.RunCompleted, then: func(r nodes.Run) { e.scripts(r, true) }},
		{name: "a script is due", status: nodes.RunCompleted, then: func(r nodes.Run) { e.scripts(r, false) }},
		{name: "a script runs", status: nodes.RunCompleted, then: func(r nodes.Run) { e.ended(r, nodes.ScriptRunning) }},
		{name: "a script failed", status: nodes.RunCompleted, then: func(r nodes.Run) { e.ended(r, nodes.ScriptFailed) }},
		{name: "a script is unknown", status: nodes.RunCompleted, then: func(r nodes.Run) { e.ended(r, nodes.ScriptUnknown) }},
		{name: "a script is done", status: nodes.RunCompleted, finished: true, then: func(r nodes.Run) { e.ended(r, nodes.ScriptDone) }},
	}
	made := make([]nodes.Run, len(cases))
	for i, c := range cases {
		set := c.set
		if set == nil {
			set = func(*nodes.Run) {}
		}
		made[i] = e.run("task-"+strconv.Itoa(i), c.status, set)
		if c.then != nil {
			c.then(made[i])
		}
	}
	list := e.list()
	for i, c := range cases {
		at := slices.IndexFunc(list, func(one row) bool { return one.ID == made[i].ID })
		if at < 0 {
			t.Errorf("%s: not in the list", c.name)
		} else if got := list[at]; got.Finished != c.finished || got.AsksMerge != c.asks || got.CardAsks != c.card {
			t.Errorf("%s: finished %v, asks %v, its card %v", c.name, got.Finished, got.AsksMerge, got.CardAsks)
		}
	}
}

func TestOneRowForATask(t *testing.T) {
	t.Parallel()
	e := newRecords(t)
	sent := func(r nodes.Run) nodes.Run {
		e.sent(r)
		return r
	}
	e.run("plain", nodes.RunCancelled)
	e.run("plain", nodes.RunFailed)
	merged := sent(e.run("plain", nodes.RunCompleted))
	e.Must(e.Engine.Pull(e.Ctx, merged.ID, true, ""))
	last := e.run("plain", nodes.RunRunning)

	// What the earlier run waits for does not vanish behind the newer one.
	asking := sent(e.run("asking", nodes.RunCompleted))
	e.Must(e.Engine.AskMerge(e.Ctx, asking.ID, "one"))
	e.run("asking", nodes.RunCancelled)
	newer := e.run("asking", nodes.RunRunning)

	if got := e.rowsOf("plain"); !slices.Equal(got, []string{last.ID}) {
		t.Errorf("plain: %v", got)
	}
	if got := e.rowsOf("asking"); !slices.Equal(got, []string{newer.ID, asking.ID}) {
		t.Errorf("asking: %v", got)
	}
}

// A count of the finished says nothing if the older of them are left out.
func TestEveryFinishedTaskIsInTheList(t *testing.T) {
	t.Parallel()
	e := newRecords(t)
	for i := range 60 {
		e.run("task-"+strconv.Itoa(i), nodes.RunCancelled)
	}
	// The run that everything here is made like is one more.
	if got := e.list(); len(got) != 61 || got[60].Task != "first" {
		t.Errorf("%d rows", len(got))
	}
}

func TestThePageOfARunListsTheRunsOfItsTask(t *testing.T) {
	t.Parallel()
	e := newRecords(t)
	// The one that only judged the class has no row, and is still a run with a page.
	judged := e.run("a", nodes.RunSuperseded, func(r *nodes.Run) { r.Class = "" })
	failed := e.run("a", nodes.RunFailed, func(r *nodes.Run) { r.Reason = "out of attempts" })
	asking := e.run("a", nodes.RunCompleted)
	e.sent(asking)
	e.Must(e.Engine.AskMerge(e.Ctx, asking.ID, "one"))
	last := e.run("a", nodes.RunRunning)
	e.run("b", nodes.RunRunning)

	type one struct {
		ID, Status, Need, Reason string
		AsksMerge                bool
		CardAsks                 bool
		CreatedAt                time.Time
	}
	for _, open := range []nodes.Run{last, judged} {
		page := e.Get("/projects/" + e.Project.ID + "/runs/" + open.ID)
		var run struct {
			ID   string
			Runs []one
		}
		page.Prop(t, "run", &run)
		if page.Status != 200 || run.ID != open.ID {
			t.Fatalf("%d, %q", page.Status, run.ID)
		}
		var ids []string
		for _, r := range run.Runs {
			ids = append(ids, r.ID)
		}
		if !slices.Equal(ids, []string{last.ID, asking.ID, failed.ID, judged.ID}) {
			t.Fatalf("%v", ids)
		}
		if got := run.Runs[1]; !got.AsksMerge || got.Status != "completed" || !got.CreatedAt.Equal(asking.CreatedAt) {
			t.Errorf("%+v", got)
		}
		if got := run.Runs[2]; got.Reason != "out of attempts" || got.AsksMerge {
			t.Errorf("%+v", got)
		}
	}
}
