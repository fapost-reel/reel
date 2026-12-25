package nodes_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/hooks"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

const (
	announce = ".reel/hooks/announce.sh"
	deploy   = ".reel/hooks/deploy.sh"
)

func listed(digest string, paths ...string) nodes.ScriptPlan {
	p := nodes.ScriptPlan{Commit: "c1", Digest: digest}
	for _, path := range paths {
		p.Scripts = append(p.Scripts, nodes.ScriptEntry{Run: path, Timeout: time.Minute})
	}
	return p
}

// hooked is a project at the level merge with one finished run per task.
func hooked(t *testing.T) *harness {
	h := newHarness(t, nodes.Off)
	h.must(h.engine.SetReach(h.ctx, h.project, reach.Merge))
	return h
}

// landed is a run whose pull request Reel merged.
func (h *harness) landed(task string) nodes.Run {
	h.Helper()
	r := h.manual(task)
	h.must(h.store.Write(h.ctx, func(tx nodes.Tx) error {
		r.Status = nodes.RunCompleted
		return tx.UpdateRun(r)
	}))
	h.must(h.engine.Pull(h.ctx, r.ID, true, ""))
	return r
}

func (h *harness) unplanned() (runs []string) {
	h.Helper()
	list, err := h.engine.UnplannedScripts(h.ctx)
	h.must(err)
	for _, m := range list {
		runs = append(runs, m.Run)
	}
	return runs
}

func (h *harness) scripts(run string) (s nodes.Scripts) {
	h.Helper()
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { s, err = nodes.ScriptsOf(tx, run, hooks.Merged); return err }))
	return s
}

func (h *harness) script(run, path string) nodes.Script {
	h.Helper()
	s, ok := h.scripts(run).Of(path)
	if !ok {
		h.Fatalf("no script %s of %+v", path, h.scripts(run))
	}
	return s
}

func (h *harness) start(run, path, id string) (bool, nodes.Script) {
	h.Helper()
	s, ok, err := h.engine.StartScript(h.ctx, run, path, h.script(run, path).Seq, id)
	h.must(err)
	return ok, s
}

// Old merges are not the business of a new yes, and nothing counts while there is none.
func TestOnlyMergesAfterTheYesRunScripts(t *testing.T) {
	h := hooked(t)
	h.landed("before")
	if got := h.unplanned(); len(got) != 0 {
		t.Fatalf("with no yes: %v", got)
	}
	h.must(h.engine.AllowScripts(h.ctx, h.project, "d1"))
	if got := h.unplanned(); len(got) != 0 {
		t.Fatalf("merged before the yes: %v", got)
	}
	after := h.landed("after")
	if got := h.unplanned(); len(got) != 1 || got[0] != after.ID {
		t.Fatalf("merged after the yes: %v", got)
	}
	// A yes to another text keeps what counts from the first one.
	h.must(h.engine.AllowScripts(h.ctx, h.project, "d2"))
	if got := h.unplanned(); len(got) != 1 {
		t.Fatalf("after a changed text was allowed: %v", got)
	}
	h.must(h.engine.TurnScriptsOff(h.ctx, h.project))
	if p := h.projectNow(); p.ScriptsDigest != "" || p.ScriptsSince != 0 || len(h.unplanned()) != 0 {
		t.Fatalf("turned off: %+v", p)
	}
	h.landed("meanwhile")
	h.must(h.engine.AllowScripts(h.ctx, h.project, "d2"))
	if got := h.unplanned(); len(got) != 0 {
		t.Fatalf("merged while off: %v", got)
	}
	for _, kind := range []string{nodes.ScriptsAllowed, nodes.ScriptsOff} {
		var said int
		h.must(h.store.Read(h.ctx, func(tx nodes.Tx) error {
			events, err := tx.RunEvents(nodes.EventFilter{Types: []string{kind}})
			for _, e := range events {
				if e.Actor == "person" && e.Project == h.project {
					said++
				}
			}
			return err
		}))
		if said == 0 {
			t.Errorf("%s is not in the journal as the person's", kind)
		}
	}
}

