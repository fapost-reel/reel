package apfs

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/sandbox/seatbelt"
	"github.com/fapost-reel/reel/domain/settings"
	"github.com/fapost-reel/reel/domain/workspace"
)

// filled is a project whose commit holds the ignore rules and the files, and a tree of it.
type filled struct {
	t             *testing.T
	trees         *Trees
	project, repo string
	commit        string
	tree          workspace.Tree
}

// filling makes the tree as Create does, with the paths a team's file names.
func filling(t *testing.T, ignored string, committed map[string]string, carry ...string) *filled {
	t.Helper()
	repo, _ := repository(t)
	write(t, filepath.Join(repo, ".gitignore"), ignored)
	git(t, repo, "add", ".gitignore")
	for name, content := range committed {
		write(t, filepath.Join(repo, name), content)
		git(t, repo, "add", "-f", name)
	}
	git(t, repo, "commit", "-qm", "files")
	f := &filled{t: t, project: repo, repo: repo, commit: git(t, repo, "rev-parse", "HEAD")}
	f.trees, _ = newTrees(t)
	f.create(carry...)
	return f
}

func (f *filled) create(carry ...string) {
	f.t.Helper()
	tree, err := f.trees.Create(context.Background(), "run-1", f.repo, f.project, f.commit, carry)
	if err != nil {
		f.t.Fatal(err)
	}
	f.tree = tree
}

// theirs writes a file of the project's folder.
func (f *filled) theirs(name, content string) {
	f.t.Helper()
	write(f.t, filepath.Join(f.project, name), content)
}

func (f *filled) link(to, name string) {
	f.t.Helper()
	if err := os.Symlink(to, filepath.Join(f.project, name)); err != nil {
		f.t.Fatal(err)
	}
}

func (f *filled) fill(paths ...string) []workspace.Left {
	f.t.Helper()
	var d settings.Derived
	for _, path := range paths {
		d.Carry = append(d.Carry, settings.DerivedPath{Path: path, Install: "make it"})
	}
	return f.derived(d)
}

func (f *filled) derived(d settings.Derived) []workspace.Left {
	f.t.Helper()
	left, err := f.trees.Fill(context.Background(), f.tree, f.project, d)
	if err != nil {
		f.t.Fatal(err)
	}
	// Nothing is left beside the tree, and nothing of the tree counts as a change.
	if _, err := os.Lstat(filepath.Join(filepath.Dir(f.tree.Path), "carry")); !errors.Is(err, fs.ErrNotExist) {
		f.t.Errorf("the staging folder is left: %v", err)
	}
	if status := git(f.t, f.tree.Path, "status", "--porcelain", "--untracked-files=all"); status != "" {
		f.t.Errorf("the tree has a change: %q", status)
	}
	for _, l := range left {
		if strings.Contains(l.What, f.project) || strings.Contains(l.What, filepath.Dir(f.tree.Path)) || strings.ContainsAny(l.What, "\n\t") {
			f.t.Errorf("said %q", l.What)
		}
	}
	return left
}

func (f *filled) has(name string) bool {
	_, err := os.Lstat(filepath.Join(f.tree.Path, name))
	return err == nil
}

// said checks that each line has its words, in the order of the lines.
func said(t *testing.T, left []workspace.Left, want ...[]string) {
	t.Helper()
	if len(left) != len(want) {
		t.Fatalf("%d lines, want %d: %+v", len(left), len(want), left)
	}
	for i, words := range want {
		for _, word := range words {
			if !strings.Contains(left[i].What, word) {
				t.Errorf("%q says nothing of %q", left[i].What, word)
			}
		}
	}
}

