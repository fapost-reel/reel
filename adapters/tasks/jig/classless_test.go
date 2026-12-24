package jig

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// words runs the project's Jig and gives what it prints, for a command that has no JSON.
func (p jigAt) words(args ...string) string {
	p.t.Helper()
	repo, err := filepath.Abs("../../..")
	if err != nil {
		p.t.Fatal(err)
	}
	ctx, done := context.WithTimeout(context.Background(), time.Minute)
	defer done()
	cmd := exec.CommandContext(ctx, filepath.Join(repo, ".ai/scripts/jig"), args...)
	cmd.Dir, cmd.Env = p.root, p.env()
	out, err := cmd.CombinedOutput()
	if err != nil {
		p.t.Fatalf("jig %v: %v\n%s", args, err, out)
	}
	return string(out)
}

// keys are the names of the fields of a task's state.
func (p jigAt) keys(id string) []string {
	p.t.Helper()
	b, err := os.ReadFile(filepath.Join(tasksDir(p.root), id, stateFile))
	if err != nil {
		p.t.Fatal(err)
	}
	var out []string
	for line := range strings.Lines(string(b)) {
		key, _, _ := strings.Cut(line, ":")
		out = append(out, key)
	}
	slices.Sort(out)
	return out
}

// AC-04: the real Jig reads a task of Reel's with no class as its own, before and after the class.
func TestJigReadsATaskBeforeAndAfterItsClass(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	p := newJigProject(t, now)
	if err := os.WriteFile(filepath.Join(p.root, ".gitignore"), []byte(".ai/workspace/\n.ai/runtime/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := Tasks{Now: func() time.Time { return now }}
	if err := a.Create(p.root, nodes.NewTask{ID: "a", Title: "A change", Goal: "It changes."}); err != nil {
		t.Fatal(err)
	}
	p.words("task", "new", "b", "--goal", "It changes.")
	if got, want := p.keys("a"), p.keys("b"); !slices.Equal(got, want) {
		t.Errorf("Reel writes %v, Jig %v", got, want)
	}
	files, err := a.Read(p.root, "a")
	if err != nil || files.Class != "" {
		t.Fatalf("%q, %v", files.Class, err)
	}
	if said := p.words("task", "list"); !strings.Contains(said, "a class=- status=active") {
		t.Errorf("Jig lists:\n%s", said)
	}
	if said := p.words("task", "route", "a"); !strings.Contains(said, "none until the task is classified") {
		t.Errorf("Jig says of its route:\n%s", said)
	}

	if err := a.SetClass(p.root, "a", process.T2, "it crosses components", files.StateDigest); err != nil {
		t.Fatal(err)
	}
	p.words("task", "set", "b", "class", "T2")
	if got, want := p.words("task", "route", "a"), p.words("task", "route", "b"); got != want || !strings.HasPrefix(got, "class: T2\n") {
		t.Errorf("after the class Jig says\n%s\nand of its own\n%s", got, want)
	}
	if got, want := p.keys("a"), p.keys("b"); !slices.Equal(got, want) {
		t.Errorf("after the class Reel has %v, Jig %v", got, want)
	}
	b, err := os.ReadFile(filepath.Join(tasksDir(p.root), "a", stateFile))
	if err != nil {
		t.Fatal(err)
	}
	if class, _ := jigformat.ParseFlat(b).Get("class"); class != "T2" {
		t.Errorf("class %q", class)
	}
}

// No class is allowed and writes no line; a class Jig does not have is refused.
func TestATaskHasAClassOfJigsOrNone(t *testing.T) {
	t.Parallel()
	a, root := Tasks{Now: time.Now}, t.TempDir()
	task := nodes.NewTask{ID: "a", Title: "A change", Goal: "It changes.", Class: "T9"}
	if err := a.Check(root, task); !errors.Is(err, nodes.ErrInvalidTask) {
		t.Errorf("%v", err)
	}
	task.Class = ""
	if err := a.Create(root, task); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(tasksDir(root), "a", stateFile))
	if err != nil || strings.Contains(string(b), "class") {
		t.Errorf("%v:\n%s", err, b)
	}
	// An urgent fix may be filed before its class is known.
	if err := a.Check(root, nodes.NewTask{ID: "b", Title: "A fix", Goal: "It works.", Depth: process.Hotfix}); err != nil {
		t.Errorf("%v", err)
	}
}
