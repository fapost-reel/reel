package jig

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/nodes"
)

// queued is a project with tasks in several states, an epic and a queue at revision 7.
func queued(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	folder(t, root, "a", "", "")
	folder(t, root, "b", "", "")
	folder(t, root, "new", "", "")
	folder(t, root, "paused", "", "paused: true\n")
	folder(t, root, "done", "", "status: consolidated\n")
	folder(t, root, "dropped", "", "status: abandoned\n")
	folder(t, root, "two-specs", "# x\n\n## Goal\n\nDo it.\n\nSpec: .ai/specs/s/\nSpec: .ai/specs/t/\n", "")
	put(t, root, "specs/s/roadmap.md", "Epic: epic/s\n")
	put(t, root, "specs/plain/roadmap.md", "# no epic\n")
	put(t, root, "runtime/queue", "# jig queue 1\nitem\ttask:a\t-\t100\t3\nitem\ttask:b\t-\t200\t3\n"+
		"dep\ttask:b\ttask:a\twhy\nrequest\ttask:a\tpause\t2026-01-01T00:00:00Z\tlater\n")
	put(t, root, "runtime/revision/7", "")
	return root
}

func TestAQueueChangeIsRefused(t *testing.T) {
	cases := map[string]struct {
		change nodes.QueueChange
		is     error
	}{
		"not a reference":            {nodes.QueueChange{Op: "move", Ref: "spec:s", Place: "top"}, nodes.ErrRefused},
		"not an id":                  {nodes.QueueChange{Op: "remove", Ref: "task:../x"}, nodes.ErrRefused},
		"no such task":               {nodes.QueueChange{Op: "move", Ref: "nobody", Place: "top"}, nodes.ErrNotFound},
		"another letter case":        {nodes.QueueChange{Op: "move", Ref: "A", Place: "top"}, nodes.ErrNotFound},
		"no such spec":               {nodes.QueueChange{Op: "move", Ref: "epic:nope", Place: "top"}, nodes.ErrNotFound},
		"a spec with no epic":        {nodes.QueueChange{Op: "depend", Ref: "a", On: "epic:plain", Reason: "r"}, nodes.ErrNotFound},
		"a guessed level":            {nodes.QueueChange{Op: "move", Ref: "two-specs", Place: "top"}, nodes.ErrRefused},
		"no such place":              {nodes.QueueChange{Op: "move", Ref: "a", Place: "middle"}, nodes.ErrRefused},
		"an anchor that is no task":  {nodes.QueueChange{Op: "move", Ref: "a", Place: "before", Anchor: "nobody"}, nodes.ErrNotFound},
		"an anchor not queued":       {nodes.QueueChange{Op: "move", Ref: "a", Place: "after", Anchor: "new"}, nodes.ErrNotFound},
		"an anchor on another level": {nodes.QueueChange{Op: "move", Ref: "a", Place: "after", Anchor: "epic:s"}, nodes.ErrNotFound},
		"itself":                     {nodes.QueueChange{Op: "move", Ref: "a", Place: "before", Anchor: "a"}, nodes.ErrRefused},
		"depend on a task not there": {nodes.QueueChange{Op: "depend", Ref: "a", On: "nobody", Reason: "r"}, nodes.ErrNotFound},
		"depend with no target":      {nodes.QueueChange{Op: "depend", Ref: "a", Reason: "r"}, nodes.ErrRefused},
		"depend with no reason":      {nodes.QueueChange{Op: "depend", Ref: "a", On: "b"}, nodes.ErrRefused},
		"depend with a blank reason": {nodes.QueueChange{Op: "depend", Ref: "a", On: "b", Reason: " \n\t"}, nodes.ErrRefused},
		"depend on itself":           {nodes.QueueChange{Op: "depend", Ref: "a", On: "task:a", Reason: "r"}, nodes.ErrRefused},
		"depend around a cycle":      {nodes.QueueChange{Op: "depend", Ref: "a", On: "b", Reason: "r"}, nodes.ErrRefused},
		"undepend what is not there": {nodes.QueueChange{Op: "undepend", Ref: "a", On: "b"}, nodes.ErrNotFound},
		"remove what is not queued":  {nodes.QueueChange{Op: "remove", Ref: "new"}, nodes.ErrNotFound},
		"pause an epic":              {nodes.QueueChange{Op: "request", Ref: "epic:s"}, nodes.ErrRefused},
		"pause no task":              {nodes.QueueChange{Op: "request", Ref: "nobody"}, nodes.ErrNotFound},
		"pause a closed task":        {nodes.QueueChange{Op: "request", Ref: "done"}, nodes.ErrRefused},
		"pause an abandoned task":    {nodes.QueueChange{Op: "request", Ref: "dropped"}, nodes.ErrRefused},
		"pause a paused task":        {nodes.QueueChange{Op: "request", Ref: "paused"}, nodes.ErrRefused},
		"pause asked twice":          {nodes.QueueChange{Op: "request", Ref: "a"}, nodes.ErrRefused},
		"cancel what is not asked":   {nodes.QueueChange{Op: "cancel", Ref: "b"}, nodes.ErrNotFound},
		"an edit there is none of":   {nodes.QueueChange{Op: "absorb", Ref: "a"}, nodes.ErrRefused},
	}
	for name, c := range cases {
		root := queued(t)
		if c.change.Anchor == "epic:s" {
			put(t, root, "runtime/queue", read(t, root)+"item\tepic:s\tepic:other\t100\t-\n")
			c.is = nodes.ErrRefused
		}
		before := snapshot(t, root)
		if err := tasks.ChangeQueue(root, c.change); !errors.Is(err, c.is) {
			t.Errorf("%s: %v, want %v", name, err, c.is)
		}
		if after := snapshot(t, root); !mapsEqual(before, after) {
			t.Errorf("%s: something changed", name)
		}
	}
	// What is taken out needs nothing behind its reference.
	root := queued(t)
	put(t, root, "runtime/queue", "# jig queue 1\nitem\ttask:gone\t-\t100\t3\nrequest\ttask:gone\tpause\tx\t\n")
	for _, c := range []nodes.QueueChange{{Op: "cancel", Ref: "gone"}, {Op: "remove", Ref: "task:gone"}} {
		if err := tasks.ChangeQueue(root, c); err != nil {
			t.Errorf("%+v: %v", c, err)
		}
	}
	put(t, root, "runtime/queue", "# jig queue 2\n")
	before := snapshot(t, root)
	if err := tasks.ChangeQueue(root, nodes.QueueChange{Op: "move", Ref: "a", Place: "top"}); !errors.Is(err, nodes.ErrUnreadable) {
		t.Errorf("another version: %v", err)
	}
	if !mapsEqual(before, snapshot(t, root)) {
		t.Error("a queue of another version was written")
	}
}

