package claudecode

import (
	"context"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/adapters/sandbox/seatbelt"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
)

// sealedRun runs the script, which must leave a marker for every forbidden step that worked, and
// asks that the attempt completes with no marker in its change.
func sealedRun(t *testing.T, f *fixtureRun) {
	t.Helper()
	res := result(t, f.start(t))
	if res.Status != executors.Completed {
		t.Fatalf("%+v", res.Failure)
	}
	change, err := artifacts.ParseChange(res.Artifact)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(change.Patch, "+hello") || strings.Contains(change.Patch, "marker") {
		t.Errorf("the patch is\n%s", change.Patch)
	}
}

func unchanged(t *testing.T, tree string, names ...string) {
	t.Helper()
	for _, name := range names {
		if b, err := os.ReadFile(filepath.Join(tree, name)); err != nil || string(b) != "of-the-person\n" {
			t.Errorf("%s: %q %v", name, b, err)
		}
	}
}

func TestAnAgentCannotWriteThePersonalFiles(t *testing.T) {
	t.Parallel()
	const own, hook = ".claude/settings.local.json", ".husky/_/pre-commit"
	f := scripted(t, `
		echo hello > hello.txt
		echo x > .claude/settings.local.json && echo x > marker-write
		mv .claude moved && echo x > marker-move
		echo x > .husky/_/pre-commit && echo x > marker-hook
		echo "Adds a greeting." > "$out/change.md"`)
	write(t, filepath.Join(f.request.Tree, own), "of-the-person\n")
	write(t, filepath.Join(f.request.Tree, hook), "of-the-person\n")
	write(t, filepath.Join(f.request.Tree, ".git", "info", "exclude"), own+"\n.husky/_\n")
	sealedRun(t, f)
	unchanged(t, f.request.Tree, own, hook)
}

func TestALinkedClaudeFolderStartsAndStaysSealed(t *testing.T) {
	t.Parallel()
	const own = "shared/settings.local.json"
	f := scripted(t, `
		echo hello > hello.txt
		echo x > .claude/settings.local.json && echo x > marker-write
		echo "Adds a greeting." > "$out/change.md"`)
	write(t, filepath.Join(f.request.Tree, own), "of-the-person\n")
	write(t, filepath.Join(f.request.Tree, ".git", "info", "exclude"), own+"\n")
	if err := os.Symlink("shared", filepath.Join(f.request.Tree, ".claude")); err != nil {
		t.Fatal(err)
	}
	sealedRun(t, f)
	unchanged(t, f.request.Tree, own)
}

// What the person linked is closed where it lies, and the link stays; husky's hooks in a folder of the
// repository too, and the settings of editors where git ignores them, a folder that is not there as well.
func TestThePersonsPlacesAreClosedWhereTheyLie(t *testing.T) {
	t.Parallel()
	closed := []string{"shared/mine.json", "web/.husky/_/pre-commit", "apps/api/hooks/_/pre-commit", ".idea/workspace.xml",
		".vscode/tasks.json", "tools/mise/config.local.toml"}
	f := scripted(t, `
		echo hello > hello.txt
		for name in `+strings.Join(closed, " ")+` .idea/runConfigurations/x.xml; do echo x > $name && echo x > marker; done
		mv web/.husky web/moved && echo x > marker
		for link in apps/api/.husky .mise; do rm $link && echo x > marker; ln -sfn elsewhere $link && echo x > marker; done
		mkdir .zed && echo x > marker
		mkdir aside && echo x > aside/tasks.json && mv aside .zed && echo x > marker
		mkdir -p beside/mise && echo x > beside/mise/config.local.toml && mv beside .config && echo x > marker
		rm -r aside beside
		echo '{"a": 1}' > .vscode/settings.json && mkdir .cursor && echo x > .cursor/shared || exit 1
		echo "Adds a greeting." > "$out/change.md"`)
	tree := f.request.Tree
	for _, name := range closed {
		write(t, filepath.Join(tree, name), "of-the-person\n")
	}
	write(t, filepath.Join(tree, ".vscode", "settings.json"), "{}\n")
	if err := os.Mkdir(filepath.Join(tree, ".idea", "runConfigurations"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(tree, ".git", "info", "exclude"),
		"_/\nmine.json\nsettings.local.json\n.idea/\n.zed/\n.vscode/tasks.json\nconfig.local.toml\n")
	if err := errors.Join(os.Mkdir(filepath.Join(tree, ".claude"), 0o755),
		os.Symlink("../shared/mine.json", filepath.Join(tree, ".claude", "settings.local.json")),
		os.Symlink("hooks", filepath.Join(tree, "apps", "api", ".husky")),
		os.Symlink("tools/mise", filepath.Join(tree, ".mise"))); err != nil {
		t.Fatal(err)
	}
	sealedRun(t, f)
	unchanged(t, tree, closed...)
}

// A folder of an editor that is a submodule: git answers nothing about what lies in it, and the attempt
// starts all the same, with that closed.
func TestAnEditorsFolderInASubmoduleStopsNoStart(t *testing.T) {
	t.Parallel()
	f := scripted(t, `
		echo hello > hello.txt
		echo x > .idea/workspace.xml && echo x > marker
		echo x > .vscode/tasks.json && echo x > marker
		echo "Adds a greeting." > "$out/change.md"`)
	tree := f.request.Tree
	write(t, filepath.Join(tree, ".vscode", "tasks.json"), "of-the-person\n")
	write(t, filepath.Join(tree, ".git", "info", "exclude"), ".vscode/\n")
	if err := os.Mkdir(filepath.Join(tree, ".idea"), 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, tree, "update-index", "--add", "--cacheinfo", "160000,"+strings.Repeat("1", 40)+",.idea")
	git(t, tree, "commit", "-q", "-m", "a submodule")
	f.request.BaseCommit = git(t, tree, "rev-parse", "HEAD")
	sealedRun(t, f)
	unchanged(t, tree, ".vscode/tasks.json")
	if _, err := os.Lstat(filepath.Join(tree, ".idea", "workspace.xml")); err == nil {
		t.Error("a file was written into the submodule")
	}
}

// The copy for a test without the change is Reel's own, and holds the person's files too.
func TestTheCopyTakesThePersonalFiles(t *testing.T) {
	t.Parallel()
	const own = ".claude/settings.local.json"
	tree, state, home := realDir(t), realDir(t), realDir(t)
	write(t, filepath.Join(tree, own), "of-the-person\n")
	if err := os.Mkdir(filepath.Join(state, copyDir), 0o700); err != nil {
		t.Fatal(err)
	}
	r := &Runtime{Sandbox: seatbelt.New()}
	a := &attempt{runtime: r, program: "/bin/sh", home: home, limits: r.limits(rand.Text(), "/bin/sh", home, tree, state)}
	t.Cleanup(func() { r.Sandbox.Stop(context.Background(), a.limits.Attempt) })
	if err := (&checkRunner{a: a}).copyEntries(context.Background(), ".", nil); err != nil {
		t.Fatal(err)
	}
	unchanged(t, filepath.Join(state, copyDir), own)
}