// What runs for a merge is decided once: a script added later, or a list with none, stays so.
func TestAScriptAddedLaterDoesNotRunForAnEarlierMerge(t *testing.T) {
	h := hooked(t)
	h.must(h.engine.AllowScripts(h.ctx, h.project, "d1"))
	one, none := h.landed("one"), h.landed("none")
	h.must(h.engine.PlanScripts(h.ctx, one.ID, listed("d1", announce)))
	h.must(h.engine.PlanScripts(h.ctx, none.ID, listed("d1")))
	h.must(h.engine.PlanScripts(h.ctx, one.ID, listed("d1", announce, deploy)))
	h.must(h.engine.PlanScripts(h.ctx, none.ID, listed("d1", announce)))
	if got := h.unplanned(); len(got) != 0 {
		t.Errorf("planned twice over: %v", got)
	}
	if s := h.scripts(one.ID); len(s.List) != 1 || s.List[0].State != nodes.ScriptDue {
		t.Errorf("%+v", s)
	}
	if s := h.scripts(none.ID); !s.Planned || len(s.List) != 0 {
		t.Errorf("%+v", s)
	}
}

func TestEachScriptOfAMergeHasItsOwnState(t *testing.T) {
	h := hooked(t)
	h.must(h.engine.AllowScripts(h.ctx, h.project, "d1"))
	r := h.landed("a")
	p := listed("d1", announce, deploy)
	p.Scripts[1].Ask = true
	h.must(h.engine.PlanScripts(h.ctx, r.ID, p))
	if a, d := h.script(r.ID, announce), h.script(r.ID, deploy); a.State != nodes.ScriptDue || d.State != nodes.ScriptHeld || d.Held != nodes.HeldAsks {
		t.Fatalf("%+v %+v", a, d)
	}
	ok, started := h.start(r.ID, announce, "hook-1")
	if !ok || started.Try != 1 || started.Commit != "c1" {
		t.Fatalf("%v %+v", ok, started)
	}
	if ok, _ := h.start(r.ID, announce, "hook-2"); ok {
		t.Fatal("started twice")
	}
	h.must(h.engine.EndScript(h.ctx, r.ID, announce, "hook-other", nodes.ScriptEnd{Outcome: nodes.ScriptFailed}))
	if got := h.script(r.ID, announce); got.State != nodes.ScriptRunning {
		t.Fatalf("another start ended it: %+v", got)
	}
	h.must(h.engine.EndScript(h.ctx, r.ID, announce, "hook-1", nodes.ScriptEnd{Outcome: nodes.ScriptDone, Output: "sum"}))
	if a, d := h.script(r.ID, announce), h.script(r.ID, deploy); a.State != nodes.ScriptDone || a.Output != "sum" || d.State != nodes.ScriptHeld {
		t.Errorf("%+v %+v", a, d)
	}
}

// A start is claimed only while the yes is for the text of the plan and the merge is fresh.
func TestAStartAsksTheYesAndTheAge(t *testing.T) {
	h := hooked(t)
	h.must(h.engine.AllowScripts(h.ctx, h.project, "d1"))
	other := h.landed("other")
	h.must(h.engine.PlanScripts(h.ctx, other.ID, listed("d2", announce)))
	if s := h.script(other.ID, announce); s.State != nodes.ScriptHeld || s.Held != nodes.HeldChanged {
		t.Fatalf("%+v", s)
	}
	changed, off, old := h.landed("changed"), h.landed("off"), h.landed("old")
	for _, r := range []nodes.Run{changed, off, old} {
		h.must(h.engine.PlanScripts(h.ctx, r.ID, listed("d1", announce)))
	}
	h.must(h.engine.AllowScripts(h.ctx, h.project, "d2"))
	if ok, _ := h.start(changed.ID, announce, "hook-1"); ok || h.script(changed.ID, announce).Held != nodes.HeldChanged {
		t.Errorf("started over another yes: %+v", h.script(changed.ID, announce))
	}
	h.must(h.engine.TurnScriptsOff(h.ctx, h.project))
	if ok, _ := h.start(off.ID, announce, "hook-2"); ok || h.script(off.ID, announce).Held != nodes.HeldOff {
		t.Errorf("started with no yes: %+v", h.script(off.ID, announce))
	}
	h.must(h.engine.AllowScripts(h.ctx, h.project, "d1"))
	now := h.engine.Now()
	h.engine.Now = func() time.Time { return now.Add(25 * time.Hour) }
	if ok, _ := h.start(old.ID, announce, "hook-3"); ok || h.script(old.ID, announce).Held != nodes.HeldOld {
		t.Errorf("started a day later: %+v", h.script(old.ID, announce))
	}
	// And a merge that is planned a day late starts nothing by itself.
	late := h.landed("late")
	h.engine.Now = func() time.Time { return now.Add(50 * time.Hour) }
	h.must(h.engine.PlanScripts(h.ctx, late.ID, listed("d1", announce)))
	if s := h.script(late.ID, announce); s.Held != nodes.HeldOld {
		t.Errorf("%+v", s)
	}
}

