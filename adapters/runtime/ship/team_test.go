package ship

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/settings"
)

const (
	teamBefore = "# ours\nx.unknown:  1\ngit.branch_template: task/{id}   # ids\n"
	teamAfter  = "# ours\nx.unknown:  1\ngit.branch_template: t/{id}   # ids\n"
	teamBranch = "task/team-settings-0123abcd"
)

// teamWorld is a world whose forge holds a team file, with Reel's copy of its default branch.
func teamWorld(t *testing.T) (*world, nodes.Commit) {
	t.Helper()
	w, _ := copying(t)
	write(t, w.person, settings.TeamFile, teamBefore)
	git(t, w.person, "add", settings.TeamFile)
	git(t, w.person, "commit", "-qm", "settings")
	git(t, w.person, "push", "-q", w.origin, "main")
	return w, nodes.Commit{
		Parent:  fetched(t, w),
		Files:   []nodes.FileEdit{{Path: settings.TeamFile, Had: true, Before: []byte(teamBefore), After: []byte(teamAfter)}},
		Message: "Change the team's settings: git.branch_template\n", At: time.Unix(1_800_000_000, 0),
	}
}

func free() error { return nil }

func built(t *testing.T, w *world, c nodes.Commit) string {
	t.Helper()
	sha, err := w.ship.Build(context.Background(), w.person, c)
	if err != nil {
		t.Fatal(err)
	}
	return sha
}

// What leaves is one commit on the fresh default branch that changes the team's file and nothing
// else, to exactly the bytes the person was shown.
func TestOnlyWhatWasShownIsSent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, c := teamWorld(t)
	// What the person has changed and not committed is none of it.
	write(t, w.person, settings.TeamFile, "forge: none\n")
	write(t, w.person, "code.go", "package b\n")
	before := files(t, w.person)

	sha := built(t, w, c)
	if again := built(t, w, c); again != sha {
		t.Errorf("built again as %s", again)
	}
	if len(git(t, w.origin, "for-each-ref")) == 0 || has(w.origin, sha) {
		t.Fatal("building sent something")
	}
	refused := errors.New("not now")
	if err := w.ship.Push(ctx, w.person, "ada", teamBranch, c, sha, func() error { return refused }); !errors.Is(err, refused) || has(w.origin, sha) {
		t.Fatalf("pushed without leave: %v", err)
	}
	if err := w.ship.Push(ctx, w.person, "ada", teamBranch, c, strings.Repeat("0", 40), free); err == nil || has(w.origin, sha) {
		t.Fatalf("pushed another commit than the recorded one: %v", err)
	}
	for range 2 {
		if err := w.ship.Push(ctx, w.person, "ada", teamBranch, c, sha, free); err != nil {
			t.Fatal(err)
		}
	}
	if got := git(t, w.origin, "rev-parse", "refs/heads/"+teamBranch); got != sha {
		t.Errorf("the branch holds %s", got)
	}
	if got := git(t, w.origin, "diff-tree", "-r", "--name-only", c.Parent, sha); got != settings.TeamFile {
		t.Errorf("changed %q", got)
	}
	if got, err := tryGit(w.origin, "", "cat-file", "blob", sha+":"+settings.TeamFile); err != nil || got != teamAfter {
		t.Errorf("sent %q, %v", got, err)
	}
	if got := git(t, w.origin, "log", "-1", "--format=%P|%an <%ae>|%cn|%B", sha); got != c.Parent+"|Ada Person <ada@example.invalid>|Ada Person|Change the team's settings: git.branch_template" {
		t.Errorf("the commit: %q", got)
	}
	if !maps.Equal(files(t, w.person), before) {
		t.Error("the person's folder changed")
	}

	pull := forge.NewPullRequest{Title: "Change the team's settings", Body: "b", Head: teamBranch, Base: "main"}
	if _, err := w.ship.Open(ctx, w.person, "ada", pull, func() error { return refused }); !errors.Is(err, refused) || len(w.forge.opened) != 0 {
		t.Fatalf("opened without leave: %v", err)
	}
	for range 2 {
		if pr, err := w.ship.Open(ctx, w.person, "ada", pull, free); err != nil || pr.Number != 1 {
			t.Errorf("%+v, %v", pr, err)
		}
	}
	if len(w.forge.opened) != 1 {
		t.Errorf("%d pull requests", len(w.forge.opened))
	}

	// At the level Commit the branch stays in the person's repository, and only it is added.
	if err := w.ship.Keep(ctx, w.person, "task/kept", c, sha, free); err != nil {
		t.Fatal(err)
	}
	if got := git(t, w.person, "rev-parse", "refs/heads/task/kept"); got != sha {
		t.Errorf("kept %s", got)
	}
	whole(t, w.person)
	for name, content := range files(t, w.person) {
		if before[name] != content && !strings.HasPrefix(name, ".git"+string(filepath.Separator)) {
			t.Errorf("%s was written", name)
		}
	}

	// Another's work on the branch stays.
	git(t, w.origin, "update-ref", "refs/heads/task/taken", c.Parent)
	if err := w.ship.Push(ctx, w.person, "ada", "task/taken", c, sha, free); err == nil || git(t, w.origin, "rev-parse", "task/taken") != c.Parent {
		t.Errorf("overwritten: %v", err)
	}
}

