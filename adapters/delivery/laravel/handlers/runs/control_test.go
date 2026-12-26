package runs_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
)

type shownControl struct {
	Status, Need string
	Pause        *struct {
		By, Why  string
		Honoured bool
	}
	Stoppable *struct {
		Attempt, Node string
		Asked         bool
	}
	Stopped *struct{ By, Why string }
	Held    bool
}

func control(e *reeltest.Env, address string) (run shownControl) {
	e.Helper()
	e.Get(address).Prop(e, "run", &run)
	return run
}

// An action of the page acts on what it showed: a stop of an attempt that has ended stops nothing,
// and an answer to a stop the run has left is refused.
func TestAnOldPageStopsNothingElse(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	m := &machine{e: e}
	serveWith(e, m)
	task(e, "a", process.T1)
	r, err := e.Engine.StartManual(e.Ctx, e.Project.ID, "a", "abc")
	e.Must(err)
	address := "/projects/" + e.Project.ID + "/runs/" + r.ID
	post := func(action, body string) string {
		return refusal(e, e.Post(address, address+"/"+action, body), "action")
	}

	first := e.Claim(r.ID)
	if got := control(e, address); got.Stoppable == nil || got.Stoppable.Attempt != first.ID || got.Stoppable.Asked || got.Pause != nil {
		t.Fatalf("%+v", got)
	}
	e.Finish(first.ID, artifacts.Specification, []byte("# Spec\n"))
	second := e.Claim(r.ID)
	if said := post("stop", fmt.Sprintf(`{"attempt":%q}`, first.ID)); !strings.Contains(said, "had ended") {
		t.Errorf("an old page: %q", said)
	}
	if decisions(e, r.ID, "stop") != 0 {
		t.Fatal("the next attempt was stopped")
	}
	if said := post("stop", fmt.Sprintf(`{"attempt":%q,"why":"  too\nslow "}`, second.ID)); said != "" {
		t.Fatal(said)
	}
	if got := control(e, address); got.Status != "running" || got.Stoppable == nil || !got.Stoppable.Asked || got.Stopped != nil {
		t.Errorf("asked and not stopped: %+v", got)
	}
	e.Must(e.Engine.Finish(e.Ctx, second.ID, executors.Result{Status: executors.Stopped}))
	got := control(e, address)
	if got.Need != "stopped" || got.Stopped == nil || got.Stopped.Why != "too slow" || got.Stopped.By != "you" {
		t.Fatalf("%+v", got)
	}
	var old shownStop
	old = *shownWaiting(e, e.Get(address))
	answer := fmt.Sprintf(`{"node":%q,"stop":%d}`, old.Node, old.Stop)
	// The checkout moved on: a manual run does not go on over other commits.
	m.noStand = fmt.Errorf("%w: the project folder stands on 9c1e04d", nodes.ErrRefused)
	if said := post("repeat", answer); !strings.Contains(said, "9c1e04d") || decisions(e, r.ID, "retry") != 0 {
		t.Errorf("repeat on another commit: %q", said)
	}
	m.noStand = nil
	if said := post("repeat", answer); said != "" {
		t.Fatal(said)
	}
	if said := post("repeat", answer); !strings.Contains(said, "moved on") {
		t.Errorf("an old page: %q", said)
	}
}

