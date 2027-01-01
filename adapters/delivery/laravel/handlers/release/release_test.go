package release_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/release"
)

const tip = "abababababababababababababababababababab"

// leader stands for the leader: it gives the next of its answers and keeps what it was told the
// branch was.
type leader struct {
	read     []lead.Release
	known    []*lead.Release
	prefixes []*string
	// did are the writes that came, refuse what they are answered with.
	did    []string
	refuse error
	start  lead.ReleaseStart
	// asked and from are the prefix and the first commit the start was last looked at for.
	asked *string
	from  string
}

func (l *leader) PrepareRelease(_ context.Context, _ string, ask lead.ReleaseAsk, hold func() func()) (nodes.Run, error) {
	said := "prepare " + ask.From
	if ask.Prefix != nil {
		said += " prefix " + *ask.Prefix
	}
	if len(ask.Answers) != 0 {
		said += fmt.Sprintf(" answers %v", ask.Answers)
	}
	// Starts are held off only while the run is written, which the leader says by calling it.
	if hold == nil {
		said += " without a hold"
	}
	l.did = append(l.did, said)
	return nodes.Run{}, l.refuse
}

func (l *leader) AddToNotes(_ context.Context, _, run string, hold func() func()) (nodes.Run, error) {
	said := "add " + run
	if hold == nil {
		said += " without a hold"
	}
	l.did = append(l.did, said)
	return nodes.Run{}, l.refuse
}

func (l *leader) RulesToCorrect(_ context.Context, _, run string) ([]lead.ReleaseChoice, error) {
	l.did = append(l.did, "rules "+run)
	return l.start.Choices, l.refuse
}

func (l *leader) CorrectRules(_ context.Context, _, run string, answers map[string]string, hold func() func()) (nodes.Run, error) {
	said := fmt.Sprintf("correct %s %v", run, answers)
	if hold == nil {
		said += " without a hold"
	}
	l.did = append(l.did, said)
	return nodes.Run{}, l.refuse
}

func (l *leader) ReleaseStart(_ context.Context, _ string, prefix *string, from string) (lead.ReleaseStart, error) {
	l.asked, l.from = prefix, from
	return l.start, l.refuse
}

func (l *leader) PlanRelease(_ context.Context, _ string, chosen []string) error {
	l.did = append(l.did, "plan "+strings.Join(chosen, ","))
	return l.refuse
}

func (l *leader) ChangeRelease(_ context.Context, _, task string, wait bool, revision int64) error {
	l.did = append(l.did, fmt.Sprintf("wait %s %v %d", task, wait, revision))
	return l.refuse
}

func (l *leader) DropRelease(_ context.Context, _, task string, revision int64) error {
	l.did = append(l.did, fmt.Sprintf("drop %s %d", task, revision))
	return l.refuse
}

func (l *leader) ReadRelease(_ context.Context, _ string, known *lead.Release, prefix *string) (lead.Release, error) {
	l.known = append(l.known, known)
	l.prefixes = append(l.prefixes, prefix)
	next := l.read[0]
	if len(l.read) > 1 {
		l.read = l.read[1:]
	}
	if known != nil {
		next.Since, next.Changes, next.Why = known.Since, known.Changes, ""
	}
	return next, nil
}

func given() lead.Release {
	at := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	return lead.Release{
		Revision: 7,
		Since:    release.Since{Tip: tip, Release: strings.Repeat("1", 40), Tag: release.Tag{Name: "v0.1.0", Number: "0.1.0"}, Tagged: at, Through: strings.Repeat("2", 40)},
		Changes: []lead.ReleaseChange{
			{Landed: release.Landed{Commit: strings.Repeat("3", 40), Title: "Lead a project <b>by conversation</b>", Request: 141, At: at.Add(96 * time.Hour)}, Task: "project-conversations"},
			{Landed: release.Landed{Commit: strings.Repeat("4", 40), Title: "Pushed as it is", At: at}},
		},
		Plan: &lead.ReleasePlan{Task: "release-notes-2026-12-30", Chosen: 2, Waits: []lead.ReleaseWait{{State: nodes.DepNotStarted,
			ReleaseTask: lead.ReleaseTask{ID: "connect-a-project", Title: "Connect a project", Priority: "5", Place: 2, Queued: true}}}},
		Queue: []lead.ReleaseTask{
			{ID: "conversations-live-on", Title: "Conversations go on", Priority: "5", Queued: true, Started: true, Hold: nodes.HoldInProgress, Run: "r1", Mode: nodes.AutopilotFree},
			{ID: "what-reel-cannot-carry", Title: "Say what Reel cannot carry", Priority: "-", Place: 3, Queued: true, Hold: nodes.HoldWaiting, After: []string{"connect-a-project"}},
		},
	}
}

