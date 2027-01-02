package ship

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/reach"
)

// shipped is a run that was sent with a pull request, and the commit it made.
func shipped(t *testing.T) (*world, executors.Request, artifacts.PullRequestContent) {
	t.Helper()
	w := newWorld(t)
	req := w.simple()
	result, _ := run(t, w.ship, req)
	pr := completed(t, result)
	w.forge.stands.Head = pr.Commit
	return w, req, pr
}

// another puts a commit that the run did not make on the run's branch of the forge.
func (w *world) another() string {
	w.t.Helper()
	other := git(w.t, w.origin, "rev-parse", "refs/heads/main~1")
	git(w.t, w.origin, "update-ref", "refs/heads/"+branch, other)
	return other
}

func sent(t *testing.T, w *world, req executors.Request, commit string, want forge.Sent) {
	t.Helper()
	want.Branch = branch
	if got := w.ship.Sent(context.Background(), req, commit); got != want {
		t.Errorf("\n got %+v\nwant %+v", got, want)
	}
}

var openPR = forge.PullRequest{URL: "https://github.com/owner/name/pull/1", Number: 1}

// A branch or a pull request is the run's only by its commit, and what is merged is not missing.
func TestWhatIsThereIsToldByItsCommit(t *testing.T) {
	t.Parallel()

	t.Run("the run's own", func(t *testing.T) {
		t.Parallel()
		w, req, pr := shipped(t)
		sent(t, w, req, pr.Commit, forge.Sent{Local: forge.HeldNone, Remote: forge.HeldOurs, Pull: forge.PullOpen, PullRequest: openPR})
	})

	t.Run("other work under the name", func(t *testing.T) {
		t.Parallel()
		w, req, pr := shipped(t)
		w.forge.stands.Head = w.another()
		sent(t, w, req, pr.Commit, forge.Sent{Local: forge.HeldNone, Remote: forge.HeldOther, Pull: forge.PullUnattributed})
	})

	for name, c := range map[string]struct {
		state forge.State
		want  forge.PullState
	}{
		"merged and its branch removed": {forge.State{Merged: true}, forge.PullMerged},
		"closed":                        {forge.State{Closed: true}, forge.PullClosed},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, req, pr := shipped(t)
			c.state.Head = pr.Commit
			w.forge.over = map[int]forge.State{1: c.state}
			git(t, w.origin, "update-ref", "-d", "refs/heads/"+branch)
			sent(t, w, req, pr.Commit, forge.Sent{Local: forge.HeldNone, Remote: forge.HeldNone, Pull: c.want, PullRequest: openPR})
		})
	}

	t.Run("merged with a commit that somebody put on top", func(t *testing.T) {
		t.Parallel()
		w, req, pr := shipped(t)
		w.forge.over = map[int]forge.State{1: {Merged: true, Head: w.another()}}
		w.forge.ended, w.forge.commits = &forge.Ending{Merged: true, Base: "main"}, []string{pr.Commit}
		sent(t, w, req, pr.Commit, forge.Sent{Local: forge.HeldNone, Remote: forge.HeldOther, Pull: forge.PullMerged, PullRequest: openPR})
	})

	t.Run("somebody else's merged one of the same name", func(t *testing.T) {
		t.Parallel()
		w, req, pr := shipped(t)
		w.forge.over = map[int]forge.State{1: {Merged: true, Head: w.another()}}
		sent(t, w, req, pr.Commit, forge.Sent{Local: forge.HeldNone, Remote: forge.HeldOther, Pull: forge.PullUnattributed})
	})

	t.Run("an open one whose checks cannot be read", func(t *testing.T) {
		t.Parallel()
		w, req, pr := shipped(t)
		w.forge.unread = forge.ErrRefused
		sent(t, w, req, pr.Commit, forge.Sent{Local: forge.HeldNone, Remote: forge.HeldOurs, Pull: forge.PullOpen, PullRequest: openPR})
		// A refusal says that it is open, and an open one holds what its branch does: not the run's.
		w.another()
		sent(t, w, req, pr.Commit, forge.Sent{Local: forge.HeldNone, Remote: forge.HeldOther, Pull: forge.PullUnattributed})
		// Any other answer that is none says nothing.
		w.forge.unread = forge.ErrMerging
		sent(t, w, req, pr.Commit, forge.Sent{Local: forge.HeldNone, Remote: forge.HeldOther, Pull: forge.PullUnknown})
	})

	t.Run("no commit to tell by", func(t *testing.T) {
		t.Parallel()
		w, req, _ := shipped(t)
		sent(t, w, req, "", forge.Sent{Local: forge.HeldNone, Remote: forge.HeldThere, Pull: forge.PullUnattributed})
	})

	t.Run("nothing was sent", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		req := w.simple()
		p := preview(t, w, req)
		sent(t, w, req, p.Commit, forge.Sent{Local: forge.HeldNone, Remote: forge.HeldNone, Pull: forge.PullNone})
	})
}

