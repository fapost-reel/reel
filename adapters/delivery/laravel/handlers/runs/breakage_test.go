package runs_test

import (
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/runs"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
)

type breakageForm struct {
	Run, ID, Title, Goal, Depth string
	Priority                    int
	Node                        string
	Stop                        int64
	Mending                     string
	Merged                      bool
}

// filing is the New task page of a breakage, and the form on it sent as it came.
func filing(e *reeltest.Env, run string, start bool) (breakageForm, reeltest.Page) {
	e.Helper()
	form := breakageFormOf(e, run)
	return form, sendBreakage(e, form, "mend", start)
}

// The id the form suggests is taken at the first press, also once an earlier task of the same check has it: the
// title, made of the names of the checks alone, is the same each time.
func TestTheSuggestedIDOfABreakageIsFree(t *testing.T) {
	t.Parallel()
	e, r, _ := redRun(t)
	at := "/projects/" + e.Project.ID + "/tasks"
	for _, want := range []string{"mend-the-red-check-go-tests-go-test-1", "mend-the-red-check-go-tests-go-test-2"} {
		var f *breakageForm
		e.Get(at+"/new?breakage="+r.ID).Prop(e, "breakage", &f)
		if f == nil || f.ID != want {
			t.Fatalf("%+v, want the id %q", f, want)
		}
		if said := fields(e, e.Post(at+"/new", at, body(map[string]any{"id": f.ID, "title": f.Title, "goal": f.Goal, "depth": f.Depth,
			"priority": f.Priority, "start": false, "breakage": f.Run, "node": f.Node, "stop": f.Stop,
			"mending": f.Mending, "merged": f.Merged}))); len(said) != 0 {
			t.Fatalf("%q: %v", f.ID, said)
		}
		if got := waitingOf(e, r).Breakage; got == nil || got.Task != f.ID {
			t.Fatalf("%+v", got)
		}
	}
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
	if err := e.Engine.NameBreakage(e.Ctx, nodes.BreakageAt{Run: r.ID, Node: "another", Stop: w.Stop}, "late"); err == nil {
		t.Error("a task was tied to a stop nobody saw")
	}
}

// breakageFormOf is the New task page of a breakage as it is filled in.
func breakageFormOf(e *reeltest.Env, run string) breakageForm {
	e.Helper()
	var form *breakageForm
	e.Get("/projects/"+e.Project.ID+"/tasks/new?breakage="+run).Prop(e, "breakage", &form)
	if form == nil {
		e.Fatal("nothing is filled in")
	}
	return *form
}

// sendBreakage sends the form, as it was filled in, under the id.
func sendBreakage(e *reeltest.Env, f breakageForm, id string, start bool) reeltest.Page {
	e.Helper()
	at := "/projects/" + e.Project.ID + "/tasks"
	return e.Post(at+"/new", at, body(map[string]any{"id": id, "title": f.Title, "goal": f.Goal, "depth": f.Depth,
		"priority": f.Priority, "start": start, "breakage": f.Run, "node": f.Node, "stop": f.Stop,
		"mending": f.Mending, "merged": f.Merged}))
}

// mendingFirst starts the task "first" beside the run that waits, in a tree of its own.
func mendingFirst(e *reeltest.Env) nodes.Run {
	e.Helper()
	chosen, err := e.Engine.PrepareBreakage(e.Ctx, e.Project.ID, "first", "abc")
	e.Must(err)
	run, err := e.Engine.StartFix(e.Ctx, e.Project.ID, "first", chosen, "/work/trees/first", nodes.Begun{Level: e.Project.Reach})
	e.Must(err)
	return run
}