func served(t *testing.T, l *leader) (e *reeltest.Env, at string) {
	t.Helper()
	e = reeltest.New(t)
	d := e.Deps()
	if l != nil {
		d.Releases = l
	} else {
		d.NoReleases = "Runs need macOS."
	}
	e.Serve(d)
	return e, "/projects/" + e.Project.ID + "/release/read"
}

func read(e *reeltest.Env, at string) (out map[string]any) {
	e.Helper()
	res, err := e.Client().Get(e.URL() + at)
	e.Must(err)
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(res.Body)
	e.Must(err)
	if res.StatusCode != 200 {
		e.Fatalf("%d %.300s", res.StatusCode, raw)
	}
	e.Must(json.Unmarshal(raw, &out))
	return out
}

// The answer the tests of the page read is the handler's own.
func TestTheAnswerIsWhatThePageReads(t *testing.T) {
	e, at := served(t, &leader{read: []lead.Release{given()}})
	got := read(e, at)
	b, err := os.ReadFile("../../resources/js/release.fixture.json")
	e.Must(err)
	var want map[string]any
	e.Must(json.Unmarshal(b, &want))
	if !reflect.DeepEqual(got, want) {
		out, _ := json.MarshalIndent(got, "", "  ")
		e.Errorf("release.fixture.json is not what the handler answers:\n%s", out)
	}
}

// A live message reads the tasks over the branch as it was read, and a forge that stops answering
// leaves that branch on the page, said to be old, never an empty one.
func TestTheBranchAsItWasSeenLast(t *testing.T) {
	silent := lead.Release{Why: "ship: the forge was not reached: no network", Queue: given().Queue}
	l := &leader{read: []lead.Release{given(), given(), silent}}
	e, at := served(t, l)
	read(e, at)
	if got := read(e, at+"?live=1"); got["stale"] != false || got["commit"] != tip || l.known[1] == nil {
		t.Errorf("live: %v, told %v", got, l.known[1])
	}
	got := read(e, at)
	if got["stale"] != true || got["commit"] != tip || len(got["changes"].([]any)) != 2 || got["why"] != "The forge was not reached: no network." {
		t.Errorf("silent: %v", got)
	}
	if got := read(e, at+"?live=1"); got["stale"] != true || got["why"] != "The forge was not reached: no network." {
		t.Errorf("live after silent: %v", got)
	}
}

// A live message comes at every step of a run: after a forge that never answered it asks it nothing.
func TestALiveMessageDoesNotAskASilentForge(t *testing.T) {
	l := &leader{read: []lead.Release{{Why: "no network"}}}
	e, at := served(t, l)
	read(e, at)
	got := read(e, at+"?live=1")
	if len(l.known) != 2 || l.known[1] == nil || got["why"] != "No network." || got["stale"] != false || got["commit"] != "" {
		t.Errorf("told %v: %v", l.known, got)
	}
}

// With no forge answer yet there is no branch to show, and a Reel that reads nothing says why.
func TestNothingToShow(t *testing.T) {
	e, at := served(t, &leader{read: []lead.Release{{Why: "no network", QueueErr: errors.New("the queue is of a newer Jig")}}})
	got := read(e, at)
	if got["stale"] != false || got["commit"] != "" || got["why"] == "" || got["queueError"] == "" || len(got["changes"].([]any)) != 0 {
		t.Errorf("%v", got)
	}
	e, at = served(t, nil)
	if got := read(e, at); got["error"] != "Runs need macOS." {
		t.Errorf("%v", got)
	}
}

// The prefix a person chose goes with the reading, and a branch read for one choice is not another's.
func TestTheChosenTagsGoWithTheReading(t *testing.T) {
	several := given()
	several.Since.Prefixes = []string{"", "api-"}
	l := &leader{read: []lead.Release{several}}
	e, at := served(t, l)
	read(e, at)
	read(e, at+"?live=1&prefix=api-")
	read(e, at+"?live=1&prefix=")
	read(e, at+"?live=1&prefix=api-")
	if l.prefixes[0] != nil || l.known[1] != nil || *l.prefixes[1] != "api-" || l.known[2] != nil || *l.prefixes[2] != "" || l.known[3] == nil {
		t.Errorf("prefixes %v, known %v", l.prefixes, l.known)
	}
	// Nothing is held for a prefix that no tag has.
	read(e, at+"?prefix=made-up")
	read(e, at+"?live=1&prefix=made-up")
	if l.known[5] != nil {
		t.Errorf("held for a prefix of nothing: %+v", l.known[5])
	}
}

