package runs_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

type event struct {
	Seq  int64
	Type string
}

type journalProp struct {
	Run             string
	Events          []event
	Cursor, Before  int64
	Older, Replaced bool
}

type artifact struct {
	Kind, Text, Error       string
	Truncated, Binary, Gone bool
}

type node struct {
	Stage, Status string
	Inputs        []artifact
	Output        *artifact
	Executor      struct{ Model string }
	Attempts      []struct {
		Status, Model string
		Requested     struct{ Model string }
		Failure       *struct{ Kind, Message string }
	}
	Sums []sum
}

type sum struct {
	Metric                     string
	Value                      *float64
	Attempts, Missing, Running int
}

type span struct {
	From, To time.Time
	Open     bool
	Outcome  string
}

type routeAttempt struct {
	Number       int
	Status, Kind string
	Sums         []sum
	Span         *span
}

type run struct {
	ID, Task, Status, Need, Evaluation, Acceptance, BaseCommit, ReadAt string
	Stages                                                             []struct {
		Name, Writes string
		Executor     struct{ Model string }
		Reads        []string
		Nodes        []struct {
			ID, Status, From, Wrote string
			Attempts                []routeAttempt
			Waits                   []span
		}
	}
	Sums  []sum
	Times struct{ WorkMs, WaitingMs int64 }
}

func path(e *reeltest.Env, r nodes.Run) string {
	return "/projects/" + e.Project.ID + "/runs/" + r.ID
}

// written are all events of a run up to a place in the journal.
func written(e *reeltest.Env, run string, upTo int64) []int64 {
	e.Helper()
	var out []int64
	e.Must(e.Store.Read(e.Ctx, func(tx nodes.Tx) error {
		events, err := tx.RunEvents(nodes.EventFilter{Run: run})
		for _, ev := range events {
			if ev.Seq <= upTo {
				out = append(out, ev.Seq)
			}
		}
		return err
	}))
	return out
}

func seqs(j journalProp) (out []int64) {
	for _, e := range j.Events {
		out = append(out, e.Seq)
	}
	return out
}

// eventAfterRead appends to the journal as soon as a read has ended, as a running attempt may.
type eventAfterRead struct {
	nodes.Store
	write func()
}

func (s eventAfterRead) Read(ctx context.Context, fn func(nodes.Tx) error) error {
	err := s.Store.Read(ctx, fn)
	s.write()
	return err
}

// AC-03: the page follows the journal from its cursor, so whatever the cursor covers has to be in
// the page already: an event is either on the page or after the cursor.
func TestCursorAndDataAreOneSnapshot(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	r := e.Start("small-change")
	attempt := e.Claim(r.ID)
	deps := e.Deps()
	deps.Store = eventAfterRead{e.Store, func() {
		e.Must(e.Engine.Record(context.Background(), attempt.ID, executors.Event{Type: "tool", Message: "one more"}))
	}}
	e.Serve(deps)

	var j journalProp
	e.Get(path(e, r)).Prop(t, "journal", &j)
	if want := written(e, r.ID, j.Cursor); !slices.Equal(seqs(j), want) {
		t.Errorf("the cursor is %d, the page has the events %v of %v", j.Cursor, seqs(j), want)
	}
}

