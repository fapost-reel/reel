package apfs

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/workspace"
	"github.com/fapost-reel/reel/internal/gitpatch"
)

// taken is what a run's runtime takes from a tree: the hash of its files and the patch to it from the
// commit, in the form the runtime writes.
func taken(t *testing.T, dir, commit string) (patch []byte, hash string) {
	t.Helper()
	state := real(t)
	run := func(args ...string) ([]byte, error) {
		c := exec.Command("/usr/bin/git", append([]string{"-C", dir}, args...)...)
		c.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + state, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
			"GIT_INDEX_FILE=" + filepath.Join(state, "index")}
		return c.Output()
	}
	must := func(args ...string) string {
		out, err := run(args...)
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return strings.TrimSpace(string(out))
	}
	must("read-tree", "HEAD")
	must("add", "-A")
	hash = must("write-tree")
	patch, err := gitpatch.Patch(run, commit, hash, func(content string) (string, error) {
		file := filepath.Join(state, "attributes")
		return file, os.WriteFile(file, []byte(content), 0o600)
	})
	if err != nil {
		t.Fatal(err)
	}
	return patch, hash
}

// written is a repository with files of every kind, the patch of a change to them made in a tree of
// their commit, and the commit.
func written(t *testing.T, trees *Trees) (repo, commit string, patch []byte) {
	t.Helper()
	repo, _ = repository(t)
	write(t, filepath.Join(repo, "long"), "1\n2\n3\n4\n5\n6\n7\n8\n9\n10\n11\n12\n13\n14\n15\n16\n")
	write(t, filepath.Join(repo, "gone"), "going\n")
	write(t, filepath.Join(repo, "blob"), "\x00\x01\x02")
	write(t, filepath.Join(repo, "old-name"), "a\nb\nc\nd\ne\nf\ng\n")
	write(t, filepath.Join(repo, "plain"), "run me\n")
	if err := os.Chmod(filepath.Join(repo, "plain"), 0o644); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(repo, "latin"), "caf\xe9\n")
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-qm", "more")
	commit = git(t, repo, "rev-parse", "HEAD")
	// What a person's settings could change in the form of a diff.
	tree, err := trees.Create(context.Background(), "wrote", repo, repo, commit, nil)
	if err != nil {
		t.Fatal(err)
	}
	for key, value := range map[string]string{"diff.renames": "false", "diff.algorithm": "histogram", "diff.indentHeuristic": "false", "core.quotePath": "false"} {
		git(t, tree.Path, "config", key, value)
	}
	at := func(name string) string { return filepath.Join(tree.Path, name) }
	write(t, at("long"), "one\n2\n3\n4\n5\n6\n7\n8\n9\n10\n11\n12\n13\n14\n15\n16\n")
	write(t, at("blob"), "\x00\x03\x04")
	write(t, at("made/deep/ünew"), "new\r\n")
	write(t, at("latin"), "caf\xe9 au lait\n")
	for _, err := range []error{os.Remove(at("gone")), os.Rename(at("old-name"), at("new-name")), os.Chmod(at("plain"), 0o755)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	patch, _ = taken(t, tree.Path, commit)
	return repo, commit, patch
}

// later commits a change to a file of the repository and returns a new tree of that commit.
func later(t *testing.T, trees *Trees, repo, run, name, content string) (workspace.Tree, string) {
	t.Helper()
	write(t, filepath.Join(repo, name), content)
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-qm", "later")
	commit := git(t, repo, "rev-parse", "HEAD")
	tree, err := trees.Create(context.Background(), run, repo, repo, commit, nil)
	if err != nil {
		t.Fatal(err)
	}
	return tree, commit
}

