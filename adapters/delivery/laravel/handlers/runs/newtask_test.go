package runs_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/runs"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

// StartNew stands for the leader's: a manual run in the checkout makes it taken, and what
// startNew says is answered before anything is made.
func (m *machine) StartNew(ctx context.Context, project string, task nodes.NewTask) (nodes.Run, error) {
	m.mu.Lock()
	err := m.startNew
	m.mu.Unlock()
	if err != nil {
		return nodes.Run{}, err
	}
	if err := m.e.Engine.CheckTask(ctx, project, task); err != nil {
		return nodes.Run{}, err
	}
	for _, r := range allRuns(m.e) {
		if !r.Status.Finished() && r.Mode == nodes.Manual {
			return nodes.Run{}, &nodes.CheckoutBusy{Kind: nodes.BusyRun, Task: r.Task, Run: r.ID, Copy: true}
		}
	}
	time.Sleep(m.takes)
	if err := m.e.Engine.CreateTask(ctx, project, task); err != nil {
		return nodes.Run{}, err
	}
	return m.e.Engine.StartManual(ctx, project, task.ID, "abc")
}

type form struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Goal     string `json:"goal"`
	Priority *int   `json:"priority,omitempty"`
	Depth    string `json:"depth,omitempty"`
	Start    bool   `json:"start"`
	How      string `json:"how,omitempty"`
	Seen     string `json:"seen,omitempty"`
}

func filled(id string, start bool) form {
	priority := 4
	return form{ID: id, Title: "A change", Goal: "It changes.", Priority: &priority, Start: start}
}

// submit presses a button of the form.
func submit(e *reeltest.Env, f form) reeltest.Page {
	e.Helper()
	at := "/projects/" + e.Project.ID
	return e.Post(at+"/tasks/new", at+"/tasks", body(f))
}

type shownQueued struct {
	ID, Class, Why, Run string
	Taken               bool
}

func queuedProp(e *reeltest.Env, p reeltest.Page) (q *shownQueued) {
	e.Helper()
	p.Prop(e, "queued", &q)
	return q
}

func queue(e *reeltest.Env) []nodes.Queued {
	e.Helper()
	list, err := e.Engine.Tasks.Queue(e.Project.Path)
	e.Must(err)
	return list.Items
}

func made(e *reeltest.Env, id string) bool {
	e.Helper()
	_, err := e.Engine.Tasks.Read(e.Project.Path, id)
	if err != nil && !errors.Is(err, nodes.ErrNotFound) {
		e.Fatal(err)
	}
	return err == nil
}

func fields(e *reeltest.Env, p reeltest.Page) (errs map[string]string) {
	e.Helper()
	p.Prop(e, "errors", &errs)
	return errs
}

func TestTheNewTaskPage(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	serveWith(e, &machine{e: e})
	at := "/projects/" + e.Project.ID
	page := e.Get(at + "/tasks/new")
	if page.Component != "NewTask" {
		t.Fatalf("%d %q", page.Status, page.Component)
	}
	var routes struct {
		Error   string
		Classes []struct {
			Class  string
			Stages []struct {
				Name, Writes string
				Executor     struct{ Runtime, Provider, Model string }
			}
		}
	}
	page.Prop(e, "routes", &routes)
	if routes.Error != "" || len(routes.Classes) != 1 || routes.Classes[0].Class != "T1" {
		t.Fatalf("%+v", routes)
	}
	stages := routes.Classes[0].Stages
	if len(stages) != 4 || stages[0].Name != "analyze" || stages[0].Writes != "specification" || stages[0].Executor.Model != "sonnet" {
		t.Errorf("%+v", stages)
	}
	var startable string
	page.Prop(e, "startable", &startable)
	if startable != "" || queuedProp(e, page) != nil {
		t.Errorf("startable %q, queued %s", startable, page.Props["queued"])
	}
	var project struct{ ID string }
	page.Prop(e, "project", &project)
	if project.ID != e.Project.ID {
		t.Errorf("the frame is of %q", project.ID)
	}
}

