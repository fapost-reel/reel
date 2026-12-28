package ship

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/attach"
	"github.com/fapost-reel/reel/domain/forge"
)

// sentWorld is a connection whose branch is on the forge, with an open pull request where asked.
func sentWorld(t *testing.T, request bool) (w *world, commit, address string) {
	t.Helper()
	w, commit = connectionWorld(t)
	if err := w.push(commit, w.base); err != nil {
		t.Fatal(err)
	}
	if request {
		address = w.forge.create(forge.NewPullRequest{Head: attach.AttachBranch}).URL
		w.forge.stands = forge.State{Head: commit}
	}
	return w, commit, address
}

func (w *world) takeBack(taken forge.Taken) error {
	return w.ship.TakeBack(context.Background(), w.person, "ada", attach.AttachBranch, taken)
}

// closings are the pull requests the forge was asked to close.
func closings(w *world) (all []string) {
	w.forge.mu.Lock()
	defer w.forge.mu.Unlock()
	for _, asked := range w.forge.outbox {
		if strings.HasPrefix(asked, "close ") {
			all = append(all, asked)
		}
	}
	return all
}

// kept holds that the press was refused with the words, that nothing was closed and the branch of the
// forge holds what it held.
func kept(t *testing.T, w *world, taken forge.Taken, held, words string) {
	t.Helper()
	if err := w.takeBack(taken); err == nil || !strings.Contains(err.Error(), words) {
		t.Errorf("%q: %v", words, err)
	}
	if got := there(t, w); got != held {
		t.Errorf("%q: on the forge %q, held %q", words, got, held)
	}
	if got := closings(w); len(got) != 0 {
		t.Errorf("%q: closed %v", words, got)
	}
}

func TestTakingBackClosesTheRequestAndThenDeletesTheBranch(t *testing.T) {
	w, commit, address := sentWorld(t, true)
	main := git(t, w.origin, "rev-parse", "main")
	w.forge.closing = func() error {
		if there(t, w) != commit {
			t.Error("the branch was deleted before the request was closed")
		}
		return nil
	}
	if err := w.takeBack(forge.Taken{Commit: commit, Sent: true, Pull: address}); err != nil {
		t.Fatal(err)
	}
	if got := closings(w); !slices.Equal(got, []string{"close owner/name ada 1 " + commit}) || there(t, w) != "" {
		t.Errorf("%v %q", got, there(t, w))
	}
	if git(t, w.origin, "rev-parse", "main") != main || git(t, w.person, "rev-parse", attach.AttachBranch) != commit {
		t.Error("more than the branch of the forge went")
	}
	// A repeat finds nothing left to do.
	if err := w.takeBack(forge.Taken{Commit: commit, Sent: true, Pull: address}); err != nil || len(closings(w)) != 1 {
		t.Errorf("again: %v %v", err, closings(w))
	}
}

func TestTakingBackWhatHasNoOpenRequest(t *testing.T) {
	w, commit := connectionWorld(t)
	// Never sent.
	if err := w.takeBack(forge.Taken{Commit: commit}); err != nil || there(t, w) != "" || len(closings(w)) != 0 {
		t.Errorf("never sent: %v %v", err, closings(w))
	}
	for name, request := range map[string]bool{"no request": false, "a closed one": true} {
		w, commit, _ := sentWorld(t, request)
		if request {
			w.forge.over = map[int]forge.State{1: {Closed: true, Head: commit}}
		}
		if err := w.takeBack(forge.Taken{Commit: commit, Sent: true}); err != nil || there(t, w) != "" || len(closings(w)) != 0 {
			t.Errorf("%s: %v %q %v", name, err, there(t, w), closings(w))
		}
	}
}

