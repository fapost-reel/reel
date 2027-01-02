// Package apfs gives each run a tree of its own: a new repository with the history of the run's
// commit, and the carried paths cloned on APFS.
//
// A tree is <root>/<run>/tree, and <root>/<run>/reel.json beside it, out of the node's reach, is what
// says that Create made it. Place moves a tree beside its project; the marker stays and says where.
package apfs

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/sys/unix"

	"github.com/fapost-reel/reel/domain/settings"
	"github.com/fapost-reel/reel/domain/workspace"
	"github.com/fapost-reel/reel/internal/foldergit"
)

const (
	marker = "reel.json"
	branch = "reel"
)

var (
	runID      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)
	fullCommit = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)
)

// Trees keeps the trees of runs under a root. It implements workspace.Trees.
type Trees struct {
	root string
	box  workspace.Sandbox
	git  func() (string, error)
	// filling bounds all that Fill copies, 5 minutes unless a test sets it.
	filling time.Duration
	// move renames a placed tree; a test sets it to stand for another volume or a crash.
	move func(from, to string) error
}

// New keeps trees under root; box runs git in the main checkout.
func New(root string, box workspace.Sandbox) *Trees {
	// The git of the developer tools itself: /usr/bin/git looks for it on every run, which is slow
	// in a sandbox that cannot keep the answer.
	git := sync.OnceValues(func() (string, error) {
		find := exec.Command("/usr/bin/xcrun", "--find", "git")
		find.Env = []string{}
		out, err := find.Output()
		if err != nil {
			return "", fmt.Errorf("apfs: no git: %w", err)
		}
		return strings.TrimSpace(string(out)), nil
	})
	return &Trees{root: root, box: box, git: git}
}

// gitEnv is the whole environment of git: nothing of the person's configuration reaches it.
func gitEnv(home string) []string {
	return []string{"PATH=/usr/bin:/bin", "HOME=" + home, "TMPDIR=" + home, "LC_ALL=C",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_ATTR_NOSYSTEM=1",
		"GIT_OPTIONAL_LOCKS=0", "GIT_NO_LAZY_FETCH=1"}
}

var quiet = []string{"-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false"}

// checked checks what both kinds of run ask of a repository and returns its real path.
func checked(run, repo, commit string) (string, error) {
	if !runID.MatchString(run) {
		return "", fmt.Errorf("apfs: %q is not a run id", run)
	}
	if !fullCommit.MatchString(commit) {
		return "", fmt.Errorf("apfs: %q is not a full commit hash", commit)
	}
	return mainRepository(repo)
}

// mainRepository returns the real path of a repository with a .git directory of its own.
func mainRepository(repo string) (string, error) {
	real, err := filepath.EvalSymlinks(repo)
	if err != nil || !filepath.IsAbs(real) {
		return "", fmt.Errorf("apfs: no repository at %q: %v", repo, err)
	}
	if info, err := os.Lstat(filepath.Join(real, ".git")); err != nil || !info.IsDir() {
		return "", fmt.Errorf("apfs: %s has no .git directory of its own", real)
	}
	return real, nil
}

