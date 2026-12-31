package runs_test

import (
	"strings"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/runs"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
)

type breakageForm struct {
	Run, Title, Goal, Depth string
	Priority                int
	Node                    string
	Stop                    int64
}

// filing is the New task page of a breakage, and the form on it sent as it came.
func filing(e *reeltest.Env, run string, start bool) (breakageForm, reeltest.Page) {
	e.Helper()
	at := "/projects/" + e.Project.ID + "/tasks"
	var form *breakageForm
	e.Get(at+"/new?breakage="+run).Prop(e, "breakage", &form)
	if form == nil {
		e.Fatal("nothing is filled in")
	}
	return *form, e.Post(at+"/new", at, body(map[string]any{"id": "mend", "title": form.Title, "goal": form.Goal,
		"depth": form.Depth, "priority": form.Priority, "start": start, "breakage": form.Run, "node": form.Node, "stop": form.Stop}))
}

// A form filled in at one stop files nothing once the run waits at another.
func TestAFormOfAnEarlierStopFilesNothing(t *testing.T) {
	t.Parallel()
	e, r, _ := redRun(t)
	at := "/projects/" + e.Project.ID + "/tasks"
	w := waitingOf(e, r)
	said := refusal(e, e.Post(at+"/new", at, body(map[string]any{"id": "late", "title": "t", "goal": "g",
		"priority": 0, "start": false, "breakage": r.ID, "node": w.Node, "stop": w.Stop - 1})), "start")
	if !strings.Contains(said, "moved on") || waitingOf(e, r).Breakage != nil {
		t.Errorf("%q", said)
	}
	if err := e.Engine.NameBreakage(e.Ctx, r.ID, "another", w.Stop, "late"); err == nil {
		t.Error("a task was tied to a stop nobody saw")
	}
}

func waitingOf(e *reeltest.Env, r nodes.Run) (w runs.Waiting) {
	e.Helper()
	e.Get(path(e, r)).Prop(e, "waiting", &w)
	return w
}

// The mending run starts beside the waiting run, which says what it waits for and goes on as before: the
// stop an open page names is still the stop.
func TestABreakageIsFiledStartedAndWaitedFor(t *testing.T) {
	t.Parallel()
	e, r, _ := redRun(t)
	before := waitingOf(e, r)
	if before.Breakage != nil {
		t.Fatalf("%+v", before.Breakage)
	}
	form, page := filing(e, r.ID, true)
	if form.Run != r.ID || form.Depth != "hotfix" || form.Priority != 0 || !strings.Contains(form.Title, "go: tests (go test)") || !strings.Contains(form.Goal, "old TestA") {
		t.Fatalf("%+v", form)
	}
	list := allRuns(e)
	mending := list[len(list)-1]
	if len(list) != 2 || mending.Task != "mend" || !mending.OwnTree || !strings.HasSuffix(page.URL, path(e, mending)) {
		t.Fatalf("%d runs, %+v, %q, %s", len(list), mending, page.URL, page.Props["errors"])
	}
	if got := waitingOf(e, r).Breakage; got == nil || *got != (runs.Breakage{Task: "mend", Run: mending.ID, Open: true}) {
		t.Fatalf("%+v", got)
	}
	e.Must(e.Store.Write(e.Ctx, func(tx nodes.Tx) error {
		return tx.AppendEvent(journal.Event{Scope: journal.Scope{Project: mending.Project, Task: mending.Task, Run: mending.ID},
			Type: nodes.PullMerged, Actor: journal.Reel, Version: "reel-test"})
	}))
	if got := waitingOf(e, r).Breakage; got == nil || !got.Merged {
		t.Fatalf("%+v", got)
	}
	e.Post(path(e, r), path(e, r)+"/fresh", body(map[string]any{"node": before.Node, "stop": before.Stop}))
	if now := theRun(e, r.ID); now.Status != nodes.RunSuperseded {
		t.Errorf("not continued: %+v", now)
	}
}

// A queued task of a breakage is waited for too, and the person is led back to the run that waits. A run that
// moved on takes no task of its breakage.
func TestAQueuedBreakageIsWaitedFor(t *testing.T) {
	t.Parallel()
	e, r, m := redRun(t)
	_, page := filing(e, r.ID, false)
	if got := waitingOf(e, r).Breakage; got == nil || *got != (runs.Breakage{Task: "mend"}) || !strings.HasSuffix(page.URL, path(e, r)) {
		t.Fatalf("%+v at %q, %s", got, page.URL, page.Props["errors"])
	}
	_, err := m.ContinueOnFresh(e.Ctx, r.ID, func() func() { return func() {} })
	e.Must(err)
	at := "/projects/" + e.Project.ID + "/tasks"
	moved := e.Get(at + "/new?breakage=" + r.ID)
	var form *breakageForm
	var gone string
	moved.Prop(t, "breakage", &form)
	moved.Prop(t, "breakageGone", &gone)
	if form != nil || gone == "" {
		t.Fatalf("%+v %q", form, gone)
	}
	said := refusal(e, e.Post(at+"/new", at, body(map[string]any{"id": "late", "title": "t", "goal": "g",
		"priority": 0, "start": false, "breakage": r.ID})), "start")
	if said == "" {
		t.Error("the task was taken")
	}
}
