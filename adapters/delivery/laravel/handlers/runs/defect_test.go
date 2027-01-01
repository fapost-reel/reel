package runs_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/adapters/store/sqlite"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

// merged is an environment with a completed run of task "a" whose pull request is merged, and the page
// served with its machine.
func merged(t *testing.T) (*reeltest.Env, nodes.Run, *machine) {
	t.Helper()
	e, m := shipping(t, reach.Merge)
	r := shippedForMerge(e, "a", strings.Repeat("0", 40))
	e.Must(e.Engine.Landed(e.Ctx, r.ID, e.Engine.Now()))
	return e, r, m
}

func defectsOf(e *reeltest.Env, r nodes.Run) (d *acts.Defects) {
	e.Helper()
	var shown struct{ Defects *acts.Defects }
	e.Get(path(e, r)).Prop(e, "run", &shown)
	return shown.Defects
}

// marking presses "Mark a defect" of a run's page.
func marking(e *reeltest.Env, r nodes.Run, text string) reeltest.Page {
	e.Helper()
	return e.Post(path(e, r), path(e, r)+"/defect", body(map[string]any{"why": text}))
}

// markedRun is a merged run with one mark, and the mark's number.
func markedRun(t *testing.T) (*reeltest.Env, nodes.Run, *machine, int64) {
	t.Helper()
	e, r, m := merged(t)
	marking(e, r, "500 on the login page")
	d := defectsOf(e, r)
	if d == nil || len(d.Marks) != 1 {
		t.Fatalf("not marked: %+v", d)
	}
	return e, r, m, d.Marks[0].Mark
}

type defectForm struct {
	Run, Title, Goal, ID, Mending string
	Mark                          int64
}

// defectFormOf is what the New task page of a defect is filled with.
func defectFormOf(e *reeltest.Env, r nodes.Run, mark int64) defectForm {
	e.Helper()
	var f *defectForm
	e.Get("/projects/"+e.Project.ID+"/tasks/new?defect="+r.ID+"&mark="+strconv.FormatInt(mark, 10)).Prop(e, "defect", &f)
	if f == nil {
		e.Fatal("nothing is filled in")
	}
	return *f
}

// sendDefect sends the form of a defect as it came, under the id.
func sendDefect(e *reeltest.Env, f defectForm, id string, start bool) reeltest.Page {
	e.Helper()
	at := "/projects/" + e.Project.ID + "/tasks"
	return e.Post(at+"/new", at, body(map[string]any{"id": id, "title": f.Title, "goal": f.Goal,
		"priority": 2, "start": start, "defect": f.Run, "mark": f.Mark, "mending": f.Mending}))
}

// mending is the New task page of a defect, and the form on it sent as it came.
func mending(e *reeltest.Env, r nodes.Run, mark int64, id string, start bool) (defectForm, reeltest.Page) {
	e.Helper()
	f := defectFormOf(e, r, mark)
	return f, sendDefect(e, f, id, start)
}

// The id the form suggests is taken at the first press: for each mark of a run with a long id, and for a
// second task of one mark.
func TestTheSuggestedIDOfAMendingTaskIsFree(t *testing.T) {
	t.Parallel()
	e, _ := shipping(t, reach.Merge)
	r := shippedForMerge(e, "REEL-999-"+strings.Repeat("long-", 10)+"name", strings.Repeat("0", 40))
	e.Must(e.Engine.Landed(e.Ctx, r.ID, e.Engine.Now()))
	marking(e, r, "500 on the login page")
	marking(e, r, "the list is empty")
	marks := defectsOf(e, r).Marks
	var taken []string
	for _, mark := range []int64{marks[0].Mark, marks[1].Mark, marks[0].Mark} {
		f := defectFormOf(e, r, mark)
		if len(f.ID) > 64 || f.ID != strings.ToLower(f.ID) || !strings.HasPrefix(f.ID, "mend-reel-999-long-") {
			t.Fatalf("%q", f.ID)
		}
		if said := fields(e, sendDefect(e, f, f.ID, false)); len(said) != 0 {
			t.Fatalf("%q: %v", f.ID, said)
		}
		taken = append(taken, f.ID)
	}
	if got := linked(e, r); !slices.Equal(got, taken) || taken[0] == taken[1] || taken[1] == taken[2] || taken[0] == taken[2] {
		t.Errorf("%q %q", got, taken)
	}
}

