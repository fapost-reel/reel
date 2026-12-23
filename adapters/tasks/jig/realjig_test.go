package jig

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/nodes"
)

// The files Reel writes are read by Jig itself, the one this repository is developed with. It needs
// Node, as jig verify does.

var dates = regexp.MustCompile(`(?m)^(created_at|updated_at): .*$`)

// project is a repository that Jig and Reel both take for a project, with nothing of the machine
// the test runs on: jig gives a runner of this repository's Jig in it.
func project(t *testing.T) (root string, run func(args ...string) string) {
	t.Helper()
	script, err := filepath.Abs("../../../.ai/scripts/jig")
	if err != nil {
		t.Fatal(err)
	}
	root, home := t.TempDir(), t.TempDir()
	env := []string{
		"PATH=" + os.Getenv("PATH"), "HOME=" + home, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid",
	}
	command := func(name string, args ...string) string {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.Dir, cmd.Env = root, env
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s %s: %v\n%s", filepath.Base(name), strings.Join(args, " "), err, out)
		}
		return string(out)
	}
	if err := errors.Join(
		os.MkdirAll(filepath.Join(root, ".ai"), 0o755),
		os.WriteFile(filepath.Join(root, ".ai", "config.yaml"), []byte("git.base_branch: main\n"), 0o644),
		os.WriteFile(filepath.Join(root, ".gitignore"), []byte(".ai/workspace/\n.ai/runtime/\n"), 0o644),
	); err != nil {
		t.Fatal(err)
	}
	command("git", "init", "-q", "-b", "main")
	command("git", "add", "-A")
	command("git", "commit", "-qm", "first")
	return root, func(args ...string) string {
		t.Helper()
		return command(script, args...)
	}
}

func stateOf(t *testing.T, root string) string {
	t.Helper()
	return content(t, root, "state")
}

func TestReelWritesTheStateJigWrites(t *testing.T) {
	t.Parallel()
	theirs, jig := project(t)
	jig("task", "new", task.ID, "--class", string(task.Class), "--goal", task.Goal)
	ours := t.TempDir()
	if err := tasks.Create(ours, task); err != nil {
		t.Fatal(err)
	}
	want, got := dates.ReplaceAllString(stateOf(t, theirs), "$1:"), dates.ReplaceAllString(stateOf(t, ours), "$1:")
	if got != want {
		t.Errorf("Reel writes:\n%s\nJig writes:\n%s", got, want)
	}
}

func TestJigStartsATaskReelMade(t *testing.T) {
	t.Parallel()
	root, jig := project(t)
	if err := tasks.Create(root, task); err != nil {
		t.Fatal(err)
	}
	if out := jig("task", "list"); !strings.Contains(out, task.ID) {
		t.Errorf("jig task list:\n%s", out)
	}
	if err := tasks.MayStart(root, task.ID); err != nil {
		t.Errorf("before: %v", err)
	}
	jig("task", "start", task.ID)
	// And what Jig then writes is read back as a task that is started.
	if err := tasks.MayStart(root, task.ID); !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "started in Jig") {
		t.Errorf("after: %v", err)
	}
}

// A task Reel carried out is left open in Jig's files, and a person closes it with these.
func TestJigClosesATaskReelMade(t *testing.T) {
	t.Parallel()
	root, jig := project(t)
	if err := tasks.Create(root, task); err != nil {
		t.Fatal(err)
	}
	jig("task", "set", task.ID, "status", "ready")
	jig("task", "set", task.ID, "knowledge_consolidated", "true")
	jig("task", "set", task.ID, "status", "consolidated")
	if state := stateOf(t, root); !strings.Contains(state, "status: consolidated\n") {
		t.Errorf("state:\n%s", state)
	}
}