func TestPutCarriesEveryKindOfChange(t *testing.T) {
	t.Parallel()
	trees, _ := newTrees(t)
	repo, commitWas, patch := written(t, trees)
	tree, commit := later(t, trees, repo, "next", "file", "mended\n")

	hash, err := trees.Put(context.Background(), tree, commitWas, patch)
	if err != nil {
		t.Fatal(err)
	}
	again, stands := taken(t, tree.Path, commit)
	if stands != hash {
		t.Errorf("the tree is %s, Put said %s", stands, hash)
	}
	if !bytes.Equal(again, patch) {
		t.Errorf("the change reads as another one:\n%s", again)
	}
	for name, content := range map[string]string{"blob": "\x00\x03\x04", "made/deep/ünew": "new\r\n", "latin": "caf\xe9 au lait\n", "new-name": "a\nb\nc\nd\ne\nf\ng\n", "file": "mended\n"} {
		if got := read(t, filepath.Join(tree.Path, name)); got != content {
			t.Errorf("%s holds %q", name, got)
		}
	}
	for _, name := range []string{"gone", "old-name"} {
		if _, err := os.Lstat(filepath.Join(tree.Path, name)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s is still there: %v", name, err)
		}
	}
	if info, err := os.Lstat(filepath.Join(tree.Path, "plain")); err != nil || info.Mode()&0o111 == 0 {
		t.Errorf("plain lost its mode: %v %v", info, err)
	}
	if staged := git(t, tree.Path, "diff", "--cached", "--name-only"); staged != "" {
		t.Errorf("the index of the tree was written: %q", staged)
	}
}

func TestPutNamesWhatTheNewerCommitChanged(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ file, content, named string }{
		// git applies the patch here, and the result is one nobody read.
		"another part of a changed file": {"long", "1\n2\n3\n4\n5\n6\n7\n8\n9\n10\n11\n12\n13\n14\n15\nsixteen\n", "long"},
		"the same line":                  {"long", "eins\n2\n3\n4\n5\n6\n7\n8\n9\n10\n11\n12\n13\n14\n15\n16\n", "long"},
		"a new file that is there now":   {"made/deep/ünew", "theirs\n", "made/deep/ünew"},
		"a removed file":                 {"gone", "still needed\n", "gone"},
		"a binary file":                  {"blob", "\x00\x09", "blob"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			trees, _ := newTrees(t)
			repo, commitWas, patch := written(t, trees)
			tree, _ := later(t, trees, repo, "next", c.file, c.content)
			_, err := trees.Put(context.Background(), tree, commitWas, patch)
			if !errors.Is(err, workspace.ErrMoved) {
				t.Fatalf("Put: %v", err)
			}
			if !strings.Contains(err.Error(), c.named) || strings.Contains(err.Error(), "blob") != (c.named == "blob") {
				t.Errorf("the files are not named: %v", err)
			}
		})
	}
}

func TestPutWritesOnlyInATreeJustMade(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	trees, _ := newTrees(t)
	repo, commit, patch := written(t, trees)
	fresh := func(run string) workspace.Tree {
		tree, err := trees.Create(ctx, run, repo, repo, commit, nil)
		if err != nil {
			t.Fatal(err)
		}
		return tree
	}
	refused := func(name string, tree workspace.Tree) {
		t.Helper()
		before := files(t, tree.Path)
		if _, err := trees.Put(ctx, tree, commit, patch); err == nil {
			t.Errorf("%s: Put went into it", name)
		}
		if after := files(t, tree.Path); !maps.Equal(before, after) {
			t.Errorf("%s: its files changed", name)
		}
	}
	refused("the main checkout", workspace.Tree{Run: "wrote", Path: repo})

	edited := fresh("edited")
	write(t, filepath.Join(edited.Path, "file"), "worked on\n")
	refused("an edited tree", edited)

	added := fresh("added")
	write(t, filepath.Join(added.Path, "notes"), "left\n")
	refused("a tree with a new file", added)

	moved := fresh("moved")
	git(t, moved.Path, "commit", "-qm", "own", "--allow-empty")
	refused("a tree with a commit of its own", moved)

	placed, err := trees.Place(ctx, fresh("placed"), filepath.Join(real(t), "project.worktrees", "reel-runs"))
	if err != nil {
		t.Fatal(err)
	}
	refused("a placed tree", placed)

	if _, err := trees.Put(ctx, fresh("control"), commit, patch); err != nil {
		t.Errorf("control: %v", err)
	}
}

