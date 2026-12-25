package apfs

// What the profiles name is added to a tree after Create, as Jig fills a new worktree
// (core/task/bootstrap). Unlike worktree.carry no path of it stops a run: it is left out with words.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/fapost-reel/reel/domain/settings"
	"github.com/fapost-reel/reel/domain/workspace"
)

// Fill clones into empty places of a tree the paths of the project's folder, within one limit of time
// for all of them: nothing git does not ignore there, and no .env but what packages published.
func (t *Trees) Fill(ctx context.Context, tree workspace.Tree, project string, d settings.Derived) ([]workspace.Left, error) {
	root, err := filepath.EvalSymlinks(t.root)
	if err != nil {
		return nil, fmt.Errorf("apfs: %w", err)
	}
	if !runID.MatchString(tree.Run) || tree.Path != filepath.Join(root, tree.Run, "tree") {
		return nil, fmt.Errorf("apfs: %q is not the tree of run %q", tree.Path, tree.Run)
	}
	if _, err := made(root, tree); err != nil {
		return nil, err
	}
	if len(d.Carry) == 0 && len(d.Locks) == 0 {
		return nil, ctx.Err()
	}
	nothing := func(why error) ([]workspace.Left, error) {
		return []workspace.Left{{What: "nothing the profiles name was taken: the project's folder could not be read", Err: why}}, ctx.Err()
	}
	if project, err = filepath.EvalSymlinks(project); err != nil || !filepath.IsAbs(project) {
		return nothing(err)
	}
	git, err := t.git()
	if err != nil {
		return nothing(err)
	}
	limit := t.filling
	if limit == 0 {
		limit = 5 * time.Minute
	}
	bounded, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	// Beside the tree: what is not yet judged is in no tree, and goes with the run's folder.
	staging := filepath.Join(filepath.Dir(tree.Path), "carry")
	defer remove(staging)
	f := &filler{ctx: bounded, git: git, project: project, tree: tree.Path}
	for i, p := range d.Carry {
		if err := f.take(filepath.Join(staging, strconv.Itoa(i)), p); err != nil {
			return nil, err
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	// Outside the limit: a tree with a person's own settings in it is none.
	if len(f.taken) > 0 {
		dropped, err := dropOwn(ctx, git, project, tree.Path)
		if err != nil {
			return nil, err
		}
		for _, name := range dropped {
			f.leave(nil, "%s is not taken: it holds a person's own settings of Jig", name)
		}
	}
	for _, lock := range d.Locks {
		f.compare(lock)
	}
	return f.left, ctx.Err()
}

// filler is one Fill. Its ctx ends with the limit of time.
type filler struct {
	ctx                context.Context
	git, project, tree string
	left               []workspace.Left
	// taken are the paths that are in the tree by now.
	taken []string
}

func (f *filler) leave(err error, format string, args ...any) {
	f.left = append(f.left, workspace.Left{What: fmt.Sprintf(format, args...), Err: err})
}

// take fills one path by way of staged. The error says that the tree may now hold what git would
// send, so that it cannot be used.
func (f *filler) take(staged string, p settings.DerivedPath) error {
	name, why := settings.CleanDerived(p.Path)
	if why != "" {
		// An absolute path is a place of somebody's machine, and goes into no pull request.
		shown := strconv.Quote(p.Path)
		if filepath.IsAbs(p.Path) {
			shown = "a path of the profiles"
		}
		f.leave(nil, "%s is not taken: %s", shown, why)
		return nil
	}
	const secrets = "%s is not taken: it may hold secrets; worktree.carry in .ai/config.yaml can name it"
	refused := func(err error) error {
		if f.ctx.Err() != nil {
			f.leave(err, "%s is not taken: copying took too long", name)
		} else {
			f.leave(err, "%s is not taken: copying it failed", name)
		}
		return nil
	}
	if f.ctx.Err() != nil {
		return refused(f.ctx.Err())
	}

	// The commit may hold a link on the way, which a copy would follow out of the tree.
	to, taken := f.tree, true
	parts := strings.Split(name, "/")
	for i, part := range parts {
		to = filepath.Join(to, part)
		info, err := os.Lstat(to)
		if errors.Is(err, fs.ErrNotExist) {
			to, taken = filepath.Join(f.tree, name), false
			break
		}
		if err != nil {
			return refused(err)
		}
		if i < len(parts)-1 && !info.IsDir() {
			f.leave(nil, "%s is not taken: the commit already has something else on the way to it", name)
			return nil
		}
	}
	if taken {
		if slices.ContainsFunc(f.taken, func(whole string) bool { return strings.HasPrefix(name, whole+"/") }) {
			return nil
		}
		// What the commit holds is the run's own. Anything else is a part that worktree.carry brought.
		held, err := command(f.ctx, f.git, f.tree, "--literal-pathspecs", "ls-files", "-z", "--", name).Output()
		if err != nil || len(held) == 0 {
			f.leave(err, "%s: the run's tree already has a part of it, and the rest was not taken", name)
		}
		return nil
	}

	from := filepath.Join(f.project, name)
	info, err := os.Lstat(from)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		said := name + " is not taken: it is not in the project's folder"
		if p.Install != "" {
			said += "; `" + p.Install + "` there makes it"
		}
		f.leave(nil, "%s", said)
		return nil
	}
	if err != nil {
		return refused(err)
	}
	if settings.HoldsSecrets(name) {
		f.leave(nil, secrets, name)
		return nil
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		f.leave(nil, "%s is not taken: it is a link", name)
		return nil
	}
	if from, err = filepath.EvalSymlinks(from); err != nil {
		return refused(err)
	}
	real, err := filepath.Rel(f.project, from)
	if err != nil || !filepath.IsLocal(real) || real == "." {
		f.leave(err, "%s is not taken: it leads outside the project", name)
		return nil
	}
	if settings.HoldsSecrets(real) {
		f.leave(nil, secrets, name)
		return nil
	}
	if _, why := settings.CleanDerived(real); why != "" {
		f.leave(nil, "%s is not taken: it leads to a place no profile may name", name)
		return nil
	}

	if err := os.MkdirAll(filepath.Dir(staged), 0o700); err != nil {
		return refused(err)
	}
	if err := clone(f.ctx, from, staged); err != nil {
		return refused(err)
	}
	// What a folder of packages holds is what they published, a .env among it.
	stripped := false
	if !inPackages(name) && !inPackages(real) {
		if stripped, err = strip(f.ctx, staged); err != nil {
			return refused(err)
		}
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return refused(err)
	}
	if err := os.Rename(staged, to); err != nil {
		return refused(err)
	}
	visible, err := seen(f.ctx, f.git, f.tree, name)
	if err != nil || visible {
		if back := os.Rename(to, staged); back != nil {
			if gone := os.RemoveAll(to); gone != nil {
				return errors.Join(back, gone)
			}
		}
		if err != nil {
			return refused(err)
		}
		f.leave(nil, "%s is not taken: git does not ignore it, so it would go into the run's change; add it to .gitignore", name)
		return nil
	}
	f.taken = append(f.taken, name)
	if stripped {
		f.leave(nil, "%s is taken without its .env files: they may hold secrets", name)
	}
	return nil
}

// strip removes from a staged folder what may hold secrets by its name, without following a link.
func strip(ctx context.Context, staged string) (stripped bool, err error) {
	err = filepath.WalkDir(staged, func(at string, d fs.DirEntry, err error) error {
		if err = errors.Join(err, ctx.Err()); err != nil || at == staged || !settings.HoldsSecrets(d.Name()) {
			return err
		}
		stripped = true
		if err := os.RemoveAll(at); err != nil {
			return err
		}
		if d.IsDir() {
			return fs.SkipDir
		}
		return nil
	})
	return stripped, err
}

// inPackages says that a path is or lies in a folder of installed packages.
func inPackages(path string) bool {
	for _, part := range strings.Split(filepath.ToSlash(path), "/") {
		if strings.EqualFold(part, "node_modules") || strings.EqualFold(part, "vendor") {
			return true
		}
	}
	return false
}

// compare says that a lock file of the project's folder is another one than the commit's: what was
// taken from there may have been installed for it. Nothing but two plain files is compared.
func (f *filler) compare(lock string) {
	name, why := settings.CleanDerived(lock)
	if why != "" || settings.HoldsSecrets(name) {
		return
	}
	theirs, ours := filepath.Join(f.project, name), filepath.Join(f.tree, name)
	a, errA := os.Lstat(theirs)
	b, errB := os.Lstat(ours)
	if errA != nil || errB != nil || !a.Mode().IsRegular() || !b.Mode().IsRegular() {
		return
	}
	if a.Size() == b.Size() {
		x, errA := os.ReadFile(theirs)
		y, errB := os.ReadFile(ours)
		if errA != nil || errB != nil || bytes.Equal(x, y) {
			return
		}
	}
	f.leave(nil, "%s in the project's folder is another one than in the run's commit, so what was taken from there may be old", name)
}