// A forge that does not answer has said nothing: not that there is none.
func TestASilentForgeIsNotAbsence(t *testing.T) {
	t.Parallel()
	for name, silence := range map[string]func(*world){
		"git":     func(w *world) { w.forge.address = filepath.Join(w.t.TempDir(), "nowhere.git") },
		"account": func(w *world) { w.forge.check = func(context.Context) error { return errors.New("no answer") } },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, req, pr := shipped(t)
			silence(w)
			w.forge.find = func(context.Context) error { return errors.New("no answer") }
			sent(t, w, req, pr.Commit, forge.Sent{Local: forge.HeldNone, Remote: forge.HeldUnknown, Pull: forge.PullUnknown})
		})
	}

	t.Run("its list of pull requests alone", func(t *testing.T) {
		t.Parallel()
		w, req, pr := shipped(t)
		w.forge.find = func(context.Context) error { return errors.New("no answer") }
		sent(t, w, req, pr.Commit, forge.Sent{Local: forge.HeldNone, Remote: forge.HeldOurs, Pull: forge.PullUnknown})
	})

	t.Run("no account to ask as", func(t *testing.T) {
		t.Parallel()
		w, req, pr := shipped(t)
		w.forge.check = func(context.Context) error { return forge.ErrAccount }
		sent(t, w, req, pr.Commit, forge.Sent{Local: forge.HeldNone, Remote: forge.HeldUnasked, Pull: forge.PullUnasked})
	})

	t.Run("an origin that is no forge's", func(t *testing.T) {
		t.Parallel()
		w, req, pr := shipped(t)
		git(t, w.person, "remote", "remove", "origin")
		sent(t, w, req, pr.Commit, forge.Sent{Local: forge.HeldNone, Remote: forge.HeldNoForge, Pull: forge.PullNoForge})
	})
}

// The level may be lower than when the work went out, so both places are asked whatever it is.
func TestBothPlacesAreAskedAtEveryLevel(t *testing.T) {
	t.Parallel()

	t.Run("sent, and the level lowered since", func(t *testing.T) {
		t.Parallel()
		w, req, pr := shipped(t)
		req.Run.Reach = reach.Commit
		sent(t, w, req, pr.Commit, forge.Sent{Local: forge.HeldNone, Remote: forge.HeldOurs, Pull: forge.PullOpen, PullRequest: openPR})
	})

	t.Run("a branch in the person's repository", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		req := w.simple()
		req.Run.Reach = reach.Commit
		result, _ := run(t, w.ship, req)
		pr := completed(t, result)
		req.Run.Reach = reach.PullRequest
		sent(t, w, req, pr.Commit, forge.Sent{Local: forge.HeldOurs, Remote: forge.HeldNone, Pull: forge.PullNone})
		git(t, w.person, "update-ref", "refs/heads/"+branch, w.base)
		sent(t, w, req, pr.Commit, forge.Sent{Local: forge.HeldOther, Remote: forge.HeldNone, Pull: forge.PullNone})
	})
}

// Asking changes neither the person's repository nor the forge, and leaves nothing behind.
func TestAskingChangesNothing(t *testing.T) {
	t.Parallel()
	w, req, pr := shipped(t)
	person, origin := files(t, w.person), files(t, w.origin)
	asked := len(w.forge.asked)
	w.ship.Sent(context.Background(), req, pr.Commit)
	w.ship.Sent(context.Background(), req, "")
	if !maps.Equal(files(t, w.person), person) || !maps.Equal(files(t, w.origin), origin) || len(w.forge.opened) != 1 || len(w.forge.asked) == asked {
		t.Error("asking changed something, or asked nothing")
	}
	if left, err := os.ReadDir(filepath.Join(w.ship.Data, "ship")); err != nil || len(left) != 0 {
		t.Errorf("left %v %v", left, err)
	}
}

// Reel repeats a sending that pushed and opened no pull request: the repeat pushes nothing and opens one.
func TestARepeatOpensOnePullRequestAndPushesNothing(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	req := w.simple()
	pushes := filepath.Join(t.TempDir(), "pushes")
	hook := "#!/bin/sh\ncat >>'" + pushes + "'\n"
	syscall.ForkLock.RLock()
	err := errors.Join(os.MkdirAll(filepath.Join(w.origin, "hooks"), 0o755), os.WriteFile(filepath.Join(w.origin, "hooks", "post-receive"), []byte(hook), 0o755))
	syscall.ForkLock.RUnlock()
	if err != nil {
		t.Fatal(err)
	}
	w.forge.open = func(context.Context) error { return errors.New("the network is down") }
	first, _ := run(t, w.ship, req)
	if first.Status == executors.Completed || len(w.forge.opened) != 0 {
		t.Fatalf("%+v, opened %d", first, len(w.forge.opened))
	}
	w.forge.open = nil
	req.Attempt = "attempt-2"
	second, events := run(t, w.ship, req)
	pr := completed(t, second)
	sentOnce, err := os.ReadFile(pushes)
	if err != nil || strings.Count(string(sentOnce), "\n") != 1 || len(w.forge.opened) != 1 || pr.Number != 1 {
		t.Errorf("pushes %q %v, opened %d, %+v", sentOnce, err, len(w.forge.opened), pr)
	}
	for _, e := range events {
		if e.Type == "pushed" {
			t.Errorf("pushed again: %+v", e)
		}
	}
}
