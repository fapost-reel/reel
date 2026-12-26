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

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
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