// Only a pull request of the branch that holds the change's own commit, and is over, ends it.
func TestAPullRequestThatIsOverIsFound(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, c := teamWorld(t)
	sha := built(t, w, c)
	pull := forge.NewPullRequest{Title: "t", Body: "b", Head: teamBranch, Base: "main"}
	over := func() (forge.PullRequest, bool, bool) {
		t.Helper()
		pr, merged, found, err := w.ship.Ended(ctx, w.person, "ada", teamBranch, sha)
		if err != nil {
			t.Fatal(err)
		}
		return pr, merged, found
	}
	if _, _, found := over(); found {
		t.Error("one was found before any")
	}
	opened, err := w.ship.Open(ctx, w.person, "ada", pull, free)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name          string
		stands        forge.State
		merged, found bool
	}{
		{"open", forge.State{Head: sha}, false, false},
		{"closed", forge.State{Closed: true, Head: sha}, false, true},
		{"merged", forge.State{Merged: true, Head: sha}, true, true},
		{"of another commit", forge.State{Closed: true, Head: c.Parent}, false, false},
	} {
		w.forge.stands, w.forge.over = c.stands, map[int]forge.State{}
		if c.stands.Closed || c.stands.Merged {
			w.forge.over[opened.Number] = c.stands
		}
		pr, merged, found := over()
		if merged != c.merged || found != c.found || found && pr != opened {
			t.Errorf("%s: %+v, merged %v, found %v", c.name, pr, merged, found)
		}
	}
}

type twice struct{ *fakeForge }

func (twice) All(context.Context, forge.Repository, string, string) ([]forge.PullRequest, error) {
	return []forge.PullRequest{{Number: 1}, {Number: 2}}, nil
}

func TestAPullRequestMergedIntoABranch(t *testing.T) {
	t.Parallel()
	w, c := teamWorld(t)
	sha := built(t, w, c)
	w.ship.Forge = twice{w.forge}
	w.forge.over = map[int]forge.State{1: {Merged: true, Head: sha, Base: "main"}, 2: {Merged: true, Head: sha, Base: "staging"}}
	for base, want := range map[string]bool{"main": true, "staging": true, "other": false, "": false} {
		if got, err := w.ship.MergedInto(context.Background(), w.person, "ada", teamBranch, sha, base); err != nil || got != want {
			t.Errorf("%q: %v, %v", base, got, err)
		}
	}
}

