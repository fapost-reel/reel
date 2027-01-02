package claudecode

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/verify"
	"github.com/fapost-reel/reel/domain/workspace"
)

// The evidence of the tests runs them in a copy of the tree, with the change and with it put back to
// its base. A red package of go is tested again in such a copy with all of the change put back.
// The run's tree is only read: a copy that is left lies in the state directory and goes with it.

const (
	// copyDir is the copy in the state directory.
	copyDir = "before"
	// keptLines bounds the lines of an output that are kept wherever they stand.
	keptLines = 64 << 10
	// gitTries is how often the copy of .git is made before the copy of the tree is given up.
	gitTries = 5
)

// baseFile is a changed file as the base commit has it.
type baseFile struct {
	mode    string
	content []byte
}

// readEvidence reads by git what a copy of the tree needs, before the first check: a check may write the
// state directory, git's index among it. It adds the named test files to the texts of tree and
// returns the changed files of the base, nil where no copy will put them back.
func (a *attempt) readEvidence(git gitRun, tree snapshotTree, changed []string) (map[string]baseFile, error) {
	asked := a.request.Checks.Evidence
	if asked == nil {
		asked = &artifacts.Evidence{}
	}
	for _, name := range asked.Tests {
		if b, ok := tree.files[name]; ok && b.mode != "120000" && strings.HasSuffix(name, "_test.go") {
			text, err := git("cat-file", "blob", b.hash)
			if err != nil {
				return nil, err
			}
			tree.texts[name] = text
		}
	}
	// A hotfix is not run without its change.
	if asked.Hotfix || len(asked.Tests) == 0 && !a.request.Checks.Compares {
		return nil, nil
	}
	was, err := listTree(git, a.request.BaseCommit)
	if err != nil {
		return nil, err
	}
	base := map[string]baseFile{}
	for _, name := range changed {
		if b, ok := was[name]; ok {
			content, err := git("cat-file", "blob", b.hash)
			if err != nil {
				return nil, err
			}
			base[name] = baseFile{b.mode, content}
		}
	}
	return base, nil
}

// copyBefore makes the copy of the tree a test runs in: the tree as it is, but for the paths of
// Without, none for the run with the change, which are as the base has them. The person's own settings stay out.
func (r *checkRunner) copyBefore(ctx context.Context, c verify.Command) error {
	a := r.a
	if c.Untouched {
		if r.unfit != nil {
			return r.unfit
		}
		now, err := a.stands(r.known)
		if err != nil {
			return err
		}
		if !maps.EqualFunc(r.stood, now, time.Time.Equal) {
			return errors.New("the checks changed the tree")
		}
	}
	if err := a.root.Mkdir(copyDir, 0o700); err != nil {
		return err
	}
	if err := r.copyEntries(ctx, ".", nil); err != nil {
		return err
	}
	// Parents first: a link or a file that took the place of a folder goes before what lay in it.
	without := slices.Sorted(slices.Values(c.Without))
	// All is removed before anything is written, or a write would pass through what is to go.
	for _, name := range without {
		if err := a.root.RemoveAll(path.Join(copyDir, name)); err != nil {
			return err
		}
		// A folder the change added goes too: the base has no empty one.
		for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
			info, err := a.root.Lstat(path.Join(copyDir, dir))
			if err != nil || !info.IsDir() || a.root.Remove(path.Join(copyDir, dir)) != nil {
				break
			}
		}
	}
	for _, name := range without {
		b, ok := r.base[name]
		if !ok {
			continue
		}
		to := path.Join(copyDir, name)
		if err := a.root.MkdirAll(path.Dir(to), 0o755); err != nil {
			return err
		}
		if b.mode == "120000" {
			if err := a.root.Symlink(string(b.content), to); err != nil {
				return err
			}
			continue
		}
		mode := fs.FileMode(0o644)
		if b.mode == "100755" {
			mode = 0o755
		}
		if err := a.root.WriteFile(to, b.content, mode); err != nil {
			return err
		}
	}
	return nil
}

// settled are the paths of .ai that are the person's and Jig's, which no copy gets.
var settled = []string{"config.local.yaml", "runtime", "workspace"}

