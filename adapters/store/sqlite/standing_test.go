package sqlite

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/workspace"
)

// The records are read while the store is open, as beside a daemon.
func TestTheStandingOfAProjectIsReadBesideTheDaemon(t *testing.T) {
	f := newFixture(t)
	done := f.manual("two")
	f.must(f.engine.Cancel(f.ctx, done.ID, "not needed"))
	f.manual("one")
	t.Cleanup(func() { workspace.ReleaseGit(f.project.Path) })
	all, err := Standings(f.ctx, f.dir)
	f.must(err)
	if len(all) != 1 || all[0].Path != f.project.Path || all[0].Autopilot != string(nodes.Free) || all[0].Held || !slices.Equal(all[0].Unfinished, []string{"one"}) {
		t.Errorf("%+v", all)
	}
	f.must(f.engine.HoldGit(f.ctx, f.project.Path, []string{".git/config"}))
	if all, err = Standings(f.ctx, f.dir); err != nil || !all[0].Held {
		t.Errorf("%+v %v", all, err)
	}
}

func TestRecordsThatCannotBeReadAreNoFreeProject(t *testing.T) {
	dir := t.TempDir()
	if all, err := Standings(t.Context(), dir); err != nil || len(all) != 0 {
		t.Errorf("no records: %v %v", all, err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Error("something was written")
	}
	if err := os.WriteFile(filepath.Join(dir, File), []byte("not a database, and long enough to be read as one"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Standings(t.Context(), dir); err == nil {
		t.Error("broken records were read")
	}
}
