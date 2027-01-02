package sqlite

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"go.laravel.com/db"
	driver "go.laravel.com/db/sqlite"

	"github.com/fapost-reel/reel/domain/nodes"
)

// AC-04: a project that was connected before the question was asked runs on without it, one that was
// taken out and a folder being connected are asked, and the answers are kept.
func TestConnectedProjectsAreTrustedAfterTheUpdate(t *testing.T) {
	ctx, dir := context.Background(), dataDir(t)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	d, err := db.Open(db.Config{URL: "sqlite://" + filepath.Join(dir, File)}, driver.Driver)
	if err != nil {
		t.Fatal(err)
	}
	before := slices.IndexFunc(migrations(), func(m db.Migration) bool { return m.Name == "0045_trust" })
	if before < 0 {
		t.Fatal("there is no migration 0045_trust")
	}
	if _, err := (db.Migrator{DB: d, Migrations: migrations()[:before]}).Migrate(d.Context(ctx)); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		"insert into projects (id, path, autopilot, suspended, failures, account, reach) values ('here', '/work/here', 'off', '', 0, '', 'merge')",
		"insert into projects (id, path, autopilot, suspended, failures, account, reach, disconnected) values ('gone', '/work/gone', 'off', '', 0, '', 'merge', 1)",
		"insert into connections (path, account, at) values ('/work/new', '', '2026-12-31T00:00:00Z')",
	} {
		if _, err := d.Pool().ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	s, _ := engineOn(t, dir)
	answers := func() (here, gone, folder nodes.Trust) {
		t.Helper()
		if err := s.Read(ctx, func(tx nodes.Tx) error {
			p, err := tx.Project("here")
			if err != nil {
				return err
			}
			away, err := tx.Disconnected()
			if err != nil {
				return err
			}
			kept, err := tx.Connections()
			if err != nil {
				return err
			}
			here, gone, folder = p.Trust, away[0].Trust, kept[0].Trust
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		return
	}
	if here, gone, folder := answers(); here != nodes.TrustYes || gone != nodes.TrustWaits || folder != nodes.TrustWaits {
		t.Fatalf("after the update: %q %q %q", here, gone, folder)
	}
	if err := s.Write(ctx, func(tx nodes.Tx) error {
		p, err := tx.Project("here")
		if err != nil {
			return err
		}
		p.Trust = nodes.TrustNo
		if err := tx.UpdateProject(p); err != nil {
			return err
		}
		kept, err := tx.Connections()
		if err != nil {
			return err
		}
		kept[0].Trust = nodes.TrustYes
		return tx.PutConnection(kept[0])
	}); err != nil {
		t.Fatal(err)
	}
	if here, _, folder := answers(); here != nodes.TrustNo || folder != nodes.TrustYes {
		t.Errorf("kept: %q %q", here, folder)
	}
}
