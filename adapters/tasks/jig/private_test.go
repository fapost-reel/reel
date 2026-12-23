package jig

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/nodes"
)

// A manual run takes in whatever git sees in the checkout, so a brief git does not ignore would be
// pushed with the work, and so would the queue.
func TestANewTaskStaysOutOfGit(t *testing.T) {
	for name, c := range map[string]struct {
		ignored string
		refused bool
	}{
		"nothing ignored":        {"", true},
		"the queue left out":     {".ai/workspace\n", true},
		"the workspace left out": {".ai/runtime\n", true},
		"both":                   {".ai/workspace\n.ai/runtime\n", false},
		"the whole folder":       {".ai/\n", false},
		"the folder taken back":  {".ai/runtime\n.ai/workspace/tasks/*\n!.ai/workspace/tasks/add-login\n", true},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			if out, err := exec.Command("git", "init", "-q", root).CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
			if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte(c.ignored), 0o644); err != nil {
				t.Fatal(err)
			}
			err := tasks.Create(root, task)
			if !c.refused {
				if err != nil {
					t.Error(err)
				}
				return
			}
			if !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), ".gitignore") {
				t.Errorf("Create = %v", err)
			}
			nothingWritten(t, root)
		})
	}
}

// What the person alone ignores on this machine does not count: a run's git does not read it.
func TestThePersonsOwnIgnoresDoNotCount(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	if err := errors.Join(
		os.WriteFile(filepath.Join(home, "ignore"), []byte(".ai/\n"), 0o644),
		os.WriteFile(filepath.Join(home, ".gitconfig"), []byte("[core]\n\texcludesFile = "+filepath.Join(home, "ignore")+"\n"), 0o644),
	); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	if out, err := exec.Command("git", "init", "-q", root).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if err := tasks.Create(root, task); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("Create = %v", err)
	}
	nothingWritten(t, root)
}

// The question is asked outside the sandbox, so git must run nothing the project's settings name,
// nor leave its file monitor behind in the person's .git.
func TestAskingGitRunsNothingOfTheProject(t *testing.T) {
	root := t.TempDir()
	marker, program := filepath.Join(t.TempDir(), "ran"), filepath.Join(t.TempDir(), "monitor")
	if err := os.WriteFile(program, []byte("#!/bin/sh\ntouch '"+marker+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte(".ai/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", ".gitignore"}, {"config", "core.fsmonitor", program}} {
		if out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	if err := tasks.Check(root, task); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the project's program ran: %v", err)
	}
}
