package claudecode

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
)

func TestChangeRebuildsTheTree(t *testing.T) {
	t.Parallel()
	files := map[string]string{
		"gone.txt": "to be deleted\n", "old name.txt": strings.Repeat("a line that is kept\n", 20),
		"run.sh": "#!/bin/sh\n", "latin.txt": "caf\xe9\n", "blob.bin": "\x00\x01\x02" + strings.Repeat("\xff\x00", 100),
	}
	var long strings.Builder
	for i := range 30 {
		fmt.Fprintf(&long, "line %d\n", i)
	}
	files["long.txt"] = long.String()
	edit := func(tree, state string) {
		must := func(err error) {
			if err != nil {
				t.Error(err)
			}
		}
		write(t, filepath.Join(tree, "note.txt"), "The word is torch.\n")
		must(os.Remove(filepath.Join(tree, "gone.txt")))
		must(os.Rename(filepath.Join(tree, "old name.txt"), filepath.Join(tree, "nouveau nom é.txt")))
		must(os.Chmod(filepath.Join(tree, "run.sh"), 0o755))
		write(t, filepath.Join(tree, "long.txt"), strings.Replace(long.String(), "line 15\n", "another\n", 1))
		write(t, filepath.Join(tree, "latin.txt"), "th\xe9\n")
		write(t, filepath.Join(tree, "blob.bin"), "\x00"+strings.Repeat("\x07\xfe", 100))
		write(t, filepath.Join(tree, "new/deep.txt"), "new\n")
		must(os.Symlink("note.txt", filepath.Join(tree, "link")))
		write(t, filepath.Join(state, "out", "change.md"), "Changed things.\n")
	}
	for name, only := range map[string]bool{"all of them": false, "text alone": true} {
		tree, base := repository(t, files)
		f := newRun(t, recording(t, "success"), artifacts.Change)
		f.request.Tree, f.request.BaseCommit = tree, base
		// The person's own settings must not shape the patch.
		git(t, tree, "config", "diff.noprefix", "true")
		git(t, tree, "config", "diff.context", "0")
		f.sandbox.act = edit
		if only {
			f.sandbox.act = func(tree, state string) {
				write(t, filepath.Join(tree, "note.txt"), "The word is torch.\n")
				write(t, filepath.Join(tree, "long.txt"), strings.Replace(long.String(), "line 15\n", "another\n", 1))
				write(t, filepath.Join(state, "out", "change.md"), "Changed a word.\n")
			}
		}
		index, _ := os.ReadFile(filepath.Join(tree, ".git", "index"))
		res := result(t, f.start(t))
		if res.Status != executors.Completed {
			t.Fatalf("%s: %s %q %q", name, res.Status, res.Failure.Kind, res.Failure.Message)
		}
		if after, _ := os.ReadFile(filepath.Join(tree, ".git", "index")); string(after) != string(index) {
			t.Errorf("%s: the tree's own index changed", name)
		}
		change, err := artifacts.ParseChange(res.Artifact)
		if err != nil {
			t.Fatal(err)
		}
		if change.Base != base || change.Tree == res.TreeHash {
			t.Errorf("%s: base %s, tree %s, before %s", name, change.Base, change.Tree, res.TreeHash)
		}
		if only && !strings.Contains(change.Patch, "+The word is torch.") {
			t.Errorf("%s: a text change is not readable:\n%s", name, change.Patch)
		}

		// A second repository that has only the base commit.
		rebuilt := realDir(t)
		git(t, rebuilt, "init", "-q")
		git(t, rebuilt, "fetch", "-q", tree, "HEAD")
		git(t, rebuilt, "reset", "-q", "--hard", change.Base)
		patch := filepath.Join(realDir(t), "patch")
		write(t, patch, change.Patch)
		git(t, rebuilt, "apply", "--index", "--binary", patch)
		if got := git(t, rebuilt, "write-tree"); got != change.Tree {
			t.Errorf("%s: the rebuilt tree is %s, want %s", name, got, change.Tree)
		}
	}
}

// A repository inside the tree would be a pointer in the patch, and its code would be lost.
func TestNestedRepositoryIsRefused(t *testing.T) {
	t.Parallel()
	for name, commit := range map[string]bool{"with a commit": true, "with none": false} {
		f := newRun(t, recording(t, "success"), artifacts.Change)
		f.sandbox.act = func(tree, state string) {
			inner := filepath.Join(tree, "vendor", "lib")
			write(t, filepath.Join(inner, "a.txt"), "a\n")
			git(t, inner, "init", "-q")
			if commit {
				git(t, inner, "add", "-A")
				git(t, inner, "commit", "-q", "-m", "inner")
			}
			write(t, filepath.Join(state, "out", "change.md"), "Added.\n")
		}
		res := result(t, f.start(t))
		if res.Status != executors.Failed || res.Failure.Kind != executors.Validation || res.Artifact != nil {
			t.Errorf("%s: %s %q %q", name, res.Status, res.Failure.Kind, res.Failure.Message)
		}
	}
}