// Two presses, or a press on an old page, make one start.
func TestASecondPressDoesNothing(t *testing.T) {
	h := hooked(t)
	h.must(h.engine.AllowScripts(h.ctx, h.project, "d1"))
	r := h.landed("a")
	h.must(h.engine.PlanScripts(h.ctx, r.ID, listed("d1", announce)))
	h.start(r.ID, announce, "hook-1")
	h.must(h.engine.EndScript(h.ctx, r.ID, announce, "hook-1", nodes.ScriptEnd{Outcome: nodes.ScriptFailed, Note: "exited 1"}))
	shown := h.script(r.ID, announce).Seq
	h.must(h.engine.AskScript(h.ctx, r.ID, announce, shown, listed("d1", announce)))
	if err := h.engine.AskScript(h.ctx, r.ID, announce, shown, listed("d1", announce)); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("the second press: %v", err)
	}
	if err := h.engine.LeaveScript(h.ctx, r.ID, announce, shown); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("an old page: %v", err)
	}
	ok, started := h.start(r.ID, announce, "hook-2")
	if !ok || started.Try != 2 || !started.ByPerson {
		t.Fatalf("%v %+v", ok, started)
	}
	if ok, _ := h.start(r.ID, announce, "hook-3"); ok {
		t.Error("two processes for one press")
	}
	if err := h.engine.StopScript(h.ctx, r.ID, announce, shown); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("stop from an old page: %v", err)
	}
	h.must(h.engine.StopScript(h.ctx, r.ID, announce, started.Seq))
	if got := h.script(r.ID, announce); !got.Stop || got.State != nodes.ScriptRunning || got.Seq != started.Seq {
		t.Errorf("%+v", got)
	}
	h.must(h.engine.EndScript(h.ctx, r.ID, announce, "hook-2", nodes.ScriptEnd{Outcome: nodes.ScriptStopped}))
	if err := h.engine.LeaveScript(h.ctx, r.ID, announce, h.script(r.ID, announce).Seq); err != nil {
		t.Errorf("leaving a stopped one: %v", err)
	}
	if err := h.engine.AskScript(h.ctx, r.ID, announce, h.script(r.ID, announce).Seq, listed("d9", announce)); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("a text that was not allowed: %v", err)
	}
}

// A script is no stage: its failure is nobody's failed run.
func TestAFailedScriptIsNoFailureOfTheRun(t *testing.T) {
	h := hooked(t)
	h.must(h.engine.AllowScripts(h.ctx, h.project, "d1"))
	r := h.landed("a")
	before, run := h.projectNow(), h.run(r.ID)
	h.must(h.engine.PlanScripts(h.ctx, r.ID, listed("d1", announce)))
	if ok, _ := h.start(r.ID, announce, "hook-1"); !ok {
		t.Fatal("not started")
	}
	h.must(h.engine.EndScript(h.ctx, r.ID, announce, "hook-1", nodes.ScriptEnd{Outcome: nodes.ScriptFailed, Note: "exited 1"}))
	after := h.projectNow()
	if got := h.script(r.ID, announce); got.State != nodes.ScriptFailed || got.Note != "exited 1" {
		t.Fatalf("%+v", got)
	}
	if after.Failures != before.Failures || after.Suspended != "" || h.run(r.ID).Status != run.Status {
		t.Errorf("the script counts against the run: %+v", after)
	}
}

