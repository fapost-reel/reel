package git

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/attach"
	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/workspace"
	"github.com/fapost-reel/reel/internal/foldergit"
)

// Attaching and detaching make one commit on a branch of its own, from the files of a commit. The
// checkout, its index and its branch are not touched, and the branch comes last and at once: whatever
// breaks off before leaves objects nobody names.

// Move is a planned commit that puts Reel in Jig's place, or Jig back in Reel's.
type Move struct {
	attach.Plan
	// Base is the commit it is made on, On the branch that stands there and Branch the one it makes.
	Base, On, Branch string
	// Mentions are the files that still name Jig's scripts afterwards, for a person to look at.
	Mentions []string
	root     string
	subject  string
}

func notMoved(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{attach.ErrRefused}, args...)...)
}

// PlanAttach works out the commit that attaches Reel to the project whose main folder is root.
func PlanAttach(ctx context.Context, root string) (Move, error) {
	m, tree, err := planAttach(ctx, root)
	if err != nil {
		return Move{}, err
	}
	return m, m.unheld(ctx, tree)
}

// planAttach is PlanAttach before the folder is looked at for what git does not hold.
func planAttach(ctx context.Context, root string) (Move, commitTree, error) {
	m, tree, err := opened(ctx, root, attach.AttachBranch, connectSubject)
	if err != nil {
		return Move{}, tree, err
	}
	if m.Plan, err = attach.Attach(tree); err != nil {
		return Move{}, tree, err
	}
	for i, q := range m.Questions {
		if q.Was == nil && fullHash.MatchString(q.Hash) {
			// What Jig installed is in the history as a rule. Where it is not, only what is there now is shown.
			if was, err := git(ctx, root, nil, "cat-file", "blob", q.Hash); err == nil {
				m.Questions[i].Was = was
			}
		}
	}
	m.Mentions, err = m.mentions(ctx)
	return m, tree, err
}

// PlanDetach works out the commit that takes Reel away and brings Jig back as it was.
func PlanDetach(ctx context.Context, root string) (Move, error) {
	m, tree, err := opened(ctx, root, "reel/detach", "Run the project with Jig again, without Reel")
	if err != nil {
		return Move{}, err
	}
	if err := attach.Attached(tree); err != nil {
		return Move{}, err
	}
	// The newest commit that added the record is the one that attached Reel, also when it was merged as
	// one of its own. The first commit a cut-off history has names no parent.
	out, err := git(ctx, root, nil, "log", "-1", "--no-renames", "--diff-filter=A", "--format=%H %P", m.Base, "--", attach.RecordPath)
	if err != nil {
		return Move{}, err
	}
	of := strings.Fields(string(out))
	if len(of) != 2 {
		return Move{}, notMoved("the history here does not hold the commit that attached Reel and the one before it, from which Jig's files come. "+
			"Fetch the whole history (`git fetch --unshallow`); where it was rewritten, take %s away and run `jig init`", attach.RecordPath)
	}
	put, err := committed(ctx, root, of[0])
	if err != nil {
		return Move{}, err
	}
	before, err := committed(ctx, root, of[1])
	if err != nil {
		return Move{}, err
	}
	if _, hadJig := before.files[jigformat.ManifestPath]; !hadJig {
		m.subject = "Take Reel out of the project"
	}
	if m.Plan, err = attach.Detach(tree, before, put); err != nil {
		return Move{}, err
	}
	return m, m.unheld(ctx, tree)
}

// unheld refuses to write where the folder has something that git does not hold, in the place of a file or
// of a folder above it: the merge would put its own there, and say nothing where git ignores what stood
// there. A path git ignores is refused too, since a colleague may have a file of their own there.
func (m Move) unheld(ctx context.Context, tree commitTree) error {
	var made []string
	for _, c := range m.Preview() {
		if _, held := tree.files[c.Path]; held || c.Mode == "" {
			continue
		}
		made = append(made, c.Path)
		// From the top down, as git makes them: below a link nothing is the project's.
		for i := range c.Path + "/" {
			if i < len(c.Path) && c.Path[i] != '/' {
				continue
			}
			info, err := os.Lstat(filepath.Join(m.root, c.Path[:i]))
			if errors.Is(err, fs.ErrNotExist) {
				break
			}
			if err != nil {
				return err
			}
			if i == len(c.Path) || !info.IsDir() {
				return notMoved("%s stands in the folder and git does not hold it: the merge would write over it. Commit it or move it away first", c.Path[:i])
			}
		}
	}
	if len(made) == 0 {
		return nil
	}
	out, err := git(ctx, m.root, strings.NewReader(strings.Join(made, "\x00")+"\x00"), "check-ignore", "-z", "--stdin", "--no-index")
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return nil
	}
	if err != nil {
		return err
	}
	return notMoved("git ignores %s in this project: a file of their own that somebody has there would be written over by the merge. Take the rule out of .gitignore or .git/info/exclude first",
		strings.Join(strings.Split(strings.Trim(string(out), "\x00"), "\x00"), ", "))
}

