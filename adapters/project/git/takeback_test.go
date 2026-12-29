package git

import (
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/attach"
)

const connection = "refs/heads/" + attach.AttachBranch

// madeConnection is a folder with the branch Reel made.
func madeConnection(t *testing.T) (root, commit string) {
	t.Helper()
	root = ownedByJig(t)
	return root, attachIt(t, root)
}

func connectionOf(t *testing.T, root string) string {
	t.Helper()
	return runGit(t, root, "for-each-ref", "--format=%(objectname)", connection)
}

// left holds that the removal is refused with the words and the branch is where it was.
func left(t *testing.T, root, commit, words string) {
	t.Helper()
	before := connectionOf(t, root)
	for _, ask := range []error{Removable(t.Context(), root, commit), Remove(t.Context(), root, commit)} {
		if !errors.Is(ask, attach.ErrRefused) || !strings.Contains(ask.Error(), words) || strings.Contains(ask.Error(), "nothing was changed") {
			t.Errorf("%q: %v", words, ask)
		}
	}
	if got := connectionOf(t, root); got != before || got == "" {
		t.Errorf("%q: the branch holds %q, held %q", words, got, before)
	}
}

func TestTheBranchReelMadeIsRemovedAndNothingElse(t *testing.T) {
	root, commit := madeConnection(t)
	main := runGit(t, root, "rev-parse", "main")
	for _, wrong := range []string{commit[:12], main, strings.Repeat("a", 40)} {
		if err := Removable(t.Context(), root, wrong); !errors.Is(err, attach.ErrRefused) {
			t.Errorf("%s: %v", wrong, err)
		}
	}
	// Packed, as git's own housekeeping leaves refs.
	runGit(t, root, "pack-refs", "--all")
	runGit(t, root, "gc", "-q")
	for range 2 {
		if err := Remove(t.Context(), root, commit); err != nil {
			t.Fatal(err)
		}
	}
	if got := connectionOf(t, root); got != "" || runGit(t, root, "rev-parse", "main") != main {
		t.Errorf("left %q", got)
	}
}

// A connection with a board in it is Reel's own too.
func TestABranchWithABoardIsRemoved(t *testing.T) {
	root := neverJig(t)
	p := proposedWith(t, root, chosen("BOOK"))
	commit, err := CommitShown(t.Context(), root, attach.Answer{Base: p.Base, Digest: p.Digest(), Tracker: chosen("BOOK")})
	if err != nil || !strings.Contains(runGit(t, root, "show", commit+":"+processFile), "board:") {
		t.Fatalf("no board is in it: %v", err)
	}
	if err := Remove(t.Context(), root, commit); err != nil || connectionOf(t, root) != "" {
		t.Errorf("%v", err)
	}
}

func TestACommitOfAPersonOnTheBranchIsKept(t *testing.T) {
	root, commit := madeConnection(t)
	runGit(t, root, "checkout", "-q", attach.AttachBranch)
	lay(t, root, map[string]string{"mine.go": "package main\n"})
	commitAll(t, root, "my work")
	mine := runGit(t, root, "rev-parse", "HEAD")
	runGit(t, root, "checkout", "-q", "main")
	left(t, root, commit, "another commit")
	left(t, root, mine, "not as Reel made it")
}