func TestOnlyWhatWasShownIsTakenFromTheForge(t *testing.T) {
	w, commit, address := sentWorld(t, true)
	shown := forge.Taken{Commit: commit, Sent: true, Pull: address}

	kept(t, w, forge.Taken{Commit: commit, Pull: address}, commit, "Look again")
	kept(t, w, forge.Taken{Commit: commit, Sent: true}, commit, "Look again")
	kept(t, w, forge.Taken{Commit: commit, Sent: true, Pull: address + "0"}, commit, "Look again")
	kept(t, w, forge.Taken{Commit: commit[:12], Sent: true, Pull: address}, commit, "full hash")

	// The server's default branch is never deleted, whatever it holds.
	main := git(t, w.origin, "rev-parse", "main")
	if err := w.ship.TakeBack(context.Background(), w.person, "ada", "main", forge.Taken{Commit: main, Sent: true}); err == nil ||
		git(t, w.origin, "rev-parse", "main") != main || !strings.Contains(err.Error(), "default branch") {
		t.Errorf("the default branch: %v", err)
	}

	w.forge.over = map[int]forge.State{1: {Merged: true, Closed: false, Head: commit}}
	kept(t, w, shown, commit, "merged")
	w.forge.over = nil

	w.forge.find = func(context.Context) error { return errors.New("GitHub did not answer") }
	kept(t, w, shown, commit, "could not be read")
	w.forge.find = nil

	// Somebody added to it, or put other work there.
	git(t, w.origin, "update-ref", "refs/heads/"+attach.AttachBranch, w.base)
	kept(t, w, shown, w.base, "another commit")

	w.forge.address = w.origin + "-gone"
	kept(t, w, shown, w.base, "not reached")
}

// What moved after the look stays: git deletes the branch only while it holds the one commit.
func TestAServerBranchThatMovedAfterTheLookStays(t *testing.T) {
	w, commit, _ := sentWorld(t, false)
	w.forge.find = func(context.Context) error {
		git(t, w.origin, "update-ref", "refs/heads/"+attach.AttachBranch, w.base)
		return nil
	}
	if err := w.takeBack(forge.Taken{Commit: commit, Sent: true}); err == nil || there(t, w) != w.base {
		t.Errorf("%v %q", err, there(t, w))
	}
}

func TestAHalfDoneTakingBackIsFinishedByARepeat(t *testing.T) {
	w, commit, address := sentWorld(t, true)
	shown := forge.Taken{Commit: commit, Sent: true, Pull: address}

	w.forge.closing = func() error { return forge.ErrUnknown }
	if err := w.takeBack(shown); !errors.Is(err, forge.ErrUnknown) || there(t, w) != commit || !strings.Contains(err.Error(), "not known") {
		t.Errorf("a lost answer of the closing: %v %q", err, there(t, w))
	}
	w.forge.closing = nil

	git(t, w.origin, "config", "receive.denyDeletes", "true")
	err := w.takeBack(shown)
	if err == nil || there(t, w) != commit {
		t.Fatalf("the deletion refused: %v", err)
	}
	for _, said := range []string{address, "closed", attach.AttachBranch, "again"} {
		if !strings.Contains(err.Error(), said) {
			t.Errorf("%q is not said: %v", said, err)
		}
	}
	git(t, w.origin, "config", "--unset", "receive.denyDeletes")
	if err := w.takeBack(shown); err != nil || there(t, w) != "" || len(closings(w)) != 2 {
		t.Errorf("the repeat: %v %q %v", err, there(t, w), closings(w))
	}
}

func TestTheForgeSaysWhyItCannotBeAsked(t *testing.T) {
	w, _ := connectionWorld(t)
	ctx := context.Background()
	if err := w.ship.Reachable(ctx, w.person, "ada"); err != nil {
		t.Errorf("%v", err)
	}
	var choose *ChooseAccount
	w.forge.accounts = []string{"ada", "bob"}
	if err := w.ship.Reachable(ctx, w.person, ""); !errors.As(err, &choose) || len(choose.Logins) != 2 {
		t.Errorf("%v", err)
	}
	git(t, w.person, "remote", "remove", "origin")
	if err := w.ship.Reachable(ctx, w.person, "ada"); !errors.Is(err, ErrNoRepository) {
		t.Errorf("%v", err)
	}
}

// Deleting a branch ends every pull request from it and into it: one that was not shown stops it all.
func TestARequestThatHangsOnTheBranchStopsTheTaking(t *testing.T) {
	for name, c := range map[string]struct {
		other   forge.NewPullRequest
		request bool
	}{
		"a second from the branch":                   {forge.NewPullRequest{Head: attach.AttachBranch, Base: "release"}, true},
		"one based on it":                            {forge.NewPullRequest{Head: "work", Base: attach.AttachBranch}, true},
		"one based on a branch with none of its own": {forge.NewPullRequest{Head: "work", Base: attach.AttachBranch}, false},
	} {
		t.Run(name, func(t *testing.T) {
			w, commit, address := sentWorld(t, c.request)
			w.forge.hanging = []forge.NewPullRequest{c.other}
			kept(t, w, forge.Taken{Commit: commit, Sent: true, Pull: address}, commit, "pull/9 hangs on the branch")
		})
	}
}