// opened reads the commit a move is made on: the default branch, checked out in the main folder of the
// project and not behind what is known of origin's.
func opened(ctx context.Context, root, branch, subject string) (m Move, tree commitTree, err error) {
	m = Move{root: root, Branch: branch, subject: subject}
	text := func(args ...string) string {
		out, _ := git(ctx, root, nil, args...)
		return string(bytes.TrimSpace(out))
	}
	// Where the repository lies is read from its files: git would answer with the stand-in it is given.
	if err := workspace.GitHeld(root); err != nil {
		return m, tree, notMoved("%w", err)
	}
	at, err := foldergit.Find(root)
	switch {
	case errors.Is(err, foldergit.ErrNoRepository):
		return m, tree, notMoved("%s is not a git repository", root)
	case err != nil:
		return m, tree, notMoved("%w", err)
	}
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		return m, tree, err
	}
	if at.Top != real {
		return m, tree, notMoved("%s is not the top folder of its repository", root)
	}
	if at.Git != at.Common {
		return m, tree, notMoved("%s is a second working copy: run this in the project's main folder", root)
	}
	name, found := defaultBranch(text)
	m.On = strings.TrimPrefix(text("symbolic-ref", "-q", "HEAD"), "refs/heads/")
	if m.On == "" || found && m.On != name {
		return m, tree, notMoved("the folder does not stand on %s, the project's default branch: check it out first, or work of another branch would go along", name)
	}
	if m.Base, err = Head(ctx, root); err != nil {
		return m, tree, err
	}
	if origin := text("rev-parse", "--verify", "-q", "refs/remotes/origin/"+m.On); origin != "" {
		if _, err := git(ctx, root, nil, "merge-base", "--is-ancestor", origin, m.Base); err != nil {
			return m, tree, notMoved("%s is behind origin/%s: pull it first", m.On, m.On)
		}
	}
	if text("rev-parse", "--verify", "-q", "refs/heads/"+branch) != "" {
		return m, tree, notMoved("the branch %s is there already: merge it, or remove it with `git branch -D %s` and run this again", branch, branch)
	}
	tree, err = committed(ctx, root, m.Base)
	return m, tree, err
}

// defaultBranch is the name of origin's default branch, else main or master where there is one.
func defaultBranch(text func(args ...string) string) (name string, found bool) {
	name, found = strings.CutPrefix(text("symbolic-ref", "-q", "refs/remotes/origin/HEAD"), "refs/remotes/origin/")
	for _, usual := range []string{"main", "master"} {
		if !found && text("rev-parse", "--verify", "-q", "refs/heads/"+usual) != "" {
			name, found = usual, true
		}
	}
	return name, found
}

// commitTree is a commit's files as the domain reads them.
type commitTree struct {
	ctx     context.Context
	root    string
	files   map[string]attach.File
	entries map[string]entry
}

func committed(ctx context.Context, root, commit string) (commitTree, error) {
	t := commitTree{ctx, root, map[string]attach.File{}, map[string]entry{}}
	entries, err := list(ctx, root, "-r", commit)
	for _, e := range entries {
		t.files[e.path], t.entries[e.path] = attach.File{Mode: e.mode, Blob: e.object}, e
	}
	return t, err
}

func (t commitTree) Files() map[string]attach.File { return t.files }

func (t commitTree) Read(path string) ([]byte, error) {
	e, there := t.entries[path]
	if !there {
		return nil, fmt.Errorf("the commit has no %s", path)
	}
	contents, err := read(t.ctx, t.root, []entry{e})
	return contents[path], err
}

// mentions are the files outside .ai that name Jig's scripts and stay.
func (m Move) mentions(ctx context.Context) ([]string, error) {
	out, err := git(ctx, m.root, nil, "grep", "-lIzF", "-e", ".ai/scripts/", m.Base, "--", ".", ":(exclude).ai")
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var all []string
	for name := range strings.SplitSeq(string(out), "\x00") {
		name = strings.TrimPrefix(name, m.Base+":")
		stays := !slices.ContainsFunc(m.Preview(), func(c attach.Change) bool {
			return c.Path == name && (c.Mode == "" || !bytes.Contains(c.Content, []byte(".ai/scripts/")))
		})
		if name != "" && stays {
			all = append(all, name)
		}
	}
	return all, nil
}

