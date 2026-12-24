package jig

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/nodes"
)

const openState = "task_id: a\n# kept as it is\nclass: T1\nstatus: active\nknowledge_consolidated: false\n" +
	"route_evidence: required\nanother_key:   spaced  \ncreated_at: 2026-01-01\nupdated_at: 2026-01-01\n"

// closing is a project with one task of the state, and a closer of it dated 2026-12-24.
func closing(t *testing.T, state string) (root string, a Tasks) {
	t.Helper()
	root = t.TempDir()
	put(t, root, "workspace/tasks/a/task.md", "# a\n")
	put(t, root, "workspace/tasks/a/state", state)
	return root, Tasks{Now: func() time.Time { return time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC) }}
}

// A close writes the three keys and keeps every other byte, under a claim of the revision.
func TestCloseWritesWhatJigWrites(t *testing.T) {
	t.Parallel()
	root, a := closing(t, openState)
	put(t, root, "runtime/revision/5", "")
	if err := a.Close(root, "a"); err != nil {
		t.Fatal(err)
	}
	// As in Jig, one claim and one bump.
	if highest, _, err := revisions(root); err != nil || highest != 7 {
		t.Errorf("revision %d, %v", highest, err)
	}
	want := strings.NewReplacer("status: active", "status: consolidated", "consolidated: false", "consolidated: true",
		"updated_at: 2026-01-01", "updated_at: 2026-12-24").Replace(openState)
	if got := stateOfTask(t, root, "a"); got != want {
		t.Errorf("%q", got)
	}
	names := revisionNames(t, root)
	if err := a.Close(root, "a"); err != nil || stateOfTask(t, root, "a") != want || len(revisionNames(t, root)) != len(names) {
		t.Errorf("closing a closed task: %v", err)
	}
	if left, err := filepath.Glob(filepath.Join(tasksDir(root), "a", "*")); err != nil || len(left) != 2 {
		t.Errorf("%v %v", left, err)
	}
}