// AC-02: the whole route with the node made for each stage, what the node read and wrote, how it
// was run, and sums that say what they miss.
func TestRunPageShowsTheRoute(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	r := e.Start("small-change")
	zero, used := 0.0, 1200.0
	first := e.Claim(r.ID)
	e.Finish(first.ID, artifacts.Questions, []byte(`{"questions":[{"id":"q1","text":"Which way?","options":["short","long"],"recommended":"short","reason":"less to break"}]}`),
		journal.Measurement{Metric: "tokens.input", Value: &used, Unit: "token", Source: "result", Availability: journal.Measured, MethodVersion: "1"},
		journal.Measurement{Metric: "tokens.output", Value: &zero, Unit: "token", Source: "result", Availability: journal.Measured, MethodVersion: "1"},
		journal.Measurement{Metric: "cost", Unit: "usd", Source: "result", Availability: journal.Unavailable, MethodVersion: "1"})
	e.Must(e.Engine.Answer(e.Ctx, r.ID, []artifacts.Answer{{ID: "q1", Choice: "long"}}))
	second := e.Claim(r.ID)
	e.Serve(e.Deps())

	page := e.Get(path(e, r))
	if page.Component != "Project" || page.Status != 200 {
		t.Fatalf("%d %q", page.Status, page.Component)
	}
	var got run
	page.Prop(t, "run", &got)
	if got.ID != r.ID || got.Task != "small-change" || got.Status != "running" || got.Evaluation != "not_verified" || got.Acceptance != "pending" {
		t.Errorf("run %+v", got)
	}
	var names []string
	for _, s := range got.Stages {
		names = append(names, s.Name)
	}
	if !slices.Equal(names, []string{"analyze", "implement", "verify", "consolidate"}) {
		t.Fatalf("stages %v", names)
	}
	asked := got.Stages[0].Nodes
	if len(asked) != 2 || asked[0].Wrote != "questions" || asked[1].From != asked[0].ID {
		t.Errorf("the nodes of the analysis %+v", asked)
	}
	if s := got.Stages[1]; len(s.Nodes) != 0 || s.Writes != "change" || !slices.Equal(s.Reads, []string{"brief", "specification"}) {
		t.Errorf("a stage not started %+v", s)
	}
	// The attempt still running is in no sum.
	total := map[string]sum{}
	for _, s := range got.Sums {
		total[s.Metric] = s
	}
	if s := total["tokens.input"]; s.Value == nil || *s.Value != 1200 || s.Missing != 0 || s.Attempts != 1 {
		t.Errorf("input tokens %+v", s)
	}
	if s := total["tokens.output"]; s.Value == nil || *s.Value != 0 {
		t.Errorf("a measured zero %+v", s)
	}
	if s := total["cost"]; s.Value != nil || s.Missing != 1 {
		t.Errorf("cost %+v", s)
	}
	if s := total["tokens.cache_read"]; s.Value != nil || s.Missing != 1 {
		t.Errorf("a metric nobody observed %+v", s)
	}

	if s := total["tokens"]; s.Value == nil || *s.Value != 1200 || s.Missing != 0 {
		t.Errorf("the one figure of tokens %+v", s)
	}
	if m := got.Stages[1].Executor.Model; m != "sonnet" || got.BaseCommit != "abc" {
		t.Errorf("who would run a stage not started %q, base %q", m, got.BaseCommit)
	}
	// The bars: each attempt has its span, the wait stands with the node that asked.
	first0 := asked[0].Attempts
	if len(first0) != 1 || first0[0].Span == nil || first0[0].Span.Open || first0[0].Span.Outcome != "completed" || first0[0].Sums[0].Metric != "tokens" {
		t.Errorf("the first attempt %+v", first0)
	}
	if w := asked[0].Waits; len(w) != 1 || w[0].Open || w[0].To.Before(w[0].From) {
		t.Errorf("the wait %+v", w)
	}
	if s := asked[1].Attempts[0].Sums[0]; s.Running != 1 || s.Attempts != 0 || asked[0].Attempts[0].Sums[0].Running != 0 || total["tokens"].Running != 1 {
		t.Errorf("what still runs: %+v, %+v", s, total["tokens"])
	}
	if a := asked[1].Attempts; len(a) != 1 || a[0].Span == nil || !a[0].Span.Open || len(asked[1].Waits) != 0 {
		t.Errorf("the running attempt %+v", a)
	}
	// The run says when it was read: a later refresh around it brings a newer time of its own.
	var now string
	page.Prop(t, "now", &now)
	if got.ReadAt == "" || got.ReadAt != now {
		t.Errorf("the run was read at %q, the page at %q", got.ReadAt, now)
	}
	// Without a choice the node is the newest one.
	var n node
	page.Prop(t, "node", &n)
	if n.Stage != "analyze" || n.Status != "running" || len(n.Attempts) != 1 || n.Attempts[0].Status != "running" || n.Attempts[0].Requested.Model != "sonnet" || n.Output != nil {
		t.Errorf("the newest node %+v", n)
	}
	e.Get(path(e, r)+"?node="+asked[0].ID).Prop(t, "node", &n)
	if len(n.Inputs) != 1 || n.Inputs[0].Kind != "brief" || !strings.Contains(n.Inputs[0].Text, "It changes.") {
		t.Errorf("inputs %+v", n.Inputs)
	}
	if n.Output == nil || n.Output.Kind != "questions" || !strings.Contains(n.Output.Text, "Which way?") || n.Attempts[0].Model != "sonnet-5" {
		t.Errorf("output %+v, attempts %+v", n.Output, n.Attempts)
	}

	e.Must(e.Engine.Finish(e.Ctx, second.ID, executors.Result{
		Status: executors.Failed, Failure: executors.Failure{Kind: executors.Crash, Message: "it broke off"},
	}))
	e.Get(path(e, r)).Prop(t, "node", &n)
	if f := n.Attempts[0].Failure; f == nil || f.Kind != "crash" || f.Message != "it broke off" {
		t.Errorf("failure %+v", n.Attempts[0])
	}

	// The journal is this run's, and the project's page shows its newest run.
	var j journalProp
	e.Get("/projects/"+e.Project.ID).Prop(t, "journal", &j)
	if j.Run != r.ID || j.Older || j.Replaced || !slices.Equal(seqs(j), written(e, r.ID, j.Cursor)) {
		t.Errorf("journal %+v", j)
	}
}

