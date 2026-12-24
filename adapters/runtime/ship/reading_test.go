package ship

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
)

// A reading is of the change alone, from its patch, and leaves nothing behind.
func TestReading(t *testing.T) {
	w := newWorld(t)
	write(t, w.node, "code.go", "package a\n\n// done\n")
	write(t, w.node, ".ai/knowledge/RULES.md", "# Rules\n\nMore.\n")
	write(t, w.node, ".ai/knowledge/new.md", "new\n")
	write(t, w.node, ".ai/specs/plan.md", "plan\n")
	if err := os.Remove(filepath.Join(w.node, ".ai", "knowledge", "gone.md")); err != nil {
		t.Fatal(err)
	}
	change, err := artifacts.ParseChange(w.snapshot("Did it."))
	if err != nil {
		t.Fatal(err)
	}
	left := func() {
		t.Helper()
		if entries, err := os.ReadDir(filepath.Join(w.ship.Data, "ship")); err != nil || len(entries) != 0 {
			t.Errorf("left in the scratch directory: %v %v", entries, err)
		}
	}

	got, err := w.ship.Reading(context.Background(), w.person, w.base, change.Tree, change.Patch)
	if err != nil {
		t.Fatal(err)
	}
	left()
	// What the node's tree holds without the knowledge and the specifications.
	git(t, w.node, "rm", "-r", "-q", "--cached", ".ai")
	own := git(t, w.node, "write-tree")
	if got.Tree != own || !slices.Equal(got.Files, []string{"code.go"}) {
		t.Errorf("tree %s with %v, want %s with code.go", got.Tree, got.Files, own)
	}
	if !slices.Equal(got.Gone, []string{".ai/knowledge/gone.md"}) || string(got.Edited[".ai/knowledge/RULES.md"]) != "# Rules\n\nMore.\n" || len(got.Edited) != 1 {
		t.Errorf("gone %v, edited %q", got.Gone, got.Edited)
	}

	// The base's own tree is not what the patch gives.
	if _, err := w.ship.Reading(context.Background(), w.person, w.base, git(t, w.person, "rev-parse", w.base+"^{tree}"), change.Patch); err == nil {
		t.Error("a patch that does not give its tree is read")
	}
	left()

	ended, end := context.WithCancel(context.Background())
	end()
	if _, err := w.ship.Reading(ended, w.person, w.base, change.Tree, change.Patch); err == nil {
		t.Error("read after the context ended")
	}
	left()
}
