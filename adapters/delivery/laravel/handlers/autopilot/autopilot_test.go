package autopilot_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

type state struct{ Position, Suspended string }

func shown(e *reeltest.Env, page reeltest.Page) (s state, refusal string) {
	e.Helper()
	page.Prop(e, "autopilot", &s)
	var errs map[string]string
	page.Prop(e, "errors", &errs)
	return s, errs["autopilot"]
}

func kept(e *reeltest.Env) (p nodes.Project) {
	e.Helper()
	e.Must(e.Store.Read(e.Ctx, func(tx nodes.Tx) (err error) {
		p, err = tx.Project(e.Project.ID)
		return err
	}))
	return p
}

// AC-05: the switch is moved from the page, and a move that is refused says why and changes
// nothing.
func TestSwitchingTheAutopilot(t *testing.T) {
	e := reeltest.New(t)
	e.Serve(e.Deps())
	at := "/projects/" + e.Project.ID

	for _, to := range []string{"stops", "free", "off"} {
		body, err := json.Marshal(map[string]string{"to": to})
		e.Must(err)
		position, refusal := shown(e, e.Post(at, at+"/autopilot", string(body)))
		if position.Position != to || refusal != "" || string(kept(e).Autopilot) != to {
			t.Errorf("to %s: %+v %q", to, position, refusal)
		}
	}
	position, refusal := shown(e, e.Post(at, at+"/autopilot", `{"to":"always"}`))
	if position.Position != "off" || !strings.Contains(refusal, "always") || kept(e).Autopilot != nodes.Off {
		t.Errorf("a position that is none: %+v %q", position, refusal)
	}
	if page := e.Post(at, "/projects/nope/autopilot", `{"to":"free"}`); page.Status != 404 {
		t.Errorf("an unknown project: %d", page.Status)
	}
}

// The framework's protection stands: a request without the page's token moves nothing.
func TestASwitchWithoutTheTokenIsRefused(t *testing.T) {
	e := reeltest.New(t)
	e.Serve(e.Deps())
	if page := e.PostWithoutToken("/projects/"+e.Project.ID+"/autopilot", `{"to":"free"}`); page.Status != 403 || kept(e).Autopilot != nodes.Off {
		t.Errorf("%d, %s", page.Status, kept(e).Autopilot)
	}
}

// AC-05: a suspension shows its reason, and a person lifts it from the page.
func TestLiftingASuspension(t *testing.T) {
	e := reeltest.New(t)
	e.Must(e.Engine.SetAutopilot(e.Ctx, e.Project.ID, nodes.Free))
	e.Must(e.Engine.CreateTask(e.Ctx, e.Project.ID, nodes.NewTask{ID: "small-change", Title: "A small change", Goal: "It changes.", Class: process.T1}))
	r, err := e.Engine.StartAutopilot(e.Ctx, e.Project.ID, "small-change", "abc", "/work/trees/small-change", 1)
	e.Must(err)
	e.Must(e.Engine.Finish(e.Ctx, e.Claim(r.ID).ID, executors.Result{
		Status: executors.Failed, Failure: executors.Failure{Kind: executors.Authentication, Message: "the login expired"},
	}))
	e.Serve(e.Deps())
	at := "/projects/" + e.Project.ID

	position, _ := shown(e, e.Get(at))
	if position.Suspended == "" {
		t.Fatalf("not suspended: %+v", kept(e))
	}
	position, refusal := shown(e, e.Post(at, at+"/autopilot/resume", ""))
	if position.Suspended != "" || refusal != "" || kept(e).Suspended != "" {
		t.Errorf("%+v %q", position, refusal)
	}
}

// The page is left where it was: the switch is moved from an older run as much as from the newest.
func TestAMoveAnswersWithTheRunItWasMadeFrom(t *testing.T) {
	e := reeltest.New(t)
	e.Must(e.Engine.SetAutopilot(e.Ctx, e.Project.ID, nodes.Free))
	start := func(task string) nodes.Run {
		t.Helper()
		e.Must(e.Engine.CreateTask(e.Ctx, e.Project.ID, nodes.NewTask{ID: task, Title: task, Goal: "It changes.", Class: process.T1}))
		r, err := e.Engine.StartAutopilot(e.Ctx, e.Project.ID, task, "abc", "/work/trees/"+task, 10)
		e.Must(err)
		return r
	}
	older := start("older")
	start("newer")
	e.Serve(e.Deps())
	from := "/projects/" + e.Project.ID + "/runs/" + older.ID
	for _, to := range []string{"stops", "always"} {
		page := e.Post(from, "/projects/"+e.Project.ID+"/autopilot", `{"to":"`+to+`"}`)
		if page.Status != 200 || page.URL != from {
			t.Errorf("%s: %d at %s", to, page.Status, page.URL)
		}
	}
}