// A list that cannot be taken runs nothing for the merge, so the list of runs says it until the person
// has said that it may be left.
func TestAMergeWhoseListCannotBeTakenHasAWord(t *testing.T) {
	h := hooked(t)
	h.must(h.engine.AllowScripts(h.ctx, h.project, "d1"))
	r := h.landed("a")
	h.must(h.engine.PlanScripts(h.ctx, r.ID, nodes.ScriptPlan{Commit: "c1", Problem: "schema"}))
	s := h.scripts(r.ID)
	if nodes.ScriptMark(s) != "waits" || s.ProblemSeq == 0 {
		t.Fatalf("%q, %+v", nodes.ScriptMark(s), s)
	}
	if err := h.engine.LeaveScript(h.ctx, r.ID, "", s.ProblemSeq+1); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("another state was left: %v", err)
	}
	h.must(h.engine.LeaveScript(h.ctx, r.ID, "", s.ProblemSeq))
	s = h.scripts(r.ID)
	if nodes.ScriptMark(s) != "" || s.Problem == "" || !s.ProblemLeft {
		t.Errorf("%q, %+v", nodes.ScriptMark(s), s)
	}
	if err := h.engine.LeaveScript(h.ctx, r.ID, "", s.ProblemSeq); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("left twice: %v", err)
	}
}

// found is a finished run whose pull request is found merged, as long ago as said.
func (h *harness) found(task string, ago time.Duration) nodes.Run {
	h.Helper()
	r := h.manual(task)
	h.must(h.store.Write(h.ctx, func(tx nodes.Tx) error {
		r.Status = nodes.RunCompleted
		return tx.UpdateRun(r)
	}))
	h.must(h.engine.Landed(h.ctx, r.ID, h.engine.Now().Add(-ago)))
	return r
}

// A merge Reel finds late counts from when it happened: none from before the yes or before the watch,
// and one older than a day waits for a person. Turning off and on again counts anew; a yes to another
// text does not.
func TestAMergeFoundLateCountsFromWhenItHappened(t *testing.T) {
	h := hooked(t)
	now := time.Now().UTC()
	h.engine.Now = func() time.Time { return now }
	later := func(d time.Duration) { now = now.Add(d) }
	h.must(h.engine.AllowScripts(h.ctx, h.project, "d1"))
	later(time.Hour)
	unwatched := h.found("unwatched", time.Minute)
	later(time.Hour)
	h.must(h.engine.BeginWatch(h.ctx))
	later(time.Hour)
	before := h.found("before", 3*time.Hour+time.Minute)
	upgrade := h.found("upgrade", 2*time.Hour)
	counted := h.found("counted", time.Minute)
	if got := h.unplanned(); !slices.Equal(got, []string{counted.ID}) {
		t.Fatalf("%v: not %s, %s, %s", got, unwatched.ID, before.ID, upgrade.ID)
	}
	h.must(h.engine.PlanScripts(h.ctx, upgrade.ID, listed("d1", announce)))
	if s := h.scripts(upgrade.ID); s.Planned {
		t.Errorf("planned one from before the watch: %+v", s)
	}
	later(30 * time.Hour)
	old := h.found("old", 25*time.Hour)
	h.must(h.engine.PlanScripts(h.ctx, old.ID, listed("d1", announce)))
	if s := h.script(old.ID, announce); s.State != nodes.ScriptHeld || s.Held != nodes.HeldOld {
		t.Errorf("a day after the merge: %+v", s)
	}
	// The day is counted from the merge at the start too, not from the record of it.
	fresh := h.found("fresh", 23*time.Hour)
	h.must(h.engine.PlanScripts(h.ctx, fresh.ID, listed("d1", announce)))
	later(2 * time.Hour)
	if ok, _ := h.start(fresh.ID, announce, "hook-1"); ok || h.script(fresh.ID, announce).Held != nodes.HeldOld {
		t.Errorf("started two hours later: %+v", h.script(fresh.ID, announce))
	}
	h.must(h.engine.AllowScripts(h.ctx, h.project, "d2"))
	changed := h.found("changed", 90*time.Minute)
	if got := h.unplanned(); !slices.Contains(got, changed.ID) {
		t.Errorf("after a yes to another text: %v", got)
	}
	h.must(h.engine.TurnScriptsOff(h.ctx, h.project))
	later(time.Hour)
	h.must(h.engine.AllowScripts(h.ctx, h.project, "d2"))
	later(time.Minute)
	off := h.found("off", 30*time.Minute)
	if got := h.unplanned(); slices.Contains(got, off.ID) {
		t.Errorf("merged while off: %v", got)
	}
}