// Commit makes the commit and its branch, once every question has a yes. It names the commit.
func (m Move) Commit(ctx context.Context, yes map[string]bool) (string, error) {
	changes, err := m.Changes(yes)
	if err != nil {
		return "", err
	}
	name, email, err := identity(ctx, m.root)
	if err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp("", "reel-attach")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	env := []string{"GIT_INDEX_FILE=" + filepath.Join(dir, "index"), "GIT_AUTHOR_NAME=" + name, "GIT_AUTHOR_EMAIL=" + email,
		"GIT_COMMITTER_NAME=" + name, "GIT_COMMITTER_EMAIL=" + email}
	do := func(in []byte, args ...string) (string, error) {
		out, err := gitWith(ctx, m.root, env, bytes.NewReader(in), args...)
		return string(bytes.TrimSpace(out)), err
	}
	var index bytes.Buffer
	for _, c := range changes {
		switch {
		case c.Mode == "":
			fmt.Fprintf(&index, "0 %s\t%s\x00", strings.Repeat("0", len(m.Base)), c.Path)
			continue
		case c.Blob == "":
			if c.Blob, err = do(c.Content, "hash-object", "-w", "--stdin"); err != nil {
				return "", err
			}
		}
		fmt.Fprintf(&index, "%s %s\t%s\x00", c.Mode, c.Blob, c.Path)
	}
	if _, err := do(nil, "read-tree", m.Base); err != nil {
		return "", err
	}
	if _, err := do(index.Bytes(), "update-index", "-z", "--index-info"); err != nil {
		return "", err
	}
	tree, err := do(nil, "write-tree")
	if err != nil {
		return "", err
	}
	// What was shown is what is made: git may replace more than it was told.
	made, err := gitWith(ctx, m.root, env, nil, "diff-tree", "-r", "-z", "--no-renames", "--name-only", m.Base, tree)
	if err != nil {
		return "", err
	}
	for name := range strings.SplitSeq(strings.Trim(string(made), "\x00"), "\x00") {
		if name != "" && !slices.ContainsFunc(changes, func(c attach.Change) bool { return c.Path == name }) {
			return "", notMoved("the commit would change %s too, which was not shown", name)
		}
	}
	commit, err := do([]byte(m.subject+"\n"), "commit-tree", tree, "-p", m.Base, "-F", "-")
	if err != nil {
		return "", err
	}
	// The old value of zeros makes a branch and moves none.
	if _, err := do(nil, "update-ref", "--no-deref", "-m", m.subject, "refs/heads/"+m.Branch, commit, strings.Repeat("0", len(commit))); err != nil {
		return "", err
	}
	return commit, nil
}

// identity is who commits in the checkout, by the settings of the person too. It only prints two of
// them, which starts no program, and needs the folder's own: so this one git reads them.
func identity(ctx context.Context, root string) (name, email string, err error) {
	for _, one := range []struct {
		key string
		to  *string
	}{{"user.name", &name}, {"user.email", &email}} {
		cmd := exec.CommandContext(ctx, "git", "-C", root, "config", "--get", one.key)
		// In English whatever this Mac speaks: what git says stands in a sentence of Reel's.
		cmd.Env = []string{"LC_ALL=C", "PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME"), "XDG_CONFIG_HOME=" + os.Getenv("XDG_CONFIG_HOME")}
		// Whoever starts Reel may name other settings than those of the home folder, as a sandbox that closes it does.
		for _, name := range []string{"GIT_CONFIG_GLOBAL", "GIT_CONFIG_NOSYSTEM"} {
			if value, set := os.LookupEnv(name); set {
				cmd.Env = append(cmd.Env, name+"="+value)
			}
		}
		cmd.Err = cmp.Or(workspace.GitHeld(root), cmd.Err)
		out, err := cmd.Output()
		// git ends with 1 where the setting is missing, and with another code where it could not look.
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() != 1 {
			return "", "", notMoved("git could not read %s: %s", one.key, bytes.TrimSpace(exit.Stderr))
		}
		if err != nil && exit == nil {
			return "", "", notMoved("git could not read %s: %w", one.key, err)
		}
		if *one.to = string(bytes.TrimSpace(out)); *one.to == "" {
			return "", "", notMoved("git has no %s for this project; set it with: git config %s \"…\"", one.key, one.key)
		}
	}
	return name, email, nil
}

// Difference shows two texts as git does, without its header.
func Difference(ctx context.Context, was, now []byte) (string, error) {
	dir, err := os.MkdirTemp("", "reel-diff")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	if err := errors.Join(os.WriteFile(filepath.Join(dir, "was"), was, 0o600), os.WriteFile(filepath.Join(dir, "now"), now, 0o600)); err != nil {
		return "", err
	}
	out, err := gitWith(ctx, dir, nil, nil, "diff", "--no-index", "--text", "--no-ext-diff", "--no-textconv", "--no-color", "was", "now")
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		err = nil
	}
	_, body, _ := strings.Cut(string(out), "\n@@")
	if body != "" {
		body = "@@" + body
	}
	return body, err
}
