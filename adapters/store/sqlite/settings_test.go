package sqlite

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"go.laravel.com/db"
	driver "go.laravel.com/db/sqlite"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
)

// A person who updates Reel keeps their level and account, and gets the limits Reel had before as
// their own: one task at a time and half an hour for the checks.
func TestSettingsSurviveTheUpdate(t *testing.T) {
	ctx, dir := context.Background(), dataDir(t)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	d, err := db.Open(db.Config{URL: "sqlite://" + filepath.Join(dir, File)}, driver.Driver)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (db.Migrator{DB: d, Migrations: migrations()[:3]}).Migrate(d.Context(ctx)); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Pool().ExecContext(ctx, `insert into projects (id, path, autopilot, suspended, failures, account, reach)
		values ('p', '/work/p', 'stops', '', 0, 'ada', 'branch')`); err != nil {
		t.Fatal(err)
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}

	s, _ := engineOn(t, dir)
	if err := s.Read(ctx, func(tx nodes.Tx) error {
		p, err := tx.Project("p")
		if err != nil {
			return err
		}
		want := nodes.Project{ID: "p", Path: "/work/p", Trust: nodes.TrustYes, Autopilot: nodes.Stops, Account: "ada", Reach: reach.Branch, Parallel: 1, ChecksWait: 30, Depth: process.Full, Access: nodes.Closed, Conversations: nodes.OneConversation}
		if p != want {
			t.Errorf("%+v", p)
		}
		m, err := tx.Machine()
		if m.Parallel != 16 {
			t.Errorf("%+v", m)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestALimitIsSetAndSaidOnce(t *testing.T) {
	f := newFixture(t)
	seen := func() (p nodes.Project, m nodes.Machine, said []string) {
		f.read(func(tx nodes.Tx) (err error) {
			if p, err = tx.Project(f.project.ID); err != nil {
				return err
			}
			if m, err = tx.Machine(); err != nil {
				return err
			}
			events, err := tx.Events(0, 0)
			for _, e := range events {
				if e.Type == "project.parallel" || e.Type == "project.checks_wait" || e.Type == "machine.parallel" {
					said = append(said, e.Type+" "+string(e.Actor)+" "+e.Project+" "+e.Reason)
				}
			}
			return err
		})
		return p, m, said
	}
	if p, m, _ := seen(); p.Parallel != 1 || p.ChecksWait != 30 || m.Parallel != 16 {
		t.Fatalf("new: %+v, %+v", p, m)
	}
	for range 2 {
		f.must(f.engine.SetParallel(f.ctx, f.project.ID, 64))
		f.must(f.engine.SetChecksWait(f.ctx, f.project.ID, 1440))
		f.must(f.engine.SetMachineParallel(f.ctx, 3))
	}
	for name, err := range map[string]error{
		"no task": f.engine.SetParallel(f.ctx, f.project.ID, 0), "too many": f.engine.SetParallel(f.ctx, f.project.ID, 65),
		"no wait": f.engine.SetChecksWait(f.ctx, f.project.ID, 0), "too long": f.engine.SetChecksWait(f.ctx, f.project.ID, 1441),
		"no place": f.engine.SetMachineParallel(f.ctx, 0), "too many places": f.engine.SetMachineParallel(f.ctx, 65),
	} {
		if !errors.Is(err, nodes.ErrRefused) {
			t.Errorf("%s: %v", name, err)
		}
	}
	p, m, said := seen()
	want := []string{"project.parallel person " + p.ID + " 64", "project.checks_wait person " + p.ID + " 1440", "machine.parallel person  3"}
	if p.Parallel != 64 || p.ChecksWait != 1440 || m.Parallel != 3 || !slices.Equal(said, want) {
		t.Errorf("%+v, %+v, %q", p, m, said)
	}
	// The database refuses what the domain would, and keeps the machine's one row.
	for _, statement := range []string{
		"update projects set parallel = 0", "update projects set checks_wait = 1441", "update machine set parallel = 65",
		"delete from machine", "insert into machine (id, parallel) values (2, 1)",
	} {
		if _, err := f.store.db.Pool().ExecContext(f.ctx, statement); err == nil {
			t.Errorf("%s was taken", statement)
		}
	}
}

// The branch is chosen when a run starts, and a repeat of its sending has to find it there.
func TestABranchOfARunIsWrittenOnce(t *testing.T) {
	f := newFixture(t)
	r := f.manual("a")
	f.read(func(tx nodes.Tx) error {
		got, err := tx.Run(r.ID)
		if got.Branch != "task/a" {
			t.Errorf("%q", got.Branch)
		}
		return err
	})
	if _, err := f.store.db.Pool().ExecContext(f.ctx, "update runs set branch = 'task/b'"); err == nil {
		t.Error("the branch was changed")
	}
}