// One script may stand under both moments: each moment of a run has its own state of it.
func TestOneScriptUnderBothMoments(t *testing.T) {
	h := hooked(t)
	h.must(h.engine.AllowScripts(h.ctx, h.project, "d1"))
	r := h.landed("a")
	h.must(h.store.Write(h.ctx, func(tx nodes.Tx) error {
		return tx.AppendEvent(journal.Event{Scope: journal.Scope{Project: h.project, Task: r.Task, Run: r.ID},
			Type: nodes.PullOpened, Actor: journal.Reel, Version: "t", OccurredAt: h.engine.Now(), RecordedAt: h.engine.Now()})
	}))
	both, err := h.engine.UnplannedScripts(h.ctx)
	h.must(err)
	if len(both) != 2 {
		t.Fatalf("%+v", both)
	}
	of := func(moment string) nodes.Script {
		var s nodes.Scripts
		h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { s, err = nodes.ScriptsOf(tx, r.ID, moment); return err }))
		one, _ := s.Of(announce)
		return one
	}
	asks := listed("d1", announce)
	asks.Scripts[0].Ask = true
	asks.Moment = hooks.Opened
	h.must(h.engine.PlanScripts(h.ctx, r.ID, asks))
	// The plan of one moment keeps the other from having none.
	asks.Moment = hooks.Merged
	h.must(h.engine.PlanScripts(h.ctx, r.ID, asks))
	opened, merged := of(hooks.Opened), of(hooks.Merged)
	if opened.Moment != hooks.Opened || merged.Moment != hooks.Merged || opened.Seq == merged.Seq {
		t.Fatalf("%+v %+v", opened, merged)
	}
	h.must(h.engine.LeaveScript(h.ctx, r.ID, announce, merged.Seq))
	if a, b := of(hooks.Opened), of(hooks.Merged); a.State != nodes.ScriptHeld || b.State != nodes.ScriptDropped {
		t.Errorf("a press on one moved the other: %+v %+v", a, b)
	}
	h.must(h.engine.AskScript(h.ctx, r.ID, announce, opened.Seq, asks))
	started, ok, err := h.engine.StartScript(h.ctx, r.ID, announce, of(hooks.Opened).Seq, "hook-1")
	h.must(err)
	if !ok || started.Moment != hooks.Opened {
		t.Fatalf("%v %+v", ok, started)
	}
	h.must(h.engine.StopScript(h.ctx, r.ID, announce, started.Seq))
	h.must(h.engine.EndScript(h.ctx, r.ID, announce, "hook-1", nodes.ScriptEnd{Outcome: nodes.ScriptFailed}))
	a, b := of(hooks.Opened), of(hooks.Merged)
	if a.State != nodes.ScriptFailed || !a.Stop || b.State != nodes.ScriptDropped || b.Stop {
		t.Errorf("%+v %+v", a, b)
	}
}

// What was not opened by this Reel, or by a run that did not complete, runs nothing.
func TestOnlyACompletedRunThatOpenedRunsItsScripts(t *testing.T) {
	h := hooked(t)
	h.must(h.engine.AllowScripts(h.ctx, h.project, "d1"))
	r := h.manual("a")
	h.must(h.store.Write(h.ctx, func(tx nodes.Tx) error {
		r.Status = nodes.RunCancelled
		if err := tx.UpdateRun(r); err != nil {
			return err
		}
		return tx.AppendEvent(journal.Event{Scope: journal.Scope{Project: h.project, Task: r.Task, Run: r.ID},
			Type: nodes.PullOpened, Actor: journal.Reel, Version: "t", OccurredAt: h.engine.Now(), RecordedAt: h.engine.Now()})
	}))
	if got := h.unplanned(); len(got) != 0 {
		t.Errorf("%v", got)
	}
}
