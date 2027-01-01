package jig

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/nodes/nodestest"
)

// A prune leaves alone what Reel is working on, whatever Jig's files say of it.
func TestAPruneLeavesWhatReelWorksOn(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	folder(t, root, "a", "", "status: consolidated\n")
	folder(t, root, "b", "", "")
	folder(t, root, "c", "", "status: consolidated\n")
	const queue = "# jig queue 1\nitem\ttask:a\t-\t100\t3\nitem\ttask:b\t-\t200\t3\nitem\ttask:c\t-\t300\t3\n" +
		"dep\ttask:b\ttask:a\twhy\ndep\ttask:b\ttask:c\twhy\n"
	put(t, root, "runtime/queue", queue)
	put(t, root, "runtime/revision/7", "")
	engine := &nodes.Engine{Store: &nodestest.Memory{}, Tasks: tasks, Version: "reel-test", Now: time.Now}
	p, err := engine.AddProject(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if err := engine.SetTrust(ctx, p.ID, "", true); err != nil {
		t.Fatal(err)
	}
	run := nodes.Run{ID: "r", Project: p.ID, Task: "a", Status: nodes.RunWaiting}
	if err := engine.Store.Write(ctx, func(tx nodes.Tx) error { return tx.InsertRun(run) }); err != nil {
		t.Fatal(err)
	}
	prune := func(removed []nodes.PrunedItem, met []nodes.PrunedDependency, left string) {
		t.Helper()
		for _, dry := range []bool{true, false} {
			got, err := engine.PruneQueue(ctx, p.ID, dry, nil)
			if err != nil || !slices.Equal(got.Removed, removed) || !slices.Equal(got.Met, met) {
				t.Errorf("dry %v: %+v %v", dry, got, err)
			}
		}
		if got := read(t, root); got != left {
			t.Errorf("%q, want %q", got, left)
		}
	}
	// Its row is under way and nothing to take out, though the files call it finished.
	if q, err := engine.Queue(ctx, p.ID); err != nil || q.Items[0].Finished || !q.Items[0].Started || q.Items[0].Run != "r" || !q.Items[2].Finished {
		t.Errorf("%+v %v", q.Items, err)
	}
	prune([]nodes.PrunedItem{{Ref: "task:c", Status: "consolidated"}}, []nodes.PrunedDependency{{Ref: "task:b", On: "task:c"}},
		"# jig queue 1\nitem\ttask:a\t-\t100\t3\nitem\ttask:b\t-\t200\t3\ndep\ttask:b\ttask:a\twhy\n")
	run.Status = nodes.RunCancelled
	if err := engine.Store.Write(ctx, func(tx nodes.Tx) error { return tx.UpdateRun(run) }); err != nil {
		t.Fatal(err)
	}
	prune([]nodes.PrunedItem{{Ref: "task:a", Status: "consolidated"}}, []nodes.PrunedDependency{{Ref: "task:b", On: "task:a"}},
		"# jig queue 1\nitem\ttask:b\t-\t200\t3\n")
}

// A run of Reel lies over a task whose state cannot be read; without one it stays unreadable.
func TestARunOfReelLiesOverAnUnreadableTask(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	folder(t, root, "a", "", "")
	put(t, root, "runtime/queue", "# jig queue 1\nitem\ttask:a\t-\t100\t3\n")
	loop(t, filepath.Join(tasksDir(root), "a", stateFile))
	engine := &nodes.Engine{Store: &nodestest.Memory{}, Tasks: tasks, Version: "reel-test", Now: time.Now}
	p, err := engine.AddProject(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if err := engine.SetTrust(ctx, p.ID, "", true); err != nil {
		t.Fatal(err)
	}
	held := func(want nodes.Hold) {
		t.Helper()
		if q, err := engine.Queue(ctx, p.ID); err != nil || len(q.Items) != 1 || q.Items[0].Hold != want {
			t.Errorf("%+v %v, want %q", q.Items, err, want)
		}
	}
	held(nodes.HoldUnreadable)
	if err := engine.Store.Write(ctx, func(tx nodes.Tx) error {
		return tx.InsertRun(nodes.Run{ID: "r", Project: p.ID, Task: "a", Status: nodes.RunWaiting})
	}); err != nil {
		t.Fatal(err)
	}
	held(nodes.HoldStopped)
}