// Create makes a new repository holding the commit and its history, and nothing else of the
// person's one: no other branch, stash or loose object. Git runs here outside the sandbox: no node
// ever wrote what it reads.
func (t *Trees) Create(ctx context.Context, run, repo, project, commit string, carry []string) (tree workspace.Tree, err error) {
	repo, err = checked(run, repo, commit)
	if err != nil {
		return tree, err
	}
	git, err := t.git()
	if err != nil {
		return tree, err
	}
	// The repository is the person's: git reads none of its settings.
	theirs, err := foldergit.Open(ctx, git, repo)
	if err != nil {
		return tree, fmt.Errorf("apfs: %w", err)
	}
	defer theirs.Close()
	find := reading(ctx, theirs, "rev-parse", "--verify", "-q", commit+"^{commit}")
	if found, err := find.Output(); err != nil || strings.TrimSpace(string(found)) != commit {
		return tree, errors.Join(ctx.Err(), fmt.Errorf("apfs: %s has no commit %s: %v", repo, commit, err))
	}
	if err := os.MkdirAll(t.root, 0o700); err != nil {
		return tree, err
	}
	root, err := filepath.EvalSymlinks(t.root)
	if err != nil {
		return tree, err
	}
	dir := filepath.Join(root, run)
	if err := os.Mkdir(dir, 0o700); err != nil {
		return tree, fmt.Errorf("apfs: the tree of run %s: %w", run, err)
	}
	defer func() {
		if err != nil {
			tree, err = workspace.Tree{}, errors.Join(err, discard(dir))
		}
	}()
	// The marker comes first, so that what a crash leaves can still be removed.
	first, err := json.Marshal(note{Repository: repo, Commit: commit})
	if err != nil {
		return tree, err
	}
	if err := os.WriteFile(filepath.Join(dir, marker), first, 0o600); err != nil {
		return tree, err
	}

	path := filepath.Join(dir, "tree")
	format := "sha1"
	if len(commit) == 64 {
		format = "sha256"
	}
	outside := func(cmd *exec.Cmd) error {
		if out, err := cmd.CombinedOutput(); err != nil {
			return errors.Join(ctx.Err(), fmt.Errorf("apfs: %s: %w: %s", strings.Join(cmd.Args, " "), err, out))
		}
		return nil
	}
	// An empty template: no sample hooks and no exclude file.
	if err := outside(command(ctx, git, root, "init", "-q", "--template=", "--object-format="+format, "-b", branch, path)); err != nil {
		return tree, err
	}
	if err := transfer(ctx, git, repo, path, commit); err != nil {
		return tree, err
	}
	// A shallow repository ends where this file says; without it git misses the parents.
	shallow := filepath.Join(repo, ".git", "shallow")
	if _, err := os.Lstat(shallow); err == nil {
		if err := clone(ctx, shallow, filepath.Join(path, ".git", "shallow")); err != nil {
			return tree, err
		}
	}
	if err := outside(command(ctx, git, path, "update-ref", "refs/heads/"+branch, commit)); err != nil {
		return tree, err
	}
	if err := outside(command(ctx, git, path, "reset", "-q", "--hard")); err != nil {
		return tree, err
	}
	// What git ignores is in the project's folder: repo may be a copy that holds only commits.
	if len(carry) > 0 {
		if project, err = filepath.EvalSymlinks(project); err != nil || !filepath.IsAbs(project) {
			return tree, fmt.Errorf("apfs: no project folder to carry from: %v", err)
		}
	}
	for _, name := range carry {
		from, to, err := carried(project, path, name)
		if err != nil {
			return tree, err
		}
		if from == "" {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return tree, err
		}
		if err := clone(ctx, from, to); err != nil {
			return tree, err
		}
		if left, err := seen(ctx, git, path, name); err != nil {
			return tree, err
		} else if left {
			return tree, fmt.Errorf("apfs: cannot carry %q: git does not ignore it, so it would go into the run's change: add it to .gitignore and commit, or take it out of worktree.carry in .ai/config.yaml", name)
		}
	}
	if len(carry) > 0 {
		if _, err := dropOwn(ctx, git, project, path); err != nil {
			return tree, err
		}
	}
	return workspace.Tree{Run: run, Path: path}, nil
}

