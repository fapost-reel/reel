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

// What the person linked is closed where it lies, and husky's hooks in a folder of the repository too.
func TestThePersonsPlacesAreClosedWhereTheyLie(t *testing.T) {
	t.Parallel()
	closed := []string{"shared/mine.json", "web/.husky/_/pre-commit", "apps/api/hooks/_/pre-commit"}
	f := scripted(t, `
		echo hello > hello.txt
		for name in `+strings.Join(closed, " ")+`; do echo x > $name && echo x > marker; done
		mv web/.husky web/moved && echo x > marker
		echo "Adds a greeting." > "$out/change.md"`)
	tree := f.request.Tree
	for _, name := range closed {
		write(t, filepath.Join(tree, name), "of-the-person\n")
	}
	write(t, filepath.Join(tree, ".git", "info", "exclude"), "_/\nmine.json\nsettings.local.json\n")
	if err := errors.Join(os.Mkdir(filepath.Join(tree, ".claude"), 0o755),
		os.Symlink("../shared/mine.json", filepath.Join(tree, ".claude", "settings.local.json")),
		os.Symlink("hooks", filepath.Join(tree, "apps", "api", ".husky"))); err != nil {
		t.Fatal(err)
	}
	sealedRun(t, f)
	unchanged(t, tree, closed...)
}

// An agent may make .claude itself, a folder or a link: its work is taken, and the file stays closed.
func TestAnAgentMayMakeTheClaudeFolder(t *testing.T) {
	t.Parallel()
	for name, make := range map[string]string{"a folder": "mkdir .claude", "a link": "mkdir .agents && ln -s .agents .claude"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := scripted(t, `
				echo hello > hello.txt
				`+make+` || exit 1
				echo '{}' > .claude/settings.json || exit 1
				echo x > .claude/settings.local.json && echo x > marker
				echo "Adds a greeting." > "$out/change.md"`)
			sealedRun(t, f)
			if _, err := os.Lstat(filepath.Join(f.request.Tree, ".claude", "settings.local.json")); err == nil {
				t.Error("the file was made")
			}
		})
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
