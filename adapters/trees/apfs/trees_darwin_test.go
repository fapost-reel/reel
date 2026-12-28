package apfs

import (
	"context"
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/sandbox/seatbelt"
	"github.com/fapost-reel/reel/domain/workspace"
)

var _ workspace.Trees = (*Trees)(nil)

func TestTreeHoldsOnlyTheCommit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repo, commit := repository(t)
	// Everything personal that lies in the checkout and is not in the commit.
	write(t, filepath.Join(repo, ".env"), "KEY=lantern\n")
	write(t, filepath.Join(repo, ".ai", "config.local.yaml"), "token: lantern\n")
	write(t, filepath.Join(repo, "untracked"), "x\n")
	write(t, filepath.Join(repo, "file"), "edited\n")
	write(t, filepath.Join(repo, "node_modules", "dep", "index.js"), "dep\n")
	write(t, filepath.Join(repo, ".git", "hooks", "post-checkout"), "#!/bin/sh\nexit 1\n")
	git(t, repo, "remote", "add", "origin", "https://example.invalid/x.git")
	git(t, repo, "config", "reel.personal", "lantern")

	// What the repository holds beside the commit's history.
	others := map[string]string{}
	git(t, repo, "stash", "push", "-q")
	others["a stash"] = git(t, repo, "rev-parse", "stash")
	git(t, repo, "checkout", "-q", "-b", "other")
	write(t, filepath.Join(repo, "secret"), "another branch\n")
	git(t, repo, "add", "secret")
	git(t, repo, "commit", "-qm", "other")
	others["another branch"] = git(t, repo, "rev-parse", "HEAD")
	others["its file"] = git(t, repo, "rev-parse", "HEAD:secret")
	git(t, repo, "checkout", "-q", "main")
	write(t, filepath.Join(repo, "dangling"), "lantern\n")
	others["a dangling blob"] = git(t, repo, "hash-object", "-w", "dangling")
	if err := os.Remove(filepath.Join(repo, "dangling")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(repo, "file"), "edited\n")

	trees, root := newTrees(t)
	tree, err := trees.Create(ctx, "run-1", repo, repo, commit, []string{"node_modules", "vendor"})
	if err != nil {
		t.Fatal(err)
	}
	if tree.Run != "run-1" || tree.Path != filepath.Join(root, "run-1", "tree") {
		t.Fatalf("%+v", tree)
	}
	var files []string
	filepath.WalkDir(tree.Path, func(path string, d os.DirEntry, err error) error {
		if d.Name() == ".git" {
			return filepath.SkipDir
		}
		if !d.IsDir() {
			name, _ := filepath.Rel(tree.Path, path)
			files = append(files, name)
		}
		return err
	})
	if want := []string{".gitignore", "file", "node_modules/dep/index.js"}; !slices.Equal(files, want) {
		t.Errorf("files %v, want %v", files, want)
	}
	if got := read(t, filepath.Join(tree.Path, "file")); got != "x\n" {
		t.Errorf("file holds %q", got)
	}
	if head := git(t, tree.Path, "rev-parse", "HEAD"); head != commit {
		t.Errorf("HEAD %s", head)
	}
	if status := git(t, tree.Path, "status", "--porcelain"); status != "" {
		t.Errorf("status %q", status)
	}
	if remotes := git(t, tree.Path, "remote"); remotes != "" {
		t.Errorf("remotes %q", remotes)
	}
	if config := read(t, filepath.Join(tree.Path, ".git", "config")); strings.Contains(config, "lantern") || strings.Contains(config, "example.invalid") {
		t.Errorf("config %q", config)
	}
	if hooks, _ := os.ReadDir(filepath.Join(tree.Path, ".git", "hooks")); len(hooks) != 0 {
		t.Errorf("hooks %v", hooks)
	}
	for name, object := range others {
		if !holds(repo, object) {
			t.Fatalf("control: the repository has not %s", name)
		}
		if holds(tree.Path, object) {
			t.Errorf("the tree has %s", name)
		}
	}
	// No file of git's is the person's file under a second name.
	mine := map[uint64]bool{}
	inodes := func(dir string, see func(uint64, string)) {
		filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
			if info, err := os.Lstat(path); err == nil && !info.IsDir() {
				see(info.Sys().(*syscall.Stat_t).Ino, path)
			}
			return err
		})
	}
	inodes(filepath.Join(repo, ".git"), func(n uint64, _ string) { mine[n] = true })
	inodes(filepath.Join(tree.Path, ".git"), func(n uint64, path string) {
		if mine[n] {
			t.Errorf("%s is shared with the repository", path)
		}
	})
}

