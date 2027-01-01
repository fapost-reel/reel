package ship

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/reach"
)

// gates stand for the runtime that runs the project's scripts: they refuse, or say a word and let
// the gate go.
type gates struct {
	mu      sync.Mutex
	refuse  bool
	during  func(context.Context)
	asked   int
	discard []string
	// says is how many words it says before it answers.
	says int
}

func (g *gates) Gate(ctx context.Context, _ executors.Request, emit func(string, string)) executors.Result {
	g.mu.Lock()
	g.asked++
	refuse, during := g.refuse, g.during
	g.mu.Unlock()
	if during != nil {
		during(ctx)
	}
	for range g.says {
		emit("hooks", "a word")
	}
	switch {
	case ctx.Err() != nil:
		return executors.Result{Status: executors.Stopped}
	case refuse:
		return executors.Result{Status: executors.Completed, Kind: artifacts.Refusal,
			Artifact: []byte("---\nresult: failed\nchecks: failed\n---\n\n## Checks run by Reel\n\nhooks.ship: a.sh: fail (exited 1)\n")}
	}
	emit("hooks", "hooks.ship: a.sh: pass\nfine")
	return executors.Result{Status: executors.Completed}
}

func (g *gates) Discard(_ context.Context, attempt string) error {
	g.discard = append(g.discard, attempt)
	return nil
}

func (g *gates) times() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.asked
}

// guarded is a world whose project has a script before the sending, at the level.
func guarded(t *testing.T, level reach.Level, g *gates) (*world, executors.Request) {
	t.Helper()
	w := newWorld(t)
	w.ship.Gates = g
	req := w.simple()
	req.Run.Reach = level
	req.Hooks = &executors.Hooks{Gate: "ship", Paths: []string{"a.sh"}}
	return w, req
}

// onPerson reports whether the branch is in the person's own repository.
func (w *world) onPerson() bool {
	_, err := tryGit(w.person, "", "rev-parse", "--verify", "-q", "refs/heads/"+branch)
	return err == nil
}

func (w *world) nothingSent(name string) {
	w.t.Helper()
	if w.onOrigin() != "" || w.onPerson() || len(w.forge.opened) != 0 {
		w.t.Errorf("%s: something was sent", name)
	}
}

// A script that refuses stops the ship before anything is written or sent, at every level.
func TestARefusingScriptSendsNothing(t *testing.T) {
	t.Parallel()
	for _, level := range []reach.Level{reach.Commit, reach.Branch, reach.PullRequest, reach.Merge} {
		g := &gates{refuse: true}
		w, req := guarded(t, level, g)
		res, _ := run(t, w.ship, req)
		if res.Status != executors.Completed || res.Kind != artifacts.Refusal || res.TreeHash == "" || g.times() != 1 {
			t.Errorf("%s: %s %s %+v", level, res.Status, res.Kind, res.Failure)
		}
		w.nothingSent(string(level))
	}
}

func TestAPassingScriptIsToldAndTheWorkIsSent(t *testing.T) {
	t.Parallel()
	g := &gates{}
	w, req := guarded(t, reach.PullRequest, g)
	g.during = func(context.Context) { w.nothingSent("while the script runs") }
	res, events := run(t, w.ship, req)
	completed(t, res)
	if g.times() != 1 || !slices.ContainsFunc(events, func(e executors.Event) bool { return e.Type == "hooks" && strings.Contains(e.Message, "fine") }) {
		t.Errorf("%+v", events)
	}
}

// A preview runs no script, and without scripts nothing is asked.
func TestAPreviewAndAProjectWithoutScriptsRunNone(t *testing.T) {
	t.Parallel()
	g := &gates{refuse: true}
	w, req := guarded(t, reach.PullRequest, g)
	if _, err := w.ship.Preview(context.Background(), req); err != nil || g.times() != 0 {
		t.Errorf("%v, %d", err, g.times())
	}
	req.Hooks = nil
	res, _ := run(t, w.ship, req)
	completed(t, res)
	if g.times() != 0 {
		t.Error("asked")
	}
}

func TestScriptsNothingRuns(t *testing.T) {
	t.Parallel()
	w, req := guarded(t, reach.PullRequest, &gates{})
	w.ship.Gates = nil
	res, _ := run(t, w.ship, req)
	failedAs(t, "no gates", res, executors.Configuration, "nothing was sent")
	w.nothingSent("no gates")
}