// A second task does not take the place of the first without a word: not from a form filled in before the
// first was filed, and not while the first is under way.
func TestASecondTaskDoesNotReplaceTheFirstSilently(t *testing.T) {
	t.Parallel()
	refused := func(e *reeltest.Env, r nodes.Run, f defectForm, says string) {
		e.Helper()
		for _, start := range []bool{false, true} {
			said := refusal(e, sendDefect(e, f, "second", start), "start")
			if !strings.Contains(said, "first") || !strings.Contains(said, says) {
				t.Errorf("start %v: %q", start, said)
			}
		}
		if got := linked(e, r); made(e, "second") || !slices.Equal(got, []string{"first"}) {
			t.Errorf("%q", got)
		}
	}
	t.Run("filed from an old tab", func(t *testing.T) {
		t.Parallel()
		e, r, _, mark := markedRun(t)
		old := defectFormOf(e, r, mark)
		mending(e, r, mark, "first", false)
		refused(e, r, old, "since this form was filled in")
	})
	t.Run("under way", func(t *testing.T) {
		t.Parallel()
		e, r, _, mark := markedRun(t)
		mending(e, r, mark, "first", false)
		again := defectFormOf(e, r, mark)
		if again.Mending != "first" {
			t.Fatalf("%+v", again)
		}
		_, err := e.Engine.StartManual(e.Ctx, e.Project.ID, "first", "abc")
		e.Must(err)
		refused(e, r, again, "under way")
		var f *defectForm
		var gone string
		page := e.Get("/projects/" + e.Project.ID + "/tasks/new?defect=" + r.ID + "&mark=" + strconv.FormatInt(mark, 10))
		page.Prop(e, "defect", &f)
		page.Prop(e, "mendsGone", &gone)
		if f != nil || !strings.Contains(gone, "under way") {
			t.Errorf("%+v %q", f, gone)
		}
	})
}

// Of two presses at once the second finds what the first named for the mark, and makes no task.
func TestTwoTasksOfAMarkFiledAtOnce(t *testing.T) {
	t.Parallel()
	e, r, _, mark := markedRun(t)
	d := e.Deps()
	d.Machine = &machine{e: e, takes: 300 * time.Millisecond}
	url := e.Serve(d)
	at := "/projects/" + e.Project.ID
	from := at + "/tasks/new?defect=" + r.ID + "&mark=" + strconv.FormatInt(mark, 10)
	answers := make(chan string, 2)
	var presses []func() (int, string, error)
	for _, id := range []string{"one", "two"} {
		presses = append(presses, press(e, url, from, at+"/tasks", body(map[string]any{"id": id, "title": "t", "goal": "g",
			"priority": 2, "start": true, "defect": r.ID, "mark": mark, "mending": ""})))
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
	if strings.Contains(said, "failed: ") || made(e, "one") == made(e, "two") || len(linked(e, r)) != 1 || !strings.Contains(said, "mends this mark and is under way") {
		t.Fatalf("one %v, two %v, linked %q, %q", made(e, "one"), made(e, "two"), linked(e, r), said)
	}
}

// linked are the tasks of the defect records of a run.
func linked(e *reeltest.Env, r nodes.Run) (out []string) {
	e.Helper()
	e.Must(e.Store.Read(e.Ctx, func(tx nodes.Tx) error {
		list, err := tx.Decisions(r.ID)
		for _, d := range list {
			if d.Kind == "defect_task" {
				out = append(out, d.Choice)
			}
		}
		return err
	}))
	return out
}

// A mark is there after Reel was stopped and started again.
func TestAMarkIsThereAfterARestart(t *testing.T) {
	t.Parallel()
	e, m := shipping(t, reach.Merge)
	r := shippedForMerge(e, "a", strings.Repeat("0", 40))
	e.Must(e.Engine.Landed(e.Ctx, r.ID, e.Engine.Now()))
	// The first Reel is a copy whose server ends with the subtest.
	t.Run("mark", func(t *testing.T) {
		first := *e
		first.T = t
		serveWith(&first, m)
		marking(&first, r, "  500 on\n the login page")
	})
	e.Must(e.Store.Close())
	store, err := sqlite.Open(e.Ctx, e.Dir)
	e.Must(err)
	t.Cleanup(func() { _ = store.Close() })
	engine := *e.Engine
	engine.Store = store
	e.Store, e.Engine = store, &engine
	serveWith(e, &machine{e: e})
	d := defectsOf(e, r)
	if d == nil || d.State != acts.Marked || len(d.Marks) != 1 || d.Marks[0].Text != "500 on the login page" || d.Marks[0].By != "person" {
		t.Fatalf("%+v", d)
	}
}

// A run that is not merged has nothing to mark and is refused by the server.
func TestAnUnmergedRunTakesNoMark(t *testing.T) {
	t.Parallel()
	commit := strings.Repeat("0", 40)
	for name, made := range map[string]func(e *reeltest.Env) nodes.Run{
		"completed": func(e *reeltest.Env) nodes.Run { return shippedForMerge(e, "a", commit) },
		"left open": func(e *reeltest.Env) nodes.Run {
			r := shippedForMerge(e, "a", commit)
			e.Must(e.Engine.Pull(e.Ctx, r.ID, false, "a check failed"))
			return r
		},
		"running": func(e *reeltest.Env) nodes.Run { return e.Start("a") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e, _ := shipping(t, reach.Merge)
			r := made(e)
			if d := defectsOf(e, r); d != nil {
				t.Fatalf("%+v", d)
			}
			if said := refusal(e, marking(e, r, "the list is empty"), "action"); !strings.Contains(said, "merged") {
				t.Errorf("%q", said)
			}
			if d := defectsOf(e, r); d != nil {
				t.Errorf("%+v", d)
			}
			// Its form of a task is not filled in either.
			at := "/projects/" + e.Project.ID + "/tasks"
			page := e.Get(at + "/new?defect=" + r.ID + "&mark=1")
			var f *defectForm
			var gone string
			page.Prop(e, "defect", &f)
			page.Prop(e, "mendsGone", &gone)
			if f != nil || !strings.HasPrefix(gone, "Nothing is filled in") {
				t.Errorf("%+v %q", f, gone)
			}
		})
	}
}

