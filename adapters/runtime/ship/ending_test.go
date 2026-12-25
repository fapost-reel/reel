package ship

import (
	"context"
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