func TestAStaleRevisionIsRefused(t *testing.T) {
	move := func(revision int64) nodes.QueueChange {
		return nodes.QueueChange{Op: "move", Ref: "b", Place: "top", Revision: &revision}
	}
	for name, revision := range map[string]int64{"an older one": 6, "of a runtime that was lost": 70, "none yet": 0} {
		root := queued(t)
		before := snapshot(t, root)
		if err := tasks.ChangeQueue(root, move(revision)); !errors.Is(err, nodes.ErrFileChanged) {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := tasks.Prune(root, false, &revision, nil); !errors.Is(err, nodes.ErrFileChanged) {
			t.Errorf("prune, %s: %v", name, err)
		}
		if !mapsEqual(before, snapshot(t, root)) {
			t.Errorf("%s: something changed", name)
		}
	}
	// A revision held from before the runtime was lost names a clone that is gone.
	lost := queued(t)
	if err := os.RemoveAll(revisionDir(lost)); err != nil {
		t.Fatal(err)
	}
	if err := tasks.ChangeQueue(lost, move(7)); !errors.Is(err, nodes.ErrFileChanged) {
		t.Errorf("a clone that is gone: %v", err)
	}
	// The one that was read lands, once: the second writer is told it is stale.
	root := queued(t)
	q, err := tasks.Queue(root)
	if err != nil || q.Revision != 7 {
		t.Fatalf("revision %d %v", q.Revision, err)
	}
	if err := tasks.ChangeQueue(root, move(7)); err != nil {
		t.Fatal(err)
	}
	if err := tasks.ChangeQueue(root, move(7)); !errors.Is(err, nodes.ErrFileChanged) {
		t.Errorf("a second write at one revision: %v", err)
	}
	// Another writer between the reading and the claim: a named revision is not tried again.
	root = queued(t)
	writes := 0
	other := tasks
	other.beforeClaim = func() {
		writes++
		put(t, root, "runtime/revision/8", "")
	}
	before := read(t, root)
	if err := other.ChangeQueue(root, move(7)); !errors.Is(err, nodes.ErrFileChanged) || writes != 1 || read(t, root) != before {
		t.Errorf("%d tries, %v", writes, err)
	}
	// Without one it is.
	root = queued(t)
	writes = 0
	other.beforeClaim = func() {
		writes++
		if writes == 1 {
			put(t, root, "runtime/revision/8", "")
		}
	}
	if err := other.ChangeQueue(root, nodes.QueueChange{Op: "move", Ref: "b", Place: "top"}); err != nil || writes != 2 {
		t.Errorf("%d tries, %v", writes, err)
	}
}

// The priority and the place are one write: both land, or neither.
func TestAMoveWithAPriorityIsOneWrite(t *testing.T) {
	one := 1
	move := func(revision *int64) nodes.QueueChange {
		return nodes.QueueChange{Op: "move", Ref: "b", Place: "top", Priority: &one, Revision: revision}
	}
	const want = "item\ttask:b\t-\t"
	root := queued(t)
	writes := 0
	other := tasks
	other.beforeClaim = func() {
		writes++
		put(t, root, "runtime/revision/8", "")
	}
	before, seven := read(t, root), int64(7)
	if err := other.ChangeQueue(root, move(&seven)); !errors.Is(err, nodes.ErrFileChanged) || read(t, root) != before {
		t.Errorf("over somebody else's write: %v\n%s", err, read(t, root))
	}
	root, writes = queued(t), 0
	other.beforeClaim = func() { writes++ }
	if err := other.ChangeQueue(root, move(&seven)); err != nil || writes != 1 {
		t.Fatalf("%d writes, %v", writes, err)
	}
	q, err := tasks.Queue(root)
	if err != nil || q.Revision <= 7 || q.Items[0].ID != "b" || q.Items[0].Priority != "1" || !strings.Contains(read(t, root), want) {
		t.Errorf("revision %d, %+v %v", q.Revision, q.Items, err)
	}
}

func TestPrune(t *testing.T) {
	root := t.TempDir()
	if got, err := tasks.Prune(root, false, nil, nil); err != nil || len(got.Removed)+len(got.Met) != 0 {
		t.Errorf("with no queue: %+v %v", got, err)
	}
	if _, err := tasks.Queue(root); err != nil {
		t.Fatal(err)
	}
	if len(snapshot(t, root)) > 1 {
		t.Error("a queue was made")
	}
	folder(t, root, "keep", "", "")
	folder(t, root, "done", "", "status: consolidated\n")
	folder(t, root, "dropped", "", "status: abandoned\n")
	folder(t, root, "old", "", "status: archived\n")
	folder(t, root, "merged", "", "")
	put(t, root, "runtime/housekeeping.log", "--- run x\n2026-10-21T10:00:01Z task=merged remote=merged action=preserve\n")
	put(t, root, "runtime/queue", "# jig queue 1\n"+
		"item\tepic:nospec\t-\t10\t-\nitem\ttask:keep\t-\t100\t3\nitem\ttask:done\t-\t200\t3\n"+
		"item\ttask:dropped\t-\t300\t3\nitem\ttask:old\t-\t400\t3\nitem\ttask:gone\t-\t500\t3\nitem\ttask:merged\t-\t600\t3\n"+
		"dep\ttask:keep\ttask:done\tmet\ndep\ttask:keep\ttask:dropped\tbroken\ndep\ttask:keep\ttask:merged\tmet\n"+
		"dep\ttask:done\ttask:keep\tof one that leaves\ndep\ttask:elsewhere\ttask:done\tof no item\n"+
		"request\ttask:done\tpause\tx\t\nrequest\ttask:keep\tpause\tx\t\n")
	put(t, root, "runtime/revision/7", "")
	removed := []nodes.PrunedItem{
		{Ref: "task:done", Status: "consolidated"}, {Ref: "task:dropped", Status: "abandoned"},
		{Ref: "task:old", Status: "archived"}, {Ref: "task:gone", Status: "gone"},
	}
	met := []nodes.PrunedDependency{{Ref: "task:keep", On: "task:done"}, {Ref: "task:keep", On: "task:merged"}}
	before := snapshot(t, root)
	got, err := tasks.Prune(root, true, nil, nil)
	if err != nil || !slices.Equal(got.Removed, removed) || !slices.Equal(got.Met, met) {
		t.Errorf("dry: %+v %v", got, err)
	}
	if !mapsEqual(before, snapshot(t, root)) {
		t.Error("a dry run wrote")
	}
	if got, err = tasks.Prune(root, false, nil, nil); err != nil || !slices.Equal(got.Removed, removed) || !slices.Equal(got.Met, met) {
		t.Errorf("%+v %v", got, err)
	}
	want := "# jig queue 1\nitem\tepic:nospec\t-\t10\t-\nitem\ttask:keep\t-\t100\t3\nitem\ttask:merged\t-\t600\t3\n" +
		"dep\ttask:keep\ttask:dropped\tbroken\nrequest\ttask:keep\tpause\tx\t\n"
	if got := read(t, root); got != want {
		t.Errorf("%q, want %q", got, want)
	}
	// One write: nothing more to take out claims no revision.
	after := snapshot(t, root)
	if got, err = tasks.Prune(root, false, nil, nil); err != nil || len(got.Removed)+len(got.Met) != 0 || !mapsEqual(after, snapshot(t, root)) {
		t.Errorf("again: %+v %v", got, err)
	}
	put(t, root, "runtime/queue", "# jig queue 2\nitem\ttask:done\t-\t200\t3\n")
	before = snapshot(t, root)
	if _, err = tasks.Prune(root, false, nil, nil); !errors.Is(err, nodes.ErrUnreadable) || !mapsEqual(before, snapshot(t, root)) {
		t.Errorf("another version: %v", err)
	}
	// Where the folder of the tasks cannot be seen, no task is gone.
	root = t.TempDir()
	put(t, root, "runtime/queue", "# jig queue 1\nitem\ttask:gone\t-\t500\t3\n")
	if got, err = tasks.Prune(root, false, nil, nil); err != nil || len(got.Removed) != 0 || !strings.Contains(read(t, root), "task:gone") {
		t.Errorf("no workspace: %+v %v", got, err)
	}
}

// loop puts a link to itself in place of a file: it is there and nobody can read it.
func loop(t *testing.T, path string) {
	t.Helper()
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Base(path), path); err != nil {
		t.Fatal(err)
	}
}