// An open pull request is left to Open: nothing that is asked about it, its checks among them, can
// hold the change back.
func TestAnOpenPullRequestIsNotAskedAbout(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, c := teamWorld(t)
	sha := built(t, w, c)
	if _, err := w.ship.Open(ctx, w.person, "ada", forge.NewPullRequest{Title: "t", Body: "b", Head: teamBranch, Base: "main"}, free); err != nil {
		t.Fatal(err)
	}
	w.forge.unread = errors.New("the checks cannot be read")
	if _, _, found, err := w.ship.Ended(ctx, w.person, "ada", teamBranch, sha); found || err != nil {
		t.Errorf("found %v, %v", found, err)
	}
}

// The default branch may move for any other reason, and the change then goes on from its new tip.
// Where the file itself is another than the one shown, nothing is built.
func TestAChangeIsNotBuiltOnAnotherFile(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, c := teamWorld(t)
	absent := c
	absent.Files = []nodes.FileEdit{{Path: settings.TeamFile, After: []byte(teamAfter)}}
	if _, err := w.ship.Build(ctx, w.person, absent); !errors.Is(err, nodes.ErrFileChanged) {
		t.Errorf("a file that was not there: %v", err)
	}
	advance(w, "other.txt")
	c.Parent = fetched(t, w)
	sha := built(t, w, c)
	if err := w.ship.Push(ctx, w.person, "ada", teamBranch, c, sha, free); err != nil {
		t.Fatal(err)
	}
	if got := git(t, w.origin, "diff-tree", "-r", "--name-only", c.Parent, sha); got != settings.TeamFile {
		t.Errorf("changed %q", got)
	}

	theirs := filepath.Join(t.TempDir(), "theirs")
	git(t, w.person, "clone", "-q", w.origin, theirs)
	write(t, theirs, settings.TeamFile, teamBefore+"forge: auto\n")
	git(t, theirs, "commit", "-qam", "theirs")
	git(t, theirs, "push", "-q", "origin", "main")
	c.Parent = fetched(t, w)
	if _, err := w.ship.Build(ctx, w.person, c); !errors.Is(err, nodes.ErrFileChanged) {
		t.Errorf("the file moved: %v", err)
	}
	content, had, err := w.ship.TeamFile(ctx, w.person, c.Parent)
	if err != nil || !had || string(content) != teamBefore+"forge: auto\n" {
		t.Errorf("%q, %v, %v", content, had, err)
	}
}

// A path is carried into a tree that has the commit's rules of what git ignores, and none of this
// checkout's own.
func TestCarriedPathsAreJudgedByTheCommit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newWorld(t)
	write(t, w.person, ".gitignore", "node_modules/\nvendor/\n*.env\nbuild/\n!build/keep\n")
	write(t, w.person, "web/.gitignore", "cache/\n")
	write(t, w.person, "tracked/file", "x\n")
	git(t, w.person, "add", "-A")
	git(t, w.person, "commit", "-qm", "rules")
	commit := git(t, w.person, "rev-parse", "HEAD")
	write(t, w.person, ".git/info/exclude", "local/\n")
	write(t, w.person, ".gitignore", "node_modules/\nvendor/\n*.env\nunsaved/\n")
	for _, path := range []string{"node_modules/a/vendor/x", "web/node_modules/x", "web/cache/x", "local/x", "unsaved/x", "src/vendor/x", "build/keep", "a/b/c/d/e/node_modules/x", ".env"} {
		write(t, w.person, path, "x\n")
	}
	// A link is carried as what it leads to, so it is judged so, and one that leads out not at all.
	for link, to := range map[string]string{"vendor": "node_modules", "away.env": t.TempDir()} {
		if err := os.Symlink(to, filepath.Join(w.person, link)); err != nil {
			t.Fatal(err)
		}
	}

	got, err := w.ship.Carried(ctx, w.person, commit, []string{"node_modules", "vendor", "web/cache", "absent/node_modules", ".env", "local", "unsaved", "src", "tracked", "away.env", "build"})
	if err != nil {
		t.Fatal(err)
	}
	said := map[string][2]bool{}
	for _, p := range got {
		said[p.Path] = [2]bool{p.Ignored, p.Present}
		if !p.Ignored && p.Why == "" {
			t.Errorf("%s: no reason", p.Path)
		}
	}
	for path, want := range map[string][2]bool{
		"node_modules": {true, true}, "web/cache": {true, true}, "absent/node_modules": {true, false}, ".env": {true, true},
		"local": {false, true}, "unsaved": {false, true}, "src": {false, true}, "tracked": {false, true},
		"vendor": {true, true}, "away.env": {false, true},
		// Git takes nothing back from a folder it ignores, so there is nothing in it to look for.
		"build": {true, true},
	} {
		if said[path] != want {
			t.Errorf("%s: ignored and present %v, want %v", path, said[path], want)
		}
	}
	found, err := w.ship.Found(ctx, w.person, commit)
	if want := []string{"node_modules", "src/vendor", "web/node_modules"}; err != nil || !slices.Equal(found, want) {
		t.Errorf("found %q, %v", found, err)
	}
}

