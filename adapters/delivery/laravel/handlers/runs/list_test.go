package runs_test

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/runs"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

type listed struct {
	Tasks               []struct{ ID, Title, Class, Why string }
	Dir, Account, Error string
}

func getJSON(e *reeltest.Env, url string, into any) {
	e.Helper()
	res, err := e.Client().Get(url)
	e.Must(err)
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != 200 {
		e.Fatalf("%s answers %d", url, res.StatusCode)
	}
	e.Must(json.NewDecoder(res.Body).Decode(into))
}

// AC-05: the list of tasks says of each one that cannot be started why.
func TestTheTasksToStart(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	m := &machine{e: e, logins: []string{"ada", "bob"}}
	d := e.Deps()
	d.Machine = m
	url := e.Serve(d)
	at := "/projects/" + e.Project.ID

	var got listed
	getJSON(e, url+at+"/tasks", &got)
	if len(got.Tasks) != 0 || !strings.HasSuffix(got.Dir, "/app/.ai/workspace/tasks") || got.Error != "" {
		t.Fatalf("no tasks: %+v", got)
	}
	task(e, "big", process.T3)
	task(e, "small", process.T1)
	getJSON(e, url+at+"/tasks", &got)
	if len(got.Tasks) != 2 || got.Tasks[0].ID != "big" || !strings.Contains(got.Tasks[0].Why, "No route for class T3") || got.Tasks[1].Why != "" || got.Tasks[1].Title != "Change small" {
		t.Fatalf("%+v", got.Tasks)
	}
	m.noHead = errors.New("no commit")
	getJSON(e, url+at+"/tasks", &got)
	if !strings.Contains(got.Tasks[1].Why, "no commit to start from") {
		t.Errorf("an unread process: %+v", got.Tasks)
	}
	m.noHead = nil

	if page := e.Post(at, at+"/runs", `{"task":"small"}`); refusal(e, page, "start") != "" || page.URL != at+"/runs/"+allRuns(e)[0].ID {
		t.Fatalf("start: %q at %s", refusal(e, page, "start"), page.URL)
	}
	getJSON(e, url+at+"/tasks", &got)
	if !strings.Contains(got.Tasks[1].Why, "not finished") {
		t.Errorf("%+v", got.Tasks)
	}

	var accounts struct{ Logins []string }
	getJSON(e, url+at+"/accounts", &accounts)
	if !slices.Equal(accounts.Logins, []string{"ada", "bob"}) {
		t.Errorf("%v", accounts.Logins)
	}
	e.Post(at, at+"/account", `{"login":"bob"}`)
	getJSON(e, url+at+"/tasks", &got)
	if got.Account != "bob" {
		t.Errorf("the account is %q", got.Account)
	}
}

// A start that cannot be is refused in words, and several accounts are offered to choose from.
func TestAStartThatIsRefused(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	task(e, "small", process.T1)
	m := &machine{e: e, err: &runs.ChooseAccount{Logins: []string{"ada", "bob"}, Service: "GitHub", Err: errors.New("choose")}}
	serveWith(e, m)
	at := "/projects/" + e.Project.ID
	page := e.Post(at, at+"/runs", `{"task":"small"}`)
	if refusal(e, page, "accounts") != "ada,bob" || !strings.Contains(refusal(e, page, "start"), "GitHub account") {
		t.Errorf("%q %q", refusal(e, page, "accounts"), refusal(e, page, "start"))
	}
	m.err = errors.New("the checkout is not clean: commit or stash the changes, then run again")
	if page := e.Post(at, at+"/runs", `{"task":"small"}`); refusal(e, page, "start") != "The checkout is not clean: commit or stash the changes, then run again." {
		t.Errorf("%q", refusal(e, page, "start"))
	}
}

func TestAStartWithoutAMachine(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	task(e, "small", process.T1)
	url := e.Serve(e.Deps())
	at := "/projects/" + e.Project.ID
	var got listed
	getJSON(e, url+at+"/tasks", &got)
	if got.Error == "" || len(got.Tasks) != 1 {
		t.Errorf("%+v", got)
	}
	if said := refusal(e, e.Post(at, at+"/runs", `{"task":"small"}`), "start"); said == "" || len(allRuns(e)) != 0 {
		t.Errorf("%q", said)
	}
}

// What the page needs to answer a raised class, to cancel and to show where the work went.
func TestTheStopsAndTheResult(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	r := e.Start("small-change")
	e.Finish(e.Claim(r.ID).ID, artifacts.Specification, []byte("---\nclass: T3\n---\nBigger than it looked.\n"))
	e.Serve(e.Deps())
	at := path(e, r)
	w := shownWaiting(e, e.Get(at))
	if w == nil || w.Need != "class" || w.Raised != "T3" || w.Higher {
		t.Fatalf("%+v", w)
	}
	page := e.Post(at, at+"/class", body(map[string]any{"node": w.Node, "stop": w.Stop, "raise": false}))
	if said := refusal(e, page, "action"); said != "" || allRuns(e)[0].Status != nodes.RunRunning {
		t.Fatalf("continue: %q", said)
	}

	e.Claim(r.ID)
	var shown struct {
		Status     string
		Cancelling bool
	}
	e.Post(at, at+"/cancel", `{}`).Prop(t, "run", &shown)
	if shown.Status != "running" || !shown.Cancelling {
		t.Errorf("a cancel with a process alive: %+v", shown)
	}
	e.Must(e.Engine.Finish(e.Ctx, lastAttempt(e, r.ID), executors.Result{Status: executors.Stopped}))
	e.Get(at).Prop(t, "run", &shown)
	if shown.Status != "cancelled" || shown.Cancelling {
		t.Errorf("after it: %+v", shown)
	}
}

func lastAttempt(e *reeltest.Env, run string) (id string) {
	e.Helper()
	n := e.Node(run)
	e.Must(e.Store.Read(e.Ctx, func(tx nodes.Tx) error {
		list, err := tx.Attempts(n.ID)
		if err == nil {
			id = list[len(list)-1].ID
		}
		return err
	}))
	return id
}

// A task with no class can be started from the list: its run judges the class first.
func TestATaskWithNoClassIsStarted(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	d := e.Deps()
	d.Machine = &machine{e: e}
	url := e.Serve(d)
	at := "/projects/" + e.Project.ID
	task(e, "new", "")

	var got listed
	getJSON(e, url+at+"/tasks", &got)
	if len(got.Tasks) != 1 || got.Tasks[0].Why != "" || got.Tasks[0].Class != "" {
		t.Fatalf("%+v", got.Tasks)
	}
	page := e.Post(at, at+"/runs", `{"task":"new"}`)
	runs := allRuns(e)
	if refusal(e, page, "start") != "" || len(runs) != 1 || e.Node(runs[0].ID).Stage != process.Classify {
		t.Fatalf("%q %+v", refusal(e, page, "start"), runs)
	}
}