// The link of a run to the task that mends what holds it is never replaced by a form that did not see it:
// the second task is refused before it is made.
func TestASecondTaskOfABreakageDoesNotReplaceTheFirst(t *testing.T) {
	t.Parallel()
	refused := func(e *reeltest.Env, r nodes.Run, f breakageForm, says string) {
		e.Helper()
		before := waitingOf(e, r).Breakage
		for _, start := range []bool{false, true} {
			said := refusal(e, sendBreakage(e, f, "second", start), "start")
			if !strings.Contains(said, "first") || !strings.Contains(said, says) {
				e.Errorf("start %v: %q", start, said)
			}
		}
		if made(e, "second") || decisions(e, r.ID, "breakage") != 1 {
			e.Errorf("second made %v, %d decisions", made(e, "second"), decisions(e, r.ID, "breakage"))
		}
		if got := waitingOf(e, r).Breakage; before == nil || got == nil || *got != *before {
			e.Errorf("%+v, want %+v", got, before)
		}
	}
	queued := func(e *reeltest.Env, r nodes.Run) {
		e.Helper()
		if said := fields(e, sendBreakage(e, breakageFormOf(e, r.ID), "first", false)); len(said) != 0 {
			e.Fatal(said)
		}
	}
	t.Run("filed from an old tab", func(t *testing.T) {
		t.Parallel()
		e, r, _ := redRun(t)
		old := breakageFormOf(e, r.ID)
		queued(e, r)
		refused(e, r, old, "since this form was filled in")
	})
	t.Run("under way", func(t *testing.T) {
		t.Parallel()
		e, r, _ := redRun(t)
		queued(e, r)
		again := breakageFormOf(e, r.ID)
		if again.Mending != "first" {
			t.Fatalf("%+v", again)
		}
		mendingFirst(e)
		refused(e, r, again, "under way")
		var f *breakageForm
		var gone string
		page := e.Get("/projects/" + e.Project.ID + "/tasks/new?breakage=" + r.ID)
		page.Prop(e, "breakage", &f)
		page.Prop(e, "mendsGone", &gone)
		if f != nil || !strings.Contains(gone, "under way") {
			t.Errorf("%+v %q", f, gone)
		}
	})
	t.Run("merged since", func(t *testing.T) {
		t.Parallel()
		e, r, _ := redRun(t)
		queued(e, r)
		mending := mendingFirst(e)
		e.Must(e.Engine.Cancel(e.Ctx, mending.ID, "not now"))
		old := breakageFormOf(e, r.ID)
		if old.Mending != "first" || old.Merged {
			t.Fatalf("%+v", old)
		}
		e.Must(e.Store.Write(e.Ctx, func(tx nodes.Tx) error {
			return tx.AppendEvent(journal.Event{Scope: journal.Scope{Project: mending.Project, Task: mending.Task, Run: mending.ID},
				Type: nodes.PullMerged, Actor: journal.Reel, Version: "reel-test"})
		}))
		refused(e, r, old, "was merged since")
		fresh := breakageFormOf(e, r.ID)
		if !fresh.Merged {
			t.Fatalf("%+v", fresh)
		}
		if said := fields(e, sendBreakage(e, fresh, "third", false)); len(said) != 0 || !made(e, "third") {
			t.Fatal(said)
		}
		if got := waitingOf(e, r).Breakage; got == nil || got.Task != "third" {
			t.Errorf("%+v", got)
		}
	})
}

// Of two presses at once the second finds what the first named for the red check, and makes no task.
func TestTwoTasksOfABreakageFiledAtOnce(t *testing.T) {
	t.Parallel()
	e, r, m := redRun(t)
	form := breakageFormOf(e, r.ID)
	d := e.Deps()
	m.takes = 300 * time.Millisecond
	d.Machine = m
	url := e.Serve(d)
	at := "/projects/" + e.Project.ID
	answers := make(chan string, 2)
	var presses []func() (int, string, error)
	for _, id := range []string{"one", "two"} {
		presses = append(presses, press(e, url, at+"/tasks/new?breakage="+r.ID, at+"/tasks", body(map[string]any{"id": id, "title": "t", "goal": "g",
			"priority": 0, "start": true, "breakage": r.ID, "node": form.Node, "stop": form.Stop, "mending": "", "merged": false})))
	}
	for _, p := range presses {
		go func() {
			status, text, err := p()
			if err != nil || status != 200 {
				text = "failed: " + text
			}
			answers <- text
		}()
	}
	said := <-answers + <-answers
	if strings.Contains(said, "failed: ") || made(e, "one") == made(e, "two") || decisions(e, r.ID, "breakage") != 1 ||
		!strings.Contains(said, "mends this red check and is under way") {
		t.Fatalf("one %v, two %v, %d decisions, %q", made(e, "one"), made(e, "two"), decisions(e, r.ID, "breakage"), said)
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
	moved.Prop(t, "mendsGone", &gone)
	if form != nil || gone == "" {
		t.Fatalf("%+v %q", form, gone)
	}
	said := refusal(e, e.Post(at+"/new", at, body(map[string]any{"id": "late", "title": "t", "goal": "g",
		"priority": 0, "start": false, "breakage": r.ID})), "start")
	if said == "" {
		t.Error("the task was taken")
	}
}