// AC-03 and the limit of a page: the newest 200 events, older ones on request, and a page that
// fell too far behind is told to drop what it has.
func TestJournalComesInParts(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	r := e.Start("small-change")
	attempt := e.Claim(r.ID)
	for range 250 {
		e.Must(e.Engine.Record(e.Ctx, attempt.ID, executors.Event{Type: "tool", Message: "step"}))
	}
	all := written(e, r.ID, 1<<60)
	e.Serve(e.Deps())
	at := len(all) - 200

	var j journalProp
	e.Get(path(e, r)).Prop(t, "journal", &j)
	if !j.Older || j.Replaced || !slices.Equal(seqs(j), all[at:]) {
		t.Errorf("the newest: older %v replaced %v, %d events", j.Older, j.Replaced, len(j.Events))
	}
	before := j.Events[0].Seq
	e.Get(path(e, r)+"?before="+itoa(before)).Prop(t, "journal", &j)
	if j.Older || j.Before != before || !slices.Equal(seqs(j), all[:at]) {
		t.Errorf("older: older %v before %d, %d events", j.Older, j.Before, len(j.Events))
	}
	e.Get(path(e, r), "X-Reel-After: "+itoa(all[len(all)-3])).Prop(t, "journal", &j)
	if j.Replaced || !slices.Equal(seqs(j), all[len(all)-2:]) {
		t.Errorf("since the cursor: replaced %v, %v", j.Replaced, seqs(j))
	}
	e.Get(path(e, r), "X-Reel-After: "+itoa(all[2])).Prop(t, "journal", &j)
	if !j.Replaced || !j.Older || !slices.Equal(seqs(j), all[at:]) {
		t.Errorf("too far behind: replaced %v, older %v, %d events", j.Replaced, j.Older, len(j.Events))
	}
}

// AC-02: an artifact that cannot be shown says so in its place and the page still works.
func TestAnArtifactThatCannotBeShown(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	r := e.Start("small-change")
	// One byte before the cut, so that the cut falls inside a letter of two bytes.
	long := "# " + strings.Repeat("a", 200<<10-3) + "ж and the rest\n"
	e.Finish(e.Claim(r.ID).ID, artifacts.Specification, []byte(long))
	e.Serve(e.Deps())

	var n node
	e.Get(path(e, r)).Prop(t, "node", &n)
	spec := n.Inputs[1]
	if !spec.Truncated || spec.Binary || spec.Error != "" || len(spec.Text) != 200<<10-1 || !strings.HasSuffix(spec.Text, "a") {
		t.Errorf("a long one: truncated %v, %d bytes", spec.Truncated, len(spec.Text))
	}

	digest := artifacts.Digest([]byte(long))
	var file string
	e.Must(filepath.WalkDir(e.Dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.Contains(p, digest[2:]) {
			file = p
		}
		return err
	}))
	e.Must(os.Chmod(file, 0o600))
	e.Must(os.WriteFile(file, []byte("changed by hand"), 0o600))
	page := e.Get(path(e, r))
	page.Prop(t, "node", &n)
	if page.Status != 200 || n.Inputs[1].Error == "" || n.Inputs[1].Text != "" || n.Inputs[0].Text == "" {
		t.Errorf("a changed one: %d %+v", page.Status, n.Inputs[1].Error)
	}
	if n.Inputs[1].Gone {
		t.Error("a changed file is called gone")
	}
	e.Must(os.Remove(file))
	e.Get(path(e, r)).Prop(t, "node", &n)
	if !n.Inputs[1].Gone || !strings.Contains(n.Inputs[1].Error, "removed") {
		t.Errorf("a removed one: %+v", n.Inputs[1].Error)
	}
}