// The scripts have limits of their own: what they took is none of the ship's.
func TestAScriptLongerThanTheShipsLimit(t *testing.T) {
	t.Parallel()
	g := &gates{}
	w, req := guarded(t, reach.PullRequest, g)
	w.ship.bound = 3 * time.Second
	g.during = func(context.Context) { time.Sleep(4 * time.Second) }
	res, _ := run(t, w.ship, req)
	completed(t, res)
}

// A branch that holds the commit passed the scripts when it was sent: a new refusal would ask for
// another commit, which nothing could then send.
func TestARepeatAfterTheBranchRunsNoScript(t *testing.T) {
	t.Parallel()
	for _, level := range []reach.Level{reach.Commit, reach.PullRequest} {
		g := &gates{}
		w, req := guarded(t, level, g)
		if level == reach.PullRequest {
			w.forge.open = func(context.Context) error { return errors.New("the forge is down") }
		}
		first, _ := run(t, w.ship, req)
		if level == reach.PullRequest && (first.Status == executors.Completed || w.onOrigin() == "") {
			t.Fatalf("%s %+v", first.Status, first.Failure)
		}
		w.forge.open, g.refuse = nil, true
		req.Attempt = "attempt-2"
		res, events := run(t, w.ship, req)
		completed(t, res)
		if g.times() != 1 || !slices.ContainsFunc(events, func(e executors.Event) bool { return strings.Contains(e.Message, "holds the commit already") }) {
			t.Errorf("%s: asked %d times, %+v", level, g.times(), events)
		}
	}
}

func TestCancelDuringAScript(t *testing.T) {
	t.Parallel()
	g := &gates{}
	w, req := guarded(t, reach.PullRequest, g)
	entered := make(chan struct{})
	g.during = func(ctx context.Context) {
		close(entered)
		<-ctx.Done()
	}
	execution, err := w.ship.Start(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	await(t, entered)
	if err := execution.Cancel(context.Background()); err != nil {
		t.Fatal(err)
	}
	if res, _ := end(t, execution); res.Status != executors.Stopped {
		t.Errorf("%s %+v", res.Status, res.Failure)
	}
	w.nothingSent("cancelled")
}

// What a person set aside is named once in the commit and once in the pull request.
func TestTheWaiversAreNamed(t *testing.T) {
	t.Parallel()
	w, req := guarded(t, reach.PullRequest, &gates{})
	req.Run.Waived = []string{"hooks.ship a.sh: today it is fine, @someone"}
	res, _ := run(t, w.ship, req)
	sent := completed(t, res)
	message := git(t, w.origin, "log", "-1", "--format=%B", sent.Commit)
	body := w.forge.opened[0].Body
	for name, c := range map[string][2]string{"the commit": {message, "Hook waivers:\n"}, "the body": {body, "**Hook waivers**\n"}} {
		text := c[0]
		if strings.Count(text, c[1]+"- hooks.ship a.sh: today it is fine, @\u200bsomeone") != 1 {
			t.Errorf("%s:\n%s", name, text)
		}
	}
}

func TestDiscardGoesToTheGates(t *testing.T) {
	g := &gates{}
	if err := (&Runtime{Gates: g}).Discard(context.Background(), "a"); err != nil || !slices.Equal(g.discard, []string{"a"}) {
		t.Errorf("%v %q", err, g.discard)
	}
}

// What does not fit while nobody reads is dropped and counted, and a ship of which all was kept says 0.
func TestTheEventsAShipLostAreCounted(t *testing.T) {
	t.Parallel()
	for _, says := range []int{3, 40} {
		w, req := guarded(t, reach.PullRequest, &gates{refuse: true, says: says})
		execution, err := w.ship.Start(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		// Nobody reads until the end.
		res, err := execution.Result(context.Background())
		kept := 0
		for range execution.Observe() {
			kept++
		}
		if err != nil || res.Lost == nil || kept+*res.Lost != says || (says == 3) != (*res.Lost == 0) {
			t.Errorf("%d said, %d kept: %+v %v", says, kept, res, err)
		}
	}
}
