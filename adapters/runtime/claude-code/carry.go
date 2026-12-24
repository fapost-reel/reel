package claudecode

// The record of a green run (Jig's verify/carry.ts). Jig keeps it in the checkout; an agent writes
// there, so Reel keeps it in its data folder, where no node can. What runs the checks has to be as it
// was, and the tree byte for byte but for its documents. At any doubt nothing is carried: the checks run.

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/fapost-reel/reel/domain/verify"
	"github.com/fapost-reel/reel/domain/workspace"
)

const (
	// carriedLimit bounds the bytes of a tree that are hashed; a larger one is never carried.
	carriedLimit = 2 << 30
	// recordFormat changes with what a record or its key holds.
	recordFormat = 1
)

var errLate = errors.New("the time of the checks ran out")

// green is what Reel saw of a tree when the checks passed.
type green struct {
	Tree string    `json:"tree"`
	At   time.Time `json:"at"`
	// Key is of everything beside the tree, Rest of everything in it but Documents, which maps a
	// document of the snapshot to its mode and hash.
	Key       string            `json:"key"`
	Rest      string            `json:"rest"`
	Documents map[string]string `json:"documents"`
}

// greenRun is the record of the attempt's tree: the one taken, and the key of what runs now.
type greenRun struct {
	a    *attempt
	path string
	old  []byte
	seen green
	// key is "" when nothing may be carried or recorded.
	key string
	// now is the tree as the checks found it, with its Rest and Documents alone.
	now green
}

// takeGreen reads the record of the tree and removes it, before any check: what does not end green
// leaves none. One that cannot be removed would outlive a red run.
func (a *attempt) takeGreen() (*greenRun, error) {
	name := fmt.Sprintf("%x.json", sha256.Sum256([]byte(a.limits.Tree)))
	g := &greenRun{a: a, path: filepath.Join(a.runtime.Data, "green", name)}
	old, err := os.ReadFile(g.path)
	if errors.Is(err, fs.ErrNotExist) {
		return g, nil
	}
	if removed := os.Remove(g.path); removed != nil {
		return nil, fmt.Errorf("the record of the last green run cannot be removed: %w", removed)
	}
	if err == nil {
		err = json.Unmarshal(old, &g.seen)
	}
	if err != nil {
		g.missed(err)
		g.seen = green{}
		return g, nil
	}
	g.old = old
	return g, nil
}

// missed tells why a green result is not carried or kept.
func (g *greenRun) missed(err error) {
	g.a.emit("state", short("no green result is carried or kept: "+g.a.clear(err.Error())))
}

// identify makes the key of what runs the checks. Its error is of a cancel alone: anything else that
// is not known leaves the key empty. git is the context of the short commands.
func (g *greenRun) identify(ctx, git context.Context, until time.Time, open checkAccess) error {
	key, err := g.a.greenKey(ctx, git, until, open)
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case err != nil:
		g.missed(err)
	default:
		g.key = key
	}
	return nil
}

func (a *attempt) greenKey(ctx, git context.Context, until time.Time, open checkAccess) (string, error) {
	reel, err := a.runtime.running()
	if err != nil {
		return "", err
	}
	// The PATH as the login shell of a check gives it. It runs nothing of the project.
	limits := a.limits
	limits.Hosts = nil
	out, err := a.runtime.Sandbox.Run(git, limits, workspace.Command{
		Path: "/bin/zsh", Args: []string{"-lc", `print -r -- "$PATH"`}, Env: nodeEnv(a.program, a.home, a.limits.State),
	})
	if err != nil {
		return "", fmt.Errorf("the PATH of a check is not known: %w", err)
	}
	said := strings.Split(strings.TrimRight(string(out), "\n"), "\n")
	programs, err := programsState(ctx, until, said[len(said)-1], a.limits.Tree, a.limits.State)
	if err != nil {
		return "", err
	}
	checks := *a.request.Checks
	// The risk tests are proven anew at every verification.
	checks.Evidence = nil
	var scripts []string
	if a.request.Hooks != nil {
		scripts = a.request.Hooks.All
	}
	encoded, err := json.Marshal(struct {
		Format                         int
		Reel, Base, Tree, Access, Note string
		Checks                         any
		Read, Scripts                  []string
		Programs                       string
	}{recordFormat, reel, a.request.BaseCommit, a.limits.Tree, open.access, open.note, checks, a.runtime.Read, scripts, programs})
	return fmt.Sprintf("%x", sha256.Sum256(encoded)), err
}

// The program of Reel as it lay there when it started.
var (
	executable, _ = os.Executable()
	atStart, _    = os.Stat(executable)
)