func TestFillTakesAFolderWhole(t *testing.T) {
	t.Parallel()
	f := filling(t, "data/\nnode_modules/\n", nil)
	f.theirs("data/data/x", "x\n")
	f.theirs("web/node_modules/dep/index.js", "dep\n")
	f.link("index.js", "web/node_modules/dep/alias")
	said(t, f.fill("data", "web/node_modules"))
	if got := read(t, filepath.Join(f.tree.Path, "data", "data", "x")); got != "x\n" || f.has("data/data/data") {
		t.Errorf("data: %q", got)
	}
	if to, err := os.Readlink(filepath.Join(f.tree.Path, "web", "node_modules", "dep", "alias")); err != nil || to != "index.js" {
		t.Errorf("the link: %q, %v", to, err)
	}
}

// Only an empty place is filled: what worktree.carry put there, or the commit holds, stays.
func TestFillLeavesWhatTheTreeHas(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		committed map[string]string
		carry     []string
		want      [][]string
	}{
		// The queue drops such a path; given it all the same, the folder stays as it is and the run goes on.
		"carried whole": {nil, []string{"vendor"}, [][]string{{"vendor", "a part of it"}}},
		"a part":        {nil, []string{"vendor/acme/pkg"}, [][]string{{"vendor", "a part of it", "the rest was not taken"}}},
		"the commit's":  {map[string]string{"vendor/.gitkeep": ""}, nil, nil},
	} {
		ctx := context.Background()
		repo, _ := repository(t)
		write(t, filepath.Join(repo, ".gitignore"), "vendor/*\n!vendor/.gitkeep\n")
		git(t, repo, "add", ".gitignore")
		for file, content := range c.committed {
			write(t, filepath.Join(repo, file), content)
			git(t, repo, "add", "-f", file)
		}
		git(t, repo, "commit", "-qm", "files")
		write(t, filepath.Join(repo, "vendor", "acme", "pkg", "a"), "a\n")
		write(t, filepath.Join(repo, "vendor", "other", "b"), "b\n")
		trees, _ := newTrees(t)
		tree, err := trees.Create(ctx, "run-1", repo, repo, git(t, repo, "rev-parse", "HEAD"), c.carry)
		if err != nil {
			t.Fatal(err)
		}
		left, err := trees.Fill(ctx, tree, repo, settings.Derived{Carry: []settings.DerivedPath{{Path: "vendor"}}})
		if err != nil {
			t.Fatal(err)
		}
		t.Run(name, func(t *testing.T) { said(t, left, c.want...) })
	}
}

// A path below one that was just taken is there already, and nothing of it is missing.
func TestFillTakesAPathOnce(t *testing.T) {
	t.Parallel()
	f := filling(t, "data/\n", nil)
	f.theirs("data/sub/x", "x\n")
	said(t, f.fill("data", "data/sub"))
	if !f.has("data/sub/x") {
		t.Error("data is not in the tree")
	}
}

