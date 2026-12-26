package sqlite

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"go.laravel.com/db"
	driver "go.laravel.com/db/sqlite"

	"github.com/fapost-reel/reel/domain/nodes"
)

func TestTheToolsOfTheHomeFolderAreStored(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.must(f.engine.SetHomeTool(f.ctx, f.project.ID, "nvm", "v20.1.0"))
	f.must(f.engine.SetHomeTool(f.ctx, f.project.ID, "pyenv", "3.12.1"))
	f.read(func(tx nodes.Tx) error {
		p, err := tx.Project(f.project.ID)
		if p.HomeTools != "nvm/v20.1.0 pyenv/3.12.1" {
			t.Errorf("kept %q", p.HomeTools)
		}
		return err
	})
}

// A database from before opens with nothing allowed.
func TestAnOlderDatabaseAllowsNoToolOfTheHomeFolder(t *testing.T) {
	now := newFixture(t)
	before := 0
	for i, m := range migrations() {
		if m.Name == "0016_home_tools" {
			before = i
		}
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
		p, err := tx.Project(now.project.ID)
		if p.HomeTools != "" {
			t.Errorf("allowed %q", p.HomeTools)
		}
		return err
	})
	upgraded.must(engine.SetHomeTool(now.ctx, now.project.ID, "nvm", "v20.1.0"))
}

// Records that may name a PHP of Herd's are left alone by a build that knows no such manager: it would
// read the choice as one it cannot, and write over it.
func TestABuildFromBeforeHerdRefusesTheRecords(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.must(f.engine.SetHomeTool(f.ctx, f.project.ID, "herd", "php84"))
	known := migrations()
	for i, m := range known {
		if m.Name == "0019_php_of_herd" {
			known = known[:i]
			break
		}
	}
	if _, err := open(context.Background(), f.dir, known, hooks{}); !errors.Is(err, ErrNewer) {
		t.Error("an older build opened the records", err)
	}
}