// A run is marked on the address of its own project alone.
func TestAMarkOfAnotherProjectIsRefused(t *testing.T) {
	t.Parallel()
	e, r, _ := merged(t)
	other := e.AddProject("other")
	from := path(e, r)
	e.Post(from, "/projects/"+other.ID+"/runs/"+r.ID+"/defect", body(map[string]any{"why": "the list is empty"}))
	if d := defectsOf(e, r); d == nil || d.State != acts.NotMarked || len(d.Marks) != 0 {
		t.Errorf("%+v", d)
	}
}

// Without a mark the page says "not marked"; a mark files no task; a mark taken back is no defect and
// stays in the history.
func TestAMarkIsMadeAndTakenBack(t *testing.T) {
	t.Parallel()
	e, r, _ := merged(t)
	if d := defectsOf(e, r); d == nil || d.State != acts.NotMarked || len(d.Marks) != 0 {
		t.Fatalf("%+v", d)
	}
	if said := refusal(e, marking(e, r, strings.Repeat("я", 1001)), "action"); !strings.Contains(said, "1000") {
		t.Errorf("%q", said)
	}
	marking(e, r, "500 on the login page")
	d := defectsOf(e, r)
	if d == nil || len(d.Marks) != 1 || len(queue(e)) != 0 || len(allRuns(e)) != 1 || len(linked(e, r)) != 0 {
		t.Fatalf("%+v %v", d, queue(e))
	}
	if said := refusal(e, marking(e, r, "500 on the login page"), "action"); !strings.Contains(said, "marked already") {
		t.Errorf("%q", said)
	}
	back := body(map[string]any{"mark": d.Marks[0].Mark})
	e.Post(path(e, r), path(e, r)+"/defect/back", back)
	d = defectsOf(e, r)
	if d.State != acts.NotMarked || len(d.Marks) != 0 || len(d.TakenBack) != 1 {
		t.Fatalf("%+v", d)
	}
	if said := refusal(e, e.Post(path(e, r), path(e, r)+"/defect/back", back), "action"); !strings.Contains(said, "taken back") {
		t.Errorf("%q", said)
	}
	var shown struct {
		History []struct{ Kind, Choice, Reason string }
	}
	e.Get(path(e, r)).Prop(e, "run", &shown)
	raw, err := json.Marshal(shown.History)
	e.Must(err)
	for _, line := range []string{`"Choice":"marked","Reason":"500 on the login page"`, `"Choice":"taken_back","Reason":"500 on the login page"`} {
		if !strings.Contains(string(raw), line) {
			t.Errorf("the history lacks %s: %s", line, raw)
		}
	}
}