// running names the running Reel by how it was built and what its file holds: two local builds give
// themselves no version. A file that another one took the place of says nothing of what runs.
func (r *Runtime) running() (string, error) {
	if r.build != "" {
		return r.build, nil
	}
	changed := errors.New("the program of Reel is not the one that was started")
	file, err := os.Open(executable)
	if err != nil {
		return "", err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return "", err
	}
	if atStart == nil || !os.SameFile(atStart, info) || atStart.Size() != info.Size() || !atStart.ModTime().Equal(info.ModTime()) {
		return "", changed
	}
	sum := sha256.New()
	if _, err := io.Copy(sum, file); err != nil {
		return "", err
	}
	built, _ := debug.ReadBuildInfo()
	return fmt.Sprintf("%s\n%x", built, sum.Sum(nil)), nil
}

// walk reads the tree as it lies now. One that cannot be read leaves nothing to carry or record; its
// error is of a cancel alone.
func (g *greenRun) walk(ctx context.Context, until time.Time, snapshot map[string]blob) (now green, ok bool, err error) {
	now.Rest, now.Documents, err = treeState(ctx, until, g.a.limits.Tree, snapshot, g.a.limits.Hidden)
	switch {
	case ctx.Err() != nil:
		return green{}, false, ctx.Err()
	case err != nil:
		g.missed(err)
		return green{}, false, nil
	}
	return now, true, nil
}

// carried reads the tree before the checks and gives what differs since the record was made, nil for
// nothing to carry.
func (g *greenRun) carried(ctx context.Context, until time.Time, snapshot map[string]blob) (*verify.Carried, error) {
	if g.key == "" {
		return nil, nil
	}
	now, ok, err := g.walk(ctx, until, snapshot)
	if !ok {
		g.key = ""
		return nil, err
	}
	g.now = now
	if g.seen.Key != g.key || g.seen.Rest != now.Rest {
		return nil, nil
	}
	since := differences(g.seen.Documents, now.Documents)
	for _, name := range since {
		was, _, _ := strings.Cut(g.seen.Documents[name], " ")
		is, _, _ := strings.Cut(now.Documents[name], " ")
		if was != "" && is != "" && was != is {
			return nil, nil
		}
	}
	return &verify.Carried{At: g.seen.At, Since: since}, nil
}

