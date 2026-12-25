package claudecode

// A project whose container a person allowed has its checks run there, by workspace.Containers. No
// agent, git or script of the project goes along. The container writes what it mounts, the project's
// own folder among it, so what git there runs and what Reel reads is compared around the checks.

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"

	"github.com/fapost-reel/reel/domain/verify"
	"github.com/fapost-reel/reel/domain/workspace"
)

// errNoWord reports a command whose end the container did not write down: whether it failed is not
// known, so nothing is judged.
var errNoWord = errors.New("the container did not say how the check ended")

// boxed is the container the checks of an attempt run in.
type boxed struct {
	workspace.Container
	// placed says that Reel put the tree beside the project, so that only this run works in it.
	placed bool
}

func (a *attempt) contained() bool { return a.request.Checks.Place.Kind == verify.InContainer }

// container finds the container the checks are to run in, or says why none can be used.
func (a *attempt) container(ctx context.Context) (*boxed, string) {
	if why := a.request.Checks.Place.Why; why != "" {
		return nil, a.clear(why)
	}
	if a.runtime.Containers == nil {
		return nil, "Reel cannot run checks in a container here"
	}
	c, found, err := a.runtime.Containers.Find(ctx, a.limits.Tree)
	allowed := a.request.Checks.Place.Digest
	switch {
	case errors.Is(err, workspace.ErrDockerSilent):
		return nil, "Docker does not answer: start Docker and verify again"
	case err != nil:
		return nil, a.clear(err.Error())
	case !found:
		return nil, "no container sees this tree: see that Devilbox runs and shares the project's folder; " +
			"a run begun before the container was allowed has to be started anew"
	case allowed == "":
		return nil, fmt.Sprintf("the container %s was not allowed yet: allow it in the project's settings", c.Name)
	case c.Digest() != allowed:
		return nil, fmt.Sprintf("the container %s is not as it was allowed: look at it and allow it again in the project's settings", c.Name)
	case c.Socket:
		return nil, fmt.Sprintf("the container %s holds Docker's socket, which gives its code all of this Mac: take that mount away", c.Name)
	case !c.Running:
		start := "docker start " + c.Name
		if c.StackDir != "" {
			start = "docker compose up -d in " + a.clear(c.StackDir)
		}
		return nil, fmt.Sprintf("the container %s is not running: start it with %s, then verify again", c.Name, start)
	}
	placed := workspace.Placed(a.limits.Tree) && a.limits.Tree != real(a.request.Run.Repository)
	return &boxed{Container: c, placed: placed}, ""
}