// Without origin there is only what the checkout knows.
func TestWhetherThereIsAnOrigin(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newWorld(t)
	if has, err := w.ship.HasOrigin(ctx, w.person); err != nil || !has {
		t.Errorf("%v, %v", has, err)
	}
	git(t, w.person, "remote", "remove", "origin")
	if has, err := w.ship.HasOrigin(ctx, w.person); err != nil || has {
		t.Errorf("removed: %v, %v", has, err)
	}
	main := git(t, w.person, "rev-parse", "main")
	git(t, w.person, "checkout", "-q", "-b", "feature")
	git(t, w.person, "commit", "-q", "--allow-empty", "-m", "unfinished")
	if branch, tip, err := w.ship.LocalDefault(ctx, w.person); err != nil || branch != "main" || tip != main {
		t.Errorf("%q at %q, %v", branch, tip, err)
	}
}

// A name is taken on the forge by a branch of it or below it, fetched or not.
func TestABranchNameTheForgeHas(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, c := teamWorld(t)
	git(t, w.origin, "update-ref", "refs/heads/task/a", c.Parent)
	git(t, w.origin, "update-ref", "refs/heads/task/b/below", c.Parent)
	git(t, w.origin, "update-ref", "refs/heads/other/task/c", c.Parent)
	for name, want := range map[string]bool{"task/a": true, "task/b": true, "task/c": false, "task/d": false} {
		if taken, err := w.ship.BranchOnForge(ctx, w.person, "ada", name); err != nil || taken != want {
			t.Errorf("%s: taken %v, %v", name, taken, err)
		}
		tips, err := w.ship.BranchTipsOnForge(ctx, w.person, "ada", name)
		if err != nil || (len(tips) > 0) != want || want && (tips[0].Commit != c.Parent || !strings.HasPrefix(tips[0].Name, name)) {
			t.Errorf("%s: tips %+v, %v", name, tips, err)
		}
	}
}

// The file of a person's own settings of Jig, which may hold a token, is no path to carry, nor is a
// folder that holds it, however it is written or reached.
func TestAPersonsOwnSettingsAreNotCarried(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newWorld(t)
	write(t, w.person, ".gitignore", ".ai/\nown\nhome\nnode_modules/\n")
	git(t, w.person, "add", ".gitignore")
	git(t, w.person, "commit", "-qm", "rules")
	write(t, w.person, ".ai/config.local.yaml", "x: 1\n")
	write(t, w.person, ".ai/cache/x", "x\n")
	// One leads to the folder itself, the other to the whole repository, which holds it too.
	for link, to := range map[string]string{"own": ".ai", "home": "."} {
		if err := os.Symlink(to, filepath.Join(w.person, link)); err != nil {
			t.Fatal(err)
		}
	}
	got, err := w.ship.Carried(ctx, w.person, git(t, w.person, "rev-parse", "HEAD"),
		[]string{".ai/config.local.yaml", ".AI/Config.Local.yaml", ".ai", ".Ai", "own", "home", ".ai/cache"})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range got {
		refused := p.Path != ".ai/cache"
		if p.Ignored == refused || refused && !strings.Contains(p.Why, "config.local.yaml") {
			t.Errorf("%+v", p)
		}
	}
}
