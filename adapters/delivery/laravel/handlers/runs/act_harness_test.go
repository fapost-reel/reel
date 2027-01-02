package runs_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// machine stands for what cmd/reel gives the interface. Its start reads, takes its time and then
// writes, as the leader's does while it asks GitHub and git.
type machine struct {
	e     *reeltest.Env
	takes time.Duration

	mu     sync.Mutex
	starts int
	err    error
	logins []string
	noHead error
	// startNew is what a start of a new task is refused with.
	startNew error

	preview forge.Preview
	// noStand is why a manual run cannot go on in the checkout.
	noStand   error
	noPreview error
	previewed []string
	// noFresh is why a run cannot be continued on a newer commit.
	noFresh error
	// outcome is what a look at an unknown outcome finds, noOutcome how it fails.
	outcome      lead.Outcome
	noOutcome    error
	changes      lead.Changes
	noChanges    error
	changesAsked int
	// words are those of the forge of the project; asked are the checkouts Accounts was asked of.
	words forge.Words
	asked []string
	// holds is what each task's start would meet, noLook how the look fails; looked are the tasks
	// of each look.
	holds  map[string]lead.TaskStart
	noLook error
	looked [][]string
}

func (m *machine) StartManual(ctx context.Context, project, task string) (nodes.Run, error) {
	m.mu.Lock()
	m.starts++
	err := m.err
	m.mu.Unlock()
	if err != nil {
		return nodes.Run{}, err
	}
	var unfinished bool
	if err := m.e.Store.Read(ctx, func(tx nodes.Tx) error {
		runs, err := tx.Runs(nodes.RunFilter{Project: project})
		for _, r := range runs {
			unfinished = unfinished || !r.Status.Finished()
		}
		return err
	}); err != nil {
		return nodes.Run{}, err
	}
	if unfinished {
		return nodes.Run{}, fmt.Errorf("%w: %s has a run that is not finished: answer it or cancel it first", nodes.ErrRefused, task)
	}
	time.Sleep(m.takes)
	return m.e.Engine.StartManual(ctx, project, task, "abc")
}

func (m *machine) Head(context.Context, string) (string, error) { return "abc", m.noHead }

func (m *machine) Accounts(_ context.Context, root string) ([]string, forge.Words, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.asked = append(m.asked, root)
	return m.logins, m.words, nil
}

func (m *machine) Preview(_ context.Context, run string) (forge.Preview, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.previewed = append(m.previewed, run)
	return m.preview, m.noPreview
}

func (m *machine) Outcome(context.Context, string) (lead.Outcome, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.outcome, m.noOutcome
}

func (m *machine) Changes(context.Context, string) (lead.Changes, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.changesAsked++
	return m.changes, m.noChanges
}

// StartAside does as the leader does, but for the network, the tree and what Jig's files say.
func (m *machine) StartAside(ctx context.Context, project string, a lead.Aside) (nodes.Run, error) {
	var none nodes.Run
	chosen, err := m.e.Engine.PrepareAside(ctx, project, "abc", a.Task, a.Now)
	if err != nil {
		return none, err
	}
	defer a.Hold()()
	if a.May != nil {
		if err := a.May(ctx); err != nil {
			return none, err
		}
	}
	if !a.Existing {
		if err := m.e.Engine.CreateTask(ctx, project, a.Task); err != nil {
			return none, err
		}
		a.Made(ctx)
	}
	return m.e.Engine.StartFix(ctx, project, a.Task.ID, chosen, "/work/trees/"+a.Task.ID, nodes.Begun{Level: m.e.Project.Reach, Seen: a.Seen})
}

func (m *machine) StartFix(context.Context, string, nodes.NewTask, bool, func() func()) (nodes.Run, error) {
	return nodes.Run{}, nodes.ErrRefused
}

// ContinueOnFresh does as the leader does, but for the network and the tree.
func (m *machine) ContinueOnFresh(ctx context.Context, run string, hold func() func()) (nodes.Run, error) {
	stop, err := m.e.Engine.MayContinue(ctx, run)
	if err != nil {
		return nodes.Run{}, err
	}
	if m.noFresh != nil {
		return nodes.Run{}, m.noFresh
	}
	defer hold()()
	return m.e.Engine.ContinueOnFresh(ctx, stop, freshBase, "/work/trees/next", strings.Repeat("0", 39)+"9")
}

func (m *machine) Stands(context.Context, string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.noStand
}