func TestCreateRefuses(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repo, commit := repository(t)
	trees, root := newTrees(t)

	if _, err := trees.Create(ctx, "good", repo, repo, commit, nil); err != nil {
		t.Fatalf("control: %v", err)
	}

	worktree := filepath.Join(real(t), "linked")
	git(t, repo, "worktree", "add", "-q", "--detach", worktree)
	outside := real(t)
	for name, link := range map[string]string{"away": outside, "gitward": ".git", "itself": "."} {
		if err := os.Symlink(link, filepath.Join(repo, name)); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(repo, "cache", "x"), "x\n")
	for name, c := range map[string]struct {
		run, repo, commit string
		carry             []string
	}{
		"a linked worktree":    {"a", worktree, commit, nil},
		"a short hash":         {"c", repo, commit[:12], nil},
		"a branch":             {"d", repo, "main", nil},
		"a missing commit":     {"e", repo, strings.Repeat("0", 39) + "1", nil},
		"a path for a run":     {"../f", repo, commit, nil},
		"the tree that exists": {"good", repo, commit, nil},
		"carry of git":         {"g", repo, commit, []string{".git"}},
		"carry of git's case":  {"h", repo, commit, []string{".GIT/config"}},
		"carry upwards":        {"i", repo, commit, []string{"../x"}},
		"carry of everything":  {"j", repo, commit, []string{"."}},
		"carry leading out":    {"k", repo, commit, []string{"away"}},
		"carry leading to git": {"l", repo, commit, []string{"gitward"}},
		"carry leading home":   {"m", repo, commit, []string{"itself"}},
		"carry of a committed": {"n", repo, commit, []string{"file"}},
	} {
		if _, err := trees.Create(ctx, c.run, c.repo, c.repo, c.commit, c.carry); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	left, _ := os.ReadDir(root)
	if len(left) != 1 || left[0].Name() != "good" {
		t.Errorf("a failed Create left %v", left)
	}
	if _, err := os.Stat(filepath.Join(root, "good", "tree", "file")); err != nil {
		t.Errorf("the tree that existed: %v", err)
	}
}

// A repository that borrows its objects, or lacks old history, gives a tree that stands alone.
func TestCreateFromPartialRepositories(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	source, first := repository(t)
	write(t, filepath.Join(source, "file"), "y\n")
	git(t, source, "commit", "-qam", "second")
	commit := git(t, source, "rev-parse", "HEAD")
	git(t, source, "branch", "older", first)
	for name, c := range map[string]struct {
		clone   []string
		history string
	}{
		"borrowing": {[]string{"--shared"}, "2"},
		"shallow":   {[]string{"--depth=1", "--no-single-branch"}, "1"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repo := filepath.Join(real(t), name)
			git(t, source, append(append([]string{"clone", "-q"}, c.clone...), "file://"+source, repo)...)
			if name == "borrowing" {
				// --shared works on a path only, not on a URL.
				repo = filepath.Join(real(t), "shared")
				git(t, source, "clone", "-q", "--shared", source, repo)
			}
			trees, _ := newTrees(t)
			tree, err := trees.Create(ctx, "run-1", repo, repo, commit, nil)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := os.Lstat(filepath.Join(tree.Path, ".git", "objects", "info", "alternates")); err == nil {
				t.Error("the tree borrows objects")
			}
			if n := git(t, tree.Path, "rev-list", "--count", "HEAD"); n != c.history {
				t.Errorf("history of %s commits, want %s", n, c.history)
			}
			git(t, tree.Path, "fsck", "--full")
			if status := git(t, tree.Path, "status", "--porcelain"); status != "" {
				t.Errorf("status %q", status)
			}
		})
	}
	t.Run("a missing commit", func(t *testing.T) {
		t.Parallel()
		trees, root := newTrees(t)
		_, err := trees.Create(ctx, "run-1", source, source, strings.Repeat("0", 39)+"1", nil)
		if err == nil || !strings.Contains(err.Error(), "no commit") {
			t.Errorf("%v", err)
		}
		if left, _ := os.ReadDir(root); len(left) != 0 {
			t.Errorf("left %v", left)
		}
	})
}