// dropOwn removes from a tree no node has been in the copies of a person's own settings of Jig, and
// names them. The settings are the files that an .ai of the tree leads to, there or in the project's
// folder, and the project's own. A copy is known by the file it was made from and not by its name or
// by a link's text: one file has many names. What the commit holds is no person's.
func dropOwn(ctx context.Context, git, project, tree string) (dropped []string, err error) {
	walk := func(do func(at, name string, d fs.DirEntry) error) error {
		return filepath.WalkDir(tree, func(at string, d fs.DirEntry, err error) error {
			if err = errors.Join(err, ctx.Err()); err != nil {
				return err
			}
			if at == filepath.Join(tree, ".git") {
				return fs.SkipDir
			}
			name, err := filepath.Rel(tree, at)
			if err != nil {
				return err
			}
			return do(at, name, d)
		})
	}
	var own []fs.FileInfo
	// What leads nowhere leads an agent nowhere.
	add := func(dir string) {
		if info, err := os.Stat(filepath.Join(dir, filepath.Base(settings.OwnFile))); err == nil {
			own = append(own, info)
		}
	}
	add(filepath.Join(project, filepath.Dir(settings.OwnFile)))
	err = walk(func(at, name string, d fs.DirEntry) error {
		if strings.EqualFold(d.Name(), filepath.Dir(settings.OwnFile)) {
			add(at)
			add(filepath.Join(project, name))
		}
		return nil
	})
	if err == nil && len(own) > 0 {
		err = walk(func(at, name string, d fs.DirEntry) error {
			if !d.Type().IsRegular() {
				return nil
			}
			// The copy itself, and what it was copied from.
			if !slices.ContainsFunc([]string{at, filepath.Join(project, name)}, func(path string) bool {
				info, err := os.Stat(path)
				return err == nil && slices.ContainsFunc(own, func(o fs.FileInfo) bool { return os.SameFile(info, o) })
			}) {
				return nil
			}
			held, err := command(ctx, git, tree, "--literal-pathspecs", "ls-files", "-z", "--", name).Output()
			if err != nil || len(held) > 0 {
				return err
			}
			dropped = append(dropped, filepath.ToSlash(name))
			// The copy of a folder that is closed to writing is closed too.
			dir := filepath.Dir(at)
			info, err := os.Lstat(dir)
			if err != nil {
				return err
			}
			syscall.Chflags(at, 0)
			if err := os.Chmod(dir, info.Mode().Perm()|0o700); err != nil {
				return err
			}
			return errors.Join(os.Remove(at), os.Chmod(dir, info.Mode().Perm()))
		})
	}
	if err != nil {
		return nil, fmt.Errorf("apfs: a person's own settings in a tree: %w", err)
	}
	return dropped, nil
}

// clone copies a path without following a link in it. The system clones a whole folder in one call,
// many times faster than cp, which goes file by file. The call cannot be ended half way, and makes
// nothing when it fails: then cp tries, which can copy to another disk too and says what is wrong.
func clone(ctx context.Context, from, to string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if unix.Clonefile(from, to, unix.CLONE_NOFOLLOW) == nil {
		return ctx.Err()
	}
	cp := exec.CommandContext(ctx, "/bin/cp", "-cR", from, to)
	cp.Env = []string{}
	if out, err := cp.CombinedOutput(); err != nil {
		return errors.Join(ctx.Err(), fmt.Errorf("apfs: %s: %w: %s", strings.Join(cp.Args, " "), err, out))
	}
	return nil
}

// seen asks the tree, which no node has been in yet, whether git takes something of a copied path for
// a new file: it would count as the run's change and be sent.
func seen(ctx context.Context, git, tree, name string) (bool, error) {
	out, err := command(ctx, git, tree, "--literal-pathspecs", "ls-files", "--others", "--exclude-standard", "-z", "--", filepath.Clean(name)).Output()
	if err != nil {
		return false, errors.Join(ctx.Err(), fmt.Errorf("apfs: whether git ignores %q is not known: %w", name, err))
	}
	return len(out) > 0, nil
}

// reading is git in the person's repository.
func reading(ctx context.Context, theirs *foldergit.Folder, args ...string) *exec.Cmd {
	cmd := theirs.Command(ctx, args...)
	cmd.Env = append(cmd.Env, gitEnv("/var/empty")...)
	return cmd
}