// The form is filled from the records, with Reel's words first, and the address holds no text.
func TestTheFormOfADefectIsFilledIn(t *testing.T) {
	t.Parallel()
	e, r, _, mark := markedRun(t)
	var f *defectForm
	e.Get("/projects/"+e.Project.ID+"/tasks/new?defect="+r.ID+"&mark="+strconv.FormatInt(mark, 10)).Prop(e, "defect", &f)
	if f == nil || f.Run != r.ID || f.Mark != mark || f.Title != "Mend what a broke: 500 on the login page" ||
		!strings.Contains(f.Goal, "task a") || !strings.Contains(f.Goal, "500 on the login page") || strings.HasPrefix(f.Goal, "500") || strings.HasPrefix(f.Goal, "#") {
		t.Fatalf("%+v", f)
	}
}

// A task filed to mend a defect is linked to it once on every way it comes to be, and not where none was
// made.
func TestTheTaskOfADefectIsLinkedOnce(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		start  bool
		setup  func(e *reeltest.Env, m *machine)
		links  int
		landed func(e *reeltest.Env, r nodes.Run) string
	}{
		"started": {start: true, links: 1},
		"started and not run": {start: true, links: 1, setup: func(_ *reeltest.Env, m *machine) {
			m.startNew = fmt.Errorf("%w: no instruction", nodes.ErrTaskSaved)
		}},
		"checkout taken": {start: true, links: 1, setup: func(e *reeltest.Env, _ *machine) { e.Start("busy") },
			landed: func(e *reeltest.Env, _ nodes.Run) string {
				return "/projects/" + e.Project.ID + "/tasks/new?queued=mend&taken=1"
			}},
		"queued": {links: 1, landed: func(e *reeltest.Env, r nodes.Run) string { return path(e, r) }},
		"saved and not queued": {links: 1, setup: func(e *reeltest.Env, _ *machine) {
			e.Must(os.MkdirAll(filepath.Join(e.Project.Path, ".ai", "runtime"), 0o755))
			e.Must(os.WriteFile(filepath.Join(e.Project.Path, ".ai", "runtime", "revision"), nil, 0o644))
		}},
		"refused": {start: true, setup: func(_ *reeltest.Env, m *machine) { m.startNew = errors.New("the checkout is not clean") }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e, r, m, mark := markedRun(t)
			if c.setup != nil {
				c.setup(e, m)
			}
			_, page := mending(e, r, mark, "mend", c.start)
			if got := linked(e, r); len(got) != c.links || c.links == 1 && got[0] != "mend" {
				t.Fatalf("%q, %s", got, page.Props["errors"])
			}
			if c.landed != nil && page.URL != c.landed(e, r) {
				t.Errorf("at %q", page.URL)
			}
			d := defectsOf(e, r)
			if c.links == 1 && (d.Marks[0].Task == nil || d.Marks[0].Task.Task != "mend") || c.links == 0 && d.Marks[0].Task != nil {
				t.Errorf("%+v", d.Marks[0].Task)
			}
		})
	}
}

// A mark taken back after the form was filled in files nothing, and a form names one thing it mends.
func TestAFormOfAMarkThatIsGoneFilesNothing(t *testing.T) {
	t.Parallel()
	e, r, _, mark := markedRun(t)
	at := "/projects/" + e.Project.ID + "/tasks"
	send := func(more map[string]any) string {
		data := map[string]any{"id": "late", "title": "t", "goal": "g", "priority": 2, "start": false, "defect": r.ID, "mark": mark}
		for k, v := range more {
			data[k] = v
		}
		return refusal(e, e.Post(at+"/new", at, body(data)), "start")
	}
	if said := send(map[string]any{"breakage": r.ID}); said == "" {
		t.Error("a task that mends two things was taken")
	}
	e.Must(e.Engine.TakeDefectBack(e.Ctx, r.ID, mark))
	if said := send(nil); !strings.Contains(said, "taken back") {
		t.Errorf("%q", said)
	}
	if made(e, "late") || len(queue(e)) != 0 || len(linked(e, r)) != 0 {
		t.Error("a task was made")
	}
}