// Both halves of the copy end when the context does.
func TestCancelEndsBothGits(t *testing.T) {
	t.Parallel()
	dir := real(t)
	pids := filepath.Join(dir, "pids")
	fake := filepath.Join(dir, "git")
	write(t, fake, "#!/bin/sh\necho $$ >> '"+pids+"'\nexec sleep 30\n")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- transfer(ctx, fake, dir, dir, strings.Repeat("0", 40)) }()
	var started []string
	for end := time.Now().Add(5 * time.Second); len(started) < 2 && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		content, _ := os.ReadFile(pids)
		started = strings.Fields(string(content))
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("%v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the copy did not end")
	}
	if len(started) != 2 {
		t.Fatalf("started %v", started)
	}
	for _, pid := range started {
		n, err := strconv.Atoi(pid)
		if err != nil || !errors.Is(syscall.Kill(n, 0), syscall.ESRCH) {
			t.Errorf("process %s runs", pid)
		}
	}
}

func TestRemoveOnlyOwnTree(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repo, commit := repository(t)
	trees, root := newTrees(t)
	tree, err := trees.Create(ctx, "run-1", repo, repo, commit, nil)
	if err != nil {
		t.Fatal(err)
	}
	outside := real(t)
	write(t, filepath.Join(outside, "kept"), "x\n")
	// What a node may leave behind: links out, and a directory closed to its owner.
	if err := os.Symlink(outside, filepath.Join(tree.Path, "away")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(tree.Path, "closed", "deep", "x"), "x\n")
	if err := os.Chmod(filepath.Join(tree.Path, "closed"), 0o500); err != nil {
		t.Fatal(err)
	}

	write(t, filepath.Join(tree.Path, "flagged"), "x\n")
	if err := syscall.Chflags(filepath.Join(tree.Path, "flagged"), 2); err != nil { // UF_IMMUTABLE
		t.Fatal(err)
	}
	t.Cleanup(func() { syscall.Chflags(filepath.Join(tree.Path, "flagged"), 0) })

	// Directories Reel did not make: one without the mark, one that is a link, one whose tree is.
	write(t, filepath.Join(root, "stranger", "tree", "kept"), "x\n")
	if err := os.Symlink(filepath.Join(root, "run-1"), filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(root, "swapped", marker), "{}")
	if err := os.Symlink(outside, filepath.Join(root, "swapped", "tree")); err != nil {
		t.Fatal(err)
	}

	list, err := trees.List(ctx)
	if err != nil || !slices.Equal(list, []workspace.Tree{tree}) {
		t.Fatalf("List %v %v", list, err)
	}
	for name, not := range map[string]workspace.Tree{
		"the main checkout":   {Run: "run-1", Path: repo},
		"main under its name": {Run: "x", Path: repo},
		"outside the root":    {Run: "run-1", Path: outside},
		"the root":            {Run: ".", Path: root},
		"the run directory":   {Run: "run-1", Path: filepath.Join(root, "run-1")},
		"a climb":             {Run: "..", Path: filepath.Join(root, "..", "tree")},
		"a stranger":          {Run: "stranger", Path: filepath.Join(root, "stranger", "tree")},
		"a link to a run":     {Run: "alias", Path: filepath.Join(root, "alias", "tree")},
		"a link for a tree":   {Run: "swapped", Path: filepath.Join(root, "swapped", "tree")},
	} {
		if err := trees.Remove(ctx, not); err == nil {
			t.Errorf("%s: removed", name)
		}
	}
	for _, path := range []string{
		filepath.Join(repo, "file"), filepath.Join(outside, "kept"),
		filepath.Join(root, "stranger", "tree", "kept"), filepath.Join(tree.Path, "file"),
	} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("gone after a refusal: %v", err)
		}
	}

	if err := trees.Remove(ctx, tree); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(root, "run-1")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the tree is still there: %v", err)
	}
	if _, err := os.Stat(filepath.Join(outside, "kept")); err != nil {
		t.Errorf("a link was followed: %v", err)
	}
	if list, err := trees.List(ctx); err != nil || len(list) != 0 {
		t.Errorf("List %v %v", list, err)
	}
}