// noText answers for any content with bytes that are not UTF-8. The engine publishes no such
// artifact, but a file is only bytes.
type noText struct{ nodes.Content }

func (noText) Get(context.Context, string) ([]byte, error) { return []byte("# x\n\xff\xfe\n"), nil }

func TestBytesThatAreNotText(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	r := e.Start("small-change")
	deps := e.Deps()
	deps.Content = noText{e.Content}
	e.Serve(deps)

	var n node
	e.Get(path(e, r)).Prop(t, "node", &n)
	if !n.Inputs[0].Binary || n.Inputs[0].Text != "" {
		t.Errorf("%+v", n.Inputs[0])
	}
}

// AC-01: a project's page names every project by its folder.
func TestAProjectAndTheOthers(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	other := e.AddProject("other")
	e.Serve(e.Deps())

	page := e.Get("/projects/" + e.Project.ID)
	var project struct{ ID, Name string }
	page.Prop(t, "project", &project)
	if project.ID != e.Project.ID || project.Name != "app" {
		t.Errorf("project %+v", project)
	}
	var projects []struct{ ID, Name, Path string }
	page.Prop(t, "projects", &projects)
	if len(projects) != 2 || projects[1].ID != other.ID || projects[1].Name != "other" || projects[1].Path != other.Path {
		t.Errorf("projects %+v", projects)
	}
	var runs []struct{ ID string }
	page.Prop(t, "runs", &runs)
	if string(page.Props["run"]) != "null" || string(page.Props["node"]) != "null" || len(runs) != 0 {
		t.Errorf("a project without runs: %s", page.Props["run"])
	}
}

// The page follows one run. A newer one only joins the list, whether the page asks for news, for
// older events or comes back from a move of the switch.
func TestThePageStaysOnItsRun(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	at := "/projects/" + e.Project.ID
	e.Serve(e.Deps())

	shown := func(page reeltest.Page) string {
		t.Helper()
		var r *run
		page.Prop(t, "run", &r)
		if r == nil {
			return ""
		}
		return r.ID
	}
	empty := e.Get(at)
	first := e.Start("first-change")
	// A project with no run picks up its first one.
	watching := e.Get(empty.URL)
	if shown(empty) != "" || shown(watching) != first.ID {
		t.Fatalf("the first run: %q then %q", shown(empty), shown(watching))
	}
	if watching.URL != path(e, first) {
		t.Errorf("the page of the first run is at %s", watching.URL)
	}

	e.Must(e.Engine.SetAutopilot(e.Ctx, e.Project.ID, nodes.Free))
	e.Must(e.Engine.CreateTask(e.Ctx, e.Project.ID, nodes.NewTask{ID: "second-change", Title: "Another", Goal: "It changes.", Class: process.T1}))
	second, err := e.Engine.StartAutopilot(e.Ctx, e.Project.ID, "second-change", "abc", "/work/trees/second-change")
	e.Must(err)

	var j journalProp
	watching.Prop(t, "journal", &j)
	for name, page := range map[string]reeltest.Page{
		"news":         e.Get(watching.URL, "X-Reel-After: "+itoa(j.Cursor)),
		"older events": e.Get(watching.URL + "?before=" + itoa(j.Cursor)),
		"the switch":   e.Post(watching.URL, at+"/autopilot", `{"to":"off"}`),
	} {
		var runs []struct{ ID string }
		page.Prop(t, "runs", &runs)
		if shown(page) != first.ID || len(runs) != 2 {
			t.Errorf("%s: shows %q, lists %v", name, shown(page), runs)
		}
	}
	// Asking for the project anew leads to the newest run, with what was asked for.
	if page := e.Get(at + "?before=9"); shown(page) != second.ID || page.URL != path(e, second)+"?before=9" {
		t.Errorf("the project anew: %q at %s", shown(page), page.URL)
	}
}