func TestANewTaskIsStarted(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	serveWith(e, &machine{e: e})
	f := filled("a", true)
	f.ID, f.Title = " a ", "  A\n  change "
	page := submit(e, f)
	runs := allRuns(e)
	if len(runs) != 1 || runs[0].Task != "a" || runs[0].Mode != nodes.Manual || page.URL != "/projects/"+e.Project.ID+"/runs/"+runs[0].ID {
		t.Fatalf("%q %+v %s", page.URL, runs, page.Props["errors"])
	}
	files, err := e.Engine.Tasks.Read(e.Project.Path, "a")
	e.Must(err)
	want := "# A change\n\n## Goal\n\nIt changes.\n"
	if string(files.Brief) != want || files.Class != "" || files.Status != "active" {
		t.Errorf("%q %+v", files.Brief, files)
	}
	if got := queue(e); len(got) != 0 {
		t.Errorf("queued: %v", got)
	}
}

// Both buttons end in the queue file, the one that starts only while the checkout is taken.
func TestANewTaskIsFiled(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	serveWith(e, &machine{e: e})
	at := "/projects/" + e.Project.ID
	f := filled("a", false)
	*f.Priority = 0
	page := submit(e, f)
	if page.URL != at+"/tasks/new?queued=a" || len(allRuns(e)) != 0 {
		t.Fatalf("%q %s", page.URL, page.Props["errors"])
	}
	if q := queuedProp(e, page); q == nil || *q != (shownQueued{ID: "a"}) {
		t.Errorf("%s", page.Props["queued"])
	}
	text, err := os.ReadFile(filepath.Join(e.Project.Path, ".ai", "runtime", "queue"))
	e.Must(err)
	if !strings.Contains(string(text), "item\ttask:a\t-\t") || !strings.HasSuffix(strings.TrimSpace(string(text)), "\t0") {
		t.Errorf("the queue file: %q", text)
	}
	// The address is only believed as far as the queue file goes.
	for _, query := range []string{"?queued=b", "?queued=b&taken=1", "?taken=1", "?queued=../a"} {
		if q := queuedProp(e, e.Get(at+"/tasks/new"+query)); q != nil {
			t.Errorf("%s: %+v", query, q)
		}
	}
}

// A run of Reel's own that is under way is no reason the autopilot leaves a task, so the page gives
// none.
func TestAFiledTaskReelRunsIsNotSaidToBeLeft(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	serveWith(e, &machine{e: e})
	submit(e, filled("a", false))
	_, err := e.Engine.StartManual(e.Ctx, e.Project.ID, "a", "abc")
	e.Must(err)
	page := e.Get("/projects/" + e.Project.ID + "/tasks/new?queued=a")
	if q := queuedProp(e, page); q == nil || q.ID != "a" || q.Why != "" || q.Run == "" {
		t.Errorf("%s", page.Props["queued"])
	}
}

func TestATakenCheckoutFilesTheTask(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	e.Start("busy")
	serveWith(e, &machine{e: e})
	f := filled("a", true)
	*f.Priority = 2
	page := submit(e, f)
	if page.URL != "/projects/"+e.Project.ID+"/tasks/new?queued=a&taken=1" || len(allRuns(e)) != 1 {
		t.Fatalf("%q %s", page.URL, page.Props["errors"])
	}
	if q := queuedProp(e, page); q == nil || q.ID != "a" || !q.Taken {
		t.Errorf("%s", page.Props["queued"])
	}
	file, err := os.ReadFile(filepath.Join(e.Project.Path, ".ai", "runtime", "queue"))
	e.Must(err)
	if got := queue(e); len(got) != 1 || got[0].ID != "a" || !strings.HasSuffix(strings.TrimSpace(string(file)), "\t2") {
		t.Errorf("%v %q", got, file)
	}
}