func TestMainRefusesDirtyCheckout(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, c := range map[string]struct {
		spoil func(t *testing.T, repo string)
		busy  bool
	}{
		"clean":     {func(*testing.T, string) {}, false},
		"ignored":   {func(t *testing.T, repo string) { write(t, filepath.Join(repo, ".env"), "x\n") }, false},
		"untracked": {func(t *testing.T, repo string) { write(t, filepath.Join(repo, "new"), "x\n") }, true},
		"modified":  {func(t *testing.T, repo string) { write(t, filepath.Join(repo, "file"), "y\n") }, true},
		"staged": {func(t *testing.T, repo string) {
			write(t, filepath.Join(repo, "new"), "x\n")
			git(t, repo, "add", "new")
		}, true},
		"moved on": {func(t *testing.T, repo string) {
			git(t, repo, "commit", "-q", "--allow-empty", "-m", "next")
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repo, commit := repository(t)
			trees, _ := newTrees(t)
			c.spoil(t, repo)
			tree, err := trees.Main(ctx, "run-1", repo, commit)
			if c.busy {
				if !errors.Is(err, workspace.ErrBusy) {
					t.Errorf("%v", err)
				}
			} else if err != nil || tree != (workspace.Tree{Run: "run-1", Path: repo}) {
				t.Errorf("%+v %v", tree, err)
			}
		})
	}
	t.Run("a .git that is a file", func(t *testing.T) {
		t.Parallel()
		repo, commit := repository(t)
		worktree := filepath.Join(real(t), "linked")
		git(t, repo, "worktree", "add", "-q", "--detach", worktree)
		trees, _ := newTrees(t)
		if _, err := trees.Main(ctx, "run-1", worktree, commit); err == nil {
			t.Error("accepted")
		}
	})
}

// A submodule's own configuration can name programs, and git runs them while it looks for changes.
func TestMainRunsNestedGitInside(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	marked := filepath.Join(real(t), "ran")
	nested := func() (string, string) {
		repo, _ := repository(t)
		inner := filepath.Join(repo, "inner")
		write(t, filepath.Join(inner, "file"), "x\n")
		git(t, inner, "init", "-q", "-b", "main")
		git(t, inner, "add", "file")
		git(t, inner, "commit", "-qm", "inner")
		git(t, repo, "add", "inner")
		git(t, repo, "commit", "-qm", "with a nested repository")
		git(t, inner, "config", "filter.plant.clean", "echo ran > '"+marked+"'; cat")
		write(t, filepath.Join(inner, ".git", "info", "attributes"), "* filter=plant\n")
		write(t, filepath.Join(inner, "file"), "y\n")
		return repo, git(t, repo, "rev-parse", "HEAD")
	}
	repo, _ := nested()
	git(t, repo, "-c", "core.fsmonitor=false", "-c", "core.hooksPath=/dev/null", "status", "--porcelain")
	if _, err := os.Stat(marked); err != nil {
		t.Fatalf("control: git outside runs nothing: %v", err)
	}
	os.Remove(marked)
	repo, commit := nested()
	trees, _ := newTrees(t)
	if _, err := trees.Main(ctx, "run-1", repo, commit); !errors.Is(err, workspace.ErrBusy) {
		t.Errorf("%v", err)
	}
	if _, err := os.Stat(marked); !errors.Is(err, os.ErrNotExist) {
		t.Error("a nested repository's program ran outside the sandbox")
	}
}

func newTrees(t *testing.T) (*Trees, string) {
	t.Helper()
	root := filepath.Join(real(t), "trees")
	return New(root, seatbelt.New()), root
}

func real(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func repository(t *testing.T) (repo, commit string) {
	t.Helper()
	repo = real(t)
	git(t, repo, "init", "-q", "-b", "main")
	write(t, filepath.Join(repo, ".gitignore"), ".env\n.ai/\nnode_modules/\ncache/\n/away\n/gitward\n/itself\n")
	write(t, filepath.Join(repo, "file"), "x\n")
	git(t, repo, "add", ".gitignore", "file")
	git(t, repo, "commit", "-qm", "first")
	return repo, git(t, repo, "rev-parse", "HEAD")
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	c := exec.Command("/usr/bin/git", append([]string{"-c", "user.name=a", "-c", "user.email=a@example.invalid",
		"-c", "protocol.file.allow=always", "-c", "core.hooksPath=/dev/null"}, args...)...)
	c.Dir = dir
	c.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + dir, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1"}
	out, err := c.Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimSpace(string(out))
}

func holds(repo, object string) bool {
	return exec.Command("/usr/bin/git", "--git-dir="+filepath.Join(repo, ".git"), "cat-file", "-e", object).Run() == nil
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Error(err)
	}
	return string(b)
}