// dated is git as a later moment has it: a commit made again in the same second would be the same one.
func dated(t *testing.T, root string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = root
	cmd.Env = []string{"PATH=" + realPath, "HOME=" + root, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_AUTHOR_DATE=2001-02-03T04:05:06Z", "GIT_COMMITTER_DATE=2001-02-03T04:05:06Z"}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestAnAmendedCommitIsKept(t *testing.T) {
	root, _ := madeConnection(t)
	runGit(t, root, "checkout", "-q", attach.AttachBranch)
	// The message and the files as they were: only the committer's time tells it apart.
	dated(t, root, "commit", "-q", "--amend", "--no-edit")
	amended := runGit(t, root, "rev-parse", "HEAD")
	runGit(t, root, "checkout", "-q", "main")
	left(t, root, amended, "not as Reel made it")
}

// A commit made again can look as Reel's in all it holds: the branch's history here says otherwise.
func TestACommitMadeAgainToLookAlikeIsKept(t *testing.T) {
	added := func(t *testing.T, root string) {
		lay(t, root, map[string]string{"mine.go": "package main\n"})
		runGit(t, root, "add", "mine.go")
	}
	for name, rewrite := range map[string]func(t *testing.T, root string){
		"amended with its author": func(t *testing.T, root string) {
			runGit(t, root, "checkout", "-q", attach.AttachBranch)
			added(t, root)
			dated(t, root, "commit", "-q", "--amend", "--reset-author", "--no-edit")
		},
		"taken back and committed anew": func(t *testing.T, root string) {
			runGit(t, root, "checkout", "-q", attach.AttachBranch)
			subject := runGit(t, root, "log", "-1", "--format=%s")
			runGit(t, root, "reset", "-q", "--soft", "HEAD~1")
			added(t, root)
			dated(t, root, "commit", "-q", "-m", subject)
		},
		"the branch removed and made again": func(t *testing.T, root string) {
			other := dated(t, root, "commit-tree", attach.AttachBranch+"^{tree}", "-p", attach.AttachBranch+"~1",
				"-m", runGit(t, root, "log", "-1", "--format=%s", attach.AttachBranch))
			runGit(t, root, "branch", "-q", "-D", attach.AttachBranch)
			runGit(t, root, "branch", "-q", attach.AttachBranch, other)
		},
	} {
		t.Run(name, func(t *testing.T) {
			root, made := madeConnection(t)
			rewrite(t, root)
			now := connectionOf(t, root)
			runGit(t, root, "checkout", "-q", "main")
			if now == made {
				t.Fatal("nothing was made again")
			}
			left(t, root, now, "not as Reel made it")
		})
	}
}

func TestABranchWithNoHistoryHereIsKept(t *testing.T) {
	root := ownedByJig(t)
	runGit(t, root, "config", "core.logallrefupdates", "false")
	left(t, root, attachIt(t, root), "cannot show")
}

func TestACheckedOutBranchIsKept(t *testing.T) {
	root, commit := madeConnection(t)
	runGit(t, root, "checkout", "-q", attach.AttachBranch)
	left(t, root, commit, "checked out")
	runGit(t, root, "checkout", "-q", "main")
	tree := filepath.Join(t.TempDir(), "tree")
	runGit(t, root, "worktree", "add", "-q", tree, attach.AttachBranch)
	left(t, root, commit, "checked out")
	runGit(t, root, "worktree", "remove", tree)
	if err := Remove(t.Context(), root, commit); err != nil {
		t.Fatal(err)
	}
}

// The last look is not the removal: git itself checks what the branch holds as it deletes it.
func TestABranchThatMovedSinceTheLookIsKept(t *testing.T) {
	root, commit := madeConnection(t)
	main := runGit(t, root, "rev-parse", "main")
	runGit(t, root, "update-ref", connection, main)
	if err := removeAt(t.Context(), root, commit); err == nil || connectionOf(t, root) != main {
		t.Errorf("%v %q", err, connectionOf(t, root))
	}
}

func TestOnlyARepositoryWithNoCommitIsEmpty(t *testing.T) {
	root := t.TempDir()
	runGit(t, root, "init", "-q", "-b", "main")
	empty := func() bool {
		t.Helper()
		got, err := Empty(t.Context(), root)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if !empty() {
		t.Error("a new one is not empty")
	}
	var none attach.NoCommit
	if _, err := Propose(t.Context(), root, nil); !errors.As(err, &none) || !errors.Is(err, attach.ErrNoCommit) {
		t.Errorf("proposed: %v", err)
	}
	runGit(t, root, "config", "user.name", "Ada")
	runGit(t, root, "config", "user.email", "ada@example.invalid")
	runGit(t, root, "commit", "-q", "--allow-empty", "-m", "first")
	if empty() {
		t.Error("one with a commit is empty")
	}
	// A branch with no commit yet beside others is no empty repository.
	runGit(t, root, "checkout", "-q", "--orphan", "new")
	if empty() {
		t.Error("one with another branch is empty")
	}
}

// A branch with no commit beside others is not a repository with none.
func TestAnUnbornBranchBesideOthersIsNotAFolderWithNoCommit(t *testing.T) {
	root := neverJig(t)
	runGit(t, root, "checkout", "-q", "--orphan", "new")
	_, err := Propose(t.Context(), root, nil)
	if errors.Is(err, attach.ErrNoCommit) || !errors.Is(err, attach.ErrRefused) || !strings.Contains(err.Error(), "branch with no commit") {
		t.Errorf("%v", err)
	}
}