// What a person has to close is refused and left as it was.
func TestCloseRefuses(t *testing.T) {
	t.Parallel()
	with := func(old, new string) string { return strings.Replace(openState, old, new, 1) }
	for name, c := range map[string]struct{ state, file, content string }{
		"abandoned":               {state: with("status: active", "status: abandoned")},
		"archived":                {state: with("status: active", "status: archived")},
		"T2 asked evidence of":    {state: with("class: T1", "class: T2")},
		"T3 asked evidence of":    {state: with("class: T1", "class: T3")},
		"T4 whatever it says":     {state: strings.Replace(with("class: T1", "class: T4"), "route_evidence: required\n", "", 1)},
		"no class":                {state: with("class: T1\n", "")},
		"an open P0":              {state: openState, file: "findings", content: "F1\tP0\topen\t-\tone\n"},
		"a fixed P1":              {state: openState, file: "findings", content: "F1\tP1\tfixed\t-\tone\n"},
		"T2 with another receipt": {state: with("class: T1", "class: T2"), file: "receipt", content: "stages: architecture-review\n"},
		"T3 with a review alone":  {state: with("class: T1", "class: T3"), file: "receipt", content: "stages: review\n"},
	} {
		root, a := closing(t, c.state)
		if c.file != "" {
			put(t, root, "workspace/tasks/a/"+c.file, c.content)
		}
		if err := a.Close(root, "a"); !errors.Is(err, nodes.ErrRefused) || stateOfTask(t, root, "a") != c.state {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Filed before the evidence was asked for, a T2 closes as in Jig.
	root, a := closing(t, strings.Replace(with("class: T1", "class: T2"), "route_evidence: required\n", "", 1))
	if err := a.Close(root, "a"); err != nil {
		t.Errorf("T2 without route_evidence: %v", err)
	}
	// With the review Jig asks for in its receipt, and with findings that block nothing.
	yes := "gate: approved\ngate_design: " + designHash("sha1", "", "", designOf("shape\n")) + "\n"
	for class, review := range map[string]string{"T2": "review", "T3": "architecture-review"} {
		state := with("class: T1", "class: "+class)
		if class == "T3" {
			state += yes
		}
		root, a := closing(t, state)
		put(t, root, "workspace/tasks/a/design.md", "shape\n")
		put(t, root, "workspace/tasks/a/receipt", "stage: "+review+"\nstages: "+review+"\n")
		put(t, root, "workspace/tasks/a/findings", "F1\tP1\tclosed\t-\tone\nF2\tP2\topen\t-\ttwo\n")
		if err := a.Close(root, "a"); err != nil {
			t.Errorf("%s: %v", class, err)
		}
	}
}

// A session of Jig and a task that cannot be read are not refusals: the close is tried again.
func TestCloseWaits(t *testing.T) {
	t.Parallel()
	root, a := closing(t, openState)
	took(t, root, "a", "s1", "checkout=/x\n", 0)
	a.Now = tasks.Now
	if err := a.Close(root, "a"); err == nil || errors.Is(err, nodes.ErrRefused) || stateOfTask(t, root, "a") != openState {
		t.Errorf("a live session: %v", err)
	}
	if err := a.Close(root, "b"); !errors.Is(err, nodes.ErrNotFound) {
		t.Errorf("a task that is not there: %v", err)
	}
}

// Jig's plain writes claim no revision, so the file is compared again after the claim.
func TestCloseKeepsAWriteThatClaimedNothing(t *testing.T) {
	t.Parallel()
	root, a := closing(t, openState)
	path := filepath.Join(tasksDir(root), "a", stateFile)
	other := openState + "domains: x\n"
	a.beforeClaim = func() {
		if err := os.WriteFile(path, []byte(other), 0o644); err != nil {
			t.Error(err)
		}
	}
	if err := a.Close(root, "a"); err != nil {
		t.Fatal(err)
	}
	if got := stateOfTask(t, root, "a"); !strings.Contains(got, "domains: x\n") || !strings.Contains(got, "status: consolidated\n") {
		t.Errorf("%q", got)
	}

	// One that writes each time is given up after three tries.
	root, a = closing(t, openState)
	path = filepath.Join(tasksDir(root), "a", stateFile)
	writes := 0
	a.beforeClaim = func() {
		writes++
		if err := os.WriteFile(path, []byte(openState+strings.Repeat("# more\n", writes)), 0o644); err != nil {
			t.Error(err)
		}
	}
	err := a.Close(root, "a")
	if !errors.Is(err, nodes.ErrFileChanged) || writes != 3 || strings.Contains(stateOfTask(t, root, "a"), "consolidated\n") {
		t.Errorf("%d writes, %v", writes, err)
	}
}

// A T3 closes only with a yes to its design.md as it is, as in Jig.
func TestAT3IsNotClosedWithoutAYesToItsDesign(t *testing.T) {
	yes := "gate: approved\ngate_design: " + designHash("sha1", "", "", designOf("shape\n")) + "\n"
	for name, c := range map[string]struct{ gate, design string }{
		"no gate":                {"", "shape\n"},
		"an answer":              {strings.Replace(yes, "approved", "answered", 1), "shape\n"},
		"a design changed since": {yes, "shape\nmore\n"},
		"a yes and no design.md": {yes, ""},
	} {
		root, a := closing(t, strings.Replace(openState, "class: T1", "class: T3", 1)+c.gate)
		put(t, root, "workspace/tasks/a/receipt", "stages: architecture-review\n")
		if c.design != "" {
			put(t, root, "workspace/tasks/a/design.md", c.design)
		}
		if err := a.Close(root, "a"); !errors.Is(err, nodes.ErrRefused) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Jig's route of a hotfix has no review, so a hotfix of T2 closes without a receipt, as in Jig.
func TestAHotfixOfT2ClosesWithoutAReceipt(t *testing.T) {
	root, a := closing(t, strings.Replace(openState, "class: T1", "class: T2", 1)+"route_depth: hotfix\n")
	if err := a.Close(root, "a"); err != nil {
		t.Error(err)
	}
	// A T3 has no hotfix.
	root, a = closing(t, strings.Replace(openState, "class: T1", "class: T3", 1)+"route_depth: hotfix\n")
	if err := a.Close(root, "a"); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("T3: %v", err)
	}
}
