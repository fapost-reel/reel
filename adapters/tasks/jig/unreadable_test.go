package jig

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/nodes"
)

// A state nobody can read holds its own task and what waits for it, and names why.
func TestOneUnreadableStateHoldsItsOwnTask(t *testing.T) {
	root := t.TempDir()
	for _, id := range []string{"a", "b", "c", "d", "e"} {
		folder(t, root, id, "", "")
	}
	folder(t, root, "done", "", "status: consolidated\n")
	// b is queued, c is not.
	put(t, root, "runtime/queue", "# jig queue 1\nitem\ttask:a\t-\t100\t3\nitem\ttask:b\t-\t200\t3\n"+
		"item\ttask:d\t-\t300\t3\nitem\ttask:e\t-\t400\t3\nitem\ttask:done\t-\t500\t3\n"+
		"dep\ttask:d\ttask:b\twhy\ndep\ttask:e\ttask:c\twhy\n")
	put(t, root, "runtime/revision/7", "")
	before := snapshot(t, root)
	states := map[string]string{}
	for _, id := range []string{"b", "c"} {
		path := filepath.Join(tasksDir(root), id, stateFile)
		states[path] = before[path]
		loop(t, path)
	}
	q, err := tasks.Queue(root)
	if err != nil {
		t.Fatal(err)
	}
	held := map[string]nodes.Queued{}
	for _, i := range q.Items {
		held[i.ID] = i
	}
	if len(q.Items) != 5 || held["a"].Hold != "" {
		t.Errorf("the others: %+v", q.Items)
	}
	if b := held["b"]; b.Hold != "unreadable" ||
		!strings.HasPrefix(b.Why, "its state cannot be read: .ai/workspace/tasks/b/state: ") || strings.Contains(b.Why, root) {
		t.Errorf("b: %q %q", b.Hold, b.Why)
	}
	for id, on := range map[string]string{"d": "task:b", "e": "task:c"} {
		i := held[id]
		if i.Hold != nodes.HoldBehind || len(i.Waits) != 1 || i.Waits[0].On != on || i.Waits[0].State != nodes.DepUnknown || i.Waits[0].Stop != "unreadable" {
			t.Errorf("%s: %q %+v", id, i.Hold, i.Waits)
		}
	}
	advice := q.Next()
	want := []nodes.Blocked{{ID: "b", Kind: "unreadable"}, {ID: "c", Kind: "unreadable"}}
	if advice.Next == nil || advice.Next.ID != "a" || !slices.Equal(advice.Blocked, want) {
		t.Errorf("next: %+v", advice)
	}
	for _, dry := range []bool{true, false} {
		got, err := tasks.Prune(root, dry, nil, nil)
		if err == nil || !strings.Contains(err.Error(), filepath.Join("b", stateFile)) || len(got.Removed)+len(got.Met) != 0 {
			t.Errorf("prune, dry %v: %+v %v", dry, got, err)
		}
	}
	for path, state := range states {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(state), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if !mapsEqual(before, snapshot(t, root)) {
		t.Error("a refused prune wrote")
	}
}

// The words name what the system answered.
func TestAStateWithNoRightToReadSaysSo(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads every file")
	}
	root := t.TempDir()
	folder(t, root, "a", "", "")
	put(t, root, "runtime/queue", "# jig queue 1\nitem\ttask:a\t-\t100\t3\n")
	if err := os.Chmod(filepath.Join(tasksDir(root), "a", stateFile), 0); err != nil {
		t.Fatal(err)
	}
	q, err := tasks.Queue(root)
	const want = "its state cannot be read: .ai/workspace/tasks/a/state: permission denied"
	if err != nil || len(q.Items) != 1 || q.Items[0].Why != want {
		t.Errorf("%+v %v", q.Items, err)
	}
}

// A row says what its task is for, and one whose task.md says nothing of it still stands.
func TestARowSaysWhatItsTaskIsFor(t *testing.T) {
	root := t.TempDir()
	folder(t, root, "a", "# Keep the basket\n\n## Goal\n\n<!-- why -->\nA guest signs in\n### and keeps it.\n\n## Notes\n\nnot the goal\n", "")
	folder(t, root, "bare", "## Goal\n\n<!-- nothing -->\n", "")
	folder(t, root, "lost", "", "")
	folder(t, root, "loop", "", "")
	folder(t, root, "done", "", "status: consolidated\n")
	folder(t, root, "ready", "", "status: ready\n")
	folder(t, root, "begun", "", "branch: task/x\nbase_commit: 1111111111111111111111111111111111111111\n")
	folder(t, root, "asked", "", "")
	folder(t, root, "injig", "", "paused: true\n")
	if err := os.Remove(filepath.Join(tasksDir(root), "lost", briefFile)); err != nil {
		t.Fatal(err)
	}
	loop(t, filepath.Join(tasksDir(root), "loop", briefFile))
	put(t, root, "runtime/queue", queueOf("a", "", "bare", "", "lost", "", "loop", "", "done", "", "ready", "", "begun", "", "asked", "", "injig", "", "gone", "")+
		"request\ttask:asked\tpause\t2026-01-01T00:00:00Z\t\nrequest\ttask:injig\tpause\t2026-01-01T00:00:00Z\t\n")
	q, err := tasks.Queue(root)
	if err != nil || len(q.Items) != 10 {
		t.Fatalf("%+v %v", q.Items, err)
	}
	of := map[string]nodes.Queued{}
	for _, i := range q.Items {
		of[i.ID] = i
	}
	if a := of["a"]; a.Title != "Keep the basket" || a.Goal != "A guest signs in\n### and keeps it." || a.Finished || a.Started || a.PauseAsked {
		t.Errorf("a: %+v", a)
	}
	for _, id := range []string{"bare", "lost", "loop", "gone"} {
		if i := of[id]; i.Title != "" || i.Goal != "" {
			t.Errorf("%s: %q %q", id, i.Title, i.Goal)
		}
	}
	for id, i := range of {
		if i.Finished != (id == "done" || id == "gone") {
			t.Errorf("%s: finished %v", id, i.Finished)
		}
		if i.Started != (id == "begun") {
			t.Errorf("%s: started %v", id, i.Started)
		}
		// A task paused in Jig without a request is none that a cancel brings back.
		if i.PauseAsked != (id == "asked") {
			t.Errorf("%s: a pause asked %v", id, i.PauseAsked)
		}
	}
}

// A task whose state cannot be read is moved like any other: Jig's set needs only the queue.
func TestAnUnreadableTaskIsMoved(t *testing.T) {
	root := t.TempDir()
	folder(t, root, "a", "", "")
	folder(t, root, "b", "", "")
	put(t, root, "runtime/queue", queueOf("a", "", "b", ""))
	put(t, root, "runtime/revision/7", "")
	loop(t, filepath.Join(tasksDir(root), "b", stateFile))
	one := 1
	if err := tasks.ChangeQueue(root, nodes.QueueChange{Op: "move", Ref: "b", Place: "top", Priority: &one}); err != nil {
		t.Fatal(err)
	}
	if err := tasks.ChangeQueue(root, nodes.QueueChange{Op: "move", Ref: "a", Place: "before", Anchor: "b", Priority: &one}); err != nil {
		t.Fatal(err)
	}
	q, err := tasks.Queue(root)
	if err != nil || len(q.Items) != 2 || q.Items[0].ID != "a" || q.Items[1].ID != "b" || q.Items[1].Priority != "1" {
		t.Errorf("%+v %v", q.Items, err)
	}
}