func TestWhatIsNotThere(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	r := e.Start("small-change")
	other := e.AddProject("other")
	e.Serve(e.Deps())
	for _, p := range []string{
		"/projects/nope", "/projects/" + e.Project.ID + "/runs/nope", "/projects/" + other.ID + "/runs/" + r.ID,
		path(e, r) + "?node=nope", "/projects/nope/decisions",
	} {
		if page := e.Get(p); page.Status != 404 {
			t.Errorf("%s: %d", p, page.Status)
		}
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

type waiting struct {
	Need, Reason, Stage, Error string
	Questions                  []struct {
		ID, Text, Recommended, Reason string
		Options                       []string
	}
}

const asked = `{"questions":[{"id":"q1","text":"Which way?","options":["short","long"],"recommended":"short","reason":"less to break"},` +
	`{"id":"q2","text":"Keep the old name?","options":["yes","no"],"recommended":"no","reason":"nobody uses it"}]}`

// broken answers for every content with something that is no list of questions.
type broken struct{ nodes.Content }

func (broken) Get(context.Context, string) ([]byte, error) { return []byte("{"), nil }

// AC-02: a run that waits says what for. Questions it cannot read do not hide that it waits.
func TestTheWaitingQuestion(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	r := e.Start("small-change")
	e.Finish(e.Claim(r.ID).ID, artifacts.Questions, []byte(asked))
	deps := e.Deps()
	e.Serve(deps)

	var w *waiting
	e.Get(path(e, r)).Prop(t, "waiting", &w)
	if w == nil || w.Need != "question" || w.Stage != "analyze" || w.Error != "" || len(w.Questions) != 2 {
		t.Fatalf("%+v", w)
	}
	q := w.Questions[0]
	if q.ID != "q1" || q.Text != "Which way?" || !slices.Equal(q.Options, []string{"short", "long"}) || q.Recommended != "short" || q.Reason != "less to break" {
		t.Errorf("%+v", q)
	}

	deps.Content = broken{e.Content}
	e.Serve(deps)
	page := e.Get(path(e, r))
	page.Prop(t, "waiting", &w)
	if page.Status != 200 || w == nil || w.Need != "question" || w.Error == "" || len(w.Questions) != 0 {
		t.Errorf("unreadable: %d %+v", page.Status, w)
	}
}

func TestARunThatWaitsForSomethingElse(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	r := e.Start("small-change")
	var w *waiting
	for range 2 {
		e.Must(e.Engine.Finish(e.Ctx, e.Claim(r.ID).ID, executors.Result{
			Status: executors.Failed, Failure: executors.Failure{Kind: executors.Crash, Message: "it broke off"},
		}))
	}
	e.Serve(e.Deps())
	e.Get(path(e, r)).Prop(t, "waiting", &w)
	if w == nil || w.Need != "attempts" || len(w.Questions) != 0 || w.Error != "" {
		t.Errorf("%+v", w)
	}
}

type entry struct {
	ID, Task, Status, CreatedAt string
	Strip                       []string
}

// The list has every task, however many came after it.
func TestOldRunsStayInTheList(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	e.Must(e.Engine.SetAutopilot(e.Ctx, e.Project.ID, nodes.Stops))
	e.Must(e.Engine.CreateTask(e.Ctx, e.Project.ID, nodes.NewTask{ID: "old-and-waiting", Title: "Old", Goal: "It changes.", Class: process.T1}))
	old, err := e.Engine.StartAutopilot(e.Ctx, e.Project.ID, "old-and-waiting", "abc", "/work/trees/old")
	e.Must(err)
	e.Finish(e.Claim(old.ID).ID, artifacts.Questions, []byte(asked))
	// The newer ones are copies of it written at once: started one by one they take seconds, and
	// the list reads nothing of them but the run and its nodes.
	var last nodes.Run
	e.Must(e.Store.Write(e.Ctx, func(tx nodes.Tx) error {
		task, err := tx.Task(e.Project.ID, "old-and-waiting")
		if err != nil {
			return err
		}
		for i := range 51 {
			task.ID = "task-" + itoa(int64(i))
			last = old
			last.ID, last.Task, last.Tree, last.Status, last.Need = "run-"+task.ID, task.ID, "/work/trees/"+task.ID, nodes.RunReady, nodes.NeedNothing
			if err := tx.InsertTask(task); err != nil {
				return err
			}
			if err := tx.InsertRun(last); err != nil {
				return err
			}
		}
		return nil
	}))
	e.Serve(e.Deps())

	var list []entry
	e.Get(path(e, last)).Prop(t, "runs", &list)
	if len(list) != 52 || list[0].ID != last.ID || list[51].ID != old.ID {
		t.Fatalf("%d runs of %d", len(list), 52)
	}
	if w := list[51]; w.Status != "waiting" || w.CreatedAt == "" || !slices.Equal(w.Strip, []string{"waiting", "", "", ""}) {
		t.Errorf("%+v", w)
	}
	if !slices.Equal(list[0].Strip, []string{"", "", "", ""}) {
		t.Errorf("not started: %q", list[0].Strip)
	}
	// The project's address still leads to the newest run.
	if page := e.Get("/projects/" + e.Project.ID); page.URL != path(e, last) {
		t.Errorf("at %s", page.URL)
	}
}

// A stage that was cancelled did start: the strip must not read as if it never had.
func TestTheStripOfACancelledRun(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	r := e.Start("small-change")
	e.Must(e.Engine.Cancel(e.Ctx, r.ID, "not needed"))
	e.Serve(e.Deps())
	var list []entry
	e.Get(path(e, r)).Prop(t, "runs", &list)
	if !slices.Equal(list[0].Strip, []string{"cancelled", "", "", ""}) {
		t.Errorf("%q", list[0].Strip)
	}
}

// A run may have no class yet. It is shown, not taken for broken.
func TestARunWithoutAClass(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	r := e.Start("small-change")
	e.Must(e.Store.Write(e.Ctx, func(tx nodes.Tx) error {
		task, err := tx.Task(e.Project.ID, "small-change")
		if err != nil {
			return err
		}
		task.ID, r.ID, r.Task, r.Class, r.Status, r.Tree = "unclassed", "unclassed", "unclassed", "", nodes.RunReady, "/work/trees/unclassed"
		r.Route = process.Route{}
		if err := tx.InsertTask(task); err != nil {
			return err
		}
		return tx.InsertRun(r)
	}))
	e.Serve(e.Deps())
	var got struct{ ID, Class string }
	page := e.Get(path(e, r))
	page.Prop(t, "run", &got)
	if page.Status != 200 || got.ID != "unclassed" || got.Class != "" {
		t.Errorf("%d %+v", page.Status, got)
	}
}

// Every file of a run is named on its page: what a stage was given, at the first that received it, and what it made.
func TestTheRouteNamesEveryFileOfTheRun(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	r := e.Start("a")
	ask(e, r.ID)
	e.Must(e.Engine.Answer(e.Ctx, r.ID, []artifacts.Answer{{ID: "q1", Choice: "short"}}))
	done(e, r.ID, "")
	e.Serve(e.Deps())
	var run struct {
		Stages []struct {
			Nodes []struct {
				ID, Wrote string
				Given     []struct{ ID, Kind string }
			}
		}
	}
	e.Get(path(e, r)).Prop(e, "run", &run)
	var files []string
	for _, s := range run.Stages {
		for _, n := range s.Nodes {
			for _, g := range n.Given {
				files = append(files, "given "+g.Kind)
				// The page reads it among the inputs of that very node.
				var node struct{ Inputs []struct{ ID string } }
				e.Get(path(e, r)+"?node="+n.ID).Prop(e, "node", &node)
				if !slices.ContainsFunc(node.Inputs, func(in struct{ ID string }) bool { return in.ID == g.ID }) {
					t.Errorf("%s is not among the inputs of its node", g.Kind)
				}
			}
			if n.Wrote != "" {
				files = append(files, n.Wrote)
			}
		}
	}
	if got := strings.Join(files, ", "); got != "given brief, questions, given answers, specification" {
		t.Error(got)
	}
}
