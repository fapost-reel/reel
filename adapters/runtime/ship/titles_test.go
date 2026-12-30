package ship

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The titles are those of what was merged into the branch: a merge gives the title in its body, a
// release says nothing of how work is named, and the person's repository is only read.
func TestTheTitlesOfWhatWasMerged(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	key := "ghp_" + strings.Repeat("a1", 20)
	// made adds a commit of the same tree on the branch, with a second parent where it is a merge.
	head := w.base
	made := func(merge bool, message ...string) {
		t.Helper()
		args := []string{"commit-tree", git(t, w.person, "rev-parse", w.base+"^{tree}"), "-p", head}
		if merge {
			side := git(t, w.person, "commit-tree", git(t, w.person, "rev-parse", w.base+"^{tree}"), "-p", head, "-m", "a commit of the side "+strconv.Itoa(len(message)))
			args = append(args, "-p", side)
		}
		for _, m := range message {
			args = append(args, "-m", m)
		}
		head = git(t, w.person, args...)
	}
	for i := range 6 {
		made(false, "Older "+strconv.Itoa(i))
	}
	made(false, "Добавить счётчик запусков (#3)", "why it was done")
	made(true, "Merge pull request #4 from o/task", "Count what is run")
	made(true, "Merge branch 'side'")
	made(true, "Merge branch 'x' into 'main'", "Keep the key "+key, "See merge request o/n!5")
	made(false, "Release 1.2.0 (#6)")
	made(false, "The notes of the next one", "Release-Notes-Through: "+w.base)
	made(false, strings.Repeat("é", 300))
	for i := range 4 {
		made(false, "Newer "+strconv.Itoa(i))
	}
	before := files(t, w.person)
	got, err := w.ship.Titles(context.Background(), w.person, head)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 10 {
		t.Fatalf("%d titles: %q", len(got), got)
	}
	want := []string{"Newer 3", "Newer 2", "Newer 1", "Newer 0", strings.Repeat("é", 200)}
	if !slices.Equal(got[:5], want) || got[6] != "Count what is run" || got[7] != "Добавить счётчик запусков (#3)" || got[8] != "Older 5" {
		t.Errorf("%q", got)
	}
	if !strings.HasPrefix(got[5], "Keep the key ") || strings.Contains(got[5], key) {
		t.Errorf("%q", got[5])
	}
	if !maps.Equal(files(t, w.person), before) {
		t.Error("the person's repository was written")
	}
	// The branch as it was at another commit, and a commit nobody has.
	if older, err := w.ship.Titles(context.Background(), w.person, w.base); err != nil || !slices.Equal(older, []string{"second", "first"}) {
		t.Errorf("%q %v", older, err)
	}
	for _, commit := range []string{"", "main", "--all", strings.Repeat("9", 40)} {
		if _, err := w.ship.Titles(context.Background(), w.person, commit); err == nil {
			t.Errorf("%q was taken", commit)
		}
	}
}
