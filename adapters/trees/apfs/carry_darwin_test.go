package apfs

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

// What git does not ignore in the tree would count as the run's change and go into its pull
// request, so it is not carried. A rule that stands only in this checkout is not in the tree.
func TestACarriedPathIsIgnoredByGit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repo, commit := repository(t)
	write(t, filepath.Join(repo, "scratch", "a"), "a\n")
	write(t, filepath.Join(repo, ".git", "info", "exclude"), "local/\n")
	write(t, filepath.Join(repo, "local", "a"), "a\n")
	write(t, filepath.Join(repo, "node_modules", "dep", "index.js"), "dep\n")
	trees, _ := newTrees(t)
	for run, carried := range map[string]string{"new": "scratch", "local": "local"} {
		_, err := trees.Create(ctx, run, repo, repo, commit, []string{carried})
		if err == nil || !strings.Contains(err.Error(), `"`+carried+`"`) || !strings.Contains(err.Error(), "worktree.carry") {
			t.Errorf("%s: %v", carried, err)
		}
	}
	if left, err := trees.List(ctx); err != nil || len(left) != 0 {
		t.Errorf("left %v, %v", left, err)
	}
	tree, err := trees.Create(ctx, "ignored", repo, repo, commit, []string{"node_modules", "vendor"})
	if err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(tree.Path, "node_modules", "dep", "index.js")); got != "dep\n" {
		t.Errorf("%q", got)
	}
}

// The tree of an autopilot run is made from Reel's copy of the default branch when the base is only
// there. A copy holds nothing that git ignores, so the carried paths are the project's folder's.
func TestCarriedPathsComeFromTheProjectsFolder(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	project, commit := repository(t)
	copied := real(t)
	git(t, copied, "clone", "-q", project, ".")
	write(t, filepath.Join(project, "node_modules", "dep", "index.js"), "dep\n")
	trees, _ := newTrees(t)
	tree, err := trees.Create(ctx, "run-1", copied, project, commit, []string{"node_modules"})
	if err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(tree.Path, "node_modules", "dep", "index.js")); got != "dep\n" {
		t.Errorf("%q", got)
	}
}