// real is a path as it lies, or as it is written where that cannot be asked.
func real(at string) string {
	if at == "" {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(at); err == nil {
		return resolved
	}
	return at
}

// enter waits for the container, which the checks of one attempt use at a time as they share its
// databases, and then looks at it again. why says why it cannot be used.
func (a *attempt) enter(ctx context.Context) (box *boxed, release func(), why string, err error) {
	release = func() {}
	if box, why = a.container(ctx); why != "" {
		return nil, release, why, nil
	}
	held, err := a.alone(ctx, box.ID, "waiting for the checks of another run in this container to end")
	if err != nil {
		return nil, release, "", err
	}
	box, why = a.container(ctx)
	return box, held, why, nil
}

// seen says why the checks may not start in the container: it does not read this tree, or the tests
// could empty a database that the project's .env names.
func (a *attempt) seen(ctx context.Context, box *boxed) string {
	why, err := databaseRefusal(a.request.Checks.Profiles, a.limits.Tree, a.request.Run.Repository, box.Sets)
	switch {
	case err != nil:
		return "the tree cannot be read to see which database its tests use: " + a.clear(err.Error())
	case why != "":
		return why
	}
	switch err := a.runtime.Containers.Sees(ctx, box.Container, a.limits.Tree, box.placed); {
	case errors.Is(err, workspace.ErrOtherCode):
		return fmt.Sprintf("the container %s sees other code than this tree: start the task anew", box.Name)
	case errors.Is(err, workspace.ErrDockerSilent):
		return "Docker does not answer, or the container stopped: start it and verify again"
	case err != nil:
		return a.clear(err.Error())
	}
	return ""
}

// inContainer starts a command of a check in the container: with the words of the check, and of this
// Mac's environment nothing. The state directory is not there, so a command that needs a file of it
// is not run.
func (r *checkRunner) inContainer(ctx context.Context, c verify.Command, stdin, stdout, stderr *os.File) (workspace.Process, error) {
	var dirs []string
	for _, name := range slices.Sorted(maps.Keys(c.Dirs)) {
		if len(c.Dirs[name]) > 0 {
			return nil, errors.New("a command of the checks needs files that the container has not")
		}
		// The command has an empty home folder of its own already.
		if name != "HOME" {
			dirs = append(dirs, name)
		}
	}
	if c.Without != nil || c.Report || len(c.Files) > 0 {
		return nil, errors.New("a command of the checks needs files that the container has not")
	}
	there := func(words []string) []string {
		words = slices.Clone(words)
		for i := range words {
			words[i] = strings.ReplaceAll(words[i], r.a.limits.Tree, r.box.Dir)
		}
		return words
	}
	return r.a.runtime.Containers.Start(ctx, workspace.ContainerCommand{
		Attempt: r.a.request.Attempt, In: r.box.Container, Folder: r.a.limits.Tree, Placed: r.box.placed,
		Args: there(c.Args), Env: there(append([]string{"GOFLAGS=-count=1"}, c.Env...)), Dirs: dirs,
		Stdin: stdin, Stdout: stdout, Stderr: stderr,
	})
}

const (
	// includeLimit bounds the files a config of git is followed to, configLimit what is read of one.
	includeLimit = 50
	configLimit  = 1 << 20
)

// guardedPaths are what git in a folder runs or is led by, and Reel's own files of a project.
var guardedPaths = []string{".git/config", ".git/config.worktree", ".git/commondir", ".git/hooks", ".git/info", ".git/objects/info/alternates", ".reel"}

// guardedFiles is how the guarded files of the tree and of the project's folder stand, by the name
// a person is told. It reads them itself: no git, and no link is followed. A tree that is gone is
// left out: nothing runs git there.
func guardedFiles(tree, repository string) map[string]string {
	out := map[string]string{}
	repository = real(repository)
	folders := map[string]string{tree: ""}
	if repository != "" && repository != tree {
		folders = map[string]string{tree: "<tree>/", repository: ""}
	}
	for folder, prefix := range folders {
		// Two files may be told by one name: what stands there is then all that was found under it.
		tell := func(at, state string) { out[prefix+at] += state + "\n" }
		for _, name := range guardedPaths {
			look(folder, name, tell)
		}
		for _, name := range []string{"config", "config.worktree"} {
			included(folder, filepath.Join(folder, ".git", name), map[string]bool{}, tell)
		}
	}
	return out
}

// look tells what stands at name under folder, and below it. A link or a file on the way is told in
// its place.
func look(folder, name string, tell func(name, state string)) {
	parts := strings.Split(name, "/")
	for i := range parts[:len(parts)-1] {
		on := path.Join(parts[:i+1]...)
		info, err := os.Lstat(filepath.Join(folder, on))
		if errors.Is(err, fs.ErrNotExist) {
			return
		}
		if err != nil || !info.IsDir() {
			tell(on, stands(filepath.Join(folder, on)))
			return
		}
	}
	_ = filepath.WalkDir(filepath.Join(folder, name), func(at string, _ fs.DirEntry, _ error) error {
		if _, err := os.Lstat(at); errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		below, err := filepath.Rel(folder, at)
		if err != nil {
			return err
		}
		tell(filepath.ToSlash(below), stands(at))
		return nil
	})
}

var (
	configSection = regexp.MustCompile(`^\s*\[\s*([A-Za-z0-9.-]+)[^\]]*\]`)
	configPath    = regexp.MustCompile(`(?i)^\s*path\s*=\s*(?:"([^"]*)"|([^;#]*))`)
)

// included tells of the files that a config of git includes, and those include: they lead git as the
// config does. One outside the folder is told by its last name alone.
func included(folder, config string, seen map[string]bool, tell func(name, state string)) {
	if seen[config] || len(seen) >= includeLimit {
		return
	}
	seen[config] = true
	file, err := os.OpenFile(config, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return
	}
	defer file.Close()
	if info, err := file.Stat(); err != nil || !info.Mode().IsRegular() {
		return
	}
	content, _ := io.ReadAll(io.LimitReader(file, configLimit))
	var including bool
	for line := range strings.Lines(string(content)) {
		if m := configSection.FindStringSubmatch(line); m != nil {
			including = strings.EqualFold(m[1], "include") || strings.EqualFold(m[1], "includeIf")
			line = line[len(m[0]):]
		}
		m := configPath.FindStringSubmatch(line)
		if !including || m == nil {
			continue
		}
		at := strings.TrimSpace(m[1] + m[2])
		if rest, ok := strings.CutPrefix(at, "~/"); ok {
			home, _ := os.UserHomeDir()
			at = filepath.Join(home, rest)
		} else if !filepath.IsAbs(at) {
			at = filepath.Join(filepath.Dir(config), at)
		}
		name, err := filepath.Rel(folder, at)
		if err != nil || !filepath.IsLocal(name) {
			name = "included " + filepath.Base(at)
		}
		state := stands(at)
		if to := real(at); to != at {
			state += " to " + stands(to)
		}
		tell(filepath.ToSlash(name), state)
		included(folder, at, seen, tell)
	}
}

// stands is one entry as it is: its kind and rights, and what a file holds or where a link leads.
func stands(at string) string {
	info, err := os.Lstat(at)
	if err != nil {
		return "unreadable"
	}
	switch {
	case info.Mode()&fs.ModeSymlink != 0:
		to, err := os.Readlink(at)
		if err != nil {
			return "unreadable"
		}
		return "link " + to
	case !info.Mode().IsRegular():
		return info.Mode().String()
	}
	// Neither a link nor a pipe put there since is opened.
	file, err := os.OpenFile(at, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "unreadable " + info.Mode().String()
	}
	defer file.Close()
	sum := sha256.New()
	if _, err := io.Copy(sum, file); err != nil {
		return "unreadable " + info.Mode().String()
	}
	return fmt.Sprintf("%s %x", info.Mode(), sum.Sum(nil))
}

// changedSince are the guarded files that stand another way than before.
func changedSince(before, after map[string]string) []string {
	var out []string
	for name, state := range after {
		if before[name] != state {
			out = append(out, name)
		}
	}
	for name := range before {
		if _, ok := after[name]; !ok {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// tampered compares the guarded files with how they stood before the checks, and says of a
// difference both to the one who holds git off the project and in the report.
func (a *attempt) tampered(ctx context.Context, before map[string]string) (*verify.Report, error) {
	changed := changedSince(before, guardedFiles(a.limits.Tree, a.request.Run.Repository))
	if len(changed) == 0 {
		return nil, a.unguard()
	}
	if a.runtime.Tampered != nil {
		if err := a.runtime.Tampered(context.WithoutCancel(ctx), a.request.Run.Repository, changed); err != nil {
			return nil, fmt.Errorf("%s changed while the checks ran, and that cannot be kept: %w", strings.Join(changed, ", "), err)
		}
	}
	if err := a.unguard(); err != nil {
		return nil, err
	}
	report := verify.Unplaced("while the checks ran, what git runs or Reel reads changed; look at it before anything else: " + strings.Join(changed, ", "))
	return &report, nil
}

// keepBefore writes down how the guarded files stand before the first command in the container.
func (a *attempt) keepBefore(files map[string]string) error {
	a.runtime.guarding.Store(a.request.Attempt, true)
	return a.runtime.keepGuard(a.request.Attempt, guard{Repository: a.request.Run.Repository, Tree: a.limits.Tree, Files: files})
}

// unguard forgets the record once the comparison is kept. Where a process of the attempt would not
// stop, the record stays for CompareGuards.
func (a *attempt) unguard() error {
	if a.stopErr != nil {
		a.runtime.guarding.Delete(a.request.Attempt)
		return nil
	}
	return a.runtime.dropGuard(a.request.Attempt)
}

// databaseRefusal reads of the tree on the disk, ignored files too, what verify.DatabaseRefusal
// asks, and of the project's folder its .env. No
// link leads it out of either. sets are the variables of the container that go before the files.
func databaseRefusal(profiles []string, tree, repository string, sets []string) (string, error) {
	root, err := os.OpenRoot(tree)
	if err != nil {
		return "", err
	}
	defer root.Close()
	files := diskTree{root: root, files: map[string]bool{}}
	for _, name := range verify.DatabaseFiles {
		if info, err := root.Lstat(name); err == nil {
			files.files[name] = !info.Mode().IsRegular() && (name != verify.Packages || !info.IsDir())
		} else if !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR) {
			files.files[name] = true
		}
	}
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return "", err
	}
	for _, d := range entries {
		// As this Mac finds them, whatever the case.
		if strings.HasPrefix(strings.ToLower(d.Name()), verify.EnvironmentFiles) {
			files.files[d.Name()] = !d.Type().IsRegular()
		}
	}
	var project verify.Tree
	if repository = real(repository); repository != "" && repository != real(tree) {
		own, err := os.OpenRoot(repository)
		if err != nil {
			return "", err
		}
		defer own.Close()
		of := diskTree{root: own, files: map[string]bool{}}
		if info, err := own.Lstat(".env"); err == nil {
			of.files[".env"] = !info.Mode().IsRegular()
		} else if !errors.Is(err, fs.ErrNotExist) {
			of.files[".env"] = true
		}
		project = of
	}
	return verify.DatabaseRefusal(profiles, files, project, sets)
}

// diskTree is the files of a tree as they lie on the disk.
type diskTree struct {
	root  *os.Root
	files map[string]bool
}

func (t diskTree) Files() map[string]bool           { return t.files }
func (t diskTree) Read(name string) ([]byte, error) { return t.root.ReadFile(name) }
func (diskTree) Shebang(string) string              { return "" }
