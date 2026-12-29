package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/adapters/store/sqlite"
	"github.com/fapost-reel/reel/domain/attach"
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
	p, err := f.Propose(t.Context(), root, nil)
	if err != nil || !slices.Contains(p.OpenTasks, "one") {
		t.Fatalf("%v %v", p.OpenTasks, err)
	}
	commit, err := f.Commit(t.Context(), root, attach.Answer{Base: p.Base, Digest: p.Digest()})
	if err != nil {
		t.Fatal(err)
	}
	if b, err := f.Branch(t.Context(), root); err != nil || b.Commit != commit {
		t.Errorf("%+v %v", b, err)
	}
}

// The page's look at a project Jig was at work in names its open tasks.
func TestAProposalReadsAProjectInUse(t *testing.T) {
	t.Parallel()
	f := connectFolder{records: []string{t.TempDir()}}
	p, err := f.Propose(t.Context(), projectInUse(t), nil)
	if err != nil || !slices.Equal(p.OpenTasks, openInUse) {
		t.Errorf("%v %v", p.OpenTasks, err)
	}
}

// bareProject is a repository Jig was never in.
func bareProject(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(root, "package.json"), "{}\n")
	put(t, filepath.Join(root, "run.sh"), "#!/bin/sh\n")
	gitOut(t, root, nil, "init", "-q", "-b", "main")
	gitOut(t, root, nil, "config", "user.name", "Ada")
	gitOut(t, root, nil, "config", "user.email", "ada@example.invalid")
	commitIn(t, root, "first")
	return root
}

// The real Jig reads what Reel made, and after a detach `jig init` finds nothing of its own to mend.
func TestRealJigReadsAProjectConnectedWithoutIt(t *testing.T) {
	t.Parallel()
	root, home := bareProject(t), t.TempDir()
	f := connectFolder{records: []string{t.TempDir()}}
	p, err := f.Propose(t.Context(), root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Commit(t.Context(), root, attach.Answer{Base: p.Base, Digest: p.Digest()}); err != nil {
		t.Fatal(err)
	}
	gitOut(t, root, nil, "merge", "-q", "--ff-only", "reel/attach")
	for _, args := range [][]string{{"status"}, {"knowledge", "check"}} {
		if said, ok := jigIn(t, root, home, args...); !ok {
			t.Errorf("jig %v:\n%s", args, said)
		} else if args[0] == "knowledge" && !strings.Contains(said, "0 failures") {
			t.Errorf("%s", said)
		}
	}
	if said, err := move(t, root, t.TempDir(), "y\n", true); err != nil || !strings.Contains(said, "jig init") || strings.Contains(said, "Jig and Reel") {
		t.Fatalf("%v\n%s", err, said)
	}
	gitOut(t, root, nil, "merge", "-q", "--ff-only", "reel/detach")

	// `jig init` installs from a Jig of this Mac's, which a CI machine may not have.
	installed := filepath.Join(personHome, ".local/share/jig/scripts/jig")
	if _, err := os.Stat(installed); err != nil {
		t.Skip("no Jig installed here: `jig init` is not tried")
	}
	for _, args := range [][]string{{"init"}, {"status"}} {
		cmd := exec.CommandContext(t.Context(), installed, args...)
		cmd.Dir, cmd.Env = root, []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "JIG_HOME=" + filepath.Join(personHome, ".local/share/jig"),
			"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null"}
		said, err := cmd.CombinedOutput()
		if err != nil || args[0] == "status" && !strings.Contains(string(said), "drift: 0 modified, 0 missing") {
			t.Fatalf("jig %v: %v\n%s", args, err, said)
		}
	}
}
