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
	"github.com/fapost-reel/reel/domain/process"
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
		"NODE_COMPILE_CACHE=" + nodeCache,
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

// A task Reel leaves open in Jig's files a person closes with these.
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

// What Reel closes, Jig lists as closed and its queue lets go; a T2 it may not close stays open.
func TestJigReadsWhatReelCloses(t *testing.T) {
	t.Parallel()
	root, jig := project(t)
	bigger := task
	bigger.ID, bigger.Class = "bigger", process.T2
	for _, made := range []nodes.NewTask{task, bigger} {
		if err := errors.Join(tasks.Create(root, made), tasks.Enqueue(root, made.ID, 2)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tasks.Close(root, task.ID); err != nil {
		t.Fatal(err)
	}
	if err := tasks.Close(root, bigger.ID); !errors.Is(err, nodes.ErrRefused) {
		t.Fatalf("a T2: %v", err)
	}
	listed := jig("task", "list", "--all")
	for line := range strings.Lines(listed) {
		if strings.Contains(line, task.ID) && !strings.Contains(line, "consolidated") ||
			strings.Contains(line, bigger.ID) && !strings.Contains(line, "active") {
			t.Errorf("jig task list --all:\n%s", listed)
		}
	}
	if !strings.Contains(listed, task.ID) || !strings.Contains(listed, bigger.ID) {
		t.Errorf("jig task list --all:\n%s", listed)
	}
	pruned, err := tasks.Prune(root, false, nil, nil)
	if err != nil || len(pruned.Removed) != 1 || pruned.Removed[0].Ref != "task:"+task.ID {
		t.Fatalf("%+v %v", pruned, err)
	}
	if queue := jig("queue", "list"); strings.Contains(queue, "task:"+task.ID) || !strings.Contains(queue, bigger.ID) {
		t.Errorf("jig queue list:\n%s", queue)
	}
}

// Jig reads the class Reel lowered, the depth it filed and the reason, and takes a raise back.
func TestJigReadsTheClassReelWrites(t *testing.T) {
	t.Parallel()
	root, jig := project(t)
	made := task
	made.Class, made.Depth = process.T2, process.Lean
	if err := tasks.Create(root, made); err != nil {
		t.Fatal(err)
	}
	set := func(class process.Class, reason string) {
		t.Helper()
		files, err := tasks.Read(root, made.ID)
		if err == nil {
			err = tasks.SetClass(root, made.ID, class, reason, files.StateDigest)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	says := func(wants ...string) {
		t.Helper()
		got := jig("task", "route", made.ID)
		for _, want := range wants {
			if !strings.Contains(got, want) {
				t.Errorf("jig task route lacks %q:\n%s", want, got)
			}
		}
	}
	says("depth: lean", "class: T2")
	set(process.T1, "one file: \"only\" # one")
	says("class: T1", "lowered: from T2: one file: \"only\" # one")
	set(process.T2, "")
	if got := jig("task", "route", made.ID); strings.Contains(got, "lowered:") {
		t.Errorf("raised back:\n%s", got)
	}
}

// How far the notes of a release go is written as "jig task set" writes it.
func TestReelWritesTheNotesThroughAsJigDoes(t *testing.T) {
	t.Parallel()
	root, jig := project(t)
	jig("task", "new", task.ID, "--class", string(task.Class), "--goal", task.Goal)
	head := strings.TrimSpace(func() string {
		out, err := exec.Command("git", "-C", root, "rev-parse", "HEAD").Output()
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}())
	before := stateOf(t, root)
	jig("task", "set", task.ID, "notes_through", head)
	theirs := stateOf(t, root)
	if err := os.WriteFile(filepath.Join(root, ".ai", "workspace", "tasks", task.ID, "state"), []byte(before), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := (Tasks{Now: time.Now}).SetNotesThrough(root, task.ID, head); err != nil {
		t.Fatal(err)
	}
	if got := stateOf(t, root); dates.ReplaceAllString(got, "") != dates.ReplaceAllString(theirs, "") {
		t.Errorf("Reel wrote\n%s\nJig writes\n%s", got, theirs)
	}
}