// A person's own settings of Jig may lie in a project below a carried folder, and be reached through a
// link that is carried, stands in the commit or stands in the project's folder alone.
func TestAPersonsNestedSettingsStayOutOfATree(t *testing.T) {
	t.Parallel()
	const rules = "packages/\nnode_modules/\nconf/\nshared/\n/.ai\n"
	for name, c := range map[string]struct {
		// files hold a person's settings; links are of the project's folder, committed of the commit too.
		files            []string
		links, committed map[string]string
		carry            []string
	}{
		"nested":          {[]string{"packages/lib/.ai/config.local.yaml", "node_modules/dep/.AI/config.local.yaml"}, nil, nil, []string{"packages", "node_modules"}},
		"named":           {[]string{"packages/lib/.ai/config.local.yaml"}, nil, nil, []string{"packages/lib/.ai"}},
		"a named link":    {[]string{"packages/settings/config.local.yaml"}, map[string]string{"packages/lib/.ai": "../settings"}, nil, []string{"packages/lib/.ai"}},
		"a link inside":   {[]string{"packages/settings/config.local.yaml"}, map[string]string{"packages/lib/.ai": "../settings"}, nil, []string{"packages"}},
		"a linked file":   {[]string{"packages/settings/mine.yaml"}, map[string]string{"packages/lib/.ai/config.local.yaml": "../../settings/mine.yaml"}, nil, []string{"packages"}},
		"two folders":     {[]string{"shared/config.local.yaml"}, map[string]string{"packages/lib/.ai": "../../shared"}, nil, []string{"packages", "shared"}},
		"a committed one": {[]string{"shared/config.local.yaml"}, nil, map[string]string{"lib/.ai": "../shared"}, []string{"shared"}},
		"the project's":   {[]string{"conf/config.local.yaml"}, map[string]string{".ai": "conf"}, nil, []string{"conf"}},
		// <project> stands for the project's folder: a link may be written with its whole path.
		"a whole path":              {[]string{"packages/settings/config.local.yaml"}, map[string]string{"packages/lib/.ai": "<project>/packages/settings"}, nil, []string{"packages"}},
		"a whole path to the file":  {[]string{"packages/settings/mine.yaml"}, map[string]string{"packages/lib/.ai/config.local.yaml": "<project>/packages/settings/mine.yaml"}, nil, []string{"packages"}},
		"a whole path, other case":  {[]string{"packages/settings/config.local.yaml"}, map[string]string{"packages/lib/.ai": "<PROJECT>/Packages/settings"}, nil, []string{"packages"}},
		"a whole path, other alias": {[]string{"packages/settings/config.local.yaml"}, map[string]string{"packages/lib/.ai": "<alias>/packages/settings"}, nil, []string{"packages"}},
		"a committed whole path":    {[]string{"shared/config.local.yaml"}, nil, map[string]string{"lib/.ai": "<project>/shared"}, []string{"shared"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for _, by := range []string{"the team", "a profile"} {
				f := filling(t, rules, nil)
				lay := func(links map[string]string) {
					for at, to := range links {
						to = strings.NewReplacer("<project>", f.project, "<PROJECT>", strings.ToUpper(f.project),
							"<alias>", strings.TrimPrefix(f.project, "/private")).Replace(to)
						if err := os.MkdirAll(filepath.Dir(filepath.Join(f.project, at)), 0o755); err != nil {
							t.Fatal(err)
						}
						f.link(to, at)
					}
				}
				for _, file := range c.files {
					f.theirs(file, "token: lantern\n")
					f.theirs(filepath.Join(filepath.Dir(file), "rest"), "rest\n")
				}
				lay(c.links)
				lay(c.committed)
				for at := range c.committed {
					git(t, f.repo, "add", "-f", at)
					git(t, f.repo, "commit", "-qm", "link")
				}
				f.commit = git(t, f.repo, "rev-parse", "HEAD")
				named := map[bool][]string{true: c.carry}[by == "the team"]
				tree, err := f.trees.Create(context.Background(), "run-2", f.repo, f.project, f.commit, named)
				if err != nil {
					t.Fatal(err)
				}
				f.tree = tree
				if by == "a profile" {
					// A path that leads into .ai is not taken at all.
					if left := f.fill(c.carry...); len(left) == 0 {
						t.Error("nothing was said")
					}
				}
				kept := 0
				err = filepath.WalkDir(tree.Path, func(at string, d fs.DirEntry, err error) error {
					if err != nil || !d.Type().IsRegular() {
						return err
					}
					if d.Name() == "rest" {
						kept++
					}
					if strings.Contains(read(t, at), "lantern") {
						t.Errorf("%s brought %s", by, strings.TrimPrefix(at, tree.Path))
					}
					return nil
				})
				if err != nil || by == "the team" && kept != len(c.files) {
					t.Errorf("%s: %d of the rest, %v", by, kept, err)
				}
				for _, file := range c.files {
					if got := read(t, filepath.Join(f.project, file)); got != "token: lantern\n" {
						t.Errorf("the project's %s: %q", file, got)
					}
				}
			}
		})
	}
}