func (m *machine) TaskStarts(_ context.Context, _ string, tasks []string) ([]lead.TaskStart, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.looked = append(m.looked, tasks)
	out := []lead.TaskStart{}
	for _, task := range tasks {
		s := m.holds[task]
		s.Task = task
		out = append(out, s)
	}
	return out, m.noLook
}

func serveWith(e *reeltest.Env, m *machine) {
	e.Helper()
	d := e.Deps()
	d.Machine = m
	e.Serve(d)
}

func task(e *reeltest.Env, id string, class process.Class) {
	e.Helper()
	e.Must(e.Engine.CreateTask(e.Ctx, e.Project.ID, nodes.NewTask{ID: id, Title: "Change " + id, Goal: "It changes.", Class: class}))
}

func allRuns(e *reeltest.Env) (out []nodes.Run) {
	e.Helper()
	e.Must(e.Store.Read(e.Ctx, func(tx nodes.Tx) (err error) {
		out, err = tx.Runs(nodes.RunFilter{Project: e.Project.ID})
		return err
	}))
	return out
}

func refusal(e *reeltest.Env, page reeltest.Page, field string) string {
	e.Helper()
	var errs map[string]string
	page.Prop(e, "errors", &errs)
	return errs[field]
}

var csrf = regexp.MustCompile(`<meta name="csrf-token" content="([^"]*)">`)

// press is one browser that has the page open and presses a button when told to.
func press(e *reeltest.Env, url, from, path, body string) func() (int, string, error) {
	e.Helper()
	e.Browser()
	client := e.Client()
	found := csrf.FindStringSubmatch(e.Get(from).HTML)
	if found == nil {
		e.Fatal("the page has no token")
	}
	return func() (int, string, error) {
		req, err := http.NewRequest(http.MethodPost, url+path, strings.NewReader(body))
		if err != nil {
			return 0, "", err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Referer", url+from)
		req.Header.Set("X-CSRF-TOKEN", html.UnescapeString(found[1]))
		res, err := client.Do(req)
		if err != nil {
			return 0, "", err
		}
		defer func() { _ = res.Body.Close() }()
		text, err := io.ReadAll(res.Body)
		return res.StatusCode, html.UnescapeString(string(text)), err
	}
}

type shownStop struct {
	Need, Stage, Node, Raised string
	Why                       string
	Stop                      int64
	Higher                    bool
	Questions                 []struct{ ID string }
}

func shownWaiting(e *reeltest.Env, page reeltest.Page) (w *shownStop) {
	e.Helper()
	page.Prop(e, "waiting", &w)
	return w
}

const oneQuestion = `{"questions":[{"id":"q1","text":"Which way?","options":["short","long"],"recommended":"short","reason":"less to break"}]}`

func body(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func decisions(e *reeltest.Env, run, kind string) (n int) {
	e.Helper()
	e.Must(e.Store.Read(e.Ctx, func(tx nodes.Tx) error {
		list, err := tx.Decisions(run)
		for _, d := range list {
			if d.Kind == kind {
				n++
			}
		}
		return err
	}))
	return n
}

func ask(e *reeltest.Env, run string) {
	e.Helper()
	e.Finish(e.Claim(run).ID, artifacts.Questions, []byte(oneQuestion))
}

func fail(e *reeltest.Env, run string, kind executors.ErrorKind) {
	e.Helper()
	e.Must(e.Engine.Finish(e.Ctx, e.Claim(run).ID, executors.Result{
		Status: executors.Failed, Failure: executors.Failure{Kind: kind, Message: "as the test says"},
	}))
}

// StartBreakage does as the leader does, but for the network and the tree. It takes the lock it is
// given, which its caller may not be holding.
func (m *machine) StartBreakage(ctx context.Context, project string, task nodes.NewTask, at nodes.BreakageAt, hold func() func()) (nodes.Run, error) {
	// A start takes its time before the lock, so that two presses both come this far.
	time.Sleep(m.takes)
	chosen, err := m.e.Engine.PrepareBreakage(ctx, project, task.ID, "abc")
	if err != nil {
		return nodes.Run{}, err
	}
	defer hold()()
	if err := m.e.Engine.MayFileBreakage(ctx, project, at); err != nil {
		return nodes.Run{}, err
	}
	err = m.e.Engine.CreateTask(ctx, project, task)
	if err == nil || errors.Is(err, nodes.ErrTaskSaved) {
		_ = m.e.Engine.NameBreakage(ctx, at, task.ID)
	}
	if err != nil {
		return nodes.Run{}, err
	}
	return m.e.Engine.StartFix(ctx, project, task.ID, chosen, "/work/trees/mend", nodes.Begun{Level: m.e.Project.Reach})
}
