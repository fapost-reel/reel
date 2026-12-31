package sqlite

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"go.laravel.com/db"
	driver "go.laravel.com/db/sqlite"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// A route kept before there was a depth says nothing of one and reads as a full route.
func TestARouteKeptWithoutADepthReadsAsBefore(t *testing.T) {
	before := `{"schema":1,"class":"T1","version":"T1/old","stages":[{"name":"analyze","inputs":["brief"],"output":"specification",` +
		`"max_attempts":2,"executor":{"runtime":"claude-code","provider":"subscription","model":"sonnet"},"instruction_version":"v","acts_outside":false}]}`
	r, err := decodeRoute(before)
	if err != nil || r.Depth != "" || r.Class != process.T1 || len(r.Stages) != 1 {
		t.Fatalf("%+v, %v", r, err)
	}
	if got := encodeRoute(r); got != before {
		t.Errorf("written again it is another route:\n%s", got)
	}
	r.Depth = process.Hotfix
	if again, err := decodeRoute(encodeRoute(r)); err != nil || !reflect.DeepEqual(again, r) {
		t.Errorf("%+v, %v", again, err)
	}
}

// A project of an older database takes its routes in full, a person may make them lean, and
// hotfix is not a setting.
func TestTheDepthOfAProject(t *testing.T) {
	f := newFixture(t)
	p := f.project
	p.Depth = process.Lean
	f.must(f.store.Write(f.ctx, func(tx nodes.Tx) error { return tx.UpdateProject(p) }))
	f.read(func(tx nodes.Tx) error {
		got, err := tx.Project(p.ID)
		if got.Depth != process.Lean {
			t.Errorf("%q", got.Depth)
		}
		return err
	})
	p.Depth = process.Hotfix
	if err := f.store.Write(f.ctx, func(tx nodes.Tx) error { return tx.UpdateProject(p) }); err == nil {
		t.Error("a hotfix was kept as a setting")
	}

	dir := dataDir(t)
	f.must(os.MkdirAll(dir, 0o700))
	d, err := db.Open(db.Config{URL: "sqlite://" + filepath.Join(dir, File)}, driver.Driver)
	f.must(err)
	_, err = (db.Migrator{DB: d, Migrations: migrations()[:4]}).Migrate(d.Context(f.ctx))
	f.must(err)
	_, err = d.Pool().ExecContext(f.ctx, "insert into projects (id, path, autopilot, suspended, failures) values ('old', '/work/old', 'off', '', 0)")
	f.must(err)
	f.must(d.Close())
	s, _ := engineOn(t, dir)
	f.must(s.Read(f.ctx, func(tx nodes.Tx) error {
		got, err := tx.Project("old")
		if got.Depth != process.Full {
			t.Errorf("an older project is %q", got.Depth)
		}
		return err
	}))
}

// A run whose class nobody has said yet is kept and read.
func TestARunWithoutAClassIsKept(t *testing.T) {
	f := newFixture(t)
	run := f.manual("a")
	_, err := f.store.db.ExecContext(f.ctx, `insert into runs select 'other', project_id, task_id, mode, 'cancelled', need, reason,
		'', replace(route, '"class":"T1"', '"class":""'), brief, base_commit, tree, previous, created_at, reach, branch, issue, fix, release, own_tree from runs where id = ?`, run.ID)
	f.must(err)
	f.read(func(tx nodes.Tx) error {
		got, err := tx.Run("other")
		if err != nil || got.Class != "" || got.Route.Class != "" || got.Route.Validate() != nil || !strings.HasPrefix(got.Route.Version, "T1/") {
			t.Errorf("%+v", got)
		}
		return err
	})
}
