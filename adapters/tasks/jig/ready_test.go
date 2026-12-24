package jig

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/nodes"
)

// stateSet is openState with a status, dated as the closer of closing writes.
func stateSet(status string) string {
	return strings.NewReplacer("status: active", "status: "+status, "updated_at: 2026-01-01", "updated_at: 2026-12-24").Replace(openState)
}

// Ready and Reopen move the status alone, under a claim of the revision, and write nothing twice.
func TestReadyAndReopen(t *testing.T) {
	t.Parallel()
	root, a := closing(t, openState)
	put(t, root, "runtime/revision/5", "")
	for _, c := range []struct {
		name  string
		write func(string, string) error
		want  string
	}{{"ready", a.Ready, stateSet("ready")}, {"reopen", a.Reopen, stateSet("active")}} {
		if err := c.write(root, "a"); err != nil || stateOfTask(t, root, "a") != c.want {
			t.Fatalf("%s: %v\n%q", c.name, err, stateOfTask(t, root, "a"))
		}
		names := revisionNames(t, root)
		if err := c.write(root, "a"); err != nil || stateOfTask(t, root, "a") != c.want || len(revisionNames(t, root)) != len(names) {
			t.Errorf("%s twice: %v", c.name, err)
		}
	}
	// As in Jig, one claim and one bump each.
	if highest, _, err := revisions(root); err != nil || highest != 9 {
		t.Errorf("revision %d, %v", highest, err)
	}
	if left, err := filepath.Glob(filepath.Join(tasksDir(root), "a", "*")); err != nil || len(left) != 2 {
		t.Errorf("%v %v", left, err)
	}
}

// What a person has to close is never made ready, and only an active task is.
func TestReadyRefuses(t *testing.T) {
	t.Parallel()
	with := func(old, new string) string { return strings.Replace(openState, old, new, 1) }
	for name, c := range map[string]struct{ state, file, text string }{
		"abandoned":               {state: with("status: active", "status: abandoned")},
		"archived":                {state: with("status: active", "status: archived")},
		"closed":                  {state: with("status: active", "status: consolidated")},
		"blocked":                 {state: with("status: active", "status: blocked")},
		"T2 asked evidence of":    {state: with("class: T1", "class: T2")},
		"T4":                      {state: with("class: T1", "class: T4")},
		"T2 with another receipt": {state: with("class: T1", "class: T2"), file: "receipt", text: "stages: architecture-review\n"},
		"no class":                {state: with("class: T1\n", "")},
		"an open P1":              {state: openState, file: "findings", text: "F1\tP1\topen\t-\tone\n"},
	} {
		root, a := closing(t, c.state)
		if c.file != "" {
			put(t, root, "workspace/tasks/a/"+c.file, c.text)
		}
		if err := a.Ready(root, "a"); !errors.Is(err, nodes.ErrRefused) || stateOfTask(t, root, "a") != c.state {
			t.Errorf("%s: %v", name, err)
		}
	}
	// With the review Jig asks for in its receipt a T2 is one Reel closes.
	root, a := closing(t, with("class: T1", "class: T2"))
	put(t, root, "workspace/tasks/a/receipt", "stages: review\n")
	if err := a.Ready(root, "a"); err != nil || !strings.Contains(stateOfTask(t, root, "a"), "status: ready\n") {
		t.Errorf("a T2 that was reviewed: %v", err)
	}
}

// Only a task that is ready is taken back: a status somebody else set stays.
func TestReopenRefuses(t *testing.T) {
	t.Parallel()
	for _, status := range []string{"consolidated", "abandoned", "archived", "blocked"} {
		state := strings.Replace(openState, "status: active", "status: "+status, 1)
		root, a := closing(t, state)
		if err := a.Reopen(root, "a"); !errors.Is(err, nodes.ErrRefused) || stateOfTask(t, root, "a") != state {
			t.Errorf("%s: %v", status, err)
		}
	}
}

// A session of Jig and a task that is not there are not refusals, and a write that claimed nothing is
// kept.
func TestReadyWaits(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		from  string
		write func(Tasks, string, string) error
	}{"ready": {"active", Tasks.Ready}, "reopen": {"ready", Tasks.Reopen}} {
		state := strings.Replace(openState, "status: active", "status: "+c.from, 1)
		root, a := closing(t, state)
		if err := c.write(a, root, "b"); !errors.Is(err, nodes.ErrNotFound) {
			t.Errorf("%s of a task that is not there: %v", name, err)
		}
		held := a
		held.Now = tasks.Now
		took(t, root, "a", "s1", "checkout=/x\n", 0)
		if err := c.write(held, root, "a"); err == nil || errors.Is(err, nodes.ErrRefused) || stateOfTask(t, root, "a") != state {
			t.Errorf("%s under a live session: %v", name, err)
		}

		root, a = closing(t, state)
		path := filepath.Join(tasksDir(root), "a", stateFile)
		writes := 0
		a.beforeClaim = func() {
			if writes++; writes == 1 {
				if err := os.WriteFile(path, []byte(state+"domains: x\n"), 0o644); err != nil {
					t.Error(err)
				}
			}
		}
		if err := c.write(a, root, "a"); err != nil || writes != 2 || !strings.Contains(stateOfTask(t, root, "a"), "domains: x\n") {
			t.Errorf("%s: %d writes, %v", name, writes, err)
		}
	}
}
