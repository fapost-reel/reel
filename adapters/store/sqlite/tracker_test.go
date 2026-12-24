package sqlite

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"go.laravel.com/db"
	driver "go.laravel.com/db/sqlite"

	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/tracker"
)

// A database from before the tracker opens: nothing is allowed, and a run keeps no issue. Both are
// kept from then on, the issue of a run as it was written.
func TestAnOlderDatabaseTakesTheTracker(t *testing.T) {
	ctx, dir := context.Background(), dataDir(t)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	d, err := db.Open(db.Config{URL: "sqlite://" + filepath.Join(dir, File)}, driver.Driver)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (db.Migrator{DB: d, Migrations: migrations()[:6]}).Migrate(d.Context(ctx)); err != nil {
		t.Fatal(err)
	}
	hash := "0000000000000000000000000000000000000000000000000000000000000000"
	for _, statement := range []string{
		"insert into projects (id, path, autopilot, suspended, failures) values ('p', '/work/app', 'off', '', 0)",
		"insert into tasks (project_id, id, created_at) values ('p', 'SRD-1-a', '2026-12-22T10:00:00Z')",
		"insert into artifacts values ('b', 'p', 'SRD-1-a', 'brief', 1, 'person', '', '', '[]', '" + hash + "', 0, '2026-12-22T10:00:00Z')",
		"insert into runs (id, project_id, task_id, mode, status, need, reason, class, route, brief, base_commit, tree, previous, created_at) values ('r', 'p', 'SRD-1-a', 'manual', 'running', '', '', 'T1', '" + encodeRoute(process.Route{}) + "', 'b', 'abc', '/work/app', '', '2026-12-22T10:00:00Z')",
	} {
		if _, err := d.Pool().ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}

	s, e := engineOn(t, dir)
	read := func() (p nodes.Project, old, newer nodes.Run) {
		t.Helper()
		if err := s.Read(ctx, func(tx nodes.Tx) (err error) {
			if p, err = tx.Project("p"); err != nil {
				return err
			}
			var list []nodes.Run
			if list, err = tx.Runs(nodes.RunFilter{}); err != nil {
				return err
			}
			old, newer = list[0], list[len(list)-1]
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		return p, old, newer
	}
	p, old, _ := read()
	if p.TrackerConsent != "" || old.Issue != "" {
		t.Errorf("%q %q", p.TrackerConsent, old.Issue)
	}
	if err := e.AllowTracker(ctx, "p", "digest"); err != nil {
		t.Fatal(err)
	}
	id, err := e.ReadingStarted(ctx, "p", "SRD-1")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.ReadingEnded(ctx, "p", id, tracker.Found, []journal.Measurement{
		{Metric: "tokens.output", Unit: "token", Source: "result", MethodVersion: "1", Availability: journal.Unavailable},
	}); err != nil {
		t.Fatal(err)
	}
	var kept []journal.Observation
	if err := s.Read(ctx, func(tx nodes.Tx) (err error) {
		kept, err = tx.Observations("")
		return err
	}); err != nil || len(kept) != 1 || kept[0].Attempt != id || kept[0].Value != nil {
		t.Errorf("%+v %v", kept, err)
	}
	next := old
	next.ID, next.Task, next.Tree, next.Issue = "r2", "SRD-1-b", "/work/trees/b", "SRD-1"
	if err := s.Write(ctx, func(tx nodes.Tx) error {
		if err := tx.InsertTask(nodes.Task{Project: "p", ID: next.Task, CreatedAt: next.CreatedAt}); err != nil {
			return err
		}
		return tx.InsertRun(next)
	}); err != nil {
		t.Fatal(err)
	}
	p, old, newer := read()
	if p.TrackerConsent != "digest" || old.Issue != "" || newer.Issue != "SRD-1" {
		t.Errorf("%q %q %q", p.TrackerConsent, old.Issue, newer.Issue)
	}
	// Past the domain, the store keeps it written once.
	for _, id := range []string{"r", "r2"} {
		if _, err := s.db.Pool().ExecContext(ctx, "update runs set issue = 'SRD-2' where id = ?", id); err == nil {
			t.Errorf("%s: the issue of a run was changed", id)
		}
	}
}
