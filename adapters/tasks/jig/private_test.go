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

// A repository may name where a missing object is to be had, and a program that fetches it. A read
// of the team's settings does not start it.
func TestAMissingObjectOfTheFolderIsNotFetched(t *testing.T) {
	root, dir := t.TempDir(), t.TempDir()
	program, mark := filepath.Join(dir, "program"), filepath.Join(dir, "ran")
	if err := os.WriteFile(program, []byte("#!/bin/sh\necho ran >> '"+mark+"'\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) (string, error) {
		cmd := exec.Command("git", append([]string{"-C", root, "-c", "user.name=t", "-c", "user.email=t@example.invalid"}, args...)...)
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1"}
		out, err := cmd.Output()
		return strings.TrimSpace(string(out)), err
	}
	must := func(args ...string) string {
		t.Helper()
		out, err := run(args...)
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return out
	}
	must("init", "-q", "-b", "main")
	if err := errors.Join(os.Mkdir(filepath.Join(root, ".ai"), 0o755),
		os.WriteFile(filepath.Join(root, ".ai/config.yaml"), []byte("git.base_branch: trunk\n"), 0o644)); err != nil {
		t.Fatal(err)
	}
	must("add", "-A")
	must("commit", "-qm", "one")
	must("update-ref", "refs/remotes/origin/main", "HEAD")
	blob := must("rev-parse", "HEAD:.ai/config.yaml")
	if err := os.Remove(filepath.Join(root, ".git/objects", blob[:2], blob[2:])); err != nil {
		t.Fatal(err)
	}
	must("config", "core.repositoryformatversion", "1")
	must("config", "extensions.partialClone", "o")
	must("config", "remote.o.url", dir)
	must("config", "remote.o.promisor", "true")
	must("config", "remote.o.uploadpack", program)

	_, _ = run("cat-file", "blob", blob)
	if err := os.Remove(mark); err != nil {
		t.Fatalf("the control starts nothing: %v", err)
	}
	if base, err := baseBranch(t.Context(), root); err == nil {
		t.Errorf("read %q from an object that is not there", base)
	}
	if _, err := os.Stat(mark); err == nil {
		t.Error("the folder's program ran")
	}
}