// command is git in a directory of a repository no node wrote.
func command(ctx context.Context, git, dir string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, git, append(append([]string{"-C", dir}, quiet...), args...)...)
	cmd.Env = gitEnv("/var/empty")
	cmd.Err = cmp.Or(workspace.GitHeld(dir), cmd.Err)
	return cmd
}

// transfer packs the commit and its history in the person's repository straight into the other.
func transfer(ctx context.Context, git, from, to, commit string) error {
	read, write, err := os.Pipe()
	if err != nil {
		return err
	}
	// The parent's ends are closed once both run: a half that dies then ends the other.
	defer read.Close()
	defer write.Close()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	theirs, err := foldergit.Open(ctx, git, from)
	if err != nil {
		return fmt.Errorf("apfs: %w", err)
	}
	defer theirs.Close()
	pack := reading(ctx, theirs, "pack-objects", "--revs", "--stdout", "-q")
	index := command(ctx, git, to, "index-pack", "--stdin")
	var packed, indexed bytes.Buffer
	pack.Stdin, pack.Stdout, pack.Stderr = strings.NewReader(commit+"\n"), write, &packed
	index.Stdin, index.Stderr = read, &indexed
	if err := pack.Start(); err != nil {
		return fmt.Errorf("apfs: %w", err)
	}
	if err := index.Start(); err != nil {
		cancel()
		pack.Wait()
		return fmt.Errorf("apfs: %w", err)
	}
	read.Close()
	write.Close()
	indexErr, packErr := index.Wait(), pack.Wait()
	if indexErr == nil && packErr == nil {
		return nil
	}
	return errors.Join(ctx.Err(), fmt.Errorf("apfs: copying commit %s: pack-objects: %v: %s; index-pack: %v: %s",
		commit, packErr, packed.String(), indexErr, indexed.String()))
}

// carried says what to clone to where for a carried path; from is empty when there is nothing.
func carried(repo, tree, name string) (from, to string, err error) {
	refuse := func(why string) (string, string, error) {
		return "", "", fmt.Errorf("apfs: cannot carry %q: %s", name, why)
	}
	clean := filepath.Clean(name)
	if !filepath.IsLocal(name) || clean == "." || holdsGit(clean) {
		return refuse("not a path of the repository's files")
	}
	// Jig may carry it and a team's file may say so: it is left out, and the run goes on.
	if settings.HoldsOwnFile(filepath.ToSlash(clean)) {
		return "", "", nil
	}
	from, err = filepath.EvalSymlinks(filepath.Join(repo, clean))
	if errors.Is(err, fs.ErrNotExist) {
		return "", "", nil
	}
	if err != nil {
		return "", "", fmt.Errorf("apfs: %w", err)
	}
	real, err := filepath.Rel(repo, from)
	if err != nil || !filepath.IsLocal(real) || real == "." || holdsGit(real) {
		return refuse("it leads elsewhere")
	}
	if settings.HoldsOwnFile(filepath.ToSlash(real)) {
		return "", "", nil
	}
	// The commit may hold a link on the way, which a copy would follow out of the tree.
	to = tree
	for _, part := range strings.Split(clean, string(filepath.Separator)) {
		to = filepath.Join(to, part)
		info, err := os.Lstat(to)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil || !info.IsDir() || to == filepath.Join(tree, clean) {
			return refuse("the commit already has it")
		}
	}
	return from, to, nil
}

func holdsGit(path string) bool {
	for _, part := range strings.Split(path, string(filepath.Separator)) {
		// APFS takes .GIT for .git.
		if strings.EqualFold(part, ".git") {
			return true
		}
	}
	return false
}

// mainNamedLimit is how many files the refusal of Main names: it is read as one line of a start.
const mainNamedLimit = 5

// ignoredHint explains a new file the person does not know of: git here runs without their settings.
const ignoredHint = " (a new file that your own git status does not show is ignored by your own git settings alone," +
	" which Reel does not read: name it in .git/info/exclude, or in .gitignore and commit that)"

