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
var settled = []string{"config.local.yaml", "workspace"}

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
	flag := "-R"
	if goruntime.GOOS == "darwin" {
		// A clone of APFS: the copy takes no room and no time.
		flag = "-cR"
	}
	args := []string{flag}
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
		default:
			args = append(args, filepath.Join(a.limits.Tree, dir, e.Name()))
		}
	}
	if len(args) == 1 {
		return nil
	}
	limits := a.limits
	limits.Hosts = nil
	_, err = a.runtime.Sandbox.Run(ctx, limits, workspace.Command{
		Path: "/bin/cp", Args: append(args, filepath.Join(a.limits.State, copyDir, dir)),
		Env: nodeEnv(a.program, a.home, a.limits.State),
	})
	return err
}
