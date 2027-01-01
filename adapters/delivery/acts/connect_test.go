package acts_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/adapters/project/git"
	"github.com/fapost-reel/reel/domain/attach"
	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/nodes"
)

// folder asks real git, and counts how often it was asked.
type folder struct {
	held  error
	asked atomic.Int64
}

func (f *folder) Free(context.Context, string) error { return f.held }

func (f *folder) Branch(ctx context.Context, root string) (attach.Branch, error) {
	f.asked.Add(1)
	return git.BranchOf(ctx, root)
}

func (f *folder) Propose(ctx context.Context, root string, with *attach.Tracker) (attach.Proposal, error) {
	f.asked.Add(1)
	return git.Propose(ctx, root, with)
}

func (f *folder) Facts(ctx context.Context, root, commit string, plan *attach.Plan) (attach.Facts, error) {
	return git.FactsOf(ctx, root, commit, plan)
}

func (f *folder) Unpushed(ctx context.Context, root, on, of string) ([]attach.Commit, error) {
	return git.Unpushed(ctx, root, on, of)
}

func (f *folder) Commit(ctx context.Context, root string, a attach.Answer) (string, error) {
	f.asked.Add(1)
	return git.CommitShown(ctx, root, a)
}

func (f *folder) Empty(ctx context.Context, root string) (bool, error) { return git.Empty(ctx, root) }

func (f *folder) Removable(ctx context.Context, root, commit string) error {
	return git.Removable(ctx, root, commit)
}

