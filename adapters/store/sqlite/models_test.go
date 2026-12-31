package sqlite

import (
	"os"
	"path/filepath"
	"testing"

	"go.laravel.com/db"
	driver "go.laravel.com/db/sqlite"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
)

var chosen = executors.Executor{Runtime: "claude-code", Provider: "subscription", Model: "opus"}

// executorTaken claims the run's node with a choice made, and has the database hold it to what may
// change.
func (f *fixture) executorTaken(run string) {
	f.Helper()
	f.must(f.engine.SetModel(f.ctx, f.project.ID, chosen))
	a := f.claim(run)
	n := f.node(run)
	if a.Requested != chosen || n.Executor != chosen {
		f.Errorf("claimed %+v, the node holds %+v", a.Requested, n.Executor)
	}
	for _, column := range []func(*executors.Executor){
		func(e *executors.Executor) { e.Model = "haiku" },
		func(e *executors.Executor) { e.Provider = "openrouter" },
		func(e *executors.Executor) { e.Runtime = "codex" },
	} {
		changed := n
		column(&changed.Executor)
		if err := f.store.Write(f.ctx, func(tx nodes.Tx) error { return tx.UpdateNode(changed) }); err == nil {
			f.Errorf("a begun node took %+v", changed.Executor)
		}
	}
}

func TestAWaitingNodeTakesItsExecutorOnce(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	run := f.manual("a")
	f.executorTaken(run.ID)
	f.read(func(tx nodes.Tx) error {
		p, err := tx.Project(f.project.ID)
		if m, err := nodes.ModelsOf(p.Models); err != nil || m.General != chosen {
			t.Errorf("kept %q: %v", p.Models, err)
		}
		return err
	})
}

// A database from before the choice opens with none, and a node that waited in it takes one.
func TestAnOlderDatabaseTakesAChoice(t *testing.T) {
	now := newFixture(t)
	run := now.manual("a")
	before := 0
	for i, m := range migrations() {
		if m.Name == "0037_own_models" {
			before = i
		}
	}
	if before == 0 {
		t.Fatal("there is no migration 0037_own_models")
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
	upgraded := &fixture{T: t, ctx: now.ctx, dir: dir, store: s, engine: engine, project: now.project}
	upgraded.read(func(tx nodes.Tx) error {
		p, err := tx.Project(now.project.ID)
		if p.Models != "" {
			t.Errorf("chosen %q", p.Models)
		}
		return err
	})
	upgraded.executorTaken(run.ID)
}