func TestPauseAndResumeOnThePage(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	m := &machine{e: e}
	serveWith(e, m)
	r := e.Start("a")
	address := "/projects/" + e.Project.ID + "/runs/" + r.ID
	post := func(action, body string) string {
		return refusal(e, e.Post(address, address+"/"+action, body), "action")
	}
	if said := post("pause", fmt.Sprintf(`{"why":%q}`, strings.Repeat("я", 1001))); !strings.Contains(said, "1000") {
		t.Errorf("a long reason: %q", said)
	}
	// Flashed as old input it would not fit into the session, and a browser would drop the refusal.
	e.CookiesFit()
	a := e.Claim(r.ID)
	if said := post("pause", `{"why":"the API"}`); said != "" {
		t.Fatal(said)
	}
	if got := control(e, address); got.Status != "running" || got.Pause == nil || got.Pause.Honoured || got.Pause.Why != "the API" || got.Pause.By != "you" {
		t.Fatalf("asked: %+v %+v", got, got.Pause)
	}
	e.Finish(a.ID, artifacts.Specification, []byte("# Spec\n"))
	if _, err := e.Engine.Claim(e.Ctx, e.Node(r.ID).ID); err == nil {
		t.Fatal("claimed")
	}
	got := control(e, address)
	if got.Need != "paused" || got.Pause == nil || !got.Pause.Honoured {
		t.Fatalf("paused: %+v", got)
	}
	stop := shownWaiting(e, e.Get(address))
	m.noStand = fmt.Errorf("%w: the project folder stands on 9c1e04d", nodes.ErrRefused)
	body := fmt.Sprintf(`{"node":%q,"stop":%d}`, stop.Node, stop.Stop)
	if said := post("resume", body); !strings.Contains(said, "9c1e04d") {
		t.Errorf("another commit: %q", said)
	}
	// "Take it back" was shown while the stage worked, and says nothing of a pause that has come since.
	if said := post("resume", `{}`); !strings.Contains(said, "has paused") || control(e, address).Need != "paused" {
		t.Errorf("taken back after the pause: %q", said)
	}
	m.noStand = nil
	if said := post("resume", fmt.Sprintf(`{"node":%q,"stop":%d}`, stop.Node, stop.Stop-1)); !strings.Contains(said, "moved on") {
		t.Errorf("an old stop: %q", said)
	}
	if said := post("resume", body); said != "" {
		t.Fatal(said)
	}
	if got := control(e, address); got.Status != "running" || got.Pause != nil {
		t.Errorf("resumed: %+v", got)
	}
	if said := post("cancel", `{"why":"no longer needed"}`); said != "" {
		t.Fatal(said)
	}
	e.Must(e.Store.Read(e.Ctx, func(tx nodes.Tx) error {
		list, err := tx.Decisions(r.ID)
		if last := list[len(list)-1]; last.Kind != "cancel" || last.Reason != "no longer needed" {
			t.Errorf("%+v", last)
		}
		return err
	}))
}

func TestDoNotMergeOnThePage(t *testing.T) {
	t.Parallel()
	e, _ := shipping(t, reach.Merge)
	r := shippedForMerge(e, "a", strings.Repeat("0", 40))
	address := "/projects/" + e.Project.ID + "/runs/" + r.ID
	if control(e, address).Held {
		t.Fatal("held before anybody asked")
	}
	if said := refusal(e, e.Post(address, address+"/hold-merge", `{"why":"wait"}`), "action"); said != "" {
		t.Fatal(said)
	}
	if !control(e, address).Held {
		t.Error("the request is not shown")
	}
}

// The outcome of a stage a person stopped may be unknown: its repeat stands on the same commit too.
func TestAnUnknownOutcomeIsRepeatedOnItsOwnCommit(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	serveWith(e, &machine{e: e, noStand: fmt.Errorf("%w: the project folder stands on 9c1e04d", nodes.ErrRefused)})
	r := e.Start("a")
	address := "/projects/" + e.Project.ID + "/runs/" + r.ID
	e.Claim(r.ID)
	e.Must(e.Engine.Recover(e.Ctx, func(nodes.Run, nodes.Attempt) nodes.Proof { return nodes.Proof{} }))
	stop := shownWaiting(e, e.Get(address))
	said := refusal(e, e.Post(address, address+"/repeat", fmt.Sprintf(`{"node":%q,"stop":%d}`, stop.Node, stop.Stop)), "action")
	if !strings.Contains(said, "9c1e04d") || decisions(e, r.ID, "retry") != 0 {
		t.Errorf("%q", said)
	}
}

// Between two attempts a node is under way in the journal, but on the page of a paused run nothing runs.
func TestAPausedRunShowsNothingRunning(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	serveWith(e, &machine{e: e})
	r := e.Start("a")
	address := "/projects/" + e.Project.ID + "/runs/" + r.ID
	a := e.Claim(r.ID)
	e.Must(e.Engine.Pause(e.Ctx, r.ID, ""))
	e.Must(e.Engine.Finish(e.Ctx, a.ID, executors.Result{Status: executors.Failed, Failure: executors.Failure{Kind: executors.Network}}))
	if _, err := e.Engine.Claim(e.Ctx, e.Node(r.ID).ID); err == nil {
		t.Fatal("claimed")
	}
	var run struct {
		Need   string
		Strip  []string
		Stages []struct{ Nodes []struct{ Status string } }
	}
	e.Get(address).Prop(e, "run", &run)
	if run.Need != "paused" || run.Stages[0].Nodes[0].Status != "paused" || run.Strip[0] != "" {
		t.Errorf("%+v", run)
	}
}