// manualRun makes what a finished manual run leaves: the node's edits in the main checkout, none
// of them staged, and the patch of them as the change artifact holds it.
func manualRun(t *testing.T) (repo string, patch []byte) {
	t.Helper()
	repo, _ = repository(t)
	write(t, filepath.Join(repo, "long"), "1\n2\n3\n4\n5\n6\n7\n8\n9\n10\n11\n12\n")
	write(t, filepath.Join(repo, "gone"), "going\n")
	write(t, filepath.Join(repo, "blob"), "\x00\x01\x02")
	write(t, filepath.Join(repo, "kept"), "kept\n")
	git(t, repo, "add", "long", "gone", "blob", "kept")
	git(t, repo, "commit", "-qm", "more")

	write(t, filepath.Join(repo, "long"), "one\n2\n3\n4\n5\n6\n7\n8\n9\n10\n11\n12\n")
	write(t, filepath.Join(repo, "blob"), "\x00\x03\x04")
	write(t, filepath.Join(repo, "made", "deep", "new"), "new\r\n")
	if err := os.Remove(filepath.Join(repo, "gone")); err != nil {
		t.Fatal(err)
	}
	return repo, patchOf(t, repo)
}

// patchOf is what differs in the files of a repository from its commit.
func patchOf(t *testing.T, repo string) (patch []byte) {
	t.Helper()
	git(t, repo, "add", "-A")
	c := exec.Command("/usr/bin/git", "-C", repo, "diff", "--cached", "--binary", "--full-index", "--no-renames")
	c.Env = []string{"HOME=" + repo, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1"}
	patch, err := c.Output()
	if err != nil {
		t.Fatal(err)
	}
	git(t, repo, "reset", "-q")
	return patch
}

// files is every file under a directory with its content, to tell that nothing changed.
func files(t *testing.T, dir string) map[string]string {
	t.Helper()
	all := map[string]string{}
	filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			t.Fatal(err)
		}
		if !d.IsDir() {
			name, _ := filepath.Rel(dir, path)
			all[name] = read(t, path)
		}
		return nil
	})
	return all
}

func TestRestoreKeepsThePersonsEdit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("an untouched checkout is clean again", func(t *testing.T) {
		t.Parallel()
		repo, patch := manualRun(t)
		write(t, filepath.Join(repo, "kept"), "the person's\n")
		write(t, filepath.Join(repo, "mine"), "the person's\n")
		before := files(t, filepath.Join(repo, ".git"))
		trees, _ := newTrees(t)
		if err := trees.Restore(ctx, repo, patch, nil); err != nil {
			t.Fatal(err)
		}
		if got := files(t, filepath.Join(repo, ".git")); !maps.Equal(got, before) {
			t.Error(".git changed")
		}
		status := git(t, repo, "status", "--porcelain", "--untracked-files=all")
		if status != "M kept\n?? mine" {
			t.Errorf("status %q", status)
		}
		if _, err := os.Lstat(filepath.Join(repo, "made")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("the directory the run made stayed: %v", err)
		}
	})

	for name, spoil := range map[string]func(t *testing.T, repo string){
		// Plain git apply -R would take the patch back around this edit.
		"an edit beside the run's in one file": func(t *testing.T, repo string) {
			write(t, filepath.Join(repo, "long"), "one\n2\n3\n4\n5\n6\n7\n8\n9\n10\n11\nmine\n")
		},
		"an edit of the same lines": func(t *testing.T, repo string) {
			write(t, filepath.Join(repo, "long"), "mine\n2\n3\n4\n5\n6\n7\n8\n9\n10\n11\n12\n")
		},
		"an edit of a new file": func(t *testing.T, repo string) {
			write(t, filepath.Join(repo, "made", "deep", "new"), "mine\n")
		},
		"a deleted file written again": func(t *testing.T, repo string) {
			write(t, filepath.Join(repo, "gone"), "mine\n")
		},
		"a binary file changed": func(t *testing.T, repo string) {
			write(t, filepath.Join(repo, "blob"), "\x00mine")
		},
		"a file of the run removed": func(t *testing.T, repo string) {
			if err := os.Remove(filepath.Join(repo, "made", "deep", "new")); err != nil {
				t.Fatal(err)
			}
		},
		"a new file made executable or not": func(t *testing.T, repo string) {
			if err := os.Chmod(filepath.Join(repo, "long"), 0o644); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repo, patch := manualRun(t)
			spoil(t, repo)
			before := files(t, repo)
			trees, _ := newTrees(t)
			if err := trees.Restore(ctx, repo, patch, nil); !errors.Is(err, workspace.ErrBusy) {
				t.Errorf("want ErrBusy, got %v", err)
			}
			if !maps.Equal(files(t, repo), before) {
				t.Error("something changed")
			}
		})
	}
}

