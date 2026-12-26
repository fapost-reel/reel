package runs_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/hooks"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
)

// askedScripts keeps the presses that need the default branch.
type askedScripts struct{ calls []string }

func (a *askedScripts) AskScript(_ context.Context, project, run, path string, _ int64) error {
	a.calls = append(a.calls, project+" "+run+" "+path)
	return nil
}

func (a *askedScripts) ReadScripts(context.Context, string) (lead.ProjectScripts, error) {
	return lead.ProjectScripts{}, nil
}

func (a *askedScripts) AllowScripts(context.Context, string, string) error { return nil }

const announceScript = ".reel/hooks/announce.sh"

// A run shows the scripts of its merge and the list a word; each press names the state it saw, and a
// second one, or one through another project, does nothing.
func TestTheScriptsOfARunsMerge(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	presses := &askedScripts{}
	d := e.Deps()
	d.Scripts = presses
	e.Serve(d)
	r := e.Start("a")
	e.Must(e.Store.Write(e.Ctx, func(tx nodes.Tx) error {
		r.Status = nodes.RunCompleted
		return tx.UpdateRun(r)
	}))
	e.Must(e.Engine.AllowScripts(e.Ctx, e.Project.ID, "d1"))
	e.Must(e.Engine.Pull(e.Ctx, r.ID, true, ""))
	e.Must(e.Engine.PlanScripts(e.Ctx, r.ID, nodes.ScriptPlan{Commit: "c", Digest: "d1",
		Scripts: []nodes.ScriptEntry{{Run: announceScript, Timeout: 30 * time.Minute, Ask: true}}}))
	address := "/projects/" + e.Project.ID + "/runs/" + r.ID

	type script struct {
		Path, State, Held string
		Seq, TimeoutMs    int64
	}
	read := func() (one script, word string) {
		t.Helper()
		page := e.Get(address)
		var run struct{ Scripts *struct{ List []script } }
		page.Prop(e, "run", &run)
		var list []struct{ Script string }
		page.Prop(e, "runs", &list)
		if run.Scripts == nil || len(run.Scripts.List) != 1 || len(list) != 1 {
			t.Fatalf("%+v, %+v", run.Scripts, list)
		}
		return run.Scripts.List[0], list[0].Script
	}
	press := func(to, action string, seq int64) (int, string) {
		t.Helper()
		body, err := json.Marshal(map[string]any{"script": announceScript, "seq": seq})
		e.Must(err)
		page := e.Post(address, to+"/scripts/"+action, string(body))
		if page.Status != 200 {
			return page.Status, ""
		}
		return page.Status, refusal(e, page, "action")
	}

	shown, word := read()
	if shown.Path != announceScript || shown.State != "held" || shown.Held != "asks" || shown.TimeoutMs != 1_800_000 || word != "waits" {
		t.Fatalf("%+v, %q", shown, word)
	}
	if status, _ := press("/projects/other/runs/"+r.ID, "leave", shown.Seq); status != 404 {
		t.Errorf("through another project: %d", status)
	}
	if _, why := press(address, "stop", shown.Seq); why == "" {
		t.Error("what does not run was stopped")
	}
	press(address, "run", shown.Seq)
	if len(presses.calls) != 1 || presses.calls[0] != e.Project.ID+" "+r.ID+" "+announceScript {
		t.Errorf("run: %v", presses.calls)
	}
	if _, why := press(address, "leave", shown.Seq); why != "" {
		t.Errorf("leave: %s", why)
	}
	if now, word := read(); now.State != "left" || word != "" {
		t.Errorf("%+v, %q", now, word)
	}
	if _, why := press(address, "leave", shown.Seq); why == "" {
		t.Error("an old page did something")
	}
}

// The page has the rows and the problems of both moments, each with its moment, and the list a word for
// them.
func TestTheScriptsOfBothMomentsOfARun(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	e.Serve(e.Deps())
	r := e.Start("a")
	e.Must(e.Engine.AllowScripts(e.Ctx, e.Project.ID, "d1"))
	e.Must(e.Store.Write(e.Ctx, func(tx nodes.Tx) error {
		r.Status = nodes.RunCompleted
		if err := tx.UpdateRun(r); err != nil {
			return err
		}
		// One moment, as the engine writes it: an event that occurred before it was recorded was found late.
		at := time.Now()
		return tx.AppendEvent(journal.Event{Scope: journal.Scope{Project: e.Project.ID, Task: r.Task, Run: r.ID},
			Type: nodes.PullOpened, Actor: journal.Reel, Version: "t", OccurredAt: at, RecordedAt: at})
	}))
	e.Must(e.Engine.Pull(e.Ctx, r.ID, true, ""))
	e.Must(e.Engine.PlanScripts(e.Ctx, r.ID, nodes.ScriptPlan{Moment: hooks.Opened, Commit: "c", Digest: "d1",
		Scripts: []nodes.ScriptEntry{{Run: announceScript, Timeout: time.Minute, Ask: true}}}))
	e.Must(e.Engine.PlanScripts(e.Ctx, r.ID, nodes.ScriptPlan{Commit: "c", Digest: "d1", Problem: "schema"}))
	page := e.Get("/projects/" + e.Project.ID + "/runs/" + r.ID)
	var run struct {
		Scripts *struct {
			List     []struct{ Path, Moment string }
			Problems []struct {
				Text, Moment string
				Seq          int64
				Left         bool
			}
		}
	}
	page.Prop(e, "run", &run)
	s := run.Scripts
	if s == nil || len(s.List) != 1 || s.List[0].Moment != "opened" || len(s.Problems) != 1 || s.Problems[0].Moment != "merged" ||
		s.Problems[0].Text != "schema" || s.Problems[0].Seq == 0 {
		t.Fatalf("%+v", s)
	}
	var list []struct{ Script string }
	page.Prop(e, "runs", &list)
	if len(list) != 1 || list[0].Script != "waits" {
		t.Errorf("%+v", list)
	}
}