// Each way does what it says, with the task made once. A checkout that was chosen and is busy is no longer
// traded for the queue, from which the autopilot would take and merge the task: it says that a copy starts.
func TestANewTaskStartsTheWayThatWasChosen(t *testing.T) {
	t.Parallel()
	for how, mode := range map[string]nodes.Mode{"queue": "", "now": nodes.AutopilotFree, "copy": nodes.Manual, "checkout": ""} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			e := reeltest.New(t)
			e.Must(e.Engine.SetAutopilot(e.Ctx, e.Project.ID, nodes.Free))
			e.Start("busy")
			serveWith(e, &machine{e: e})
			f := form{ID: "a", Title: "A change", Goal: "It changes.", How: how, Seen: "free merge"}
			if how == "queue" {
				f.Priority = new(int)
			}
			page := submit(e, f)
			errs, list := fields(e, page), allRuns(e)
			if made(e, "a") != (how == "queue" || mode != "") || (len(queue(e)) == 1) != (how == "queue") || (len(list) == 2) != (mode != "") {
				t.Fatalf("made %v, %d queued, %d runs, %v", made(e, "a"), len(queue(e)), len(list), errs)
			}
			if mode != "" && (list[1].Mode != mode || list[1].InCheckout() || page.URL != path(e, list[1])) {
				t.Errorf("%+v at %q", list[1], page.URL)
			}
			if how == "checkout" && (errs["start"] != "The run of busy works in your checkout." || !strings.Contains(errs["copy"], "starts from the newest main")) {
				t.Errorf("%v", errs)
			}
		})
	}
}

// Whatever else refuses a start, such as changes in the checkout, is shown and files nothing: the
// autopilot would take the task a person meant to lead.
func TestARefusedStartFilesNothing(t *testing.T) {
	t.Parallel()
	for name, refused := range map[string]error{
		"changes":          &nodes.CheckoutBusy{Kind: nodes.BusyChanges, Files: []string{"a.go"}, Copy: true},
		"a session of Jig": &nodes.CheckoutBusy{Kind: nodes.BusySession, Task: "b", Copy: true},
		// The leader wraps a kind and its cause, which is one reason and no list of them.
		"a rule": fmt.Errorf("%w: the work could not be sent: %w", nodes.ErrRefused, errors.New("no account")),
		// Longer than the session cookie, which would lose it.
		"a long one": errors.New("the checkout /x is not clean: " + strings.Repeat("a/changed/file.go, ", 500)),
	} {
		e := reeltest.New(t)
		serveWith(e, &machine{e: e, startNew: refused})
		page := submit(e, filled("a", true))
		if got := refusal(e, page, "start"); got == "" || strings.Contains(got, "refused: ") {
			t.Errorf("%s: %q", name, got)
		}
		if got := refusal(e, page, "start"); name == "a rule" && got != "The work could not be sent: no account." {
			t.Errorf("%s: %q", name, got)
		}
		if made(e, "a") || len(queue(e)) != 0 || page.URL != "/projects/"+e.Project.ID+"/tasks/new" {
			t.Errorf("%s: something was done, %q", name, page.URL)
		}
	}
}

func TestAnAccountToChooseFilesNothing(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	serveWith(e, &machine{e: e, startNew: &runs.ChooseAccount{Logins: []string{"ada", "bob"}, Service: "GitHub", Err: errors.New("several")}})
	page := submit(e, filled("a", true))
	errs := fields(e, page)
	if errs["accounts"] != "ada,bob" || !strings.Contains(errs["start"], "Choose the GitHub account") || made(e, "a") {
		t.Errorf("%v", errs)
	}
}

// Every field that is wrong is told at once, and the id that is taken with them.
func TestEveryWrongFieldIsTold(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	task(e, "a", process.T1)
	serveWith(e, &machine{e: e})
	bad := 9
	errs := fields(e, submit(e, form{ID: "a", Title: " ", Goal: " ", Priority: &bad, Start: true}))
	for field, says := range map[string]string{
		"id":       "a is taken. Give the task another id.",
		"title":    "Give the task a title. It names the run and the pull request.",
		"goal":     "Say what to do and why. The agents work from it.",
		"priority": "priority",
	} {
		if !strings.Contains(errs[field], says) {
			t.Errorf("%s: %q", field, errs[field])
		}
	}
	if errs["start"] != "" {
		t.Errorf("start: %q", errs["start"])
	}

	// A refusal of the whole task does not hide the field's: each stays where it belongs.
	f := filled("a", false)
	f.Goal = "Use " + "gh" + "p_" + strings.Repeat("aB3d", 10) + "\n\nSpec: .ai/specs/one/\nSpec: .ai/specs/two/"
	errs = fields(e, submit(e, f))
	if errs["id"] != "a is taken. Give the task another id." || !strings.Contains(errs["start"], "specification") {
		t.Errorf("together: %v", errs)
	}

	for id, says := range map[string]string{"": "Give the task an id", "a..b": "letters", strings.Repeat("x", 5000): "letters"} {
		f := filled(id, false)
		if got := refusal(e, submit(e, f), "id"); !strings.Contains(got, says) {
			t.Errorf("id of %d: %q", len(id), got)
		}
	}
	f = filled("b", false)
	f.Goal = "# Background"
	if got := refusal(e, submit(e, f), "goal"); !strings.Contains(got, "heading") {
		t.Errorf("a goal under a heading: %q", got)
	}
	f = filled("b", false)
	f.Goal = "Use " + "gh" + "p_" + strings.Repeat("aB3d", 10)
	if got := refusal(e, submit(e, f), "start"); !strings.Contains(got, "GitHub token") || strings.Contains(got, "aB3d") {
		t.Errorf("a key: %q", got)
	}
	if made(e, "b") || len(queue(e)) != 0 {
		t.Error("something was made")
	}
}