// git reads the attributes of a tree from its files, so a change that sets how a file is compared
// reads the same only once it lies there.
func TestPutCarriesAChangeOfAttributes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	trees, _ := newTrees(t)
	repo, _ := repository(t)
	write(t, filepath.Join(repo, "icon.svg"), "<svg>1</svg>\n")
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-qm", "icon")
	commit := git(t, repo, "rev-parse", "HEAD")
	wrote, err := trees.Create(ctx, "wrote", repo, repo, commit, nil)
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(wrote.Path, ".gitattributes"), "*.svg -diff\n")
	write(t, filepath.Join(wrote.Path, "icon.svg"), "<svg>2</svg>\n")
	patch, _ := taken(t, wrote.Path, commit)
	tree, _ := later(t, trees, repo, "next", "file", "mended\n")
	if _, err := trees.Put(ctx, tree, commit, patch); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(tree.Path, "icon.svg")); got != "<svg>2</svg>\n" {
		t.Errorf("icon.svg holds %q", got)
	}
}

// A rename and a change of the mode alone carry no hash of what they found, and git applies them over
// anything: the file is compared as the two commits hold it.
func TestPutRefusesAMixOfFilesThePatchSaysNothingOf(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		change        func(at func(string) string) error
		file, content string
		named         string
	}{
		"a rename alone": {func(at func(string) string) error { return os.Rename(at("file"), at("moved-file")) },
			"file", "mended\n", "file"},
		"a change of the mode alone": {func(at func(string) string) error { return os.Chmod(at("file"), 0o644) },
			"file", "mended\n", "file"},
		"a new file that the newer commit added too": {func(at func(string) string) error { return os.WriteFile(at("both"), []byte("same\n"), 0o644) },
			"both", "same\n", "both"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			trees, _ := newTrees(t)
			repo, was := repository(t)
			wrote, err := trees.Create(ctx, "wrote", repo, repo, was, nil)
			if err != nil {
				t.Fatal(err)
			}
			if err := c.change(func(name string) string { return filepath.Join(wrote.Path, name) }); err != nil {
				t.Fatal(err)
			}
			patch, _ := taken(t, wrote.Path, was)
			tree, _ := later(t, trees, repo, "next", c.file, c.content)
			before := files(t, tree.Path)
			_, err = trees.Put(ctx, tree, was, patch)
			if !errors.Is(err, workspace.ErrMoved) || !strings.Contains(err.Error(), c.named) {
				t.Errorf("Put: %v", err)
			}
			if after := files(t, tree.Path); !maps.Equal(before, after) {
				t.Errorf("a refused patch changed the files")
			}
		})
	}
}

// A patch that git applies and that reads back otherwise is another change than the one read, and a
// person's own settings of Jig go into no tree.
func TestPutRefusesWhatItCannotStandBy(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		change func(patch []byte) []byte
		file   string
		named  string
	}{
		"a patch that reads back otherwise": {func(patch []byte) []byte {
			// git does not ask what hash a patch gives the new text.
			return regexp.MustCompile(`\.\.[0-9a-f]{40}`).ReplaceAll(patch, []byte(".."+strings.Repeat("1", 40)))
		}, "file", "another"},
		"the settings of a person": {func(patch []byte) []byte { return patch }, ".ai/Config.local.yaml", "own settings"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			trees, _ := newTrees(t)
			repo, was := repository(t)
			wrote, err := trees.Create(ctx, "wrote", repo, repo, was, nil)
			if err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(wrote.Path, c.file), "changed\n")
			// The repository ignores .ai, which a change of documents would not.
			write(t, filepath.Join(wrote.Path, ".gitignore"), "")
			patch, _ := taken(t, wrote.Path, was)
			tree, _ := later(t, trees, repo, "next", "other", "mended\n")
			_, err = trees.Put(ctx, tree, was, c.change(patch))
			if !errors.Is(err, workspace.ErrMoved) || !strings.Contains(err.Error(), c.named) {
				t.Errorf("Put: %v", err)
			}
		})
	}
}

