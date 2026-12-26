package runs_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/journal"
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
	upToShip(e, r)
	return r
}

// upToShip finishes the stages before ship.
func upToShip(e *reeltest.Env, r nodes.Run) {
	e.Helper()
	hash := strings.Repeat("0", 40)
	change, err := artifacts.EncodeChange(artifacts.ChangeContent{Summary: "# c\n", Base: hash, Tree: hash, Patch: "p"})
	e.Must(err)
	e.Finish(e.Claim(r.ID).ID, artifacts.Specification, []byte("# s\n"))
	e.Finish(e.Claim(r.ID).ID, artifacts.Change, change)
	e.Finish(e.Claim(r.ID).ID, artifacts.Verification, []byte("---\nresult: passed\n---\n# v\n"))
	e.Finish(e.Claim(r.ID).ID, artifacts.Knowledge, change)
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
	t.Parallel()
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

// The level is moved by the autopilot's handler; the list of tasks tells it for the account line.
func TestTheLevelInTheListOfTasks(t *testing.T) {
	t.Parallel()
	e, _ := shipping(t, reach.Commit)
	var list struct{ Reach string }
	if err := json.Unmarshal([]byte(e.Get("/projects/"+e.Project.ID+"/tasks").HTML), &list); err != nil || list.Reach != "commit" {
		t.Errorf("%q %v", list.Reach, err)
	}
}

// A manual run is claimed for ship only after the person's yes to what it showed.
func said(e *reeltest.Env, run string) {
	e.Helper()
	hold(e, run)
	e.Must(e.Engine.Send(e.Ctx, run, yes, false))
}

// shippedForMerge is a manual run of the level merge that sent its pull request and has ended.
func shippedForMerge(e *reeltest.Env, task, commit string) nodes.Run {
	e.Helper()
	r := toShip(e, task)
	said(e, r.ID)
	_, _, held, err := e.Engine.ClaimShip(e.Ctx, e.Node(r.ID).ID, nodes.Previewed{})
	e.Must(err)
	if held {
		e.Fatal("held")
	}
	attempt := e.Node(r.ID)
	var id string
	e.Must(e.Store.Read(e.Ctx, func(tx nodes.Tx) error {
		list, err := tx.Attempts(attempt.ID)
		id = list[0].ID
		return err
	}))
	pull, err := artifacts.EncodePullRequest(artifacts.PullRequestContent{Branch: "b", Commit: commit, URL: "https://example.invalid/pull/2", Number: 2})
	e.Must(err)
	e.Finish(id, artifacts.PullRequest, pull)
	return r
}

// The question about a merge names the pull request and the commit, the run waits in the list, and
// an answer is taken once and only for what is asked.
func TestTheMergeQuestionOnThePage(t *testing.T) {
	t.Parallel()
	e, _ := shipping(t, reach.Merge)
	commit := strings.Repeat("0", 40)
	r := shippedForMerge(e, "a", commit)
	address := "/projects/" + e.Project.ID + "/runs/" + r.ID
	type asked struct {
		Commit, URL string
		Number      int
	}
	read := func() (run struct {
		Asked   *asked
		Allowed bool
		Merge   *struct{ Reason string }
	}, waits bool) {
		page := e.Get(address)
		page.Prop(e, "run", &run)
		var list []struct{ AsksMerge bool }
		page.Prop(e, "runs", &list)
		return run, len(list) == 1 && list[0].AsksMerge
	}
	answer := func(commit string, merge bool) string {
		b, err := json.Marshal(map[string]any{"commit": commit, "merge": merge})
		e.Must(err)
		return refusal(e, e.Post(address, address+"/merge", string(b)), "action")
	}
	if got, waits := read(); got.Asked != nil || waits {
		t.Fatalf("asked before the checks passed: %+v", got.Asked)
	}
	if said := answer(commit, true); said == "" {
		t.Error("a yes before the question was taken")
	}
	e.Must(e.Engine.AskMerge(e.Ctx, r.ID, commit))
	got, waits := read()
	if got.Asked == nil || *got.Asked != (asked{commit, "https://example.invalid/pull/2", 2}) || !waits {
		t.Fatalf("%+v, waits %v", got.Asked, waits)
	}
	if said := answer(strings.Repeat("9", 40), true); !strings.Contains(said, "moved on") || decisions(e, r.ID, "merge") != 0 {
		t.Errorf("another commit: %q", said)
	}
	if said := answer(commit, true); said != "" || decisions(e, r.ID, "merge") != 1 {
		t.Errorf("the yes: %q", said)
	}
	if got, waits := read(); got.Asked != nil || waits || !got.Allowed {
		t.Errorf("after the yes: %+v", got)
	}
	for _, merge := range []bool{true, false} {
		if said := answer(commit, merge); !strings.Contains(said, "moved on") {
			t.Errorf("answered again: %q", said)
		}
	}

	left := shippedForMerge(e, "b", commit)
	e.Must(e.Engine.AskMerge(e.Ctx, left.ID, commit))
	address = "/projects/" + e.Project.ID + "/runs/" + left.ID
	if said := answer(commit, false); said != "" {
		t.Errorf("the no: %q", said)
	}
	if got, _ := read(); got.Asked != nil || got.Merge == nil || !strings.Contains(got.Merge.Reason, "left open") {
		t.Errorf("after the no: %+v", got)
	}
}

// A finished run is read again when its merge ends, so the answer carries how it ended.
func TestHowAMergeEnded(t *testing.T) {
	t.Parallel()
	e, _ := shipping(t, reach.Merge)
	r := shippedForMerge(e, "a", strings.Repeat("0", 40))

	type shown struct {
		Status, Reach, Acceptance string
		MergeSince                *string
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
	if s := read(); s.Status != "completed" || s.Reach != "merge" || s.MergeSince == nil || s.Merge != nil {
		t.Fatalf("%+v", s)
	}
	e.Must(e.Engine.Pull(e.Ctx, r.ID, false, "a check failed"))
	e.Must(e.Engine.Pull(e.Ctx, r.ID, true, ""))
	if s := read(); s.Merge == nil || s.Merge.Merged || s.Merge.Reason != "a check failed" || s.Acceptance != "pending" {
		t.Errorf("%+v %+v", s, s.Merge)
	}
}

// releasedByTheAutopilot is a run the autopilot took, which sent its pull request and has ended.
func releasedByTheAutopilot(e *reeltest.Env, task, commit string, version artifacts.VersionChange) nodes.Run {
	e.Helper()
	e.Must(e.Engine.CreateTask(e.Ctx, e.Project.ID, nodes.NewTask{ID: task, Title: "A release", Goal: "It is out.", Class: process.T1}))
	e.Must(e.Engine.SetAutopilot(e.Ctx, e.Project.ID, nodes.Stops))
	r, err := e.Engine.StartAutopilot(e.Ctx, e.Project.ID, task, "abc", "/trees/"+task)
	e.Must(err)
	upToShip(e, r)
	a, _, held, err := e.Engine.ClaimShip(e.Ctx, e.Node(r.ID).ID, nodes.Previewed{})
	e.Must(err)
	if held {
		e.Fatal("held")
	}
	e.Must(e.Engine.Started(e.Ctx, a.ID))
	pull, err := artifacts.EncodePullRequest(artifacts.PullRequestContent{Branch: "b", Commit: commit, URL: "https://example.invalid/pull/2", Number: 2, Version: version})
	e.Must(err)
	e.Finish(a.ID, artifacts.PullRequest, pull)
	return r
}

// A release of the autopilot waits on the page as a manual run does, and the page says what it does
// to the version before and after the question is put.
func TestTheAutopilotsMergeQuestionOnThePage(t *testing.T) {
	t.Parallel()
	for name, version := range map[string]artifacts.VersionChange{
		"a raise":   {Known: true, File: "VERSION", Old: "1.4.0", New: "1.5.0"},
		"not known": {},
	} {
		t.Run(name, func(t *testing.T) {
			e, _ := shipping(t, reach.Merge)
			commit := strings.Repeat("0", 40)
			r := releasedByTheAutopilot(e, "a", commit, version)
			address := "/projects/" + e.Project.ID + "/runs/" + r.ID
			type shown struct {
				Known          bool
				File, Old, New string
			}
			want := shown{version.Known, version.File, version.Old, version.New}
			var node struct {
				Output *struct{ Pull *struct{ Version shown } }
			}
			e.Get(address).Prop(e, "node", &node)
			if node.Output == nil || node.Output.Pull == nil || node.Output.Pull.Version != want {
				t.Errorf("the node: %+v", node.Output)
			}
			e.Must(e.Engine.AskMerge(e.Ctx, r.ID, commit))
			var run struct {
				Mode  string
				Asked *struct {
					Commit  string
					Version shown
				}
			}
			page := e.Get(address)
			page.Prop(e, "run", &run)
			var list []struct{ AsksMerge bool }
			page.Prop(e, "runs", &list)
			if run.Mode != string(nodes.AutopilotStop) || run.Asked == nil || run.Asked.Commit != commit || run.Asked.Version != want {
				t.Fatalf("%s: %+v", run.Mode, run.Asked)
			}
			if len(list) != 1 || !list[0].AsksMerge {
				t.Errorf("the list: %+v", list)
			}
			b, err := json.Marshal(map[string]any{"commit": commit, "merge": true})
			e.Must(err)
			if said := refusal(e, e.Post(address, address+"/merge", string(b)), "action"); said != "" || decisions(e, r.ID, "merge") != 1 {
				t.Errorf("the yes: %q", said)
			}
		})
	}
}

// A branch that was brought up to date is asked about anew: the page shows the new commit, says that
// it was updated, and does not call the version unchanged when the new commit may raise it.
func TestTheQuestionAfterAnUpdate(t *testing.T) {
	t.Parallel()
	for name, held := range map[string]bool{"no raise": false, "may raise": true} {
		t.Run(name, func(t *testing.T) {
			e, _ := shipping(t, reach.Merge)
			commit, updated := strings.Repeat("0", 40), strings.Repeat("1", 40)
			r := releasedByTheAutopilot(e, "a", commit, artifacts.VersionChange{Known: true})
			address := "/projects/" + e.Project.ID + "/runs/" + r.ID
			type asked struct {
				Commit  string
				Updated bool
				Version struct{ Known bool }
			}
			read := func() (run struct {
				MergeSince string
				Allowed    bool
				Asked      *asked
			}) {
				e.Get(address).Prop(e, "run", &run)
				return run
			}
			answer := func(commit string) string {
				b, err := json.Marshal(map[string]any{"commit": commit, "merge": true})
				e.Must(err)
				return refusal(e, e.Post(address, address+"/merge", string(b)), "action")
			}
			e.Must(e.Engine.AskMerge(e.Ctx, r.ID, commit))
			if got := read(); got.Asked == nil || got.Asked.Updated || !got.Asked.Version.Known {
				t.Fatalf("before: %+v", got.Asked)
			}
			if said := answer(commit); said != "" {
				t.Fatal(said)
			}
			answered := read().MergeSince
			e.Must(e.Engine.UpdatePull(e.Ctx, r.ID, commit, updated, strings.Repeat("2", 40), held))
			// The wait still counts from the yes, which was for another commit.
			if got := read(); got.Asked != nil || got.Allowed || got.MergeSince != answered {
				t.Errorf("after the update: %+v, answered %s", got, answered)
			}
			e.Must(e.Engine.AskMerge(e.Ctx, r.ID, updated))
			got := read()
			if got.Asked == nil || got.Asked.Commit != updated || !got.Asked.Updated || got.Asked.Version.Known == held {
				t.Fatalf("%+v", got.Asked)
			}
			if said := answer(commit); !strings.Contains(said, "moved on") {
				t.Errorf("a yes to the old commit: %q", said)
			}
			if said := answer(updated); said != "" || !read().Allowed {
				t.Errorf("the yes: %q", said)
			}
		})
	}
}

// The page says of sent work what Reel did not check itself, and nothing where it checked all.
func TestThePageSaysWhatReelDidNotCheck(t *testing.T) {
	for word, want := range map[string]string{
		"":          `{"known":true,"ran":false,"without":[]}`,
		"none":      `{"known":true,"ran":false,"without":[]}`,
		"later":     `{"known":false,"ran":false,"without":[]}`,
		"part dart": `{"known":true,"ran":true,"without":["dart"]}`,
		"all":       "null",
	} {
		e, _ := shipping(t, reach.Merge)
		r := shippedForMerge(e, "a", strings.Repeat("0", 40))
		if word != "" {
			e.Must(e.Store.Write(e.Ctx, func(tx nodes.Tx) error {
				return tx.AppendEvent(journal.Event{Scope: journal.Scope{Project: r.Project, Task: r.Task, Run: r.ID},
					Type: "checks.ran", Actor: journal.Reel, Reason: word, Version: "t", OccurredAt: r.CreatedAt, RecordedAt: r.CreatedAt})
			}))
		}
		var run struct{ Own json.RawMessage }
		e.Get("/projects/"+e.Project.ID+"/runs/"+r.ID).Prop(e, "run", &run)
		if got := string(run.Own); got != want {
			t.Errorf("%q: %s, want %s", word, got, want)
		}
	}
}
