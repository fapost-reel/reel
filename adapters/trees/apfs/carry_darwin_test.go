package apfs

import (
	"context"
	"errors"
	"io/fs"
	"os"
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

// A team's file may name a person's own settings of Jig, which Jig itself may copy. A tree of Reel's
// never gets them, asked for in whatever way, and is made all the same.
func TestAPersonsOwnSettingsStayOutOfATree(t *testing.T) {
	ctx := context.Background()
	for _, carry := range []string{".ai/config.local.yaml", ".AI/Config.Local.yaml", ".ai", "own"} {
		repo, _ := repository(t)
		write(t, filepath.Join(repo, ".gitignore"), ".ai/\nown\n")
		git(t, repo, "add", ".gitignore")
		git(t, repo, "commit", "-qm", "rules")
		write(t, filepath.Join(repo, ".ai", "config.local.yaml"), "x: 1\n")
		if err := os.Symlink(".ai", filepath.Join(repo, "own")); err != nil {
			t.Fatal(err)
		}
		trees, _ := newTrees(t)
		tree, err := trees.Create(ctx, "run-1", repo, repo, git(t, repo, "rev-parse", "HEAD"), []string{carry})
		if err != nil {
			t.Errorf("%s: %v", carry, err)
			continue
		}
		for _, name := range []string{".ai/config.local.yaml", "own/config.local.yaml"} {
			if _, err := os.Lstat(filepath.Join(tree.Path, name)); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("%s: %s is in the tree: %v", carry, name, err)
			}
		}
	}
}
