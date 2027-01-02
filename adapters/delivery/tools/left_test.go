package tools_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// The agent is told what the person is: why Reel left the pull request, where it is and what can be done.
func TestWaitingNamesALeftPullRequest(t *testing.T) {
	f := newFixture(t)
	f.must(f.root, "file_tasks", two)
	f.classed("a")
	r, err := f.engine.StartManual(f.ctx, f.project, "a", "abc")
	if err != nil {
		t.Fatal(err)
	}
	const url = "https://example.invalid/pull/7"
	if err := f.store.Write(f.ctx, func(tx nodes.Tx) error {
		r.Status = nodes.RunCompleted
		if err := tx.UpdateRun(r); err != nil {
			return err
		}
		now := time.Now()
		return tx.AppendEvent(journal.Event{Scope: journal.Scope{Project: f.project, Task: "a", Run: r.ID}, Type: nodes.PullOpened,
			Actor: journal.Reel, Reason: url, Version: "t", OccurredAt: now, RecordedAt: now})
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.engine.Pull(f.ctx, r.ID, false, "a check failed"); err != nil {
		t.Fatal(err)
	}
	var waiting struct {
		Count int
		Waits []struct{ Kind, Run, Reason, URL, Do string }
	}
	said := f.must(f.root, "waiting", `{}`)
	if err := json.Unmarshal([]byte(said), &waiting); err != nil || waiting.Count != 1 || len(waiting.Waits) != 1 {
		t.Fatalf("%v %s", err, said)
	}
	if i := waiting.Waits[0]; i.Kind != "left" || i.Run != r.ID || i.URL != url || !strings.HasSuffix(i.Reason, ": a check failed") || !strings.Contains(i.Do, "Check again") {
		t.Errorf("%s", said)
	}
}

// leave finishes a run as one whose pull request Reel stopped leading, at url where that is known.
func (f *fixture) leave(r nodes.Run, url string) {
	f.Helper()
	if err := f.store.Write(f.ctx, func(tx nodes.Tx) error {
		r.Status = nodes.RunCompleted
		if err := tx.UpdateRun(r); err != nil {
			return err
		}
		now := time.Now()
		return tx.AppendEvent(journal.Event{Scope: journal.Scope{Project: r.Project, Task: r.Task, Run: r.ID}, Type: nodes.PullOpened,
			Actor: journal.Reel, Reason: url, Version: "t", OccurredAt: now, RecordedAt: now})
	}); err != nil {
		f.Fatal(err)
	}
	if err := f.engine.Pull(f.ctx, r.ID, false, "a check failed"); err != nil {
		f.Fatal(err)
	}
}

type leftQueued struct{ Task, Hold, Why, URL, Do, LeftRun string }

func (f *fixture) queued() (items map[string]leftQueued, beside []leftQueued, said string) {
	f.Helper()
	var q struct{ Items, LeftNotQueued []leftQueued }
	said = f.must(f.root, "queue", `{}`)
	if err := json.Unmarshal([]byte(said), &q); err != nil {
		f.Fatalf("%v %s", err, said)
	}
	items = map[string]leftQueued{}
	for _, i := range q.Items {
		items[i.Task] = i
	}
	return items, q.LeftNotQueued, said
}

// The queue a tool gives says of a task what the queue page says: that Reel left its pull request.
func TestTheQueueNamesALeftPullRequest(t *testing.T) {
	f := newFixture(t)
	f.must(f.root, "file_tasks", two)
	f.classed("a")
	start := func(task string) nodes.Run {
		t.Helper()
		r, err := f.engine.StartManual(f.ctx, f.project, task, "abc")
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	const url = "https://example.invalid/pull/7"
	left := start("a")
	f.leave(left, url)
	// A task that is not in the queue, of whose pull request no address is known.
	if err := f.engine.CreateTask(f.ctx, f.project, nodes.NewTask{ID: "c", Title: "C", Goal: "Do c.", Class: process.T1}); err != nil {
		t.Fatal(err)
	}
	other := start("c")
	f.leave(other, "")

	items, beside, said := f.queued()
	if a := items["a"]; a.Hold != "in_progress" || !strings.HasSuffix(a.Why, ": a check failed") || a.URL != url || !strings.Contains(a.Do, "Check again") || a.LeftRun != left.ID {
		t.Errorf("%s", said)
	}
	if b := items["b"]; b.URL != "" || b.LeftRun != "" {
		t.Errorf("a task with no pull request: %s", said)
	}
	if len(beside) != 1 || beside[0].Task != "c" || beside[0].URL != "no data" || beside[0].LeftRun != other.ID || !strings.HasSuffix(beside[0].Why, ": a check failed") {
		t.Errorf("not queued: %s", said)
	}
	if waiting := f.must(f.root, "waiting", `{}`); !strings.Contains(waiting, `"url":"no data"`) {
		t.Errorf("waiting: %s", waiting)
	}

	// A task paused in Jig keeps its hold and still names the pull request.
	state := filepath.Join(f.root, ".ai", "workspace", "tasks", "a", "state")
	before, err := os.ReadFile(state)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(state, append(before, []byte("paused: true\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	if items, _, said = f.queued(); items["a"].Hold != "paused" || !strings.HasSuffix(items["a"].Why, ": a check failed") || strings.HasPrefix(items["a"].Why, "Reel stopped") || items["a"].URL != url {
		t.Errorf("paused: %s", said)
	}
	if err := os.WriteFile(state, before, 0o644); err != nil {
		t.Fatal(err)
	}

	// While the task runs again the new run speaks; once that one is called off, the left one does.
	again := start("a")
	if items, _, said = f.queued(); items["a"].URL != "" || items["a"].LeftRun != "" || strings.Contains(items["a"].Why, "a check failed") {
		t.Errorf("running again: %s", said)
	}
	if err := f.engine.Cancel(f.ctx, again.ID, "not now"); err != nil {
		t.Fatal(err)
	}
	if items, _, said = f.queued(); items["a"].LeftRun != left.ID {
		t.Errorf("after the new run was called off: %s", said)
	}

	// A later run that sent nothing and is over does not hide it, as on the page.
	unsent := start("a")
	if err := f.store.Write(f.ctx, func(tx nodes.Tx) error {
		unsent.Status = nodes.RunCompleted
		return tx.UpdateRun(unsent)
	}); err != nil {
		t.Fatal(err)
	}
	if items, _, said = f.queued(); items["a"].LeftRun != left.ID {
		t.Errorf("after a later run that sent nothing: %s", said)
	}

	// A task that the files call over still has an open pull request, and stands beside the queue.
	if err := os.WriteFile(state, []byte(strings.Replace(string(before), "status: active", "status: consolidated", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, beside, said = f.queued(); !slices.ContainsFunc(beside, func(l leftQueued) bool { return l.Task == "a" && l.LeftRun == left.ID }) {
		t.Errorf("a task that is over: %s", said)
	}
}

// After a second cut every tool that says why a run waits says that Reel itself stopped; a record that
// holds no cause says "no data".
func TestTheToolsSayWhyAnOutcomeIsUnknown(t *testing.T) {
	f := newFixture(t)
	f.must(f.root, "file_tasks", two)
	f.classed("a")
	f.classed("b")
	node := func(run string) (id string) {
		t.Helper()
		if err := f.store.Read(f.ctx, func(tx nodes.Tx) error {
			made, err := tx.Nodes(run)
			if len(made) > 0 {
				id = made[len(made)-1].ID
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return id
	}
	claim := func(run string) nodes.Attempt {
		t.Helper()
		a, err := f.engine.Claim(f.ctx, node(run))
		if err != nil {
			t.Fatal(err)
		}
		if err := f.engine.Started(f.ctx, a.ID); err != nil {
			t.Fatal(err)
		}
		return a
	}
	said := func(run, want string) {
		t.Helper()
		for _, tool := range []struct{ name, args string }{{"waiting", `{}`}, {"runs", `{}`}, {"run", `{"run":"` + run + `"}`}} {
			if got := f.must(f.root, tool.name, tool.args); !strings.Contains(got, want) {
				t.Errorf("%s does not say %q: %s", tool.name, want, got)
			}
		}
	}

	// An attempt its own program lost: the record does not say why.
	byHand, err := f.engine.StartManual(f.ctx, f.project, "b", "abc")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.engine.Finish(f.ctx, claim(byHand.ID).ID, executors.Result{Status: executors.Undetermined}); err != nil {
		t.Fatal(err)
	}
	said(byHand.ID, `"reason":"no data: the record does not say why"`)
	if err := f.engine.Cancel(f.ctx, byHand.ID, "done with it"); err != nil {
		t.Fatal(err)
	}

	if err := f.engine.SetAutopilot(f.ctx, f.project, nodes.Free); err != nil {
		t.Fatal(err)
	}
	r, err := f.engine.StartAutopilot(f.ctx, f.project, "a", "abc", filepath.Join(t.TempDir(), "tree"))
	if err != nil {
		t.Fatal(err)
	}
	// Without stops the second waits only where the tree holds work.
	for i := range 2 {
		claim(r.ID)
		if err := f.engine.Recover(f.ctx, func(nodes.Run, nodes.Attempt) nodes.Proof {
			return nodes.Proof{ProcessStopped: true, CleanTree: i == 0, Why: "What the probe said."}
		}); err != nil {
			t.Fatal(err)
		}
	}
	said(r.ID, "Reel itself stopped while ")
	said(r.ID, "had already been repeated once")
	// What the record holds follows the sentence.
	said(r.ID, "nobody knows. What the probe said.")
}