// A folder that nobody may write in gives its settings up too, and stays as closed as it was.
func TestAPersonsSettingsLeaveAClosedFolder(t *testing.T) {
	t.Parallel()
	f := filling(t, "packages/\n", nil)
	f.theirs("packages/lib/.ai/config.local.yaml", "token: lantern\n")
	f.theirs("packages/lib/.ai/rest", "rest\n")
	closed := filepath.Join(f.project, "packages/lib/.ai")
	if err := os.Chmod(closed, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(closed, 0o755) })
	said(t, f.fill("packages"), []string{"packages/lib/.ai/config.local.yaml", "own settings"})
	if f.has("packages/lib/.ai/config.local.yaml") || !f.has("packages/lib/.ai/rest") {
		t.Error("the settings are in the tree, or the rest is not")
	}
	copied := filepath.Join(f.tree.Path, "packages/lib/.ai")
	if info, err := os.Stat(copied); err != nil || info.Mode().Perm() != 0o555 {
		t.Errorf("the folder: %v, %v", info, err)
	}
	t.Cleanup(func() { os.Chmod(copied, 0o755) })
}

// One file may have two names in the project's folder: a folder that is carried by way of a link, and a
// file with a second hard link. A copy of it is the person's under either.
func TestAPersonsSettingsStayOutUnderAnotherName(t *testing.T) {
	t.Parallel()
	for name, lay := range map[string]func(f *filled){
		"a folder": func(f *filled) {
			f.theirs("shared/config.local.yaml", "token: lantern\n")
			f.link("shared", "conf")
			f.link("../../shared", "packages/lib/.ai")
		},
		"a file": func(f *filled) {
			f.theirs("packages/lib/.ai/config.local.yaml", "token: lantern\n")
			f.theirs("conf/rest", "rest\n")
			if err := os.Link(filepath.Join(f.project, "packages/lib/.ai/config.local.yaml"), filepath.Join(f.project, "conf/mine.yaml")); err != nil {
				f.t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := filling(t, "packages/\nconf\nshared\n", nil)
			f.theirs("packages/lib/rest", "rest\n")
			lay(f)
			tree, err := f.trees.Create(context.Background(), "run-2", f.repo, f.project, f.commit, []string{"packages", "conf"})
			if err != nil {
				t.Fatal(err)
			}
			f.tree = tree
			if !f.has("conf") || !f.has("packages/lib/rest") {
				t.Error("a folder is missing")
			}
			for _, file := range []string{"conf/config.local.yaml", "conf/mine.yaml", "packages/lib/.ai/config.local.yaml"} {
				if _, err := os.Stat(filepath.Join(tree.Path, file)); err == nil {
					t.Errorf("%s is in the tree", file)
				}
			}
		})
	}
}

// A file of the commit is the commit's, whatever its name, and an application's file of that name is no
// setting of Jig.
func TestOnlySettingsOfJigAreLeftOut(t *testing.T) {
	t.Parallel()
	f := filling(t, "app/\n", map[string]string{"lib/.ai/config.local.yaml": "committed\n"}, "app")
	f.theirs("app/config.local.yaml", "app\n")
	tree, err := f.trees.Create(context.Background(), "run-2", f.repo, f.project, f.commit, []string{"app"})
	if err != nil {
		t.Fatal(err)
	}
	f.tree = tree
	said(t, f.fill())
	if !f.has("app/config.local.yaml") || !f.has("lib/.ai/config.local.yaml") {
		t.Error("a file is missing")
	}
}

func TestFillLeavesOutWhatGitWouldSee(t *testing.T) {
	t.Parallel()
	f := filling(t, "*.o\nhalf/*\n!half/seen\n", nil)
	f.theirs("scratch/a", "a\n")
	f.theirs("mix/a.o", "a\n")
	f.theirs("half/hidden", "h\n")
	f.theirs("half/seen", "s\n")
	f.theirs("plain", "p\n")
	// A rule of this checkout alone is not in the tree.
	write(t, filepath.Join(f.project, ".git", "info", "exclude"), "local/\n")
	f.theirs("local/a", "a\n")
	// A folder that ignores itself, or of which a rule ignores every file, is seen by nobody.
	f.theirs(".venv/.gitignore", "*\n")
	f.theirs(".venv/bin/python", "p\n")
	said(t, f.fill(".venv", "mix"))
	if !f.has(".venv/bin/python") || !f.has("mix/a.o") {
		t.Error("a folder git does not see is not in the tree")
	}
	paths := []string{"scratch", "half", "plain", "local"}
	var want [][]string
	for _, path := range paths {
		want = append(want, []string{path, "git does not ignore", ".gitignore"})
	}
	said(t, f.fill(paths...), want...)
	for _, path := range paths {
		if f.has(path) {
			t.Errorf("%s is in the tree", path)
		}
	}
	if got := read(t, filepath.Join(f.project, "half", "seen")); got != "s\n" {
		t.Errorf("the project's: %q", got)
	}
}

