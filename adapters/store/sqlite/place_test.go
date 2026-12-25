package sqlite

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/db"
	driver "go.laravel.com/db/sqlite"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
	"github.com/fapost-reel/reel/domain/workspace"
)

// A yes to a container, the files nobody has looked at and the shared folder are kept, and so is the
// mark of a stage with the route a run pinned.
func TestWhereTheChecksRunIsStored(t *testing.T) {
	t.Parallel()
	route := processtest.Route(process.T1)
	for i := range route.Stages {
		route.Stages[i].Place = i == 2
	}
	got, err := decodeRoute(encodeRoute(route))
	if err != nil || !got.Stages[2].Place || got.Stages[0].Place {
		t.Errorf("%+v, %v", got.Stages, err)
	}
	f := newFixture(t)
	box := workspace.Container{Name: "box-php-1", User: "devilbox", Mounts: []workspace.Mount{{Source: "/work", Target: workspace.Shared, Write: true}}}
	f.must(f.engine.AllowContainer(f.ctx, f.project.ID, box))
	f.must(f.engine.HoldGit(f.ctx, f.project.Path, []string{".git/config", ".reel"}))
	t.Cleanup(func() { workspace.ReleaseGit(f.project.Path) })
	f.must(f.engine.SawShared(f.ctx, "/work"))
	f.read(func(tx nodes.Tx) error {
		p, err := tx.Project(f.project.ID)
		if err != nil {
			return err
		}
		consent, ok := p.Consent()
		if p.CheckPlace != nodes.PlaceContainer || p.PlaceDigest != box.Digest() || !ok || !slices.Equal(consent.Mounts, box.Mounts) ||
			!slices.Equal(p.TamperedFiles(), []string{".git/config", ".reel"}) || !strings.Contains(p.Suspended, ".git/config") {
			t.Errorf("kept %+v", p)
		}
		m, err := tx.Machine()
		if m.SharedFolder != "/work" {
			t.Errorf("the shared folder is %q", m.SharedFolder)
		}
		return err
	})
}

// A database from before the checks ran in containers opens with nothing chosen and nothing held,
// and a run pinned before goes on on this Mac.
func TestAnOlderDatabaseAllowsNoContainer(t *testing.T) {
	now := newFixture(t)
	run := now.manual("a")

	dir := dataDir(t)
	now.must(os.MkdirAll(dir, 0o700))
	d, err := db.Open(db.Config{URL: "sqlite://" + filepath.Join(dir, File)}, driver.Driver)
	now.must(err)
	_, err = (db.Migrator{DB: d, Migrations: migrations()[:11]}).Migrate(d.Context(now.ctx))
	now.must(err)
	copyRows(t, d, filepath.Join(now.dir, File))
	now.must(d.Close())

	s, engine := engineOn(t, dir)
	upgraded := &fixture{T: t, ctx: now.ctx, dir: dir, store: s, project: now.project}
	upgraded.read(func(tx nodes.Tx) error {
		p, err := tx.Project(now.project.ID)
		if err != nil {
			return err
		}
		if p.CheckPlace != nodes.PlaceUnchosen || p.PlaceDigest != "" || p.Tampered != "" {
			t.Errorf("the project has %+v", p)
		}
		r, err := tx.Run(run.ID)
		if err != nil {
			return err
		}
		for _, stage := range r.Route.Stages {
			if stage.Place {
				t.Errorf("%s of a run begun before has the mark", stage.Name)
			}
		}
		return nil
	})
	upgraded.must(engine.SetCheckPlace(now.ctx, now.project.ID, nodes.PlaceMac))
}