// Main checks that the main checkout stands clean at the commit. Git runs in the sandbox, because a
// repository nested in the checkout may name programs in its configuration, and a node wrote there.
func (t *Trees) Main(ctx context.Context, run, repo, commit string) (tree workspace.Tree, err error) {
	repo, err = checked(run, repo, commit)
	if err != nil {
		return tree, err
	}
	err = t.inMain(ctx, repo, func(main mainGit) error {
		head, err := main.ask(nil, "rev-parse", "--verify", "HEAD")
		if err != nil {
			return err
		}
		if head := strings.TrimSpace(head); head != commit {
			return fmt.Errorf("apfs: %s is at %s and not at %s: %w", repo, head, commit, workspace.ErrBusy)
		}
		edited, fresh, err := main.changes()
		if err != nil {
			return err
		}
		// New files go first, so that one the hint speaks of is among those named.
		changes := append(fresh, edited...)
		if len(changes) == 0 {
			return nil
		}
		for i, path := range changes {
			changes[i] = oneLine(path)
		}
		hint := ""
		if len(fresh) > 0 {
			hint = ignoredHint
		}
		return &workspace.Changed{Files: changes, Hint: hint, Err: fmt.Errorf("apfs: %s: %w: %s%s", repo, workspace.ErrBusy, named(changes, mainNamedLimit), hint)}
	})
	if err != nil {
		return workspace.Tree{}, err
	}
	return workspace.Tree{Run: run, Path: repo}, nil
}

// mainGit is git in the sandbox of the main checkout, with a state directory of its own.
type mainGit struct {
	state string
	// ask runs one command; env adds to git's environment.
	ask func(env []string, args ...string) (string, error)
}

// oneLine is a path as a refusal shows it: quoted where it would break the line, turn it round or not
// be text.
func oneLine(path string) string {
	if !utf8.ValidString(path) || strings.ContainsFunc(path, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return strconv.Quote(path)
	}
	return path
}

// changes are the paths that differ from the commit: those git tracks, and new ones.
func (m mainGit) changes() (edited, fresh []string, err error) {
	out, err := m.ask(nil, "status", "--porcelain", "-z", "--no-renames", "--untracked-files=all", "--ignore-submodules=none")
	if err != nil {
		return nil, nil, err
	}
	for entry := range strings.SplitSeq(out, "\x00") {
		// Two letters of status and a space stand before the path.
		switch {
		case len(entry) <= 3:
		case strings.HasPrefix(entry, "??"):
			fresh = append(fresh, entry[3:])
		default:
			edited = append(edited, entry[3:])
		}
	}
	return edited, fresh, nil
}