func (f *folder) Remove(ctx context.Context, root, commit string) error {
	return git.Remove(ctx, root, commit)
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null"}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// jigs is a repository with Jig in it, as small as Jig can be.
func jigs(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\n"
	for name, content := range map[string]string{
		".ai/scripts/jig": script,
		".ai/manifest": fmt.Sprintf("jig.version: 1.5.0\njig.mode: copy\nadapters: [claude]\n---\n%s .ai/scripts/jig\n",
			jigformat.BlobHash("", []byte(script))),
	} {
		at := filepath.Join(root, name)
		if err := errors.Join(os.MkdirAll(filepath.Dir(at), 0o755), os.WriteFile(at, []byte(content), 0o644)); err != nil {
			t.Fatal(err)
		}
	}
	gitIn(t, root, "init", "-q", "-b", "main")
	gitIn(t, root, "config", "user.name", "Ada")
	gitIn(t, root, "config", "user.email", "ada@example.invalid")
	gitIn(t, root, "add", "-A")
	gitIn(t, root, "commit", "-qm", "first")
	return root
}

func connecting(t *testing.T) (*fixture, *folder, string, acts.Looked) {
	t.Helper()
	f := newFixture(t)
	git := &folder{}
	f.acts.Folder = git
	root := jigs(t)
	f.must(f.engine.SetTrust(f.ctx, "", root, true))
	seen, err := f.acts.Look(f.ctx, "", root, nil)
	f.must(err)
	if seen.Plan == nil {
		t.Fatalf("no plan: %+v", seen)
	}
	return f, git, root, seen
}

// asShown is a yes to the plan a look gave, with no question of it answered.
func asShown(seen acts.Looked) acts.Shown {
	return acts.Shown{Base: seen.Plan.Base, Digest: seen.Plan.Digest()}
}

func branches(t *testing.T, root string) string {
	t.Helper()
	return gitIn(t, root, "for-each-ref", "--format=%(refname)", "refs/heads/reel")
}

func (f *fixture) connections() (all []acts.Connecting) {
	f.Helper()
	all, err := f.acts.Connecting(f.ctx)
	f.must(err)
	return all
}

func (f *fixture) projects() (n int) {
	f.Helper()
	f.must(f.store.Read(f.ctx, func(tx nodes.Tx) error {
		all, err := tx.Projects()
		n = len(all)
		return err
	}))
	return n
}

func TestAYesToAnOldPlanCommitsNothing(t *testing.T) {
	f, _, root, seen := connecting(t)
	gitIn(t, root, "commit", "-q", "--allow-empty", "-m", "main moved")
	_, err := f.acts.Connect(f.ctx, "", root, asShown(seen))
	if !errors.Is(err, attach.ErrMoved) || branches(t, root) != "" || len(f.connections()) != 1 {
		t.Errorf("%v %q", err, branches(t, root))
	}
}

func TestAHeldOrTakenFolderGetsNoBranch(t *testing.T) {
	f, git, root, seen := connecting(t)
	git.held = errors.New("git is held off the project")
	before := git.asked.Load()
	again, err := f.acts.Look(f.ctx, "", root, nil)
	if err != nil || again.Why == nil || again.Plan != nil {
		t.Errorf("looked at: %+v %v", again, err)
	}
	if _, err := f.acts.Connect(f.ctx, "", root, asShown(seen)); !errors.Is(err, git.held) {
		t.Errorf("connected: %v", err)
	}
	if git.asked.Load() != before || branches(t, root) != "" {
		t.Errorf("git was asked: %q", branches(t, root))
	}
	git.held = nil
	f.engine.MayAdd = func(context.Context, string) error { return nodes.Elsewhere("a project of stable") }
	if _, err := f.acts.Connect(f.ctx, "", root, asShown(seen)); !errors.Is(err, nodes.ErrElsewhere) {
		t.Errorf("the other line's: %v", err)
	}
	if branches(t, root) != "" || len(f.connections()) != 1 {
		t.Errorf("left %q %+v", branches(t, root), f.connections())
	}
}

func TestTwoPressesMakeOneBranchAndOneProject(t *testing.T) {
	f, _, root, seen := connecting(t)
	var wg sync.WaitGroup
	var commits [2]string
	for i := range commits {
		wg.Go(func() {
			done, err := f.acts.Connect(f.ctx, "", root, asShown(seen))
			if err != nil {
				t.Error(err)
			}
			commits[i] = done.Branch.Commit
		})
	}
	wg.Wait()
	if commits[0] == "" || commits[0] != commits[1] || branches(t, root) != "refs/heads/reel/attach" || len(f.connections()) != 1 {
		t.Errorf("%q %q %+v", commits, branches(t, root), f.connections())
	}
	var refused atomic.Int64
	link := filepath.Join(t.TempDir(), "link")
	f.must(os.Symlink(root, link))
	for _, path := range []string{root, link} {
		wg.Go(func() {
			var why acts.Refusal
			if _, err := f.acts.AddProject(f.ctx, "", path); errors.As(err, &why) {
				refused.Add(1)
			} else if err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if refused.Load() != 1 || f.projects() != 2 || len(f.connections()) != 0 {
		t.Errorf("refused %d, projects %d, %+v", refused.Load(), f.projects(), f.connections())
	}
}

func TestNothingIsConnectedWhileReelDrains(t *testing.T) {
	f, _, root, seen := connecting(t)
	f.engine.Drain("Reel is about to switch builds")
	_, err := f.acts.Connect(f.ctx, "", root, asShown(seen))
	if !errors.Is(err, nodes.ErrShut) || branches(t, root) != "" {
		t.Errorf("%v %q", err, branches(t, root))
	}
}

func TestAConnectionGivenUpLeavesNoProject(t *testing.T) {
	f, _, root, seen := connecting(t)
	done, err := f.acts.Connect(f.ctx, "", root, asShown(seen))
	f.must(err)
	all := f.connections()
	if done.Branch.State != attach.BranchWaits || len(all) != 1 || all[0].Path != root || all[0].Branch.State != attach.BranchWaits || f.projects() != 1 {
		t.Fatalf("%+v %+v %d", done.Branch, all, f.projects())
	}
	f.must(f.acts.ForgetConnection(f.ctx, root))
	if len(f.connections()) != 0 || f.projects() != 1 || branches(t, root) == "" {
		t.Errorf("%+v %d", f.connections(), f.projects())
	}
}

func TestAFolderIsLookedAtAsItIs(t *testing.T) {
	f, _, root, _ := connecting(t)
	gitIn(t, root, "rm", "-q", ".ai/manifest")
	gitIn(t, root, "commit", "-qm", "a part of Jig is left")
	seen, err := f.acts.Look(f.ctx, "", root, nil)
	if err != nil || !errors.Is(seen.Why, attach.ErrRefused) || seen.Plan != nil || seen.Branch.State != attach.BranchNone {
		t.Errorf("a trace of Jig: %+v %v", seen, err)
	}
	gitIn(t, root, "rm", "-q", "-r", ".ai")
	gitIn(t, root, "commit", "-qm", "no Jig")
	seen, err = f.acts.Look(f.ctx, "", root, nil)
	if err != nil || seen.Why != nil || seen.Plan == nil || !seen.Plan.Bare {
		t.Errorf("no Jig: %+v %v", seen, err)
	}
	var why acts.Refusal
	if _, err := f.acts.Look(f.ctx, "", t.TempDir(), nil); !errors.As(err, &why) {
		t.Errorf("no repository: %v", err)
	}
}
