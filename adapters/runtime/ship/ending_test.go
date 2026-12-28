package ship

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/forge"
)

// A merge holds the run's commit only where it went into the default branch, and it is asked about only
// in the repository the pull request is in.
func TestOnlyAMergeIntoTheDefaultBranchHoldsTheCommit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	commit := "0123456789012345678901234567890123456789"
	pull := artifacts.PullRequestContent{URL: "https://github.com/owner/name/pull/3", Number: 3, Branch: branch, Commit: commit}
	for base, holds := range map[string]bool{"main": true, "release": false} {
		w := newWorld(t)
		git(t, w.person, "remote", "set-url", "origin", "https://github.com/owner/name.git")
		w.forge.ended, w.forge.commits = &forge.Ending{Merged: true, Base: base}, []string{commit}
		got, err := w.ship.Ending(ctx, w.person, "", pull)
		if err != nil || !got.Merged || got.Holds != holds {
			t.Errorf("into %s: %+v %v", base, got, err)
		}
	}
	w := newWorld(t)
	git(t, w.person, "remote", "set-url", "origin", "https://github.com/other/name")
	if got, err := w.ship.Ending(ctx, w.person, "", pull); err == nil || len(w.forge.outbox) != 0 {
		t.Errorf("another repository: %+v %v, asked %q", got, err, w.forge.outbox)
	}
}

// The reviews are those of the run's own pull request, read as its project's account. In another
// repository, or for a run that opened none, the forge is not asked.
func TestReviewsAreReadWhereThePullRequestIs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pull := artifacts.PullRequestContent{URL: "https://github.com/owner/name/pull/3", Number: 3, Branch: branch, Commit: "0123456789012345678901234567890123456789"}
	for name, c := range map[string]struct {
		origin string
		pull   artifacts.PullRequestContent
		asked  int
	}{
		"its own":            {"https://github.com/owner/name.git", pull, 1},
		"another repository": {"https://github.com/other/name", pull, 0},
		"none was opened":    {"https://github.com/owner/name.git", artifacts.PullRequestContent{Branch: branch, Commit: pull.Commit}, 0},
	} {
		w := newWorld(t)
		git(t, w.person, "remote", "set-url", "origin", c.origin)
		got, err := w.ship.Reviews(ctx, w.person, "", c.pull)
		if (err == nil) != (c.asked == 1) || c.asked == 1 && got.Author != "author" {
			t.Errorf("%s: %+v %v", name, got, err)
		}
		if len(w.forge.outbox) != c.asked || c.asked == 1 && !strings.HasPrefix(w.forge.outbox[0], "reviews owner/name ") {
			t.Errorf("%s: asked %q", name, w.forge.outbox)
		}
	}
}

// Who is asked is looked for as the one account known where the project names none, and an address of another
// repository is not asked about in this one.
func TestWhoIsAskedIsLookedForWhereTheCheckoutPoints(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newWorld(t)
	git(t, w.person, "remote", "set-url", "origin", "https://github.com/owner/name.git")
	seven, other := "https://github.com/owner/name/pull/7", "https://github.com/other/name/pull/9"
	got, err := w.ship.Asked(ctx, w.person, "", []string{seven, other, seven + "/files"})
	if err != nil || got.Account != w.forge.accounts[0] || got.Repository.Owner != "owner" || len(got.Pulls) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	if len(got.Numbers) != 2 || got.Numbers[seven] != 7 || got.Numbers[seven+"/files"] != 7 {
		t.Errorf("%+v", got.Numbers)
	}
	if want := "asked owner/name " + got.Account + " [7]"; !slices.Equal(w.forge.outbox, []string{want}) {
		t.Errorf("asked %q", w.forge.outbox)
	}
}
