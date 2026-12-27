package main

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/adapters/store/sqlite"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/workspace"
)

func TestTheFolderIsAskedOfBothLines(t *testing.T) {
	stable, next, err := usualDirs("stable")
	if err != nil {
		t.Fatal(err)
	}
	alone := t.TempDir()
	for data, want := range map[string][]string{stable: {stable, next}, next: {stable, next}, alone: {alone}} {
		f, err := newConnectFolder(data)
		if err != nil || !slices.Equal(f.records, want) {
			t.Errorf("%s: %v %v", data, f.records, err)
		}
	}
}

func TestAHeldProjectIsNotConnected(t *testing.T) {
	t.Parallel()
	root, data := t.TempDir(), t.TempDir()
	store, err := sqlite.Open(t.Context(), data)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	p := nodes.Project{ID: "p", Path: root, Autopilot: nodes.Off, Reach: "ask", Parallel: 1, ChecksWait: 30, Depth: process.Full, Access: "closed", Conversations: "one"}
	write := func(fn func(nodes.Tx) error) {
		t.Helper()
		if err := store.Write(t.Context(), fn); err != nil {
			t.Fatal(err)
		}
	}
	write(func(tx nodes.Tx) error { return tx.InsertProject(p) })
	f := connectFolder{records: []string{data}}
	if err := f.Free(t.Context(), root); err != nil {
		t.Fatalf("free: %v", err)
	}
	p.Tampered = ".git/config"
	write(func(tx nodes.Tx) error { return tx.UpdateProject(p) })
	if err := f.Free(t.Context(), root); !errors.Is(err, workspace.ErrGitHeld) || !strings.Contains(err.Error(), root) {
		t.Errorf("held: %v", err)
	}
	// Asking holds nothing in this process: the other line may let the project go again.
	if err := workspace.GitHeld(root); err != nil {
		t.Errorf("asking held git: %v", err)
	}
}

func TestAProposalNamesTheOpenTasks(t *testing.T) {
	t.Parallel()
	root := jigsProject(t)
	put(t, root+"/.ai/workspace/tasks/one/task.md", "# One\n\n## Goal\n\nDo one.\n")
	put(t, root+"/.ai/workspace/tasks/one/state", "status: active\n")
	f := connectFolder{records: []string{t.TempDir()}}
	p, err := f.Propose(t.Context(), root)
	if err != nil || !slices.Contains(p.OpenTasks, "one") {
		t.Fatalf("%v %v", p.OpenTasks, err)
	}
	commit, err := f.Commit(t.Context(), root, p.Base, p.Digest(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if b, err := f.Branch(t.Context(), root); err != nil || b.Commit != commit {
		t.Errorf("%+v %v", b, err)
	}
}
