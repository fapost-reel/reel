package jig

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// classed files a task of class T2 with a line Reel does not know, and gives a writer of its class.
func classed(t *testing.T, depth string) (root string, set func(class process.Class, reason string) error) {
	t.Helper()
	root = t.TempDir()
	filedAs(t, root, "a", "# a\n\n## Goal\n\nSomething.\n", "task_id: a\nclass: T2\nstatus: active\n"+depth+"mystery: kept  as it is\ncreated_at: 2026-12-01\nupdated_at: 2026-12-01\n")
	return root, func(class process.Class, reason string) error {
		files, err := tasks.Read(root, "a")
		if err != nil {
			t.Fatal(err)
		}
		return tasks.SetClass(root, "a", class, reason, files.StateDigest)
	}
}

// Jig's rules: a lower class keeps where it came from, the highest one, and why; a way back up
// takes both out.
func TestSetClass(t *testing.T) {
	root, set := classed(t, "")
	state := func() string { return stateOfTask(t, root, "a") }
	if err := set(process.T1, ""); !errors.Is(err, nodes.ErrRefused) {
		t.Fatalf("lowered without a reason: %v", err)
	}
	if err := set(process.T1, "one\tfile\nonly"); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"class: T1\n", "class_lowered_from: T2\n", "class_lowered_reason: one file only\n", "mystery: kept  as it is\n", "updated_at: 2026-12-23\n"} {
		if !strings.Contains(state(), line) {
			t.Errorf("lacks %q:\n%s", line, state())
		}
	}
	if err := set(process.T0, "less still"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(state(), "class_lowered_from: T2\n") || !strings.Contains(state(), "class_lowered_reason: less still\n") {
		t.Errorf("the highest class is forgotten:\n%s", state())
	}
	if err := set(process.T2, "not said"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(state(), "class_lowered") || !strings.Contains(state(), "class: T2\n") {
		t.Errorf("raised back:\n%s", state())
	}
}

func TestSetClassEndsAHotfixAtT3(t *testing.T) {
	root, set := classed(t, "route_depth: hotfix\n")
	if err := set(process.T3, ""); err != nil {
		t.Fatal(err)
	}
	if got := stateOfTask(t, root, "a"); !strings.Contains(got, "route_depth: full\n") || !strings.Contains(got, "class: T3\n") {
		t.Errorf("%s", got)
	}
}

func TestSetClassRefusesAChangedFile(t *testing.T) {
	root, _ := classed(t, "")
	before := stateOfTask(t, root, "a")
	if err := tasks.SetClass(root, "a", process.T3, "", "another digest"); !errors.Is(err, nodes.ErrFileChanged) {
		t.Fatalf("%v", err)
	}
	if stateOfTask(t, root, "a") != before {
		t.Error("the file was written")
	}
}

func stateOfTask(t *testing.T, root, id string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(tasksDir(root), id, stateFile))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
