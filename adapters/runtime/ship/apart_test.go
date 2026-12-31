package ship

import (
	"context"
	"maps"
	"testing"

	"github.com/fapost-reel/reel/domain/forge"
)

// What a run's base and the newer commit each have alone is counted, with the copy or without one.
func TestHowTwoCommitsHaveParted(t *testing.T) {
	t.Parallel()
	w, copies := copying(t)
	apart := func(commit, tip string) forge.Apart {
		t.Helper()
		got, err := w.ship.Apart(context.Background(), w.person, commit, tip)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := apart(w.base, w.base); got != (forge.Apart{}) {
		t.Errorf("one commit: %+v", got)
	}
	advance(w, "a")
	advance(w, "b")
	tip := fetched(t, w)
	write(t, w.person, "mine.txt", "mine\n")
	git(t, w.person, "add", "-A")
	git(t, w.person, "commit", "-qm", "mine")
	mine := git(t, w.person, "rev-parse", "HEAD")

	before, kept := files(t, w.person), files(t, copies.Of(w.person))
	if got := apart(w.base, tip); got != (forge.Apart{New: 2}) {
		t.Errorf("behind: %+v", got)
	}
	if got := apart(mine, tip); got != (forge.Apart{Only: 1, New: 2}) {
		t.Errorf("parted: %+v", got)
	}
	if !maps.Equal(before, files(t, w.person)) || !maps.Equal(kept, files(t, copies.Of(w.person))) {
		t.Error("a repository was written")
	}
	if _, err := w.ship.Apart(context.Background(), w.person, "1234567890123456789012345678901234567890", tip); err == nil {
		t.Error("a commit nobody has was counted")
	}
}
