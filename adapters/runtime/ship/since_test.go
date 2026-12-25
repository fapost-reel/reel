package ship

import (
	"context"
	"maps"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/forge"
)

func since(t *testing.T, w *world, base string, documents map[string]string) forge.Since {
	t.Helper()
	got, err := w.ship.Since(context.Background(), w.person, base, documents)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func object(w *world, commit, path string) string {
	return git(w.t, w.person, "rev-parse", commit+":"+path)
}

// theirs puts a commit of somebody else's on the default branch of the forge.
func theirs(w *world, change func(dir string)) {
	w.t.Helper()
	dir := filepath.Join(w.t.TempDir(), "theirs")
	git(w.t, w.person, "clone", "-q", w.origin, dir)
	change(dir)
	git(w.t, dir, "add", "-A")
	git(w.t, dir, "commit", "-qm", "theirs")
	git(w.t, dir, "push", "-q", "origin", "main")
}

// What main holds that a run does not is counted from where the two parted: a commit that only the
// person's repository has is compared too, removed and renamed files are among the changed ones, and
// neither repository is written.
func TestWhatMainHoldsSinceARunBegan(t *testing.T) {
	t.Parallel()
	w, copies := copying(t)
	documents := map[string]string{
		".ai/knowledge/RULES.md": object(w, w.base, ".ai/knowledge/RULES.md"),
		".ai/knowledge/gone.md":  object(w, w.base, ".ai/knowledge/gone.md"),
	}
	if got := since(t, w, w.base, documents); !reflect.DeepEqual(got, forge.Since{}) {
		t.Fatalf("with no copy yet: %+v", got)
	}
	// A commit of the person's that was never sent, which changes a file main will not.
	write(t, w.person, "mine.txt", "mine\n")
	git(t, w.person, "add", "-A")
	git(t, w.person, "commit", "-qm", "mine")
	mine := git(t, w.person, "rev-parse", "HEAD")
	theirs(w, func(dir string) {
		write(t, dir, "with space.txt", "new\n")
		git(t, dir, "rm", "-q", "old.txt")
		git(t, dir, "mv", "moving.txt", "moved.txt")
	})
	theirs(w, func(dir string) {
		git(t, dir, "rm", "-q", ".ai/knowledge/gone.md")
		write(t, dir, "файл \"new\".txt", "new\n")
	})
	began := time.Now().Add(-time.Second)
	fetched(t, w)

	before, kept := files(t, w.person), files(t, copies.Of(w.person))
	got := since(t, w, mine, documents)
	want := forge.Since{
		Copy: true, At: got.At, Related: true, Commits: 2,
		Files:     []string{".ai/knowledge/gone.md", "moved.txt", "moving.txt", "old.txt", "with space.txt", "файл \"new\".txt"},
		Documents: []string{".ai/knowledge/gone.md"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%+v", got)
	}
	if got.At.Before(began) || got.At.After(time.Now()) {
		t.Errorf("fetched at %s", got.At)
	}
	if !maps.Equal(before, files(t, w.person)) || !maps.Equal(kept, files(t, copies.Of(w.person))) {
		t.Error("a repository was written")
	}

	// A copy of an older Reel says nothing of when it was fetched.
	git(t, copies.Of(w.person), "config", "--unset", "reel.fetched")
	if got := since(t, w, mine, documents); !got.At.IsZero() || got.Commits != 2 {
		t.Errorf("%+v", got)
	}

	// A commit that shares no history says nothing of commits and files, and still of the documents.
	alone := git(t, w.person, "commit-tree", "-m", "alone", git(t, w.person, "rev-parse", w.base+"^{tree}"))
	if got := since(t, w, alone, documents); got.Related || got.Commits != 0 || got.Files != nil || len(got.Documents) != 1 {
		t.Errorf("unrelated: %+v", got)
	}

	if _, err := w.ship.Since(context.Background(), w.person, "1234567890123456789012345678901234567890", nil); err == nil {
		t.Error("a commit nobody has was compared")
	}

	// The copy of another repository counts for nothing.
	git(t, w.person, "remote", "set-url", "origin", "https://github.com/owner/other.git")
	if got := since(t, w, mine, nil); !reflect.DeepEqual(got, forge.Since{}) {
		t.Errorf("another repository: %+v", got)
	}
	git(t, w.person, "remote", "remove", "origin")
	if got := since(t, w, mine, nil); !reflect.DeepEqual(got, forge.Since{NoRepository: true}) {
		t.Errorf("no origin: %+v", got)
	}
}