// Two commits that conflict in every way git knows are joined with their markers, and the tree git gives is
// put, as a patch from the newer one, into a tree of that commit.
func TestPutTakesAMergeWithItsConflicts(t *testing.T) {
	t.Parallel()
	trees, _ := newTrees(t)
	repo, _ := repository(t)
	at := func(name string) string { return filepath.Join(repo, name) }
	for name, content := range map[string]string{"lines": "a\nb\nc\n", "ours-gone": "x\n", "theirs-gone": "y\n", "blob": "\x00\x01",
		"moved": "1\n2\n3\n4\n5\n6\n7\n8\n", "latin": "a\ncaf\xe9\nc\n", "crlf": "a\r\nb\r\n", "merged": "1\n2\n3\n4\n5\n6\n7\n8\n9\n"} {
		write(t, at(name), content)
	}
	commit := func() string {
		git(t, repo, "add", "-A")
		git(t, repo, "commit", "-qm", "side")
		return git(t, repo, "rev-parse", "HEAD")
	}
	base := commit()
	side := func(files map[string]string, gone, renamed string) string {
		git(t, repo, "checkout", "-q", "--detach", base)
		for name, content := range files {
			write(t, at(name), content)
		}
		if err := os.Remove(at(gone)); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(at("moved"), at(renamed)); err != nil {
			t.Fatal(err)
		}
		return commit()
	}
	task := side(map[string]string{"lines": "a\nP\nc\n", "theirs-gone": "yy\n", "blob": "\x00\x02", "latin": "a\n\xe9P\nc\n", "crlf": "a\r\nP\r\n",
		"both": "P\n", "merged": "P\n2\n3\n4\n5\n6\n7\n8\n9\n", "task/new": "n\n"}, "ours-gone", "moved-p")
	tip := side(map[string]string{"lines": "a\nM\nc\n", "ours-gone": "xx\n", "blob": "\x00\x03", "latin": "a\n\xe9M\nc\n", "crlf": "a\r\nM\r\n",
		"both": "M\n", "merged": "1\n2\n3\n4\n5\n6\n7\n8\nM\n"}, "theirs-gone", "moved-m")

	said, err := exec.Command("git", "-C", repo, "merge-tree", "--write-tree", "--name-only", "--no-messages", task, tip).Output()
	if err == nil {
		t.Fatal("nothing conflicts")
	}
	joined, conflicts, _ := strings.Cut(string(said), "\n")
	t.Logf("in conflict: %q", conflicts)
	patch, err := gitpatch.Patch(func(args ...string) ([]byte, error) {
		return exec.Command("git", append([]string{"-C", repo}, args...)...).Output()
	}, tip, joined, func(content string) (string, error) {
		file := filepath.Join(t.TempDir(), "attributes")
		return file, os.WriteFile(file, []byte(content), 0o600)
	})
	if err != nil {
		t.Fatal(err)
	}
	tree, err := trees.Create(context.Background(), "joins", repo, repo, tip, nil)
	if err != nil {
		t.Fatal(err)
	}
	hash, err := trees.Put(context.Background(), tree, tip, patch)
	if err != nil {
		t.Fatal(err)
	}
	if hash != joined {
		t.Errorf("the tree is %s, git joined %s", hash, joined)
	}
	if got := read(t, filepath.Join(tree.Path, "lines")); !strings.Contains(got, "<<<<<<< "+task) || !strings.Contains(got, ">>>>>>> "+tip) {
		t.Errorf("lines holds %q", got)
	}
}

// A resolution in which the merge left the files as the default branch has them is an empty patch: git
// refuses one, and whoever puts the merge skips the call.
func TestPutOfAnEmptyPatch(t *testing.T) {
	t.Parallel()
	trees, _ := newTrees(t)
	repo, _ := repository(t)
	commit := git(t, repo, "rev-parse", "HEAD")
	tree, err := trees.Create(context.Background(), "empty", repo, repo, commit, nil)
	if err != nil {
		t.Fatal(err)
	}
	if hash, err := trees.Put(context.Background(), tree, commit, nil); err == nil || !strings.Contains(err.Error(), "No valid patches") {
		t.Errorf("%q %v", hash, err)
	}
}
