package jig

import (
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/nodes"
)

// A fix works in a tree of Reel's own, so a session of Jig in the checkout is nothing to it. A task
// on an epic is refused as any start is.
func TestALiveSessionDoesNotRefuseAFix(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	other(t, root, onTheirs, started, working, time.Minute)
	if err := tasks.MayStartNew(root, task); err == nil {
		t.Fatal("the checkout is free: the test says nothing")
	}
	if err := tasks.MayFix(root, task); err != nil {
		t.Error(err)
	}
	lay(t, root, ".ai/specs/big/roadmap.md", "# Big\n\nEpic: epic/big\n", 0)
	on := nodes.NewTask{ID: "new", Title: "New", Goal: "It changes.\n\nSpec: .ai/specs/big/"}
	refusedWith(t, tasks.MayFix(root, on), "epic")
	// A task that is there is judged by its own brief.
	filedAs(t, root, "old", goal+"\nSpec: .ai/specs/big/\n", "")
	refusedWith(t, tasks.MayFix(root, nodes.NewTask{ID: "old"}), "epic")
}