// A priority that is left out is not the most urgent one.
func TestAMissingPriorityIsAnError(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	serveWith(e, &machine{e: e})
	for _, start := range []bool{false, true} {
		f := filled("a", start)
		f.Priority = nil
		if got := refusal(e, submit(e, f), "priority"); got == "" || made(e, "a") {
			t.Errorf("start %v: %q", start, got)
		}
	}
}

// The session is a cookie of 4096 bytes: flashed as old input, a long text would take the errors
// with it, and the page would read the answer as success.
func TestALongBriefKeepsItsErrors(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	serveWith(e, &machine{e: e})
	long := strings.Repeat("It changes, and here is why. ", 1800)
	f := filled("a", false)
	f.Goal, f.Title = long, ""
	page := submit(e, f)
	if got := refusal(e, page, "title"); got == "" {
		t.Fatalf("the errors are lost: %d %s", page.Status, page.Props["errors"])
	}
	f.Title = "A change"
	if page := submit(e, f); page.URL != "/projects/"+e.Project.ID+"/tasks/new?queued=a" {
		t.Fatalf("%q %s", page.URL, page.Props["errors"])
	}
	files, err := e.Engine.Tasks.Read(e.Project.Path, "a")
	e.Must(err)
	if len(files.Brief) < 50_000 {
		t.Errorf("%d bytes", len(files.Brief))
	}
}

// A queue of another version takes no task, and none is made to be forgotten.
func TestAQueueOfAnotherVersionSaysWhatToDo(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	e.Must(os.MkdirAll(filepath.Join(e.Project.Path, ".ai", "runtime"), 0o755))
	e.Must(os.WriteFile(filepath.Join(e.Project.Path, ".ai", "runtime", "queue"), []byte("# jig queue 9\n"), 0o644))
	serveWith(e, &machine{e: e})
	got := refusal(e, submit(e, filled("a", false)), "start")
	if !strings.HasPrefix(got, "The queue cannot be read: ") || !strings.HasSuffix(got, "of Jig's queue. Update Reel, then try again.") || made(e, "a") {
		t.Errorf("%q", got)
	}
}

// What fails after the folder is made is not an error of the form to send again.
func TestASavedTaskIsSaidToBeSaved(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	// A file where the revisions of the queue are kept: it can be read and not written.
	e.Must(os.MkdirAll(filepath.Join(e.Project.Path, ".ai", "runtime"), 0o755))
	e.Must(os.WriteFile(filepath.Join(e.Project.Path, ".ai", "runtime", "revision"), nil, 0o644))
	serveWith(e, &machine{e: e})
	f := filled("a", false)
	*f.Priority = 1
	errs := fields(e, submit(e, f))
	if !made(e, "a") || !strings.Contains(errs["saved"], "a is saved") || !strings.Contains(errs["saved"], "`jig queue set a --priority 1`") || errs["id"] != "" {
		t.Errorf("%v", errs)
	}

	e = reeltest.New(t)
	serveWith(e, &machine{e: e, startNew: fmt.Errorf("%w: %w", nodes.ErrTaskSaved, fmt.Errorf("%w: there is no instruction", nodes.ErrRefused))})
	errs = fields(e, submit(e, filled("a", true)))
	if !strings.Contains(errs["saved"], "a is saved") || !strings.Contains(errs["saved"], "There is no instruction.") ||
		!strings.Contains(errs["saved"], `"Run a task"`) || strings.Contains(errs["saved"], "refused: ") || errs["start"] != "" {
		t.Errorf("%v", errs)
	}
}

