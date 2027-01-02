package runs_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

// A start takes seconds, and a button pressed twice, or in two windows, starts one run.
func TestRunPressedTwice(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	task(e, "small-change", process.T1)
	m := &machine{e: e, takes: 300 * time.Millisecond}
	d := e.Deps()
	d.Machine = m
	url := e.Serve(d)
	at := "/projects/" + e.Project.ID

	first := press(e, url, at, at+"/runs", `{"task":"small-change"}`)
	second := press(e, url, at, at+"/runs", `{"task":"small-change"}`)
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
	got := allRuns(e)
	if len(got) != 1 || strings.Contains(said, "failed: ") {
		t.Fatalf("%d runs, %q", len(got), said)
	}
	// The second is told why in words of Reel, not of the database.
	if !strings.Contains(said, "has a run that is not finished") || strings.Contains(said, "constraint") {
		t.Errorf("the answers say %q", said)
	}
}

// A small fix works in a tree of its own: the checkout is not taken by it.
func TestAFixLeavesTheCheckoutFree(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	e.Engine.Source = &processtest.Source{Proc: processtest.Classes()}
	task(e, "fix", process.T0)
	task(e, "other", process.T1)
	chosen, err := e.Engine.PrepareFix(e.Ctx, e.Project.ID, "fix", "abc")
	e.Must(err)
	_, err = e.Engine.StartFix(e.Ctx, e.Project.ID, "fix", chosen, filepath.Join(t.TempDir(), "tree"), nodes.Begun{Level: e.Project.Reach})
	e.Must(err)
	d := e.Deps()
	d.Machine = &machine{e: e}
	url := e.Serve(d)
	res, err := e.Client().Get(url + "/projects/" + e.Project.ID + "/tasks")
	e.Must(err)
	defer func() { _ = res.Body.Close() }()
	var list struct{ Tasks []struct{ ID, Why string } }
	e.Must(json.NewDecoder(res.Body).Decode(&list))
	for _, t2 := range list.Tasks {
		if t2.ID == "other" && t2.Why != "" {
			t.Errorf("other: %q", t2.Why)
		}
	}
	if len(list.Tasks) != 2 {
		t.Errorf("%+v", list.Tasks)
	}
}

// Jig starts a T0 to T2 task that says nothing of its goal and warns; T3 and T4 it refuses.
func TestATaskWithoutAGoalIsStartedWithAWarning(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	e.Engine.Source = &processtest.Source{Proc: processtest.Classes()}
	for id, class := range map[string]process.Class{"small": process.T2, "big": process.T3, "clear": process.T1} {
		task(e, id, class)
		if id == "clear" {
			continue
		}
		e.Must(os.WriteFile(filepath.Join(e.Project.Path, ".ai", "workspace", "tasks", id, "task.md"), []byte("# "+id+"\n\n## Goal\n"), 0o600))
	}
	d := e.Deps()
	d.Machine = &machine{e: e}
	url := e.Serve(d)
	res, err := e.Client().Get(url + "/projects/" + e.Project.ID + "/tasks")
	e.Must(err)
	defer func() { _ = res.Body.Close() }()
	var list struct {
		Tasks []struct{ ID, Why, Warning string }
	}
	e.Must(json.NewDecoder(res.Body).Decode(&list))
	got := map[string][2]string{}
	for _, t := range list.Tasks {
		got[t.ID] = [2]string{t.Why, t.Warning}
	}
	if w := got["small"]; w[0] != "" || !strings.Contains(w[1], "## Goal") || !strings.Contains(w[1], "task.md") {
		t.Errorf("small: %q", w)
	}
	if w := got["big"]; w[0] == "" || w[1] != "" {
		t.Errorf("big: %q", w)
	}
	if w := got["clear"]; w != [2]string{} {
		t.Errorf("clear: %q", w)
	}
}

// The accounts offered are those of the forge of the project's origin, with its name and the command
// that signs one in.
func TestTheAccountsAreThoseOfTheProjectsForge(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	m := &machine{e: e, logins: []string{"ada"},
		words: forge.Words{Service: "GitLab", Request: "merge request", SignIn: "glab auth login --hostname git.acme.test"}}
	d := e.Deps()
	d.Machine = m
	url := e.Serve(d)

	var got struct {
		Logins          []string
		Service, SignIn string
	}
	getJSON(e, url+"/projects/"+e.Project.ID+"/accounts", &got)
	if got.Service != "GitLab" || got.SignIn != "glab auth login --hostname git.acme.test" || !slices.Equal(got.Logins, []string{"ada"}) {
		t.Errorf("%+v", got)
	}
	if !slices.Equal(m.asked, []string{e.Project.Path}) {
		t.Errorf("asked about %q, not the project's checkout %q", m.asked, e.Project.Path)
	}
}

// A start from the board of the queue leaves the person there; any other leads to the run.
func TestAStartLeadsToTheRunOrStays(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	d := e.Deps()
	d.Machine = &machine{e: e}
	url := e.Serve(d)
	at := "/projects/" + e.Project.ID
	for body, want := range map[string]string{`{"task":"a","stay":true}`: `"component":"Queue"`, `{"task":"b"}`: `"component":"Project"`} {
		id := body[9:10]
		task(e, id, process.T1)
		status, text, err := press(e, url, at+"/queue", at+"/runs", body)()
		e.Must(err)
		if status != 200 || !strings.Contains(strings.ReplaceAll(text, "&#34;", `"`), want) {
			t.Errorf("%s: %d, no %s", body, status, want)
		}
		for _, r := range allRuns(e) {
			if !r.Status.Finished() {
				e.Must(e.Engine.Cancel(e.Ctx, r.ID, ""))
			}
		}
	}
	if got := len(allRuns(e)); got != 2 {
		t.Errorf("%d runs", got)
	}
}

// The press says the way, and what it was shown of the autopilot: under anything else nothing begins. "Queue" gives
// a task that had a run back to the autopilot and leads to the queue.
func TestAStartGoesTheWayThatWasChosen(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		body, says string
		mode       nodes.Mode
	}{
		"now":                   {body: `"how":"now","seen":"free merge"`, mode: nodes.AutopilotFree},
		"now, shown otherwise":  {body: `"how":"now","seen":"stops merge"`, says: "changed since this was shown"},
		"now, and not what was": {body: `"how":"now"`, says: "changed since this was shown"},
		"copy":                  {body: `"how":"copy"`, mode: nodes.Manual},
		"queue":                 {body: `"how":"queue"`},
		"no way Reel knows":     {body: `"how":"later"`, says: "no way to start"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := reeltest.New(t)
			before := e.Start("a")
			e.Must(e.Engine.Cancel(e.Ctx, before.ID, ""))
			e.Must(e.Engine.SetAutopilot(e.Ctx, e.Project.ID, nodes.Free))
			serveWith(e, &machine{e: e})
			at := "/projects/" + e.Project.ID
			page := e.Post(at, at+"/runs", `{"task":"a",`+c.body+`}`)
			said, list := refusal(e, page, "start"), allRuns(e)
			if (said == "") != (c.says == "") || !strings.Contains(said, c.says) || (len(list) == 2) != (c.mode != "") || (len(queue(e)) == 1) != (name == "queue") {
				t.Fatalf("%q, %d runs, %d queued", said, len(list), len(queue(e)))
			}
			if c.mode != "" && (list[1].Mode != c.mode || list[1].InCheckout()) || name == "queue" && page.URL != at+"/queue" {
				t.Errorf("%+v at %q", list[len(list)-1], page.URL)
			}
		})
	}
}