// A person's new file that a stage found in the tree is in its patch and was not sent: it stays.
func TestRestoreKeepsWhatWasNotSent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repo, _ := manualRun(t)
	odd := "made/deep/no[t]e*.txt"
	write(t, filepath.Join(repo, odd), "the person's\n")
	write(t, filepath.Join(repo, "made/deep/note.txt"), "the run's\n")
	patch := patchOf(t, repo)
	before := files(t, repo)
	trees, _ := newTrees(t)
	for _, unknown := range []string{"elsewhere", "long"} {
		if err := trees.Restore(ctx, repo, patch, []string{unknown}); !errors.Is(err, workspace.ErrBusy) || !maps.Equal(files(t, repo), before) {
			t.Errorf("%s is no new file of the patch: %v", unknown, err)
		}
	}
	if err := trees.Restore(ctx, repo, patch, []string{odd}); err != nil {
		t.Fatal(err)
	}
	if got := git(t, repo, "-c", "core.quotePath=false", "status", "--porcelain", "--untracked-files=all"); got != "?? "+odd && got != "?? \""+odd+"\"" {
		t.Errorf("status %q", got)
	}
}

func TestChangesNamesEveryPath(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repo, _ := repository(t)
	trees, _ := newTrees(t)
	if got, err := trees.Changes(ctx, repo); err != nil || len(got) != 0 {
		t.Fatalf("a clean checkout: %q %v", got, err)
	}
	git(t, repo, "mv", "file", "moved")
	write(t, filepath.Join(repo, "new dir", "ünïcode file"), "x\n")
	write(t, filepath.Join(repo, ".env"), "ignored\n")
	got, err := trees.Changes(ctx, repo)
	slices.Sort(got)
	if want := []string{"file", "moved", "new dir/ünïcode file"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("%q %v, want %q", got, err, want)
	}
}

// A repository may name where a missing object is to be had, and a program that fetches it. Making
// a tree from it does not start it.
func TestCreateStartsNoProgramOfTheRepository(t *testing.T) {
	trees, dir := newTrees(t)
	repo, commit := repository(t)
	program, mark := filepath.Join(dir, "program"), filepath.Join(dir, "ran")
	write(t, program, "#!/bin/sh\necho ran >> '"+mark+"'\nexit 1\n")
	if err := os.Chmod(program, 0o755); err != nil {
		t.Fatal(err)
	}
	var blob string
	for line := range strings.SplitSeq(git(t, repo, "ls-tree", "-r", commit), "\n") {
		if fields := strings.Fields(line); len(fields) == 4 && fields[1] == "blob" {
			blob = fields[2]
		}
	}
	if err := os.Remove(filepath.Join(repo, ".git/objects", blob[:2], blob[2:])); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "config", "core.repositoryformatversion", "1")
	git(t, repo, "config", "extensions.partialClone", "o")
	git(t, repo, "config", "remote.o.url", dir)
	git(t, repo, "config", "remote.o.promisor", "true")
	git(t, repo, "config", "remote.o.uploadpack", program)

	control := exec.Command("git", "-C", repo, "pack-objects", "--revs", "--stdout", "-q")
	control.Env = []string{"PATH=" + os.Getenv("PATH"), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1"}
	control.Stdin = strings.NewReader(commit + "\n")
	_ = control.Run()
	if err := os.Remove(mark); err != nil {
		t.Fatalf("the control starts nothing: %v", err)
	}
	if _, err := trees.Create(t.Context(), "run-1", repo, repo, commit, nil); err == nil {
		t.Error("a tree was made without one of its files")
	}
	if _, err := os.Stat(mark); err == nil {
		t.Error("the repository's program ran")
	}
}
