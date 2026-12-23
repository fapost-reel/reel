package jig

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

func TestList(t *testing.T) {
	root := t.TempDir()
	if got, err := tasks.List(root); err != nil || len(got) != 0 {
		t.Fatalf("with no folder at all: %v %v", got, err)
	}
	write := func(path, content string) {
		t.Helper()
		path = filepath.Join(root, ".ai", "workspace", "tasks", path)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("b/task.md", "intro\n\n# Second\n")
	write("b/state", "class: T2\nstatus: active\n")
	write("a/task.md", "no heading\n")
	write("a/state", "class: T1\nstatus: ready\n")
	// Neither a half made folder, nor one without its state, nor a stray file is a task.
	write("c/task.md", "# Third\n")
	write(".reel-new-1/task.md", "# Half\n")
	write("notes.md", "# Notes\n")
	got, err := tasks.List(root)
	want := []nodes.TaskInfo{{ID: "a", Title: "a", Class: process.T1, Status: "ready"}, {ID: "b", Title: "Second", Class: process.T2, Status: "active"}}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("%+v %v, want %+v", got, err, want)
	}
}

func TestTheDomainsOfATaskAreReadAsWords(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, ".ai", "workspace", "tasks", "a")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for state, want := range map[string][]string{
		"class: T1\ndomains: pay, ship  knowledge\n": {"pay", "ship", "knowledge"},
		"class: T1\n":           nil,
		"class: T1\ndomains:\n": nil,
	} {
		for path, content := range map[string]string{"task.md": "# a\n", "state": state} {
			if err := os.WriteFile(filepath.Join(dir, path), []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if got, err := tasks.Read(root, "a"); err != nil || !slices.Equal(got.Domains, want) {
			t.Errorf("%q: %q, %v", state, got.Domains, err)
		}
	}
}

// A list says which tasks have no goal, for a person to be warned before a start.
func TestListSaysWhichTaskHasNoGoal(t *testing.T) {
	root := t.TempDir()
	filedAs(t, root, "with", "# With\n\n## Goal\n\nSomething.\n", "task_id: with\n")
	filedAs(t, root, "without", "# Without\n\n## Goal\n", "task_id: without\n")
	list, err := tasks.List(root)
	if err != nil || len(list) != 2 || list[0].NoGoal || !list[1].NoGoal {
		t.Errorf("%+v, %v", list, err)
	}
}