// stands lists what the tree holds with the time each file was last touched, none for a folder. It is an error
// where something git does not know was written since the tree was given, as a build of the change or a
// package an agent installed: it cannot be put back.
func (a *attempt) stands(known map[string]blob) (map[string]time.Time, error) {
	since := a.request.Run.Given
	if since.IsZero() {
		return nil, errors.New("when the tree was given is not known")
	}
	folders := map[string]bool{".": true}
	for name := range known {
		for dir := path.Dir(name); !folders[dir]; dir = path.Dir(dir) {
			folders[dir] = true
		}
	}
	stood := map[string]time.Time{}
	root := a.limits.Tree
	return stood, filepath.WalkDir(root, func(at string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name, err := filepath.Rel(root, at)
		if err != nil {
			return err
		}
		name = filepath.ToSlash(name)
		dir, base := path.Split(name)
		if name == ".git" || dir == ".ai/" && slices.Contains(settled, base) {
			if e.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		when := touched(info)
		if _, ok := known[name]; !ok && !(e.IsDir() && folders[name]) && !when.Before(since) {
			return errors.New("a file git does not know was written since the tree was given")
		}
		if e.IsDir() {
			when = time.Time{}
		}
		stood[name] = when
		return nil
	})
}

// copyEntries copies what a folder of the tree holds into the copy, by a command in the sandbox.
// .ai is made by hand, to leave the person's settings and Jig's workspace out.
func (r *checkRunner) copyEntries(ctx context.Context, dir string, skip []string) error {
	a := r.a
	entries, err := os.ReadDir(filepath.Join(a.limits.Tree, dir))
	if err != nil {
		return err
	}
	var from []string
	for _, e := range entries {
		switch {
		case slices.Contains(skip, e.Name()):
		case dir == "." && e.Name() == ".ai" && e.IsDir():
			if err := a.root.Mkdir(path.Join(copyDir, ".ai"), 0o755); err != nil {
				return err
			}
			if err := r.copyEntries(ctx, ".ai", settled); err != nil {
				return err
			}
		// A worktree's .git is a file, which nothing works on.
		case dir == "." && e.Name() == ".git" && e.IsDir():
			if err := r.copyGit(ctx); err != nil {
				return err
			}
		default:
			from = append(from, filepath.Join(a.limits.Tree, dir, e.Name()))
		}
	}
	if len(from) == 0 {
		return nil
	}
	return r.cp(ctx, dir, from...)
}

// cp copies paths of the tree into a folder of the copy, by a command in the sandbox.
func (r *checkRunner) cp(ctx context.Context, dir string, from ...string) error {
	a := r.a
	flag := "-R"
	if goruntime.GOOS == "darwin" {
		// A clone of APFS: the copy takes no room and no time.
		flag = "-cR"
	}
	limits := a.limits.Offline()
	// The copy is Reel's own to fill, with the person's files too.
	limits.Sealed = nil
	_, err := a.runtime.Sandbox.Run(ctx, limits, workspace.Command{
		Path: "/bin/cp", Args: append(append([]string{flag}, from...), filepath.Join(a.limits.State, copyDir, dir)),
		Env: a.env(),
	})
	return err
}

// copyGit copies the tree's .git. git's maintenance runs in the background: it removes files under a
// copy, and it may move objects into a new pack, so that cp succeeds and the copy lacks them. A copy
// counts only when cp took it and .git stayed as it was meanwhile; else it is made anew.
func (r *checkRunner) copyGit(ctx context.Context) error {
	a := r.a
	from := filepath.Join(a.limits.Tree, ".git")
	for try, pause := 1, 100*time.Millisecond; ; try, pause = try+1, 2*pause {
		before, err := listGit(from)
		if err == nil {
			err = r.cp(ctx, ".", from)
		}
		if err == nil {
			var after map[string]gitFile
			if after, err = listGit(from); err == nil && !maps.Equal(before, after) {
				err = errors.New("git kept changing .git while it was copied")
			}
		}
		if err == nil || try == gitTries {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(pause):
		}
		if err := a.root.RemoveAll(path.Join(copyDir, ".git")); err != nil {
			return err
		}
	}
}

// gitFile is what tells that a file of .git is still the one it was.
type gitFile struct{ size, written int64 }

// listGit lists the files of .git by their names in it.
func listGit(root string) (map[string]gitFile, error) {
	files := map[string]gitFile{}
	return files, filepath.WalkDir(root, func(at string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		name, err := filepath.Rel(root, at)
		if err != nil {
			return err
		}
		if name = filepath.ToSlash(name); comesAndGoes(name) {
			return nil
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		files[name] = gitFile{info.Size(), info.ModTime().UnixNano()}
		return nil
	})
}

// comesAndGoes says of a file of .git that no check needs it: git writes it and takes it away as it
// works, so it says nothing about the copy. A lock of the index or of a ref is no such file.
func comesAndGoes(name string) bool {
	dir, base := path.Split(name)
	if base == "gc.pid" || base == "gc.pid.lock" {
		return true
	}
	// Submodules keep their objects under modules.
	return (strings.HasPrefix(base, "tmp_") || strings.HasSuffix(base, ".lock")) &&
		slices.Contains(strings.Split(dir, "/"), "objects")
}