// differences are the names that two maps do not hold alike.
func differences(before, after map[string]string) (names []string) {
	all := maps.Clone(before)
	if all == nil {
		all = map[string]string{}
	}
	maps.Copy(all, after)
	for name := range all {
		if before[name] != after[name] {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// keep records a green run, or puts back the record a carried one was made by, when the tree lies as
// the checks found it: a check may write what git does not tell, and did not run on that. It is called
// when no process is left. Its error is of a cancel alone.
func (g *greenRun) keep(ctx context.Context, until time.Time, report verify.Report, snapshot map[string]blob) error {
	carried := report.Carried() && report.Verdict == verify.Passed
	if g.key == "" || !carried && !report.Green() {
		return nil
	}
	now, ok, err := g.walk(ctx, until, snapshot)
	switch {
	case !ok:
		return err
	case now.Rest != g.now.Rest || !maps.Equal(now.Documents, g.now.Documents):
		g.missed(errors.New("the checks changed files of the tree"))
		return nil
	}
	content := g.old
	if !carried {
		now.Tree, now.At, now.Key = g.a.limits.Tree, g.a.runtime.now(), g.key
		content, err = json.Marshal(now)
	}
	if err == nil {
		err = g.write(content)
	}
	if err != nil {
		g.missed(err)
	}
	return nil
}

// write puts the record there whole or not at all, and removes those of trees that are gone.
func (g *greenRun) write(content []byte) error {
	dir := filepath.Dir(g.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, "*.tmp")
	if err != nil {
		return err
	}
	_, err = file.Write(content)
	if err = errors.Join(err, file.Close()); err == nil {
		err = os.Rename(file.Name(), g.path)
	}
	if err != nil {
		_ = os.Remove(file.Name())
		return err
	}
	others, err := filepath.Glob(filepath.Join(dir, "*.json"))
	for _, other := range others {
		var of green
		if text, err := os.ReadFile(other); err != nil || json.Unmarshal(text, &of) != nil || of.Tree == "" {
			continue
		}
		if _, err := os.Lstat(of.Tree); errors.Is(err, fs.ErrNotExist) {
			_ = os.Remove(other)
		}
	}
	return err
}

// alive is the error that ends a walk: a cancel, or the time of the checks.
func alive(ctx context.Context, until time.Time) error {
	if ctx.Err() == nil && !time.Now().Before(until) {
		return errLate
	}
	return ctx.Err()
}

// treeState hashes a tree by its bytes on disk, not by git's hashes: with text=auto a file rewritten
// with other ends of lines is the same blob. The documents of the snapshot come apart, each with its
// mode and hash; rest is one hash of all the others, what git ignores among them. hidden are files a
// check does not see, which Reel does not open either.
func treeState(ctx context.Context, until time.Time, root string, snapshot map[string]blob, hidden []string) (rest string, documents map[string]string, err error) {
	// git keeps no folder and no mode of one. A new document brings its own folder, so those that hold
	// documents alone are not hashed; true marks one that holds more.
	held := map[string]bool{}
	for name := range snapshot {
		more := !verify.IsDocument(name) || ofPackage(name)
		for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
			held[dir] = held[dir] || more
		}
	}
	sum, documents := sha256.New(), map[string]string{}
	var read int64
	err = filepath.WalkDir(root, func(at string, d fs.DirEntry, err error) error {
		if err := errors.Join(alive(ctx, until), err); err != nil {
			return err
		}
		name, err := filepath.Rel(root, at)
		if err != nil {
			return err
		}
		name = filepath.ToSlash(name)
		switch {
		case name == ".":
			return nil
		case name == ".git" && d.IsDir():
			return filepath.SkipDir
		case slices.Contains(hidden, name):
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch mode := info.Mode(); {
		case mode&fs.ModeSymlink != 0:
			return linked(sum, root, at, name)
		case mode.IsDir():
			if more, there := held[name]; !there || more {
				fmt.Fprintf(sum, "folder %q %o\n", name, mode)
			}
		case mode.IsRegular():
			if read += info.Size(); read > carriedLimit {
				return fmt.Errorf("the tree holds more than %d bytes", int64(carriedLimit))
			}
			content, err := fileSum(at)
			if err != nil {
				return err
			}
			if _, ok := snapshot[name]; ok && verify.IsDocument(name) && !ofPackage(name) {
				documents[name] = fmt.Sprintf("%o %s", mode, content)
			} else {
				fmt.Fprintf(sum, "file %q %o %s\n", name, mode, content)
			}
		default:
			return fmt.Errorf("%s is no file, folder or link", name)
		}
		return nil
	})
	if err != nil {
		return "", nil, err
	}
	return fmt.Sprintf("%x", sum.Sum(nil)), documents, nil
}

// ofPackage says whether a file is of a package, which no edit is carried over, documents neither.
func ofPackage(name string) bool {
	return slices.ContainsFunc(strings.Split(name, "/"), func(f string) bool { return strings.EqualFold(f, "vendor") || strings.EqualFold(f, "node_modules") })
}

// linked hashes a link by its target. What one reads that leads out of the tree, into git's folder or
// nowhere is not seen.
func linked(sum hash.Hash, root, at, name string) error {
	target, err := os.Readlink(at)
	if err != nil {
		return err
	}
	to, err := filepath.EvalSymlinks(at)
	if err != nil {
		return fmt.Errorf("the link %s leads nowhere: %w", name, err)
	}
	inside, err := filepath.Rel(root, to)
	first, _, _ := strings.Cut(filepath.ToSlash(inside), "/")
	if err != nil || !filepath.IsLocal(inside) || strings.EqualFold(first, ".git") {
		return fmt.Errorf("the link %s leads out of the tree", name)
	}
	fmt.Fprintf(sum, "link %q %q\n", name, target)
	return nil
}

func fileSum(name string) (string, error) {
	file, err := os.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "", err
	}
	defer file.Close()
	sum := sha256.New()
	_, err = io.Copy(sum, file)
	return fmt.Sprintf("%x", sum.Sum(nil)), err
}

// programsState hashes what the folders of the PATH hold: of each entry its name, where it leads and
// what lies there. Folders of the attempt are not asked, their content is the tree's or nobody's.
func programsState(ctx context.Context, until time.Time, search string, outside ...string) (string, error) {
	sum := sha256.New()
	within := func(dir string) bool {
		return slices.ContainsFunc(outside, func(o string) bool { return dir == o || strings.HasPrefix(dir, o+"/") })
	}
	for _, dir := range filepath.SplitList(search) {
		if err := alive(ctx, until); err != nil {
			return "", err
		}
		if !filepath.IsAbs(dir) || within(filepath.Clean(dir)) {
			continue
		}
		entries, err := os.ReadDir(dir)
		if errors.Is(err, fs.ErrNotExist) {
			fmt.Fprintf(sum, "no folder %q\n", dir)
			continue
		} else if err != nil {
			return "", err
		}
		fmt.Fprintf(sum, "folder %q\n", dir)
		for _, e := range entries {
			if err := alive(ctx, until); err != nil {
				return "", err
			}
			fmt.Fprintf(sum, "entry %q", e.Name())
			to, err := filepath.EvalSymlinks(filepath.Join(dir, e.Name()))
			if err == nil {
				var info fs.FileInfo
				if info, err = os.Stat(to); err == nil {
					fmt.Fprintf(sum, " %q %d %d %o", to, info.Size(), info.ModTime().UnixNano(), info.Mode())
				}
			}
			fmt.Fprintln(sum)
		}
	}
	return fmt.Sprintf("%x", sum.Sum(nil)), nil
}
