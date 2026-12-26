package ship

import (
	"context"
	"maps"
	"testing"

	"github.com/fapost-reel/reel/domain/nodes"
)

// An edit of a specification leaves as one commit that changes its two files alone, and the person's
// working folder, their index and their branch are as they were.
func TestASpecEditIsSentPastTheWorkingFolder(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	const (
		spec    = ".ai/specs/reel/spec.md"
		roadmap = ".ai/specs/reel/roadmap.md"
	)
	w, c := setWorld(t)
	write(t, w.person, spec, "# Reel\n")
	write(t, w.person, roadmap, "- [ ] the page\n")
	git(t, w.person, "add", "-A")
	git(t, w.person, "commit", "-qm", "spec")
	git(t, w.person, "push", "-q", w.origin, "main")
	c = nodes.Commit{Parent: fetched(t, w), Message: "Edit the specification reel\n", At: c.At, Files: []nodes.FileEdit{
		{Path: spec, Had: true, Before: []byte("# Reel\n"), After: []byte("# Reel\n\nMore.\n")},
		{Path: roadmap, Had: true, Before: []byte("- [ ] the page\n"), After: []byte("- [ ] the page\n- [ ] the panel\n")},
	}}

	write(t, w.person, spec, "my draft\n")
	git(t, w.person, "add", spec)
	write(t, w.person, spec, "my later draft\n")
	write(t, w.person, "code.md", "not staged\n")
	status, contents := git(t, w.person, "status", "--porcelain"), files(t, w.person)

	sha := built(t, w, c)
	if err := w.ship.Push(ctx, w.person, "ada", "task/spec-0123abcd", c, sha, free); err != nil {
		t.Fatal(err)
	}
	if got := git(t, w.origin, "diff-tree", "-r", "--name-only", c.Parent, sha); got != roadmap+"\n"+spec {
		t.Errorf("changed %q", got)
	}
	for _, f := range c.Files {
		if got, err := tryGit(w.origin, "", "cat-file", "blob", sha+":"+f.Path); err != nil || got != string(f.After) {
			t.Errorf("%s: %q, %v", f.Path, got, err)
		}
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