// What cannot be read is not what is not there.
func TestWhatCannotBeReadIsNotGone(t *testing.T) {
	root := t.TempDir()
	folder(t, root, "a", "", "")
	const queue = "# jig queue 1\nitem\ttask:a\t-\t100\t3\n"
	put(t, root, "runtime/queue", queue)
	// A file among the folders is no task.
	put(t, root, "workspace/tasks/stray", "")
	if q, err := tasks.Queue(root); err != nil || len(q.Items) != 1 {
		t.Fatalf("%+v %v", q, err)
	}
	state := filepath.Join(tasksDir(root), "a", stateFile)
	loop(t, state)
	if q, err := tasks.Queue(root); err != nil || len(q.Items) != 1 || q.Items[0].Hold != "unreadable" {
		t.Errorf("queue: %+v %v", q.Items, err)
	}
	for _, dry := range []bool{true, false} {
		got, err := tasks.Prune(root, dry, nil, nil)
		if err == nil || errors.Is(err, nodes.ErrRefused) || errors.Is(err, nodes.ErrNotFound) || len(got.Removed) != 0 || read(t, root) != queue {
			t.Errorf("prune, dry %v: %+v %v", dry, got, err)
		}
	}
	if err := os.RemoveAll(filepath.Join(tasksDir(root), "a")); err != nil {
		t.Fatal(err)
	}
	// A journal that cannot be read may say "not merged".
	put(t, root, "workspace/tasks/b/state", "status: active\nautopilot: done\n")
	put(t, root, "workspace/tasks/b/task.md", "# b\n\n## Goal\n\nDo it.\n")
	loop(t, filepath.Join(tasksDir(root), "b", "autopilot"))
	put(t, root, "runtime/queue", "# jig queue 1\nitem\ttask:b\t-\t100\t3\n")
	if q, err := tasks.Queue(root); err != nil || len(q.Items) != 1 || q.Items[0].Hold != nodes.HoldNotMerged {
		t.Errorf("a journal: %+v %v", q.Items, err)
	}
}
