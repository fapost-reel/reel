package jig

import (
	"errors"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/nodes"
)

func batch(ids ...string) (out []nodes.Queueing) {
	for _, id := range ids {
		out = append(out, nodes.Queueing{ID: id, Priority: 2})
	}
	return out
}

func after(on ...string) (out []nodes.After) {
	for _, id := range on {
		out = append(out, nodes.After{Task: id, Reason: "needs " + id})
	}
	return out
}

// A batch is one write: whoever reads the queue while it is made sees none of it, and then all of it
// with what each waits for.
func TestABatchIsSeenWholeOrNotAtAll(t *testing.T) {
	root := t.TempDir()
	for _, id := range []string{"a", "b", "c"} {
		folder(t, root, id, "", "")
	}
	seen := 0
	at := tasks
	at.beforeClaim = func() {
		seen++
		q, err := tasks.Queue(root)
		if err != nil || len(q.Items) != 0 {
			t.Errorf("half a batch is seen: %+v %v", q.Items, err)
		}
	}
	entries := batch("a", "b", "c")
	entries[1].After, entries[2].After = after("a"), after("a", "b")
	if err := at.EnqueueAll(root, entries); err != nil {
		t.Fatal(err)
	}
	q, err := tasks.Queue(root)
	if err != nil || len(q.Items) != 3 || seen != 1 {
		t.Fatalf("%+v %v, %d claims", q.Items, err, seen)
	}
	got := read(t, root)
	for _, line := range []string{"dep\ttask:b\ttask:a\tneeds a\n", "dep\ttask:c\ttask:a\tneeds a\n", "dep\ttask:c\ttask:b\tneeds b\n"} {
		if !strings.Contains(got, line) {
			t.Errorf("no %q in %q", line, got)
		}
	}
	// One claim and one raise after it.
	if names := revisionNames(t, root); len(names) != 2 {
		t.Errorf("revisions = %v", names)
	}
}

// The queue is checked again inside the write: what was written in between is not closed into a
// cycle, and a task that was taken out is not waited for.
func TestABatchIsCheckedAgainWhenTheQueueChanged(t *testing.T) {
	for name, c := range map[string]struct{ first, between string }{
		"a cycle":                {"item\ttask:x\t-\t100\t3\n", "item\ttask:x\t-\t100\t3\ndep\ttask:x\ttask:a\twhy\n"},
		"the wait was taken out": {"item\ttask:x\t-\t100\t3\n", ""},
	} {
		root := t.TempDir()
		folder(t, root, "a", "", "")
		folder(t, root, "x", "", "")
		put(t, root, "runtime/queue", "# jig queue 1\n"+c.first)
		entries := batch("a")
		entries[0].After = after("x")
		at, once := tasks, false
		at.beforeClaim = func() {
			if once {
				return
			}
			once = true
			put(t, root, "runtime/queue", "# jig queue 1\n"+c.between)
			put(t, root, "runtime/revision/7", "")
		}
		if err := at.EnqueueAll(root, entries); !errors.Is(err, nodes.ErrRefused) {
			t.Errorf("%s: %v", name, err)
		}
		if got := read(t, root); got != "# jig queue 1\n"+c.between {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// A batch leaves every line it has nothing to do with as it was, and ends its own like them.
func TestABatchKeepsWhatItDoesNotKnow(t *testing.T) {
	root := t.TempDir()
	folder(t, root, "a", "", "")
	folder(t, root, "b", "", "")
	kept := []string{"# jig queue 1\r\n", "# mine\r\n", "note\tsomething\tnew\r\n", "item\ttask:x\t-\t100\t3\textra\r\n", "request\ttask:x\tpause\t2026-12-01T00:00:00Z\t\r\n"}
	put(t, root, "runtime/queue", strings.Join(kept, ""))
	entries := batch("a", "b")
	entries[1].After = after("a")
	if err := tasks.EnqueueAll(root, entries); err != nil {
		t.Fatal(err)
	}
	got := read(t, root)
	for _, line := range kept {
		if !strings.Contains(got, line) {
			t.Errorf("lost %q of %q", line, got)
		}
	}
	if n := strings.Count(got, "\n"); n != len(kept)+3 || strings.Count(got, "\r\n") != n {
		t.Errorf("%q", got)
	}
}

// The check before anything is made says what the write would say, and a task stands on the level its
// brief gives it, made or not.
func TestCheckAll(t *testing.T) {
	root := t.TempDir()
	folder(t, root, "x", "", "")
	folder(t, root, "there", "", "")
	put(t, root, "runtime/queue", "# jig queue 1\nitem\ttask:x\t-\t100\t3\n")
	put(t, root, "specs/s/roadmap.md", "Epic: epic/s\n")
	fresh := func(id, goal string, on ...string) nodes.Queueing {
		return nodes.Queueing{ID: id, Priority: 1, After: after(on...), New: &nodes.NewTask{ID: id, Title: id, Goal: goal}}
	}
	before := snapshot(t, root)
	for name, entries := range map[string][]nodes.Queueing{
		"a cycle":                     {fresh("a", "Do.", "b"), fresh("b", "Do.", "a")},
		"itself":                      {fresh("a", "Do.", "a")},
		"a wait that is not queued":   {fresh("a", "Do.", "there")},
		"a task that is not there":    {{ID: "nobody", Priority: 1}},
		"two lines of specifications": {fresh("a", "Do.\n\nSpec: .ai/specs/s/\nSpec: .ai/specs/t/")},
	} {
		if err := tasks.CheckAll(root, entries); !errors.Is(err, nodes.ErrRefused) && !errors.Is(err, nodes.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := tasks.CheckAll(root, []nodes.Queueing{fresh("a", "Do.", "x"), fresh("b", "Do.", "a"), {ID: "there", Priority: 1}}); err != nil {
		t.Errorf("a good batch: %v", err)
	}
	if !mapsEqual(before, snapshot(t, root)) {
		t.Error("the check wrote something")
	}
	folder(t, root, "e", "# e\n\n## Goal\n\nDo.\n\nSpec: .ai/specs/s/\n", "")
	if err := tasks.EnqueueAll(root, batch("e")); err != nil || !strings.Contains(read(t, root), "item\ttask:e\tepic:s\t") {
		t.Errorf("%v %q", err, read(t, root))
	}
}
