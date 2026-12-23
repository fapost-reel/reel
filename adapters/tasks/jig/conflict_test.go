package jig

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

var tasks = Tasks{Now: func() time.Time { return time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC) }}

var task = nodes.NewTask{ID: "add-login", Title: "Add a login", Goal: "People sign in.", Criteria: []string{"a wrong password is refused"}, Class: process.T1}

func content(t *testing.T, root, file string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, ".ai", "workspace", "tasks", task.ID, file))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func write(t *testing.T, root, file, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, ".ai", "workspace", "tasks", task.ID, file), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCreateWritesWhatJigReads(t *testing.T) {
	root := t.TempDir()
	if err := tasks.Create(root, task); err != nil {
		t.Fatal(err)
	}
	wantBrief := "# Add a login\n\n## Goal\n\nPeople sign in.\n\n## Acceptance criteria\n\n- a wrong password is refused\n"
	wantState := "task_id: add-login\nclass: T1\nstatus: active\nknowledge_consolidated: false\nroute_evidence: required\nred_first: required\ncontext_guard: required\ncreated_at: 2026-12-23\nupdated_at: 2026-12-23\n"
	if got := content(t, root, "task.md"); got != wantBrief {
		t.Errorf("task.md:\n%s", got)
	}
	if got := content(t, root, "state"); got != wantState {
		t.Errorf("state:\n%s", got)
	}
}

func TestAnExistingTaskIsNotOverwritten(t *testing.T) {
	root := t.TempDir()
	if err := tasks.Create(root, task); err != nil {
		t.Fatal(err)
	}
	write(t, root, "task.md", "# Mine\n")
	if err := tasks.Create(root, task); !errors.Is(err, nodes.ErrTaskExists) {
		t.Errorf("Create = %v", err)
	}
	if got := content(t, root, "task.md"); got != "# Mine\n" {
		t.Errorf("task.md: %q", got)
	}
	// An empty folder is a task somebody is filing right now.
	empty := filepath.Join(root, ".ai", "workspace", "tasks", "other")
	if err := os.Mkdir(empty, 0o755); err != nil {
		t.Fatal(err)
	}
	other := task
	other.ID = "other"
	if err := tasks.Create(root, other); !errors.Is(err, nodes.ErrTaskExists) {
		t.Errorf("Create into an empty folder = %v", err)
	}
	left, _ := filepath.Glob(filepath.Join(root, ".ai", "workspace", "tasks", ".reel-*"))
	if len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

func TestAnEditFromOutsideIsNotOverwritten(t *testing.T) {
	root := t.TempDir()
	if err := tasks.Create(root, task); err != nil {
		t.Fatal(err)
	}
	read, err := tasks.Read(root, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	edited := "task_id: add-login\nclass: T1\nstatus: paused\nx-owner: me\ncreated_at: 2026-12-23\nupdated_at: 2026-12-23\n"
	write(t, root, "state", edited)
	write(t, root, "task.md", "# Changed by hand\n")
	if err := tasks.SetState(root, task.ID, "class", "T2", read.StateDigest); !errors.Is(err, nodes.ErrFileChanged) {
		t.Errorf("SetState on a changed file = %v", err)
	}
	if content(t, root, "state") != edited || content(t, root, "task.md") != "# Changed by hand\n" {
		t.Fatal("the edit was overwritten")
	}

	read, err = tasks.Read(root, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if read.Class != process.T1 || read.Status != "paused" || string(read.Brief) != "# Changed by hand\n" {
		t.Errorf("Read = %+v", read)
	}
	if err := tasks.SetState(root, task.ID, "class", "T2", read.StateDigest); err != nil {
		t.Fatal(err)
	}
	want := "task_id: add-login\nclass: T2\nstatus: paused\nx-owner: me\ncreated_at: 2026-12-23\nupdated_at: 2026-12-23\n"
	if got := content(t, root, "state"); got != want {
		t.Errorf("state:\n%s", got)
	}
	after, err := tasks.Read(root, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := tasks.SetState(root, task.ID, "route_evidence", "required", after.StateDigest); err == nil {
		t.Error("a field Reel does not write was written")
	}
}

// A case-insensitive disk opens the folder of "add-login" under any spelling; the task does not
// have any spelling.
func TestATaskIsNamedExactly(t *testing.T) {
	root := t.TempDir()
	if err := tasks.Create(root, task); err != nil {
		t.Fatal(err)
	}
	read, err := tasks.Read(root, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	state := content(t, root, "state")
	if _, err := tasks.Read(root, "Add-Login"); !errors.Is(err, nodes.ErrNotFound) {
		t.Errorf("Read under another spelling = %v", err)
	}
	if err := tasks.SetState(root, "ADD-LOGIN", "class", "T2", read.StateDigest); !errors.Is(err, nodes.ErrNotFound) {
		t.Errorf("SetState under another spelling = %v", err)
	}
	if content(t, root, "state") != state {
		t.Error("the state was written")
	}
}

func TestReadOfAMissingTask(t *testing.T) {
	if _, err := tasks.Read(t.TempDir(), "nothing"); !errors.Is(err, nodes.ErrNotFound) {
		t.Errorf("Read = %v", err)
	}
}
