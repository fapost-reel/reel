package apfs

import (
	"context"
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/workspace"
)

func TestMainNamesWhatStandsInTheWay(t *testing.T) {
	t.Parallel()
	const hint = " (a new file that your own git status does not show is ignored by your own git settings alone," +
		" which Reel does not read: name it in .git/info/exclude, or in .gitignore and commit that)"
	files := func(names ...string) func(*testing.T, string) {
		return func(t *testing.T, repo string) {
			for _, name := range names {
				write(t, filepath.Join(repo, name), "y\n")
			}
		}
	}
	for name, c := range map[string]struct {
		spoil func(t *testing.T, repo string)
		named string
	}{
		"a new file": {files(".claude/settings.local.json"), ".claude/settings.local.json" + hint},
		"an edit":    {files("file"), "file"},
		"more than are named": {files("a1", "a2 два word", "a3", "a4", "a5", "a6", "a7"),
			"a1, a2 два word, a3, a4, a5, and 2 more" + hint},
		// git lists the edit first; the new file goes ahead of it.
		"an edit and a new file": {files("file", "new"), "new, file" + hint},
		"a new file among the rest": {func(t *testing.T, repo string) {
			for _, name := range []string{"e1", "e2", "e3", "e4", "e5"} {
				write(t, filepath.Join(repo, name), "x\n")
			}
			git(t, repo, "add", "e1", "e2", "e3", "e4", "e5")
			write(t, filepath.Join(repo, "new"), "x\n")
		}, "new, e1, e2, e3, e4, and 1 more" + hint},
		"a name of two lines":      {files("bad\nname"), strconv.Quote("bad\nname") + hint},
		"a name that turns a line": {files("bad\u202ename"), strconv.Quote("bad\u202ename") + hint},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repo, commit := repository(t)
			trees, _ := newTrees(t)
			c.spoil(t, repo)
			_, err := trees.Main(context.Background(), "run-1", repo, commit)
			var changed *workspace.Changed
			if !errors.Is(err, workspace.ErrBusy) || !errors.As(err, &changed) || !strings.HasPrefix(c.named, changed.Files[0]) {
				t.Fatalf("%v", err)
			}
			want := "apfs: " + repo + ": " + workspace.ErrBusy.Error() + ": " + c.named
			if err.Error() != want {
				t.Errorf("got  %q\nwant %q", err.Error(), want)
			}
		})
	}
	t.Run("HEAD moved on", func(t *testing.T) {
		t.Parallel()
		repo, commit := repository(t)
		trees, _ := newTrees(t)
		git(t, repo, "commit", "-q", "--allow-empty", "-m", "next")
		write(t, filepath.Join(repo, "new"), "x\n")
		_, err := trees.Main(context.Background(), "run-1", repo, commit)
		if !errors.Is(err, workspace.ErrBusy) || strings.Contains(err.Error(), ".git/info/exclude") {
			t.Errorf("%v", err)
		}
	})
	t.Run("the way out it names", func(t *testing.T) {
		t.Parallel()
		ctx := context.Background()
		repo, commit := repository(t)
		trees, _ := newTrees(t)
		write(t, filepath.Join(repo, ".claude", "settings.local.json"), "{}\n")
		write(t, filepath.Join(repo, ".git", "info", "exclude"), ".claude/settings.local.json\n")
		if _, err := trees.Main(ctx, "run-1", repo, commit); err != nil {
			t.Error(err)
		}
		if changes, err := trees.Changes(ctx, repo); err != nil || len(changes) != 0 {
			t.Errorf("%q %v", changes, err)
		}
	})
}
