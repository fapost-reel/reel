package ship

import (
	"context"
	"maps"
	"testing"

	"github.com/fapost-reel/reel/domain/nodes"
)

// A set of roadmap edits leaves as one commit that changes the roadmap alone, and the person's working
// folder, their index and their branch are as they were.
func TestARoadmapIsSentPastTheWorkingFolder(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	const (
		path   = ".ai/specs/reel/roadmap.md"
		before = "## Phase 1\r\n- [ ] the page\r\n"
		after  = "## Phase 1\r\n- [ ] `page` — the page\r\n"
	)
	w, c := setWorld(t)
	write(t, w.person, path, before)
	git(t, w.person, "add", "-A")
	git(t, w.person, "commit", "-qm", "roadmap")
	git(t, w.person, "push", "-q", w.origin, "main")
	c = nodes.Commit{Parent: fetched(t, w), Message: "File page from the roadmap of reel\n", At: c.At,
		Files: []nodes.FileEdit{{Path: path, Had: true, Before: []byte(before), After: []byte(after)}}}

	write(t, w.person, path, "my draft\n")
	git(t, w.person, "add", path)
	write(t, w.person, path, "my later draft\n")
	write(t, w.person, "code.md", "not staged\n")
	status, contents := git(t, w.person, "status", "--porcelain"), files(t, w.person)

	sha := built(t, w, c)
	if err := w.ship.Push(ctx, w.person, "ada", "task/roadmap-0123abcd", c, sha, free); err != nil {
		t.Fatal(err)
	}
	if got := git(t, w.origin, "diff-tree", "-r", "--name-only", c.Parent, sha); got != path {
		t.Errorf("changed %q", got)
	}
	if got, err := tryGit(w.origin, "", "cat-file", "blob", sha+":"+path); err != nil || got != after {
		t.Errorf("%q, %v", got, err)
	}
	if got := git(t, w.person, "status", "--porcelain"); got != status {
		t.Errorf("status %q, was %q", got, status)
	}
	now := files(t, w.person)
	maps.DeleteFunc(now, func(name, content string) bool { return contents[name] == content })
	for name := range now {
		t.Errorf("%s changed or added", name)
	}
}