func TestWhatThePageWritesReachesTheLeader(t *testing.T) {
	l := &leader{read: []lead.Release{given()}}
	e, _ := served(t, l)
	at := "/projects/" + e.Project.ID + "/release"
	send := func(path, body string) (refusal string) {
		page := e.Post(at, at+path, body)
		if page.Component != "Release" {
			e.Fatalf("%s: %d %q", path, page.Status, page.Component)
		}
		var errs map[string]string
		page.Prop(e, "errors", &errs)
		return errs["action"]
	}
	for _, c := range [][2]string{
		{"/plan", `{"tasks":["a","b"]}`},
		{"/wait", `{"task":"a","wait":true,"revision":7}`},
		{"/wait", `{"task":"b","wait":false,"revision":8}`},
		{"/drop", `{"task":"release-notes-2026-12-30","revision":7}`},
	} {
		if refusal := send(c[0], c[1]); refusal != "" {
			t.Errorf("%s: %q", c[0], refusal)
		}
	}
	want := []string{"plan a,b", "wait a true 7", "wait b false 8", "drop release-notes-2026-12-30 7"}
	if !slices.Equal(l.did, want) {
		t.Errorf("%q, want %q", l.did, want)
	}
	// Without the revision it read, a change is made over anything.
	for _, path := range []string{"/wait", "/drop"} {
		if refusal := send(path, `{"task":"a"}`); refusal == "" || len(l.did) != len(want) {
			t.Errorf("%s: %q, %q", path, refusal, l.did)
		}
	}
	l.refuse = fmt.Errorf("%w: a release is planned already", nodes.ErrRefused)
	if refusal := send("/plan", `{"tasks":[]}`); refusal != "A release is planned already." {
		t.Errorf("%q", refusal)
	}
	l.refuse = jigformat.ErrCycle
	if refusal := send("/wait", `{"task":"a","wait":true,"revision":7}`); refusal != "They would wait for each other. Choose another task." {
		t.Errorf("%q", refusal)
	}
	l.refuse = nil
	if page := e.PostWithoutToken(at+"/plan", `{"tasks":[]}`); page.Status != 403 {
		t.Errorf("without the token: %d", page.Status)
	}
	if page := e.Post(at, "/projects/nope/release/plan", `{"tasks":[]}`); page.Status != 404 {
		t.Errorf("an unknown project: %d", page.Status)
	}
}

// A release that is under way is shown with what its run wrote, held to the file the page's tests
// read.
func TestTheRunIsWhatThePageReads(t *testing.T) {
	shown := given()
	a, b := strings.Repeat("3", 40), strings.Repeat("4", 40)
	shown.Plan.Waits, shown.Plan.Run = nil, "run-1"
	shown.Held = &lead.ReleaseHeld{Until: time.Date(2027, 1, 2, 10, 40, 0, 0, time.UTC)}
	shown.Run = &lead.ReleaseRun{
		Run:       nodes.Run{ID: "run-1", Status: nodes.RunWaiting, Need: nodes.NeedSend, BaseCommit: tip, Branch: "task/release-notes", Release: true},
		Stage:     "ship",
		Number:    "0.2.0",
		Questions: []artifacts.Question{{ID: "release_number", Text: "Which?", Options: []string{"0.2.0", "0.1.1", "soon"}, Recommended: "0.2.0", Reason: "A feature came."}},
		Told: artifacts.ReleaseContent{Last: artifacts.ReleaseLast{Number: "0.1.0", Tag: "v0.1.0"},
			Changes:  []artifacts.ReleaseInputChange{{Commit: a, Title: "Lead a project", Task: "project-conversations", Request: 141}, {Commit: b, Title: "Pushed as it is"}},
			Rules:    artifacts.ReleaseRules{Number: "VERSION", Notes: "CHANGELOG.md", Tag: "vX.Y.Z by a person"},
			Document: "Number: VERSION\nNotes: CHANGELOG.md\nTag: vX.Y.Z by a person\n",
			Earlier:  &artifacts.EarlierNotes{Request: "https://example.invalid/pull/140"}},
		Report: &artifacts.ReleaseReport{Number: "0.2.0", Section: "- Lead a project by conversation.", Changes: []artifacts.ReleaseReportChange{
			{Commit: a, Line: "- Lead a project by conversation."}, {Commit: b, LeftOut: "Nobody notices it."}}},
		Changed: []string{a},
		Again:   true,
	}
	e, at := served(t, &leader{read: []lead.Release{shown}})
	got := read(e, at)
	// Where the run stands is the store's, which holds no such run.
	b2, err := os.ReadFile("../../resources/js/release-run.fixture.json")
	e.Must(err)
	var want map[string]any
	e.Must(json.Unmarshal(b2, &want))
	if !reflect.DeepEqual(got, want) {
		out, _ := json.MarshalIndent(got, "", "  ")
		e.Errorf("release-run.fixture.json is not what the handler answers:\n%s", out)
	}
}

