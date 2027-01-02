package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/runs"
	"github.com/fapost-reel/reel/adapters/runtime/ship"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
)

// A Reel that leads no runs refuses every press, so the look says so of each task.
func TestALostLeaderHoldsEveryStart(t *testing.T) {
	t.Parallel()
	s := &starter{}
	s.lost.Store(true)
	_, press := s.StartManual(t.Context(), "p", "a")
	got, err := s.TaskStarts(t.Context(), "p", []string{"a", "b"})
	if err != nil || len(got) != 2 || got[1].Task != "b" {
		t.Fatalf("%+v %v", got, err)
	}
	for _, at := range got {
		if press == nil || at.Err == nil || at.Err.Error() != press.Error() {
			t.Errorf("%s: %v; the press: %v", at.Task, at.Err, press)
		}
	}
}

// The page knows an account to choose by its own type, as the leader wraps what ship says.
func TestAnAccountToChooseIsKnownInALook(t *testing.T) {
	t.Parallel()
	several := fmt.Errorf("%w: the work could not be sent: %w", nodes.ErrRefused, &ship.ChooseAccount{Logins: []string{"ada", "bob"}, Service: "GitHub"})
	got := choosingEach([]lead.TaskStart{{Task: "a", Err: several}, {Task: "b"}, {Task: "c", Err: nodes.ErrRefused}})
	var choose *runs.ChooseAccount
	if !errors.As(got[0].Err, &choose) || len(choose.Logins) != 2 {
		t.Errorf("%v", got[0].Err)
	}
	if got[1].Err != nil || errors.As(got[2].Err, &choose) {
		t.Errorf("%+v", got)
	}
}

// With git for real: whatever is pressed while the person has changes, and whether it starts or is refused, their
// files, index, branch and HEAD stay as they were.
func TestNoWayToStartTouchesABusyCheckout(t *testing.T) {
	data, repo := sandbox(t), newRepository(t)
	agent := &recording{fakeAgent: newAgent(t, repo)}
	machines(t, data, func(string) *machine {
		return &machine{
			runtimes: map[string]executors.Runtime{"claude-code": agent}, sandbox: openSandbox{}, trees: plainTrees{t},
			forge: &fakeForge{address: repo.bare}, poll: 20 * time.Millisecond,
		}
	})
	start(t, data, "--no-open")
	v := visit(t, data)
	at, _ := strings.CutSuffix(v.add(repo.path).url, "/settings")
	v.post(at, at+"/autopilot", map[string]string{"to": "stops"})
	for name, tracked := range map[string]bool{"mine.txt": true, "other.txt": false} {
		if err := os.WriteFile(filepath.Join(repo.path, name), []byte("mine\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if tracked {
			gitOut(t, repo.path, nil, "add", name)
		}
	}
	before := standing(t, repo)
	for i, c := range []struct{ how, seen, refused string }{
		{"checkout", "", "mine.txt"}, {"now", "free merge", "changed since"}, {"later", "", "Reload"}, {"copy", "", ""}, {"now", "stops merge", ""},
	} {
		page, errs := v.submit(at+"/tasks/new", at+"/tasks", map[string]any{"id": fmt.Sprint("t", i), "title": "x", "goal": "y", "how": c.how, "seen": c.seen})
		if (errs["start"] == "") != (c.refused == "") || !strings.Contains(errs["start"], c.refused) || (errs["copy"] != "") != (c.how == "checkout") {
			t.Errorf("%s: %q", c.how, errs)
		}
		if c.refused == "" {
			// By hand it asks for the word on its class, and the autopilot goes on with another run.
			v.until(page.url, "past its first stage", func(r shownRun) bool { return r.Status == "waiting" || r.Status == "superseded" })
		}
		if got := standing(t, repo); got != before {
			t.Fatalf("%s: the checkout changed:\n%s\nwas\n%s", c.how, got, before)
		}
	}
	// The look at a task that is not made yet says the same, whatever runs beside it.
	var look struct {
		Tasks []struct {
			Now, Checkout struct {
				Why  string
				Copy bool
			}
		}
	}
	res, err := v.client.Get(v.origin + at + "/starts?new=1")
	must(t, err)
	defer func() { _ = res.Body.Close() }()
	must(t, json.NewDecoder(res.Body).Decode(&look))
	if len(look.Tasks) != 1 || look.Tasks[0].Now.Why != "" || !look.Tasks[0].Checkout.Copy || !strings.Contains(look.Tasks[0].Checkout.Why, "mine.txt") {
		t.Errorf("%+v", look)
	}
	if _, trees := agent.worked(); len(trees) < 2 || slices.Contains(trees, repo.path) {
		t.Errorf("worked in %q", trees)
	}
}
