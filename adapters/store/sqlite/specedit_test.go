package sqlite

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
	"go.laravel.com/db"
	driver "go.laravel.com/db/sqlite"
)

// An edit of a specification is kept whole beside the other kinds, one under way at a time.
func TestASpecEditIsKept(t *testing.T) {
	f := newFixture(t)
	at := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	set := nodes.FileChange{
		ID: "spec", Kind: nodes.SpecEdits, Project: f.project.ID, Branch: "task/spec-1", Base: "base", BaseBranch: "main",
		Level: reach.Merge, Commit: "sha", At: at, State: nodes.ChangeSending,
		Files: []nodes.WrittenFile{{Path: ".ai/specs/reel/spec.md", Before: []byte("a\n"), After: []byte("b\n")}},
	}
	f.must(f.engine.RecordFileChange(f.ctx, set, nodes.Anew{}))
	second := set
	second.ID = "two"
	if err := f.engine.RecordFileChange(f.ctx, second, nodes.Anew{}); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("a second under way: %v", err)
	}
	f.must(f.store.Read(f.ctx, func(tx nodes.Tx) error {
		got, err := tx.FileChanges(f.project.ID, nodes.SpecEdits)
		if err != nil || len(got) != 1 || !reflect.DeepEqual(got[0].Files, set.Files) || got[0].Kind != nodes.SpecEdits {
			t.Errorf("%+v, %v", got, err)
		}
		return err
	}))
}

// The rebuild of the table of changes keeps every row of a database from before.
func TestAnOlderDatabaseKeepsItsChanges(t *testing.T) {
	now := newFixture(t)
	old := nodes.FileChange{
		ID: "old", Kind: nodes.RoadmapEdits, Project: now.project.ID, Branch: "task/roadmap-1", Base: "base", BaseBranch: "main",
		Level: reach.Merge, Commit: "sha", At: time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC), State: nodes.ChangeSending,
		Files: []nodes.WrittenFile{{Path: ".ai/specs/reel/roadmap.md", Before: []byte("a"), After: []byte("b")}},
		Edits: []nodes.RoadmapEdit{{Spec: "reel", Handle: "i-1", Text: "a", Action: nodes.EditCheck, Task: "t"}},
	}
	now.must(now.engine.RecordFileChange(now.ctx, old, nodes.Anew{}))
	before := 0
	for i, m := range migrations() {
		if m.Name == "0019_spec_text" {
			before = i
		}
	}
	if before == 0 {
		t.Fatal("there is no migration 0019_spec_text")
	}
	dir := dataDir(t)
	now.must(os.MkdirAll(dir, 0o700))
	d, err := db.Open(db.Config{URL: "sqlite://" + filepath.Join(dir, File)}, driver.Driver)
	now.must(err)
	_, err = (db.Migrator{DB: d, Migrations: migrations()[:before]}).Migrate(d.Context(now.ctx))
	now.must(err)
	copyRows(t, d, filepath.Join(now.dir, File))
	now.must(d.Close())

	s, engine := engineOn(t, dir)
	upgraded := &fixture{T: t, ctx: now.ctx, dir: dir, store: s, project: now.project}
	upgraded.read(func(tx nodes.Tx) error {
		got, err := tx.FileChange("old")
		got.UpdatedAt = time.Time{}
		if !reflect.DeepEqual(got, old) {
			t.Errorf("%+v", got)
		}
		return err
	})
	upgraded.must(engine.RecordFileChange(now.ctx, nodes.FileChange{ID: "new", Kind: nodes.SpecEdits, Project: now.project.ID, Level: reach.Merge,
		State: nodes.ChangeSending, Files: []nodes.WrittenFile{{Path: ".ai/specs/reel/spec.md"}}}, nodes.Anew{}))
}
