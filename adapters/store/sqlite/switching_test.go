package sqlite

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
)

// A copy that is gone is refused before anything is noted, so that the records stay in use.
func TestAMissingCopyIsNotPutBack(t *testing.T) {
	ctx, dir := context.Background(), kept(t)
	if err := Rewind(ctx, dir, "reel-gone.db"); err == nil {
		t.Fatal("a copy that is not there was put back")
	}
	s, err := Open(ctx, dir)
	if err != nil {
		t.Fatalf("the records cannot be opened any more: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if projects, _ := projectsIn(t, filepath.Join(dir, File)); !slices.Equal(projects, []string{"one"}) {
		t.Fatal(projects)
	}
}
