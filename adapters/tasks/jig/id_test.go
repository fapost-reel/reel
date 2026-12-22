package jig

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/fapost-reel/reel/domain/nodes"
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
		if err := tasks.SetState(root, id, "class", "T1", ""); !errors.Is(err, nodes.ErrInvalidTask) {
			t.Errorf("SetState(%q) = %v", id, err)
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
