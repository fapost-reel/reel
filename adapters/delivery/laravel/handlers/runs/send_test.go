package runs_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
	"github.com/fapost-reel/reel/domain/reach"
)

var yes = strings.Repeat("a", 64)

// shipping is an environment whose route ends in ship, with the machine of the test behind it.
func shipping(t *testing.T, level reach.Level) (*reeltest.Env, *machine) {
	t.Helper()
	e := reeltest.New(t)
	e.Engine.Source.(*processtest.Source).Proc.Routes[process.T1] = processtest.Shipping(process.T1)
	m := &machine{e: e}
	serveWith(e, m)
	e.Must(e.Engine.SetReach(e.Ctx, e.Project.ID, level))
	return e, m
}

// toShip takes a run up to its ship stage.
func toShip(e *reeltest.Env, id string) nodes.Run {
	e.Helper()
	r := e.Start(id)
	hash := strings.Repeat("0", 40)
	change, err := artifacts.EncodeChange(artifacts.ChangeContent{Summary: "# c\n", Base: hash, Tree: hash, Patch: "p"})
	e.Must(err)
	e.Finish(e.Claim(r.ID).ID, artifacts.Specification, []byte("# s\n"))
	e.Finish(e.Claim(r.ID).ID, artifacts.Change, change)
	e.Finish(e.Claim(r.ID).ID, artifacts.Verification, []byte("---\nresult: passed\n---\n# v\n"))
	e.Finish(e.Claim(r.ID).ID, artifacts.Knowledge, change)
	return r
}

func hold(e *reeltest.Env, run string) {
	e.Helper()
	_, _, held, err := e.Engine.ClaimShip(e.Ctx, e.Node(run).ID, nodes.Previewed{})
	e.Must(err)
	if !held {
		e.Fatal("not held")
	}
}

func TestThePreviewAndTheYes(t *testing.T) {
	e, m := shipping(t, reach.Ask)
	r := toShip(e, "a")
	hold(e, r.ID)
	address := "/projects/" + e.Project.ID + "/runs/" + r.ID
	m.preview = forge.Preview{
		Repository: "github.com/o/n", Account: "ada", Branch: "reel/a-1", Title: "<b>t</b>", Body: "body", Files: []string{"a.go"}, Digest: yes,
	}

	var shown map[string]any
	ask := func() {
		page := e.Get(address + "/preview")
		shown = nil
		if err := json.Unmarshal([]byte(page.HTML), &shown); err != nil {
			t.Fatalf("%d %s", page.Status, page.HTML)
		}
	}
	m.noPreview = errors.New("the network is down")
	ask()
	if shown["error"] != "The network is down." || shown["digest"] != "" {
		t.Errorf("%v", shown)
	}
	m.noPreview = nil
	e.Must(e.Engine.SetReach(e.Ctx, e.Project.ID, reach.Commit))
	ask()
	if shown["to"] != "commit" {
		t.Errorf("lowered to a commit: %v", shown)
	}
	e.Must(e.Engine.SetReach(e.Ctx, e.Project.ID, reach.Ask))
	ask()
	if shown["error"] != "" || shown["title"] != "<b>t</b>" || shown["digest"] != yes || shown["account"] != "ada" || shown["leftOut"] == nil || shown["to"] != "pull_request" {
		t.Errorf("%v", shown)
	}

	waiting := shownWaiting(e, e.Get(address))
	if waiting.Need != "send" || waiting.Stage != process.Ship {
		t.Fatalf("%+v", waiting)
	}
	// A yes that names no stop, or another one, is no yes.
	for _, b := range []string{
		body(map[string]any{"digest": yes}),
		body(map[string]any{"node": waiting.Node, "stop": waiting.Stop - 1, "digest": yes}),
		body(map[string]any{"node": waiting.Node, "stop": waiting.Stop, "digest": "no digest"}),
	} {
		if said := refusal(e, e.Post(address, address+"/send", b), "action"); said == "" || decisions(e, r.ID, "send") != 0 {
			t.Errorf("%s was taken: %q", b, said)
		}
	}
	good := body(map[string]any{"node": waiting.Node, "stop": waiting.Stop, "digest": yes})
	e.Post(address, address+"/send", good)
	if said := refusal(e, e.Post(address, address+"/send", good), "action"); said == "" {
		t.Error("a second press was taken")
	}
	if decisions(e, r.ID, "send") != 1 {
		t.Errorf("%d yeses", decisions(e, r.ID, "send"))
	}
}

func TestTheLevelOnThePage(t *testing.T) {
	e, _ := shipping(t, reach.PullRequest)
	level := func() (p nodes.Project) {
		e.Must(e.Store.Read(e.Ctx, func(tx nodes.Tx) (err error) { p, err = tx.Project(e.Project.ID); return err }))
		return p
	}
	from := "/projects/" + e.Project.ID
	post := func(b string) string { return refusal(e, e.Post(from, from+"/reach", b), "start") }
	if said := post(`{"level":"merge"}`); said == "" || level().Reach != reach.PullRequest {
		t.Errorf("merging without the confirmation: %q, %s", said, level().Reach)
	}
	if said := post(`{"level":"everything","confirmed":true}`); said == "" || level().Reach != reach.PullRequest {
		t.Errorf("%q, %s", said, level().Reach)
	}
	if said := post(`{"level":"merge","confirmed":true}`); said != "" || level().Reach != reach.Merge {
		t.Errorf("%q, %s", said, level().Reach)
	}
	var list struct{ Reach string }
	if err := json.Unmarshal([]byte(e.Get(from+"/tasks").HTML), &list); err != nil || list.Reach != "merge" {
		t.Errorf("%q %v", list.Reach, err)
	}
}

// A finished run is read again when its merge ends, so the answer carries how it ended.
func TestHowAMergeEnded(t *testing.T) {
	e, _ := shipping(t, reach.Merge)
	r := toShip(e, "a")
	_, _, held, err := e.Engine.ClaimShip(e.Ctx, e.Node(r.ID).ID, nodes.Previewed{})
	e.Must(err)
	if held {
		t.Fatal("held")
	}
	attempt := e.Node(r.ID)
	var id string
	e.Must(e.Store.Read(e.Ctx, func(tx nodes.Tx) error {
		list, err := tx.Attempts(attempt.ID)
		id = list[0].ID
		return err
	}))
	pull, err := artifacts.EncodePullRequest(artifacts.PullRequestContent{Branch: "b", Commit: strings.Repeat("0", 40), URL: "https://example.invalid/pull/2", Number: 2})
	e.Must(err)
	e.Finish(id, artifacts.PullRequest, pull)

	type shown struct {
		Status, Reach, Acceptance string
		Shipped                   *string
		Merge                     *struct {
			Merged bool
			Reason string
		}
	}
	address := "/projects/" + e.Project.ID + "/runs/" + r.ID
	read := func() (s shown) {
		e.Get(address).Prop(e, "run", &s)
		return s
	}
	if s := read(); s.Status != "completed" || s.Reach != "merge" || s.Shipped == nil || s.Merge != nil {
		t.Fatalf("%+v", s)
	}
	e.Must(e.Engine.Pull(e.Ctx, r.ID, false, "a check failed"))
	e.Must(e.Engine.Pull(e.Ctx, r.ID, true, ""))
	if s := read(); s.Merge == nil || s.Merge.Merged || s.Merge.Reason != "a check failed" || s.Acceptance != "pending" {
		t.Errorf("%+v %+v", s, s.Merge)
	}
}
