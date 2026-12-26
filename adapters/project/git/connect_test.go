package git

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/fapost-reel/reel/domain/attach"
)

// kept is what a refusal or a stop must not change besides what standing reads: the branches and the
// settings of the repository.
func kept(t *testing.T, root string) string {
	t.Helper()
	config, err := os.ReadFile(filepath.Join(root, ".git/config"))
	if err != nil {
		t.Fatal(err)
	}
	return standing(t, root) + string(config) + runGit(t, root, "for-each-ref", "--format=%(refname) %(objectname)")
}

func branchOf(t *testing.T, root string) attach.Branch {
	t.Helper()
	b, err := BranchOf(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// withOrigin is the last fetched default branch of origin, at the commit.
func withOrigin(t *testing.T, root, commit string) {
	t.Helper()
	runGit(t, root, "update-ref", "refs/remotes/origin/main", commit)
}

func TestABranchIsReadAsItIs(t *testing.T) {
	root := ownedByJig(t)
	base := runGit(t, root, "rev-parse", "HEAD")
	if b := branchOf(t, root); b.State != attach.BranchNone || b.On != "main" || b.Tip != base {
		t.Fatalf("before: %+v", b)
	}
	commit := attachIt(t, root)
	b := branchOf(t, root)
	if b.State != attach.BranchWaits || b.Commit != commit || b.Parent != base || b.Files < 3 || b.Since.IsZero() {
		t.Fatalf("made: %+v", b)
	}
	// Whatever is checked out.
	runGit(t, root, "checkout", "-q", "-b", "work")
	if b := branchOf(t, root); b.State != attach.BranchWaits || b.On != "main" {
		t.Errorf("on another branch: %+v", b)
	}
	runGit(t, root, "checkout", "-q", "main")
	lay(t, root, map[string]string{"main.go": "package main\n"})
	commitAll(t, root, "work")
	if b := branchOf(t, root); b.State != attach.BranchBehind || b.Tip == base {
		t.Errorf("main moved on: %+v", b)
	}
}

func TestAMergedConnectionIsConnectedOrOld(t *testing.T) {
	for _, how := range []string{"ff", "merge", "squash"} {
		t.Run(how, func(t *testing.T) {
			root := ownedByJig(t)
			attachIt(t, root)
			switch how {
			case "ff":
				runGit(t, root, "merge", "-q", "--ff-only", "reel/attach")
			case "merge":
				runGit(t, root, "merge", "-q", "--no-ff", "-m", "merge", "reel/attach")
			case "squash":
				runGit(t, root, "merge", "-q", "--squash", "reel/attach")
				runGit(t, root, "commit", "-qm", "squashed")
			}
			if b := branchOf(t, root); b.State != attach.Connected {
				t.Fatalf("merged: %+v", b)
			}
			runGit(t, root, "rm", "-rq", ".reel")
			runGit(t, root, "commit", "-qm", "Jig again")
			if b := branchOf(t, root); b.State != attach.BranchOld {
				t.Errorf("taken back: %+v", b)
			}
		})
	}
}

func TestABranchThatIsNotOursIsNotWaiting(t *testing.T) {
	t.Run("parent left main", func(t *testing.T) {
		root := ownedByJig(t)
		attachIt(t, root)
		runGit(t, root, "commit", "-q", "--amend", "-m", "first, rewritten")
		if b := branchOf(t, root); b.State != attach.BranchOld {
			t.Errorf("%+v", b)
		}
	})
	t.Run("another commit", func(t *testing.T) {
		root := ownedByJig(t)
		runGit(t, root, "branch", "reel/attach", "HEAD")
		if b := branchOf(t, root); b.State != attach.BranchForeign || b.Parent != "" {
			t.Errorf("%+v", b)
		}
	})
	t.Run("work on top", func(t *testing.T) {
		root := ownedByJig(t)
		attachIt(t, root)
		runGit(t, root, "checkout", "-q", "reel/attach")
		runGit(t, root, "commit", "-q", "--allow-empty", "-m", "more")
		runGit(t, root, "checkout", "-q", "main")
		if b := branchOf(t, root); b.State != attach.BranchForeign {
			t.Errorf("%+v", b)
		}
	})
}

func TestAColleaguesConnectionIsSeenAsLastFetched(t *testing.T) {
	root := ownedByJig(t)
	commit := attachIt(t, root)
	runGit(t, root, "branch", "-D", "reel/attach")
	withOrigin(t, root, commit)
	if b := branchOf(t, root); b.State != attach.Pull {
		t.Fatalf("%+v", b)
	}
	runGit(t, root, "merge", "-q", "--ff-only", commit)
	if b := branchOf(t, root); b.State != attach.Connected {
		t.Errorf("%+v", b)
	}
}

func TestReadingChangesNothing(t *testing.T) {
	root := ownedByJig(t)
	lay(t, root, map[string]string{"Makefile": "edited\n", "new.txt": "new\n", "also.txt": "new\n"})
	before := kept(t, root)
	p, err := Propose(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	if p.Uncommitted != 3 || p.Jig != "1.5.0" || p.On != "main" || p.Branch != "reel/attach" || p.Unpushed != nil || len(p.Preview()) == 0 {
		t.Errorf("%+v", p)
	}
	if kept(t, root) != before {
		t.Error("the folder was changed")
	}
	withOrigin(t, root, runGit(t, root, "rev-parse", "HEAD"))
	commitAll(t, root, "not pushed yet")
	if p, err = Propose(t.Context(), root); err != nil || len(p.Unpushed) != 1 || p.Unpushed[0].Title != "not pushed yet" || p.Uncommitted != 0 {
		t.Errorf("%+v %v", p.Unpushed, err)
	}
	// What is committed after a branch was made does not travel with it.
	if got, err := Unpushed(t.Context(), root, "main", "HEAD~1"); err != nil || len(got) != 0 {
		t.Errorf("up to the commit before: %+v %v", got, err)
	}
}

func TestARefusalOrAnotherPlanMakesNothing(t *testing.T) {
	root := ownedByJig(t)
	lay(t, root, map[string]string{".claude/skills/jig-task/SKILL.md": "mine now\n"})
	commitAll(t, root, "edited")
	p, err := Propose(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Questions) != 1 {
		t.Fatalf("%+v", p.Questions)
	}
	yes := map[string]bool{p.Questions[0].ID: true}
	for name, try := range map[string]func() error{
		"no answer":      func() error { _, err := CommitShown(t.Context(), root, p.Base, p.Digest(), nil); return err },
		"another digest": func() error { _, err := CommitShown(t.Context(), root, p.Base, "0", yes); return err },
		"another base":   func() error { _, err := CommitShown(t.Context(), root, "0", p.Digest(), yes); return err },
	} {
		before := kept(t, root)
		if err := try(); err == nil {
			t.Errorf("%s: done", name)
		}
		if kept(t, root) != before {
			t.Errorf("%s: the folder was changed", name)
		}
	}
	lay(t, root, map[string]string{"main.go": "package main\n"})
	commitAll(t, root, "main moved")
	before := kept(t, root)
	if _, err := CommitShown(t.Context(), root, p.Base, p.Digest(), yes); !errors.Is(err, attach.ErrMoved) {
		t.Errorf("after main moved: %v", err)
	}
	if kept(t, root) != before {
		t.Error("the folder was changed")
	}
	if p, err = Propose(t.Context(), root); err != nil {
		t.Fatal(err)
	}
	commit, err := CommitShown(t.Context(), root, p.Base, p.Digest(), yes)
	if err != nil || runGit(t, root, "rev-parse", "reel/attach") != commit {
		t.Fatalf("%q %v", commit, err)
	}
}

// A stop at any start of git, reading or committing, leaves the project as it was, or with the whole branch.
func TestAStopWhileConnectingLeavesNoHalf(t *testing.T) {
	root := ownedByJig(t)
	p, err := Propose(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	digest := p.Digest()
	shim := t.TempDir()
	lay(t, shim, map[string]string{"git": `#!/bin/sh
n=$(($(cat "` + shim + `/count") + 1)); echo $n >"` + shim + `/count"
[ $n -lt $(cat "` + shim + `/last") ] || exit 9
PATH="` + realPath + `" exec git "$@"
`})
	if err := os.Chmod(filepath.Join(shim, "git"), 0o755); err != nil {
		t.Fatal(err)
	}
	before := kept(t, root)
	path := os.Getenv("PATH")
	for last := 1; ; last++ {
		lay(t, shim, map[string]string{"count": "0", "last": fmt.Sprint(last)})
		t.Setenv("PATH", shim+":"+realPath)
		_, err := CommitShown(t.Context(), root, p.Base, digest, nil)
		t.Setenv("PATH", path)
		after := kept(t, root)
		if err != nil {
			if after != before {
				t.Fatalf("stopped at %d the folder is another", last)
			}
			continue
		}
		made := runGit(t, root, "for-each-ref", "--format=%(refname)", "refs/heads/reel")
		if last < 8 || !slices.Equal([]string{"refs/heads/reel/attach"}, []string{made}) {
			t.Fatalf("done after %d starts, the branches %q", last, made)
		}
		return
	}
}