// Prepare, Add and the look at the start reach the leader, and a refusal comes back in its place.
func TestThePressesThatBeginARun(t *testing.T) {
	l := &leader{read: []lead.Release{given()}, start: lead.ReleaseStart{Why: "refused: the work could not be sent: no token", Settings: true,
		Choices: []lead.ReleaseChoice{{ID: "number", Text: "Which file holds the number of the release?", Options: []lead.ReleaseOption{{Value: "VERSION", Label: "VERSION"}}, Recommended: "VERSION"}}}}
	e, _ := served(t, l)
	at := "/projects/" + e.Project.ID + "/release"
	send := func(path, body string) map[string]string {
		page := e.Post(at, at+path, body)
		if page.Component != "Release" {
			e.Fatalf("%s: %d %q", path, page.Status, page.Component)
		}
		var errs map[string]string
		page.Prop(e, "errors", &errs)
		return errs
	}
	for _, c := range [][2]string{
		{"/prepare", `{}`},
		{"/prepare", `{"prefix":"v","from":"abc","answers":{"number":"VERSION"}}`},
		{"/add", `{"run":"run-1"}`},
	} {
		if errs := send(c[0], c[1]); len(errs) != 0 {
			t.Errorf("%s: %v", c[0], errs)
		}
	}
	want := []string{"prepare ", "prepare abc prefix v answers map[number:VERSION]", "add run-1"}
	if !slices.Equal(l.did, want) {
		t.Errorf("%q, want %q", l.did, want)
	}
	l.refuse = fmt.Errorf("%w: nothing was merged since the last release", nodes.ErrRefused)
	for _, path := range []string{"/prepare", "/add"} {
		if errs := send(path, `{}`); errs["action"] != "Nothing was merged since the last release." {
			t.Errorf("%s: %v", path, errs)
		}
	}
	if page := e.PostWithoutToken(at+"/prepare", `{}`); page.Status != 403 {
		t.Errorf("without the token: %d", page.Status)
	}
	if page := e.Post(at, "/projects/nope/release/add", `{}`); page.Status != 404 {
		t.Errorf("an unknown project: %d", page.Status)
	}
	l.refuse = nil
	// The request of an earlier run that was not merged is the one to close.
	old := given()
	old.Run = &lead.ReleaseRun{Run: nodes.Run{ID: "run-2"}, Close: "https://example.invalid/pull/141"}
	l.read = []lead.Release{old}
	if got := read(e, at+"/read"); got["run"].(map[string]any)["earlier"] != "https://example.invalid/pull/141" {
		t.Errorf("%v", got["run"])
	}
	got := read(e, at+"/start?prefix=v&from=abc")
	if l.from != "abc" || l.asked == nil || *l.asked != "v" {
		t.Errorf("looked from %q with the prefix %v", l.from, l.asked)
	}
	got = read(e, at+"/start")
	choices, _ := json.Marshal(got["choices"])
	if got["why"] != "The work could not be sent: no token." || got["settings"] != true ||
		string(choices) != `[{"id":"number","options":[{"label":"VERSION","value":"VERSION"}],"recommended":"VERSION","text":"Which file holds the number of the release?"}]` {
		t.Errorf("%v", got)
	}
}