// A start takes seconds, and a button pressed twice makes one task and one run.
func TestCreateAndStartPressedTwice(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	m := &machine{e: e, takes: 300 * time.Millisecond}
	d := e.Deps()
	d.Machine = m
	url := e.Serve(d)
	at := "/projects/" + e.Project.ID

	sent := body(filled("a", true))
	first := press(e, url, at+"/tasks/new", at+"/tasks", sent)
	second := press(e, url, at+"/tasks/new", at+"/tasks", sent)
	answers := make(chan string, 2)
	for _, p := range []func() (int, string, error){first, second} {
		go func() {
			status, text, err := p()
			if err != nil || status != 200 {
				text = "failed: " + text
			}
			answers <- text
		}()
	}
	said := <-answers + <-answers
	if got := allRuns(e); len(got) != 1 || strings.Contains(said, "failed: ") {
		t.Fatalf("%d runs, %q", len(got), said)
	}
	if !strings.Contains(said, "a is taken") || len(queue(e)) != 0 {
		t.Errorf("queued %v, the answers say %q", queue(e), said)
	}
}

// Two different tasks started at once: one gets the checkout, and the other is not left lying about
// but waits in the queue.
func TestTwoNewTasksStartedAtOnce(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	d := e.Deps()
	d.Machine = &machine{e: e, takes: 300 * time.Millisecond}
	url := e.Serve(d)
	at := "/projects/" + e.Project.ID
	first := press(e, url, at+"/tasks/new", at+"/tasks", body(filled("a", true)))
	second := press(e, url, at+"/tasks/new", at+"/tasks", body(filled("b", true)))
	answers := make(chan string, 2)
	for _, p := range []func() (int, string, error){first, second} {
		go func() {
			status, text, err := p()
			if err != nil || status != 200 {
				text = "failed: " + text
			}
			answers <- text
		}()
	}
	said := <-answers + <-answers
	runs, queued := allRuns(e), queue(e)
	if len(runs) != 1 || len(queued) != 1 || strings.Contains(said, "failed: ") || !made(e, "a") || !made(e, "b") {
		t.Fatalf("%d runs, queued %v, %q", len(runs), queued, said)
	}
	if runs[0].Task == queued[0].ID {
		t.Errorf("%s runs and waits", runs[0].Task)
	}
}

// A long refusal in letters of three bytes still reaches the page: a browser drops a cookie of more
// than 4096 bytes, which Go's own does not, so its size is looked at.
func TestALongRefusalReachesThePage(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	d := e.Deps()
	d.Machine = &machine{e: e, startNew: fmt.Errorf("%w: %s", nodes.ErrRefused, strings.Repeat("漢", 2000))}
	address := e.Serve(d)
	if got := refusal(e, submit(e, filled("a", true)), "start"); !strings.HasPrefix(got, "漢") || !strings.HasSuffix(got, "漢…") {
		t.Errorf("%q", got)
	}
	at := "/projects/" + e.Project.ID
	send := press(e, address, at+"/tasks/new", at+"/tasks", body(filled("a", true)))
	// The answer itself: the page it leads to has used the errors up.
	e.Client().CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if status, _, err := send(); err != nil || status/100 != 3 {
		t.Fatalf("%d %v", status, err)
	}
	to, err := url.Parse(address)
	e.Must(err)
	for _, c := range e.Client().Jar.Cookies(to) {
		if len(c.Name)+len(c.Value) > 4000 {
			t.Errorf("the cookie %s has %d bytes", c.Name, len(c.Name)+len(c.Value))
		}
	}
}

