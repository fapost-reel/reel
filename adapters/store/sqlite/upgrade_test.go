package sqlite

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"go.laravel.com/db"
	driver "go.laravel.com/db/sqlite"

	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

// An autopilot that was on before it could take a task or merge gave no yes to either: it starts
// off. A pull request was the default level then, so a project that stands at it stands at a merge;
// another level was a person's choice. The journal says both.
func TestAnOlderDatabaseStartsWithTheAutopilotOff(t *testing.T) {
	ctx, dir := context.Background(), dataDir(t)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	d, err := db.Open(db.Config{URL: "sqlite://" + filepath.Join(dir, File)}, driver.Driver)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (db.Migrator{DB: d, Migrations: migrations()[:2]}).Migrate(d.Context(ctx)); err != nil {
		t.Fatal(err)
	}
	for _, p := range [][3]string{{"off", "off", "pull_request"}, {"stops", "stops", "ask"}, {"free", "free", "pull_request"}, {"branch", "off", "branch"}, {"chose", "off", "pull_request"}} {
		_, err := d.Pool().ExecContext(ctx, "insert into projects (id, path, autopilot, suspended, failures, account, reach) values (?, ?, ?, '', 0, '', ?)", p[0], "/work/"+p[0], p[1], p[2])
		if err != nil {
			t.Fatal(err)
		}
	}
	// A person chose the pull request of one of them on the page.
	if _, err := d.Pool().ExecContext(ctx, `insert into events (project_id, task_id, run_id, node_id, attempt_id, type, actor, reason, version, occurred_at, recorded_at)
		values ('chose', '', '', '', '', 'project.reach', 'person', 'pull_request', 'reel-test', '2026-12-22T10:00:00Z', '2026-12-22T10:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}

	s, e := engineOn(t, dir)
	var projects []nodes.Project
	var events []journal.Event
	read := func() {
		if err := s.Read(ctx, func(tx nodes.Tx) (err error) {
			if projects, err = tx.Projects(); err != nil {
				return err
			}
			events, err = tx.Events(0, 0)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	read()
	if len(projects) != 5 {
		t.Fatalf("projects = %+v", projects)
	}
	levels := map[string]reach.Level{"off": reach.Merge, "stops": reach.Ask, "free": reach.Merge, "branch": reach.Branch, "chose": reach.PullRequest}
	for _, p := range projects {
		if p.Autopilot != nodes.Off || p.Reach != levels[p.ID] {
			t.Errorf("%s: %+v", p.ID, p)
		}
	}
	var said []string
	// What was there before the upgrade comes first.
	for _, e := range events[1:] {
		if e.Actor != journal.Reel || e.Version == "" || e.OccurredAt.IsZero() || e.RecordedAt.IsZero() {
			t.Errorf("%+v", e)
		}
		said = append(said, e.Type+" "+e.Project+" "+e.Reason)
	}
	want := []string{"project.reach off merge", "project.reach free merge", "autopilot.switched stops off", "autopilot.switched free off"}
	if !slices.Equal(said, want) {
		t.Errorf("events = %v", said)
	}

	// A project added from now on stands at a merge too, whatever the column would give it.
	added, err := e.AddProject(ctx, "/work/new")
	if err != nil {
		t.Fatal(err)
	}
	read()
	for _, p := range projects {
		if p.ID == added.ID && p.Reach != reach.Merge {
			t.Errorf("a new project: %+v", p)
		}
	}
}