// A correction of the rules names the run, the stop it was pressed at and the answers; one made at an
// earlier stop does nothing, and a refusal comes back in its place.
func TestTheRulesAreCorrectedAtTheStopThatWasShown(t *testing.T) {
	l := &leader{read: []lead.Release{given()}, start: lead.ReleaseStart{Choices: []lead.ReleaseChoice{{ID: "tag", Text: "Who sets the tag of a release?",
		Options: []lead.ReleaseOption{{Value: "none", Label: "No tag"}}, Recommended: "none", Settled: true}}}}
	e, _ := served(t, l)
	r := e.Start("release-notes-2026-12-30")
	var stood acts.Named
	e.Must(e.Store.Read(t.Context(), func(tx nodes.Tx) (err error) {
		now, err := tx.Run(r.ID)
		if err != nil {
			return err
		}
		stood, err = acts.StopOf(tx, now)
		return err
	}))
	at := "/projects/" + e.Project.ID + "/release"
	send := func(stop int64) string {
		page := e.Post(at, at+"/correct", fmt.Sprintf(`{"run":%q,"node":%q,"stop":%d,"answers":{"tag":"none"}}`, r.ID, stood.Node, stop))
		if page.Component != "Release" {
			e.Fatalf("%d %q", page.Status, page.Component)
		}
		var errs map[string]string
		page.Prop(e, "errors", &errs)
		return errs["action"]
	}
	if refusal := send(stood.Stop + 1); refusal != "The run has moved on since this was shown." || len(l.did) != 0 {
		t.Errorf("%q, %q", refusal, l.did)
	}
	if refusal := send(stood.Stop); refusal != "" || !slices.Equal(l.did, []string{"correct " + r.ID + " map[tag:none]"}) {
		t.Errorf("%q, %q", refusal, l.did)
	}
	got := read(e, at+"/rules?run="+r.ID)
	choices, _ := json.Marshal(got["choices"])
	if got["why"] != "" || string(choices) != `[{"id":"tag","options":[{"label":"No tag","value":"none"}],"recommended":"none","text":"Who sets the tag of a release?"}]` || l.did[1] != "rules "+r.ID {
		t.Errorf("%v, %q", got, l.did)
	}
	l.refuse = fmt.Errorf("%w: the run no longer waits for its number", nodes.ErrRefused)
	if refusal := send(stood.Stop); refusal != "The run no longer waits for its number." {
		t.Errorf("%q", refusal)
	}
	if got := read(e, at+"/rules?run="+r.ID); got["why"] != "The run no longer waits for its number." {
		t.Errorf("%v", got)
	}
	if page := e.PostWithoutToken(at+"/correct", `{}`); page.Status != 403 {
		t.Errorf("without the token: %d", page.Status)
	}
}

// A run that stopped or failed comes with its reason, the rules it adds with what raises the number,
// and the look at the start is asked for the prefix the page chose.
func TestWhyARunStandsIsTold(t *testing.T) {
	document, err := release.WriteRules(release.Rules{Number: "VERSION", Tag: "vX.Y.Z by a person"}, "A break raises the first part.", "2026-12-31")
	if err != nil {
		t.Fatal(err)
	}
	stopped := func(reason string) lead.Release {
		out := given()
		out.Run = &lead.ReleaseRun{Run: nodes.Run{ID: "run-1", Status: nodes.RunWaiting, Need: nodes.NeedAttempts, Reason: reason},
			Told: artifacts.ReleaseContent{Document: string(document)}}
		return out
	}
	failed := given()
	failed.Failed = &lead.ReleaseFailed{ID: "run-0", Reason: "no attempt is left"}
	l := &leader{read: []lead.Release{stopped("an input is of no known kind"), stopped(string(nodes.NeedAttempts)), failed}}
	e, at := served(t, l)
	run := func() map[string]any { return read(e, at)["run"].(map[string]any) }
	if got := run(); got["reason"] != "An input is of no known kind." || got["raises"] != "A break raises the first part." {
		t.Errorf("%v %v", got["reason"], got["raises"])
	}
	// The need given as the reason says nothing more.
	if got := run(); got["reason"] != "" {
		t.Errorf("%v", got["reason"])
	}
	if got := read(e, at)["failed"]; !reflect.DeepEqual(got, map[string]any{"id": "run-0", "reason": "No attempt is left."}) {
		t.Errorf("%v", got)
	}
	read(e, strings.TrimSuffix(at, "/read")+"/start?prefix=web-")
	if l.asked == nil || *l.asked != "web-" {
		t.Errorf("%v", l.asked)
	}
}