func TestFillTakesNoSecrets(t *testing.T) {
	t.Parallel()
	f := filling(t, ".env*\n.ENV*\nconfig\nkeys\npackages/\nnode_modules/\n", nil)
	f.theirs(".env", "A=lantern\n")
	f.theirs(".ENV.local", "A=lantern\n")
	f.theirs(".env.d/key", "lantern\n")
	f.link(".env", "config")
	f.link(".env.d", "keys")
	f.theirs("packages/app/code", "c\n")
	f.theirs("packages/app/.env", "A=lantern\n")
	f.theirs("packages/.Env.testing/key", "lantern\n")
	// A folder of packages named itself is taken as it was published; the project's own may be named so too.
	f.theirs("packages/vendor/.env", "A=lantern\n")
	f.theirs("node_modules/dep/.env", "published\n")
	left := f.fill(".env", ".ENV.local", "config", "keys/key", "packages", "node_modules")
	said(t, left, []string{".env", "may hold secrets", "worktree.carry"}, []string{".ENV.local", "secrets"}, []string{"config"},
		[]string{"keys/key", "secrets"}, []string{"packages", ".env", "secrets"})
	for _, name := range []string{".env", ".ENV.local", "config", "keys", "packages/app/.env", "packages/.Env.testing", "packages/vendor/.env"} {
		if f.has(name) {
			t.Errorf("%s is in the tree", name)
		}
	}
	for _, name := range []string{"packages/app/code", "node_modules/dep/.env"} {
		if !f.has(name) {
			t.Errorf("%s is not in the tree", name)
		}
	}
	// The project keeps its own.
	for _, name := range []string{"packages/app/.env", "packages/.Env.testing/key"} {
		if _, err := os.Lstat(filepath.Join(f.project, name)); err != nil {
			t.Error(err)
		}
	}
}

func TestFillLeavesOutWhatMayNotBeTaken(t *testing.T) {
	t.Parallel()
	f := filling(t, "away\ninside\ncache/\nvendor/\nblocked/\n.ai/\nowned\n", map[string]string{"blocked": "a file\n"})
	f.theirs("cache/a", "a\n")
	f.theirs("vendor/a", "a\n")
	f.theirs(".ai/x", "x\n")
	outside := real(t)
	write(t, filepath.Join(outside, "a"), "a\n")
	f.link(outside, "away")
	f.link("cache", "inside")
	f.link(".ai", "owned")
	outer := filepath.Join(outside, "a")
	left := f.fill(outer, "../x", ".ai/x", "away/a", "inside", "owned/x", "blocked/deep", "missing", "vendor")
	said(t, left, []string{"not taken"}, []string{"../x", "not taken"}, []string{".ai/x", "not taken"}, []string{"away/a", "outside"},
		[]string{"inside", "link"}, []string{"owned/x"}, []string{"blocked/deep", "commit"}, []string{"missing", "`make it`"})
	for _, name := range []string{"away", "inside", "owned", ".ai/x", "missing"} {
		if f.has(name) {
			t.Errorf("%s is in the tree", name)
		}
	}
	if got := read(t, filepath.Join(f.tree.Path, "vendor", "a")); got != "a\n" {
		t.Errorf("the path after them: %q", got)
	}
	// A tree that is not Reel's is not filled.
	for _, tree := range []workspace.Tree{{Run: "run-1", Path: f.project}, {Run: "x", Path: f.tree.Path}} {
		if _, err := f.trees.Fill(context.Background(), tree, f.project, settings.Derived{Carry: []settings.DerivedPath{{Path: "vendor"}}}); err == nil {
			t.Errorf("%+v was filled", tree)
		}
	}
}

