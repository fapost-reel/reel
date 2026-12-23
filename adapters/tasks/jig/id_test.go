package jig

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

func TestAnIdCannotLeaveTheTasksFolder(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "project")
	for _, id := range []string{"", ".", "..", "../x", "a/b", "/abs", `a\b`, ".hidden", "-flag", "a b", "a\n", "../../../../x"} {
		bad := task
		bad.ID = id
		if err := tasks.Create(root, bad); !errors.Is(err, nodes.ErrInvalidTask) {
			t.Errorf("Create(%q) = %v", id, err)
		}
		if _, err := tasks.Read(root, id); !errors.Is(err, nodes.ErrInvalidTask) {
			t.Errorf("Read(%q) = %v", id, err)
		}
		if err := tasks.SetClass(root, id, process.T1, "", ""); !errors.Is(err, nodes.ErrInvalidTask) {
			t.Errorf("SetClass(%q) = %v", id, err)
		}
	}
	// Nothing was written anywhere.
	err := filepath.WalkDir(parent, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			t.Errorf("written: %s", path)
		}
		return err
	})
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}

func TestCreateRefusesWhatStateCouldNotHold(t *testing.T) {
	for name, change := range map[string]func(*nodes.NewTask){
		"no class":             func(n *nodes.NewTask) { n.Class = "" },
		"a class Jig has not":  func(n *nodes.NewTask) { n.Class = "T7" },
		"no title":             func(n *nodes.NewTask) { n.Title = " " },
		"a title of two lines": func(n *nodes.NewTask) { n.Title = "a\nb" },
	} {
		bad := task
		change(&bad)
		if err := tasks.Create(t.TempDir(), bad); !errors.Is(err, nodes.ErrInvalidTask) {
			t.Errorf("%s: Create = %v", name, err)
		}
	}
}

// A new task's id is stricter than what is read: it names a branch, which git would refuse to make
// only when the work is sent.
func TestANewTaskNeedsAnIdThatGitTakes(t *testing.T) {
	root := t.TempDir()
	for _, id := range []string{"", "a..b", "a.", "a.lock", "../x", "a b", strings.Repeat("a", 65), strings.Repeat("a", 5000)} {
		n := task
		n.ID = id
		if err := tasks.Check(root, n); !errors.Is(err, nodes.ErrInvalidID) {
			t.Errorf("Check(%q) = %v", id, err)
		}
		// Nothing else is wrong with it, a name too long for the disk included.
		if err := tasks.Check(root, n); err == nil || strings.Contains(err.Error(), "\n") {
			t.Errorf("Check(%q) = %v", id, err)
		}
		if err := tasks.Create(root, n); !errors.Is(err, nodes.ErrInvalidID) {
			t.Errorf("Create(%q) = %v", id, err)
		}
	}
	nothingWritten(t, root)
	for _, id := range []string{"a.b", "A_1-c", "a.locked", strings.Repeat("a", 64)} {
		n := task
		n.ID = id
		if err := tasks.Check(root, n); err != nil {
			t.Errorf("Check(%q) = %v", id, err)
		}
	}
	nothingWritten(t, root)
	// One that is there already is read as before.
	folder(t, root, "a..b", "", "")
	if _, err := tasks.Read(root, "a..b"); err != nil {
		t.Errorf("an old id is not read: %v", err)
	}
}

// Jig, and the autopilot with it, takes a brief with nothing but headings and comments under its
// goal for one that says nothing, and passes it over for ever.
func TestANewTaskNeedsAGoal(t *testing.T) {
	root := t.TempDir()
	for _, goal := range []string{"", "   ", "# Background", "## Why\n\nBecause.", "<!-- later -->", "<!-- not closed"} {
		n := task
		n.Goal = goal
		if err := tasks.Create(root, n); !errors.Is(err, nodes.ErrNoGoal) {
			t.Errorf("Create with %q = %v", goal, err)
		}
	}
	nothingWritten(t, root)
	// Both are told at once.
	n := task
	n.ID, n.Goal = "a..b", ""
	if err := tasks.Check(root, n); !errors.Is(err, nodes.ErrInvalidID) || !errors.Is(err, nodes.ErrNoGoal) {
		t.Errorf("Check = %v", err)
	}
}

// What the queue would refuse for a brief is refused before the folder is made.
func TestTwoSpecLinesAreRefusedBeforeTheTaskIsMade(t *testing.T) {
	root := t.TempDir()
	n := task
	n.Goal = "It changes.\n\nSpec: .ai/specs/one/\nSpec: .ai/specs/two/"
	if err := tasks.Create(root, n); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("two specifications: %v", err)
	}
	nothingWritten(t, root)
	put(t, root, "specs/one/roadmap.md", "Epic: one\nEpic: two\n")
	n.Goal = "It changes.\n\nSpec: .ai/specs/one/"
	if err := tasks.Check(root, n); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("two epics: %v", err)
	}
}

func nothingWritten(t *testing.T, root string) {
	t.Helper()
	if entries, err := os.ReadDir(tasksDir(root)); len(entries) != 0 || err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Errorf("written: %v %v", entries, err)
	}
}
