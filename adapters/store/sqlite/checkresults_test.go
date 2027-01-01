package sqlite

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"

	"go.laravel.com/db"
	driver "go.laravel.com/db/sqlite"
)

// checked ends the run's attempt with one check that was timed and one that was not.
func (f *fixture) checked(run string) []journal.CheckEnd {
	f.Helper()
	seconds := 2.5
	res := output("specification")
	res.CheckResults = []journal.CheckEnd{
		{Profile: "go", Check: "tests (go test)", State: "fail", Reason: "go1.27", Seconds: &seconds, Availability: journal.Measured, Source: "checks", MethodVersion: "1"},
		{Profile: "hooks.ready", Check: "", State: "skip", Availability: journal.NotApplicable, Source: "checks", MethodVersion: "1"},
	}
	f.must(f.engine.Finish(f.ctx, f.claim(run).ID, res))
	return res.CheckResults
}

func (f *fixture) checkResults(run string) (out []journal.CheckResult) {
	f.Helper()
	f.read(func(tx nodes.Tx) (err error) { out, err = tx.CheckResults(run); return err })
	return out
}

// text is a row's end with the number its pointer holds.
func text(c journal.CheckEnd) string {
	seconds := "none"
	if c.Seconds != nil {
		seconds = fmt.Sprint(*c.Seconds)
	}
	c.Seconds = nil
	return fmt.Sprintf("%+v %s", c, seconds)
}

func TestResultsOfChecksAreKeptAndNeverChanged(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	run := f.manual("a")
	node := f.node(run.ID)
	want := f.checked(run.ID)
	got := f.checkResults(run.ID)
	if len(got) != 2 {
		t.Fatalf("results %+v", got)
	}
	for i, c := range got {
		if text(c.CheckEnd) != text(want[i]) || c.Seq == 0 || c.Run != run.ID || c.Node != node.ID || c.Attempt == "" || c.Task != "a" ||
			c.Project != f.project.ID || c.OccurredAt.IsZero() || c.RecordedAt.IsZero() {
			t.Errorf("result %+v, want %+v", c, want[i])
		}
	}
	insert := "insert into check_results (project_id, task_id, run_id, node_id, attempt_id, profile, check_name, state, reason, seconds, availability, source, method_version, occurred_at, recorded_at) values ('','','','','',"
	if _, err := f.store.db.Pool().ExecContext(f.ctx, insert+"'go','','pass','',1,'measured','checks','1','','')"); err != nil {
		t.Fatal(err)
	}
	for name, statement := range map[string]string{
		"a change":                  "update check_results set state = 'pass'",
		"a removal":                 "delete from check_results",
		"a replaced row":            "insert or replace into check_results select * from check_results limit 1",
		"no profile":                insert + "'','','pass','',null,'unavailable','checks','1','','')",
		"a state nobody knows":      insert + "'go','','green','',null,'unavailable','checks','1','','')",
		"unavailable with a value":  insert + "'go','','pass','',0,'unavailable','checks','1','','')",
		"measured without a value":  insert + "'go','','pass','',null,'measured','checks','1','','')",
		"a time below zero":         insert + "'go','','pass','',-1,'measured','checks','1','','')",
		"no source":                 insert + "'go','','pass','',1,'measured','','1','','')",
		"no version of the method":  insert + "'go','','pass','',1,'measured','checks','','','')",
		"an availability of no one": insert + "'go','','pass','',null,'guessed','checks','1','','')",
	} {
		if _, err := f.store.db.Pool().ExecContext(f.ctx, statement); err == nil {
			t.Errorf("%s was let through", name)
		}
	}
}

// A database from before the records opens, its run reads as before, and nothing is made up for it.
func TestAnOlderDatabaseHasNoResultsOfChecks(t *testing.T) {
	t.Parallel()
	now := newFixture(t)
	run := now.manual("a")
	now.must(now.engine.Finish(now.ctx, now.claim(run.ID).ID, output("specification")))
	before := 0
	for i, m := range migrations() {
		if m.Name == "0042_check_results" {
			before = i
		}
	}
	if before == 0 {
		t.Fatal("there is no migration 0042_check_results")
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
		kept, err := tx.Run(run.ID)
		list, _ := tx.Nodes(run.ID)
		if kept.Task != "a" || len(list) < 2 {
			t.Errorf("run %+v with %d nodes", kept, len(list))
		}
		return err
	})
	if got := upgraded.checkResults(run.ID); len(got) != 0 {
		t.Errorf("results of an old run %+v", got)
	}
	upgraded.checked(run.ID)
	if got := upgraded.checkResults(run.ID); len(got) != 2 {
		t.Errorf("results after the upgrade %+v", got)
	}
}