// inMain runs do with git in the sandbox, the main checkout as its tree, so that .git stays as it
// is. What git left running is stopped before it returns.
func (t *Trees) inMain(ctx context.Context, repo string, do func(mainGit) error) (err error) {
	git, err := t.git()
	if err != nil {
		return err
	}
	made, err := os.MkdirTemp("", "reel-main-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(made)
	state, err := filepath.EvalSymlinks(made)
	if err != nil {
		return err
	}
	// A mark of its own: stopping what git left must not touch an attempt of the run.
	limits := workspace.Limits{Attempt: "main-" + rand.Text(), Tree: repo, State: state}
	defer func() {
		if stopped := t.box.Stop(context.WithoutCancel(ctx), limits.Attempt); stopped != nil {
			err = errors.Join(err, stopped)
		}
	}()
	return do(mainGit{state: state, ask: func(env []string, args ...string) (string, error) {
		all := append([]string{"--git-dir=" + filepath.Join(repo, ".git"), "--work-tree=" + repo}, quiet...)
		out, err := t.box.Run(ctx, limits, workspace.Command{Path: git, Args: append(all, args...), Env: append(gitEnv(state), env...)})
		return string(out), err
	}})
}

// Restore takes a patch back out of the main checkout's files; no index and nothing else of .git
// is written. Unless every file of the patch is exactly as the patch left it, nothing is changed.
func (t *Trees) Restore(ctx context.Context, repo string, patch []byte, keep []string) error {
	repo, err := mainRepository(repo)
	if err != nil {
		return err
	}
	return t.inMain(ctx, repo, func(main mainGit) error {
		file := filepath.Join(main.state, "patch")
		if err := os.WriteFile(file, patch, 0o600); err != nil {
			return err
		}
		// git apply takes a patch back around other edits of a file. What the patch left is
		// therefore built in an index of its own, and the files are compared with that.
		objects := filepath.Join(main.state, "objects")
		if err := os.Mkdir(objects, 0o700); err != nil {
			return err
		}
		left := []string{"GIT_INDEX_FILE=" + filepath.Join(main.state, "index"), "GIT_OBJECT_DIRECTORY=" + objects,
			"GIT_ALTERNATE_OBJECT_DIRECTORIES=" + filepath.Join(repo, ".git", "objects")}
		busy := func(err error) error {
			return errors.Join(ctx.Err(), fmt.Errorf("apfs: the files of %s are not as the run left them: %w: %w", repo, workspace.ErrBusy, err))
		}
		if _, err := main.ask(left, "read-tree", "HEAD"); err != nil {
			return err
		}
		if _, err := main.ask(left, "apply", "--cached", "--whitespace=nowarn", file); err != nil {
			return busy(err)
		}
		names := func(args ...string) ([]string, error) {
			out, err := main.ask(left, append([]string{"diff", "--no-ext-diff", "--no-textconv", "--no-renames",
				"--ignore-submodules=all", "--name-only", "-z"}, args...)...)
			return strings.Split(strings.TrimSuffix(out, "\x00"), "\x00"), err
		}
		patched, err := names("--cached", "HEAD")
		if err != nil {
			return err
		}
		differ, err := names()
		if err != nil {
			return err
		}
		added, err := names("--cached", "--diff-filter=A", "HEAD")
		if err != nil {
			return err
		}
		of := map[string]bool{}
		for _, path := range patched {
			of[path] = true
		}
		back := []string{"apply", "-R", "--whitespace=nowarn"}
		for _, path := range keep {
			if !slices.Contains(added, path) {
				return busy(fmt.Errorf("%s is no new file of the patch", path))
			}
			delete(of, path)
			// Git reads a pattern here.
			back = append(back, "--exclude="+patternOf.Replace(path))
		}
		for _, path := range differ {
			if of[path] {
				return busy(fmt.Errorf("%s was changed", path))
			}
		}
		// A file the patch removed and somebody wrote again is in no index: the check finds it.
		if _, err := main.ask(nil, append(slices.Clone(back), "--check", file)...); err != nil {
			return busy(err)
		}
		_, err = main.ask(nil, append(back, file)...)
		return err
	})
}

// patternOf makes a pattern of git that means one path.
var patternOf = strings.NewReplacer(`\`, `\\`, "*", `\*`, "?", `\?`, "[", `\[`)

// Changes are the paths of the main checkout that differ from its commit, new ones included.
func (t *Trees) Changes(ctx context.Context, repo string) (paths []string, err error) {
	repo, err = mainRepository(repo)
	if err != nil {
		return nil, err
	}
	err = t.inMain(ctx, repo, func(main mainGit) error {
		edited, fresh, err := main.changes()
		// The order of git status: new files last.
		paths = append(edited, fresh...)
		return err
	})
	return paths, err
}

// List returns the trees Create made, each where it lies.
func (t *Trees) List(context.Context) ([]workspace.Tree, error) {
	root, err := filepath.EvalSymlinks(t.root)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var trees []workspace.Tree
	for _, entry := range entries {
		tree := workspace.Tree{Run: entry.Name(), Path: filepath.Join(root, entry.Name(), "tree")}
		if note, err := noted(filepath.Join(root, entry.Name())); err == nil && note.At != "" {
			if _, err := os.Lstat(note.At); err == nil {
				tree.Path = note.At
			}
		}
		if _, err := made(root, tree); err == nil {
			trees = append(trees, tree)
		}
	}
	return trees, nil
}

// note is what the marker of a tree says.
type note struct {
	Repository string `json:"repository"`
	Commit     string `json:"commit"`
	// At is where Place put the tree, "" for one that was not placed.
	At string `json:"at,omitempty"`
}

// noted reads the marker of a run's directory, which has to be a file and no link.
func noted(dir string) (note, error) {
	var n note
	at := filepath.Join(dir, marker)
	info, err := os.Lstat(at)
	if err != nil {
		return n, err
	}
	if !info.Mode().IsRegular() {
		return n, fmt.Errorf("apfs: %s is not a marker", at)
	}
	content, err := os.ReadFile(at)
	if err != nil {
		return n, err
	}
	return n, json.Unmarshal(content, &n)
}

// made refuses a tree that is not a directory of Create's: nothing on the way to it is a link, and
// the marker says so. A tree that is already gone passes, so that the rest can be removed.
func made(root string, tree workspace.Tree) (note, error) {
	var n note
	refuse := fmt.Errorf("apfs: %s is not a tree of Reel's", tree.Path)
	dir := filepath.Join(root, tree.Run)
	if !runID.MatchString(tree.Run) {
		return n, refuse
	}
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return n, refuse
	}
	// A marker that cannot be read still marks a tree that was never placed.
	n, err := noted(dir)
	if info, statErr := os.Lstat(filepath.Join(dir, marker)); statErr != nil || !info.Mode().IsRegular() {
		return n, refuse
	}
	switch {
	case n.At != "" && (err != nil || !placedOf(n.At, tree.Run)):
		return n, refuse
	case tree.Path != filepath.Join(dir, "tree") && tree.Path != n.At:
		return n, refuse
	}
	for _, path := range []string{filepath.Join(dir, "tree"), n.At} {
		if path == "" {
			continue
		}
		if err := unlinked(path); err != nil {
			return n, fmt.Errorf("%w: %w", refuse, err)
		}
	}
	return n, nil
}

// placedOf says whether path has the shape Place gives the tree of a run, so that no marker sends a
// removal elsewhere.
func placedOf(path, run string) bool {
	return filepath.IsAbs(path) && filepath.Clean(path) == path && workspace.Placed(path) && filepath.Base(filepath.Dir(path)) == run
}

// unlinked refuses a path that passes a link or ends in another thing than a folder. What is not
// there passes.
func unlinked(path string) error {
	at := string(filepath.Separator)
	for _, part := range strings.Split(strings.Trim(path, at), at) {
		at = filepath.Join(at, part)
		info, err := os.Lstat(at)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("apfs: %s is a link or no folder", at)
		}
	}
	return nil
}

// Remove deletes a tree of Create, from where it was made and from where it was placed. Nothing of
// the run may still work in it.
func (t *Trees) Remove(_ context.Context, tree workspace.Tree) error {
	root, err := filepath.EvalSymlinks(t.root)
	if err != nil {
		return fmt.Errorf("apfs: %w", err)
	}
	n, err := made(root, tree)
	if err != nil {
		return err
	}
	if n.At != "" {
		if err := remove(n.At); err != nil {
			return fmt.Errorf("apfs: %w", err)
		}
		// The folders that Place made, while they are empty; the project's .worktrees stays.
		run := filepath.Dir(n.At)
		for _, dir := range []string{run, filepath.Dir(run)} {
			_ = syscall.Rmdir(dir)
		}
	}
	return discard(filepath.Join(root, tree.Run))
}

// Place moves a tree beside its project. The marker names the new path before anything is there, so
// that a crash at any step leaves nothing that Remove cannot take away.
func (t *Trees) Place(ctx context.Context, tree workspace.Tree, beside string) (workspace.Tree, error) {
	none := workspace.Tree{}
	root, err := filepath.EvalSymlinks(t.root)
	if err != nil {
		return none, fmt.Errorf("apfs: %w", err)
	}
	n, err := made(root, tree)
	if err != nil {
		return none, err
	}
	dir := filepath.Join(root, tree.Run)
	to := filepath.Join(beside, tree.Run, "tree")
	switch {
	case n.At != "" || tree.Path != filepath.Join(dir, "tree"):
		return none, fmt.Errorf("apfs: the tree of run %s is placed already", tree.Run)
	case !placedOf(to, tree.Run):
		return none, fmt.Errorf("apfs: %s is no folder for trees beside a project", beside)
	}
	if err := unlinked(to); err != nil {
		return none, err
	}
	if _, err := os.Lstat(filepath.Dir(to)); !errors.Is(err, fs.ErrNotExist) {
		return none, fmt.Errorf("apfs: %s is there already", filepath.Dir(to))
	}
	// Written through the tree's own folder: a link the commit holds does not lead it out.
	held, err := os.OpenRoot(tree.Path)
	if err != nil {
		return none, fmt.Errorf("apfs: %w", err)
	}
	defer held.Close()
	if err := held.WriteFile(workspace.Probe, []byte(rand.Text()), 0o644); err != nil {
		return none, fmt.Errorf("apfs: %w", err)
	}
	n.At = to
	if err := mark(dir, n); err != nil {
		return none, err
	}
	if err := ctx.Err(); err != nil {
		return none, err
	}
	// The run's own folder is new: what is there is nobody else's.
	if err := errors.Join(os.MkdirAll(beside, 0o755), unlinked(beside)); err != nil {
		return none, fmt.Errorf("apfs: %w", err)
	}
	if err := os.Mkdir(filepath.Dir(to), 0o755); err != nil {
		return none, fmt.Errorf("apfs: %w", err)
	}
	move := os.Rename
	if t.move != nil {
		move = t.move
	}
	err = move(tree.Path, to)
	// Another volume takes no rename.
	if errors.Is(err, syscall.EXDEV) {
		if err = clone(ctx, tree.Path, to); err == nil {
			err = remove(tree.Path)
		}
	}
	if err != nil {
		return none, fmt.Errorf("apfs: moving the tree of run %s beside the project: %w", tree.Run, err)
	}
	return workspace.Tree{Run: tree.Run, Path: to}, nil
}

// mark puts a new marker in place of the old one, on the disk before anything relies on it.
func mark(dir string, n note) error {
	content, err := json.Marshal(n)
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, marker+".*")
	if err != nil {
		return fmt.Errorf("apfs: %w", err)
	}
	defer os.Remove(file.Name())
	_, err = file.Write(content)
	if err = errors.Join(err, file.Sync(), file.Close()); err != nil {
		return fmt.Errorf("apfs: %w", err)
	}
	if err := os.Rename(file.Name(), filepath.Join(dir, marker)); err != nil {
		return fmt.Errorf("apfs: %w", err)
	}
	folder, err := os.Open(dir)
	if err != nil {
		return fmt.Errorf("apfs: %w", err)
	}
	defer folder.Close()
	return folder.Sync()
}

// discard removes a run's directory without following a link, the marker last but one so that a
// removal that stopped half way can be tried again.
func discard(dir string) error {
	for _, name := range []string{"tree", "carry"} {
		if err := remove(filepath.Join(dir, name)); err != nil {
			return fmt.Errorf("apfs: %w", err)
		}
	}
	return os.RemoveAll(dir)
}

// remove deletes a folder of a run's. A node, or a tool such as Go's module cache, may leave
// directories nobody can empty and files flagged as unchangeable. Links are passed over: both calls
// would follow them.
func remove(path string) error {
	filepath.WalkDir(path, func(path string, d fs.DirEntry, err error) error {
		if d != nil && d.Type()&fs.ModeSymlink == 0 {
			syscall.Chflags(path, 0)
			if d.IsDir() {
				os.Chmod(path, 0o700)
			}
		}
		return nil
	})
	return os.RemoveAll(path)
}
