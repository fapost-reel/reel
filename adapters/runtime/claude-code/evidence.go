package claudecode

import (
	"context"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/workspace"
)

// The evidence of the tests runs them in a copy of the tree, with the change and with it put back to
// its base.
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

// readEvidence reads by git what the evidence needs, before the first check: a check may write the
// state directory, git's index among it. It adds the named test files to the texts of tree and
// returns the changed files of the base.
func (a *attempt) readEvidence(git gitRun, tree snapshotTree, changed []string) (map[string]baseFile, error) {
	asked := a.request.Checks.Evidence
	if asked == nil || len(asked.Tests) == 0 {
		return nil, nil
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
	if asked.Hotfix {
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
// without, none for the run with the change, which are as the base has them. The person's own settings stay out.
func (r *checkRunner) copyBefore(ctx context.Context, without []string) error {
	a := r.a
	if err := a.root.Mkdir(copyDir, 0o700); err != nil {
		return err
	}
	if err := r.copyEntries(ctx, ".", nil); err != nil {
		return err
	}
	// Parents first: a link or a file that took the place of a folder goes before what lay in it.
	without = slices.Sorted(slices.Values(without))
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
			if err := r.copyEntries(ctx, ".ai", []string{"config.local.yaml", "workspace"}); err != nil {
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