func TestFillSaysThatALockDiffers(t *testing.T) {
	t.Parallel()
	f := filling(t, "vendor/\n", map[string]string{"composer.lock": "one\n", "yarn.lock": "same\n", "bun.lockb": "committed\n"})
	f.theirs("composer.lock", "two\n")
	f.theirs("vendor/a", "a\n")
	if err := os.Remove(filepath.Join(f.project, "bun.lockb")); err != nil {
		t.Fatal(err)
	}
	left := f.derived(settings.Derived{Carry: []settings.DerivedPath{{Path: "vendor"}}, Locks: []string{"composer.lock", "yarn.lock", "bun.lockb", "absent", "../x"}})
	said(t, left, []string{"composer.lock", "may be old"})
}

// Each path gets its line, a copy that did not end in time included, and the tree stays good.
func TestFillEndsInTime(t *testing.T) {
	t.Parallel()
	f := filling(t, "node_modules/\nvendor/\n", nil)
	f.theirs("node_modules/a", "a\n")
	f.theirs("vendor/a", "a\n")
	f.trees.filling = time.Nanosecond
	said(t, f.fill("node_modules", "vendor"), []string{"node_modules", "too long"}, []string{"vendor", "too long"})
	if f.has("node_modules") || f.has("vendor") {
		t.Error("a folder is in the tree")
	}
	f.trees.filling = 0
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	d := settings.Derived{Carry: []settings.DerivedPath{{Path: "node_modules"}}}
	if _, err := f.trees.Fill(ctx, f.tree, f.project, d); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}

func TestFillLeavesNoHalf(t *testing.T) {
	t.Parallel()
	f := filling(t, "node_modules/\n", nil)
	f.theirs("node_modules/a", "a\n")
	f.theirs("node_modules/closed/b", "b\n")
	closed := filepath.Join(f.project, "node_modules", "closed")
	if err := os.Chmod(closed, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(closed, 0o755) })
	left := f.fill("node_modules")
	said(t, left, []string{"node_modules", "failed"})
	if left[0].Err == nil || f.has("node_modules") {
		t.Errorf("%v, in the tree: %t", left[0].Err, f.has("node_modules"))
	}
}

// What an agent writes into a filled folder stays in its tree, and no link there leads it back into the
// project's folder.
func TestWhatIsFilledIsTheTreesOwn(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := filling(t, "node_modules/\n", nil)
	f.theirs("node_modules/dep/index.js", "dep\n")
	f.theirs("kept", "kept\n")
	f.link(filepath.Join(f.project, "kept"), "node_modules/dep/back")
	said(t, f.fill("node_modules"))
	box := seatbelt.New()
	state := real(t)
	limits := workspace.Limits{Attempt: "fill-test", Tree: f.tree.Path, State: state}
	defer box.Stop(ctx, limits.Attempt)
	run := func(script string) error {
		_, err := box.Run(ctx, limits, workspace.Command{Path: "/bin/sh", Args: []string{"-c", script}, Env: []string{"PATH=/usr/bin:/bin"}})
		return err
	}
	if err := run("echo agent > node_modules/dep/index.js"); err != nil {
		t.Fatalf("control: %v", err)
	}
	if err := run("cat node_modules/dep/back"); err == nil {
		t.Error("the project's file is read through the link")
	}
	if err := run("echo agent > node_modules/dep/back"); err == nil {
		t.Error("the project's file is written through the link")
	}
	if err := run("rm -r node_modules"); err != nil {
		t.Errorf("removing: %v", err)
	}
	for name, want := range map[string]string{"node_modules/dep/index.js": "dep\n", "kept": "kept\n"} {
		if got := read(t, filepath.Join(f.project, name)); got != want {
			t.Errorf("the project's %s: %q", name, got)
		}
	}
}
