package ship

import (
	"context"
	"testing"

	"github.com/fapost-reel/reel/domain/attach"
	"github.com/fapost-reel/reel/domain/forge"
)

// connectionWorld is a world with a branch of one commit on the base that adds Reel's record.
func connectionWorld(t *testing.T) (w *world, commit string) {
	t.Helper()
	w = newWorld(t)
	git(t, w.person, "checkout", "-q", "-b", attach.AttachBranch, w.base)
	write(t, w.person, attach.RecordPath, "{}\n")
	git(t, w.person, "add", "-f", attach.RecordPath)
	git(t, w.person, "commit", "-qm", "connect")
	commit = git(t, w.person, "rev-parse", "HEAD")
	git(t, w.person, "checkout", "-q", "main")
	return w, commit
}

// there is what the branch holds on the forge, "" where there is none.
func there(t *testing.T, w *world) string {
	t.Helper()
	return git(t, w.origin, "for-each-ref", "--format=%(objectname)", "refs/heads/"+attach.AttachBranch)
}

func (w *world) push(commit, parent string) error {
	return w.ship.PushReady(context.Background(), w.person, "ada", attach.AttachBranch, commit, parent, free)
}

func TestOnlyTheCommitOfTheConnectionIsPushed(t *testing.T) {
	w, commit := connectionWorld(t)
	empty := git(t, w.person, "commit-tree", w.base+"^{tree}", "-p", w.base, "-m", "nothing")
	if err := w.push(commit, commit); err == nil {
		t.Error("another parent went")
	}
	if err := w.push(empty, w.base); err == nil {
		t.Error("a commit the branch does not hold went")
	}
	git(t, w.person, "update-ref", "refs/heads/"+attach.AttachBranch, empty)
	if err := w.push(empty, w.base); err == nil {
		t.Error("a commit without the record went")
	}
	if got := there(t, w); got != "" {
		t.Errorf("on the forge: %s", got)
	}
	git(t, w.person, "update-ref", "refs/heads/"+attach.AttachBranch, commit)

	// Other work under the name is never written over, not even by a fast forward.
	git(t, w.person, "push", "-q", w.origin, w.base+":refs/heads/"+attach.AttachBranch)
	if err := w.push(commit, w.base); err == nil {
		t.Error("written over")
	}
	if got := there(t, w); got != w.base {
		t.Errorf("on the forge: %s", got)
	}
	git(t, w.origin, "update-ref", "-d", "refs/heads/"+attach.AttachBranch)

	for range 2 {
		if err := w.push(commit, w.base); err != nil {
			t.Fatal(err)
		}
	}
	if got := there(t, w); got != commit {
		t.Errorf("on the forge: %s", got)
	}
	sent := w.ship.BranchSent(context.Background(), w.person, "ada", attach.AttachBranch, commit)
	if sent.Local != forge.HeldOurs || sent.Remote != forge.HeldOurs || sent.Pull != forge.PullNone || sent.Branch != attach.AttachBranch {
		t.Errorf("%+v", sent)
	}
	for at, want := range map[string]bool{w.base: false, commit: true} {
		if got, err := w.ship.Attached(context.Background(), w.person, at); err != nil || got != want {
			t.Errorf("attached at %s: %v %v", at, got, err)
		}
	}
}