// A Reel that starts no runs still files tasks.
func TestANewTaskWithoutAMachine(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	d := e.Deps()
	d.NoRuns = "This directory holds a demo."
	e.Serve(d)
	page := e.Get("/projects/" + e.Project.ID + "/tasks/new")
	var routes struct {
		Error   string
		Classes []any
	}
	page.Prop(e, "routes", &routes)
	var startable string
	page.Prop(e, "startable", &startable)
	if routes.Error != d.NoRuns || routes.Classes == nil || startable != d.NoRuns {
		t.Errorf("%+v %q", routes, startable)
	}
	if got := refusal(e, submit(e, filled("a", true)), "start"); got != d.NoRuns || made(e, "a") {
		t.Errorf("start: %q", got)
	}
	if page := submit(e, filled("a", false)); page.URL != "/projects/"+e.Project.ID+"/tasks/new?queued=a" || len(queue(e)) != 1 {
		t.Errorf("%q %s", page.URL, page.Props["errors"])
	}
}

type depthRoutes struct {
	Depth   string
	Classes []struct {
		Class                string
		Stages, Lean, Hotfix []struct{ Name string }
	}
}

// The page draws the route of the chosen class and depth, and says what "My setting" is now.
func TestTheRoutesAtEachDepth(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	e.Engine.Source = &processtest.Source{Proc: processtest.Classes()}
	e.Must(e.Engine.SetDepth(e.Ctx, e.Project.ID, process.Lean))
	serveWith(e, &machine{e: e})
	var routes depthRoutes
	e.Get("/projects/"+e.Project.ID+"/tasks/new").Prop(t, "routes", &routes)
	if routes.Depth != "lean" {
		t.Errorf("my setting is %q", routes.Depth)
	}
	for _, c := range routes.Classes {
		if c.Class != "T2" {
			continue
		}
		names := func(list []struct{ Name string }) (out []string) {
			for _, s := range list {
				out = append(out, s.Name)
			}
			return out
		}
		if len(c.Stages) != 8 || slices.Contains(names(c.Lean), "plan") || !slices.Contains(names(c.Lean), "review-behaviour") || len(c.Hotfix) != 4 {
			t.Errorf("full %q, lean %q, hotfix %q", names(c.Stages), names(c.Lean), names(c.Hotfix))
		}
		return
	}
	t.Errorf("no T2 in %+v", routes)
}

func TestANewTaskHasItsDepth(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	e.Engine.Source = &processtest.Source{Proc: processtest.Classes()}
	serveWith(e, &machine{e: e})
	f := filled("quick", false)
	f.Depth = "hotfix"
	zero := 0
	f.Priority = &zero
	page := submit(e, f)
	files, err := e.Engine.Tasks.Read(e.Project.Path, "quick")
	e.Must(err)
	if files.Depth != process.Hotfix {
		t.Errorf("depth %q, %s", files.Depth, page.Props["errors"])
	}
	// "My setting" writes nothing: the person's setting holds for it later too.
	submit(e, filled("plain", false))
	if files, err := e.Engine.Tasks.Read(e.Project.Path, "plain"); err != nil || files.Depth != "" {
		t.Errorf("%q %v", files.Depth, err)
	}
}

func TestADepthThatIsNoneIsRefusedAtItsField(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	serveWith(e, &machine{e: e})
	f := filled("a", false)
	f.Depth = "nonsense"
	errs := fields(e, submit(e, f))
	if errs["depth"] == "" || errs["start"] != "" || made(e, "a") {
		t.Errorf("%q, made %v", errs, made(e, "a"))
	}
}

// What the route leaves to people is shown before the run starts, at every depth, and is no stage
// an agent carries out.
func TestTheRouteOfANewTaskNamesItsStagesOutside(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	goesOutside(e)
	serveWith(e, &machine{e: e})
	var routes struct {
		Classes []struct {
			Class        string
			Stages, Lean []struct {
				Name    string
				Outside bool
			}
		}
	}
	e.Get("/projects/"+e.Project.ID+"/tasks/new").Prop(t, "routes", &routes)
	for _, c := range routes.Classes {
		if c.Class != "T1" {
			continue
		}
		var outside []string
		for i, s := range c.Stages {
			if s.Outside {
				outside = append(outside, fmt.Sprint(i, " ", s.Name))
			}
		}
		if want := []string{"5 team-review", "6 qa"}; !slices.Equal(outside, want) {
			t.Errorf("outside %q, want %q", outside, want)
		}
		return
	}
	t.Errorf("no T1 in %+v", routes)
}
