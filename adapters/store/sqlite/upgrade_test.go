package sqlite

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	driver "go.laravel.com/db/sqlite"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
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

// Runs that are under way when Reel gets its personal settings keep the branch name they had, which
// is none written down (the ship gives them reel/<task>-<run>), and go on from where they stood.
func TestUnfinishedRunsGoOnAfterTheSettingsUpdate(t *testing.T) {
	now := newFixture(t)
	now.engine.Source.(*processtest.Source).Proc.Routes[process.T1] = processtest.Shipping(process.T1)
	ctx := now.ctx
	now.limit(now.project.ID, 8)
	step := func(run string, result func(process.Stage) executors.Result) {
		var r nodes.Run
		now.read(func(tx nodes.Tx) (err error) { r, err = tx.Run(run); return err })
		stage, _ := r.Route.Stage(now.node(run).Stage)
		a := now.claim(run)
		now.must(now.engine.Started(ctx, a.ID))
		now.must(now.engine.Finish(ctx, a.ID, result(stage)))
	}
	done := func(stage process.Stage) executors.Result { return output(stage.Output) }
	lost := func(process.Stage) executors.Result { return executors.Result{Status: executors.Undetermined} }
	auto := func(task string) string {
		r, err := now.auto(task, 8)
		now.must(err)
		return r.ID
	}

	merging := auto("merging")
	for range processtest.Shipping(process.T1).Stages {
		step(merging, done)
	}
	running := auto("running")
	// Last, as a ready run goes before every new task.
	ready := auto("ready")
	step(ready, lost)
	now.must(now.engine.Repeat(ctx, ready))
	waiting := now.manual("waiting").ID
	step(waiting, lost)

	// The same rows in a database of the version before: it has every column it had then and no other.
	dir := dataDir(t)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	now.must(os.CopyFS(dir, os.DirFS(now.dir)))
	for _, name := range []string{File, File + "-wal", File + "-shm"} {
		if err := os.Remove(filepath.Join(dir, name)); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	d, err := db.Open(db.Config{URL: "sqlite://" + filepath.Join(dir, File)}, driver.Driver)
	now.must(err)
	_, err = (db.Migrator{DB: d, Migrations: migrations()[:3]}).Migrate(d.Context(ctx))
	now.must(err)
	copyRows(t, d, filepath.Join(now.dir, File))
	now.must(d.Close())

	s, e := engineOn(t, dir)
	upgraded := &fixture{T: t, ctx: ctx, dir: dir, store: s, engine: e, project: now.project}
	status := map[string]nodes.RunStatus{merging: nodes.RunCompleted, ready: nodes.RunReady, running: nodes.RunRunning, waiting: nodes.RunWaiting}
	upgraded.read(func(tx nodes.Tx) error {
		for id, want := range status {
			r, err := tx.Run(id)
			if err != nil {
				return err
			}
			if r.Status != want || r.Branch != "" {
				t.Errorf("%s: %s, branch %q", r.Task, r.Status, r.Branch)
			}
		}
		// Records written before there were pauses and stops ask for neither.
		for id := range status {
			r, err := tx.Run(id)
			if err != nil {
				return err
			}
			if _, asked, err := nodes.PauseOf(tx, r); err != nil || asked {
				t.Errorf("%s: a pause %v %v", r.Task, asked, err)
			}
			if p, err := nodes.PullOf(tx, id); err != nil || p.Held {
				t.Errorf("%s: held %v %v", r.Task, p.Held, err)
			}
		}
		// The waiting merge still holds its place.
		if taken, err := nodes.PlacesTaken(tx, now.project.ID); err != nil || taken != 2 {
			t.Errorf("%d places, %v", taken, err)
		}
		return nil
	})
	upgraded.must(e.Pull(ctx, merging, true, ""))
	// The update gives every project one task at a time, which the running one takes.
	if _, _, err := e.Activate(ctx, now.project.ID); !errors.Is(err, nodes.ErrNoSlot) {
		t.Errorf("at one task at a time: %v", err)
	}
	upgraded.limit(now.project.ID, 8)
	if r, ok, err := e.Activate(ctx, now.project.ID); err != nil || !ok || r.ID != ready {
		t.Errorf("activated %s %v %v", r.Task, ok, err)
	}
	// An old run is paused and goes on as a new one does.
	upgraded.must(e.Pause(ctx, running, "after the update"))
	upgraded.read(func(tx nodes.Tx) error {
		r, err := tx.Run(running)
		if r.Status != nodes.RunWaiting || r.Need != nodes.NeedPaused {
			t.Errorf("an old run under a pause: %s %s", r.Status, r.Need)
		}
		return err
	})
	upgraded.must(e.Resume(ctx, running, ""))
	if _, ok, err := e.Activate(ctx, now.project.ID, running); err != nil || !ok {
		t.Errorf("resumed: %v %v", ok, err)
	}
	upgraded.must(e.Repeat(ctx, waiting))
	for _, run := range []string{ready, running, waiting} {
		a := upgraded.claim(run)
		upgraded.must(e.Started(ctx, a.ID))
		upgraded.must(e.Finish(ctx, a.ID, output(artifacts.Specification)))
	}
}

// copyRows gives d the rows of the database at from, in the tables and columns d has.
func copyRows(t *testing.T, d *db.DB, from string) {
	t.Helper()
	ctx := context.Background()
	conn, err := d.Pool().Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	list := func(query string, args ...any) (out []string) {
		rows, err := conn.QueryContext(ctx, query, args...)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				t.Fatal(err)
			}
			out = append(out, name)
		}
		return out
	}
	run := func(statement string, args ...any) {
		if _, err := conn.ExecContext(ctx, statement, args...); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	run("pragma foreign_keys = off")
	run("attach database ? as now", from)
	for _, table := range list("select name from main.sqlite_master where type = 'table' and name not like 'sqlite_%'") {
		if len(list("select 'x' from main."+table+" limit 1")) > 0 && table != "events" {
			continue
		}
		columns := strings.Join(list("select name from pragma_table_info(?, 'main')", table), ", ")
		run("insert into main." + table + " (" + columns + ") select " + columns + " from now." + table)
	}
	run("detach database now")
	run("pragma foreign_keys = on")
}

// A run begun before there were repairs has no reader of one, and goes on; its task can have
// findings from now on.
func TestARunFromBeforeTheFindingsGoesOn(t *testing.T) {
	now := newFixture(t)
	source := now.engine.Source.(*processtest.Source)
	source.Proc = processtest.Classes()
	route := source.Proc.Routes[process.T2]
	route.ReReview = process.Stage{}
	source.Proc.Routes[process.T1] = route
	run := now.manual("a")

	dir := dataDir(t)
	now.must(os.MkdirAll(dir, 0o700))
	d, err := db.Open(db.Config{URL: "sqlite://" + filepath.Join(dir, File)}, driver.Driver)
	now.must(err)
	_, err = (db.Migrator{DB: d, Migrations: migrations()[:5]}).Migrate(d.Context(now.ctx))
	now.must(err)
	copyRows(t, d, filepath.Join(now.dir, File))
	if stored := ""; d.Pool().QueryRowContext(now.ctx, "select route from runs").Scan(&stored) != nil || strings.Contains(stored, "re_review") {
		t.Fatalf("the old route: %s", stored)
	}
	now.must(d.Close())

	s, e := engineOn(t, dir)
	upgraded := &fixture{T: t, ctx: now.ctx, dir: dir, store: s, engine: e, project: now.project}
	got := upgraded.node(run.ID)
	a := upgraded.claim(run.ID)
	upgraded.must(e.Started(now.ctx, a.ID))
	upgraded.must(e.Finish(now.ctx, a.ID, output(artifacts.Specification)))
	row := finding(func(x *nodes.Finding) { x.Project, x.Task, x.Run, x.Node = run.Project, run.Task, run.ID, got.ID })
	upgraded.must(s.Write(now.ctx, func(tx nodes.Tx) error { return tx.AppendFinding(row) }))
	upgraded.read(func(tx nodes.Tx) error {
		r, err := tx.Run(run.ID)
		if err != nil {
			return err
		}
		if r.Status != nodes.RunRunning || r.Route.HasReReview() || len(r.Route.Stages) != len(route.Stages) {
			t.Errorf("%+v", r)
		}
		rows, err := tx.Findings(run.Project, run.Task)
		if len(rows) != 1 || rows[0].ID != "F1" {
			t.Errorf("findings: %+v", rows)
		}
		return err
	})
}

// A database from before there were sets keeps its changes of the team's file, the one under way
// included, as changes of that kind.
func TestOlderChangesOfTheTeamsFileStayTheirKind(t *testing.T) {
	ctx, dir := context.Background(), dataDir(t)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	d, err := db.Open(db.Config{URL: "sqlite://" + filepath.Join(dir, File)}, driver.Driver)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (db.Migrator{DB: d, Migrations: migrations()[:8]}).Migrate(d.Context(ctx)); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		"insert into projects (id, path, autopilot, suspended, failures, account, reach) values ('p', '/work/p', 'off', '', 0, '', 'merge')",
		`insert into team_changes (id, project_id, branch, base, base_branch, level, keys, created, content, commit_hash, created_at, state, reason, pull_url, pull_number, opened_at, landed, updated_at)
			values ('done', 'p', 'b', 'c', 'main', 'merge', '{"schema":1,"items":["forge"]}', 0, 'x', 'd', '2026-12-23T10:00:00Z', 'merged', '', '', 0, '0001-01-01T00:00:00Z', 'tip', '2026-12-23T10:00:00Z'),
			('going', 'p', 'b2', 'c', 'main', 'merge', '{"schema":1,"items":["forge"]}', 0, 'y', 'e', '2026-12-23T11:00:00Z', 'waiting', '', 'u', 3, '2026-12-23T11:00:00Z', '', '2026-12-23T11:00:00Z')`,
	} {
		if _, err := d.Pool().ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}

	s, e := engineOn(t, dir)
	if err := s.Read(ctx, func(tx nodes.Tx) error {
		all, err := tx.FileChanges("p", nodes.TeamSettings)
		if err != nil || len(all) != 2 || all[0].Text != "x" || all[0].Landed != "tip" || all[1].State != nodes.ChangeWaiting || all[1].PullNumber != 3 ||
			!slices.Equal(all[1].Keys, []string{"forge"}) || len(all[1].Files) != 0 || len(all[1].Decisions) != 0 {
			t.Errorf("%+v, %v", all, err)
		}
		sets, err := tx.FileChanges("p", nodes.KnowledgeDecisions)
		if len(sets) != 0 {
			t.Errorf("read as sets: %+v", sets)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	// The one under way holds its kind as it did, and is moved as before.
	second := nodes.FileChange{ID: "another", Kind: nodes.TeamSettings, Project: "p", Level: reach.Merge, State: nodes.ChangeSending}
	if err := e.RecordFileChange(ctx, second, nodes.Anew{}); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("a second under way: %v", err)
	}
	if err := e.MoveFileChange(ctx, nodes.FileChange{ID: "going", Project: "p", Kind: nodes.TeamSettings, State: nodes.ChangeOpened}); err != nil {
		t.Error(err)
	}
}

// Nothing of what was there before a project had an access of its checks is open: a project is
// closed, and a run pinned before goes on with no access at all.
func TestAnOlderDatabaseOpensNothing(t *testing.T) {
	now := newFixture(t)
	run := now.manual("a")

	dir := dataDir(t)
	now.must(os.MkdirAll(dir, 0o700))
	d, err := db.Open(db.Config{URL: "sqlite://" + filepath.Join(dir, File)}, driver.Driver)
	now.must(err)
	_, err = (db.Migrator{DB: d, Migrations: migrations()[:7]}).Migrate(d.Context(now.ctx))
	now.must(err)
	copyRows(t, d, filepath.Join(now.dir, File))
	// The route as a Reel of before wrote it.
	if stored := ""; d.Pool().QueryRowContext(now.ctx, "select route from runs").Scan(&stored) != nil || strings.Contains(stored, `"access"`) {
		t.Fatalf("the old route: %s", stored)
	}
	now.must(d.Close())

	s, _ := engineOn(t, dir)
	upgraded := &fixture{T: t, ctx: now.ctx, dir: dir, store: s, project: now.project}
	upgraded.read(func(tx nodes.Tx) error {
		p, err := tx.Project(now.project.ID)
		if err != nil {
			return err
		}
		if p.Access != nodes.Closed {
			t.Errorf("the project is %q", p.Access)
		}
		r, err := tx.Run(run.ID)
		if err != nil {
			return err
		}
		for _, stage := range r.Route.Stages {
			if stage.Access {
				t.Errorf("%s of a run begun before has the access", stage.Name)
			}
		}
		return nil
	})
}

// A database from before the project's scripts opens: no project allows any, and no merge counts.
func TestAnOlderDatabaseAllowsNoScripts(t *testing.T) {
	now := newFixture(t)

	dir := dataDir(t)
	now.must(os.MkdirAll(dir, 0o700))
	d, err := db.Open(db.Config{URL: "sqlite://" + filepath.Join(dir, File)}, driver.Driver)
	now.must(err)
	_, err = (db.Migrator{DB: d, Migrations: migrations()[:9]}).Migrate(d.Context(now.ctx))
	now.must(err)
	copyRows(t, d, filepath.Join(now.dir, File))
	now.must(d.Close())

	s, engine := engineOn(t, dir)
	upgraded := &fixture{T: t, ctx: now.ctx, dir: dir, store: s, project: now.project}
	read := func() (p nodes.Project) {
		upgraded.read(func(tx nodes.Tx) (err error) { p, err = tx.Project(now.project.ID); return err })
		return p
	}
	if p := read(); p.ScriptsDigest != "" || p.ScriptsSince != 0 || p.BoardDigest != "" || p.BoardSince != 0 {
		t.Errorf("the project allows %+v", p)
	}
	upgraded.must(engine.AllowScripts(now.ctx, now.project.ID, "d1"))
	upgraded.must(engine.AllowBoard(now.ctx, now.project.ID, external.Setup{Digest: "b1"}))
	if p := read(); p.ScriptsDigest != "d1" || p.ScriptsSince == 0 || p.BoardDigest != "b1" || p.BoardSince <= p.ScriptsSince {
		t.Errorf("the yes is not kept: %+v", p)
	}
}

// Nothing of what happened before the update is told: the cursor of the messages starts at the end of the
// journal, and a machine tells what a new one does.
func TestAnUpdateTellsNothingOfThePast(t *testing.T) {
	now := newFixture(t)
	now.manual("a")
	dir := dataDir(t)
	now.must(os.MkdirAll(dir, 0o700))
	d, err := db.Open(db.Config{URL: "sqlite://" + filepath.Join(dir, File)}, driver.Driver)
	now.must(err)
	_, err = (db.Migrator{DB: d, Migrations: migrations()[:10]}).Migrate(d.Context(now.ctx))
	now.must(err)
	copyRows(t, d, filepath.Join(now.dir, File))
	now.must(d.Close())

	s, engine := engineOn(t, dir)
	var m nodes.Machine
	var last int64
	now.must(s.Read(now.ctx, func(tx nodes.Tx) (err error) {
		if m, err = tx.Machine(); err != nil {
			return err
		}
		last, err = tx.LastEvent()
		return err
	}))
	if last == 0 || m.NoticesAfter != last || !m.NotifyMac || !m.NotifyAutopilot || m.NotifyManual || m.Chat != "" {
		t.Fatalf("last %d, %+v", last, m)
	}
	now.must(engine.SetChat(now.ctx, "1", "Ada"))
	_, _, err = engine.SelectNotices(now.ctx)
	now.must(err)
	now.must(s.Read(now.ctx, func(tx nodes.Tx) error {
		list, err := tx.Notices(nodes.NoticeFilter{})
		if len(list) != 0 {
			t.Errorf("told of the past: %+v", list)
		}
		return err
	}))
}

// A database from before an agent could act opens with what it holds, and its records say of no
// conversation; an agent's record from then on says which one.
func TestRecordsFromBeforeAgentsAreRead(t *testing.T) {
	ctx, dir := context.Background(), dataDir(t)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	d, err := db.Open(db.Config{URL: "sqlite://" + filepath.Join(dir, File)}, driver.Driver)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (db.Migrator{DB: d, Migrations: migrations()[:12]}).Migrate(d.Context(ctx)); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`insert into events (project_id, task_id, run_id, node_id, attempt_id, type, actor, reason, version, occurred_at, recorded_at)
			values ('p', 't', 'r', '', '', 'queue.changed', 'person', 'move', 'reel-test', '2026-12-22T10:00:00Z', '2026-12-22T10:00:00Z')`,
		`insert into decisions (project_id, task_id, run_id, node_id, attempt_id, kind, question, options, choice, reason, made_by, occurred_at)
			values ('p', 't', 'r', '', '', 'pause', 'Pause the run?', '{"schema":1,"items":["pause","resume"]}', 'pause', '', 'person', '2026-12-22T10:00:00Z')`,
	} {
		if _, err := d.Pool().ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}

	s, _ := engineOn(t, dir)
	said := journal.Scope{Project: "p", Task: "t", Run: "r"}
	if err := s.Write(ctx, func(tx nodes.Tx) error {
		now := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
		if err := tx.AppendEvent(journal.Event{Scope: said, Type: "queue.changed", Actor: journal.Agent, Conversation: "c-1", Client: "codex-mcp-client", Version: "reel-test", OccurredAt: now, RecordedAt: now}); err != nil {
			return err
		}
		return tx.AppendDecision(nodes.Decision{Scope: said, Kind: "stop", By: journal.Agent, Conversation: "c-1", Client: "codex-mcp-client", At: now})
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.Read(ctx, func(tx nodes.Tx) error {
		events, err := tx.TaskEvents("p", "t")
		if err != nil {
			return err
		}
		if len(events) != 2 || events[0].Actor != journal.Person || events[0].Conversation != "" || events[0].Client != "" ||
			events[1].Conversation != "c-1" || events[1].Client != "codex-mcp-client" {
			t.Errorf("events = %+v", events)
		}
		if other, err := tx.TaskEvents("p", "another"); err != nil || len(other) != 0 {
			t.Errorf("of another task: %+v %v", other, err)
		}
		decisions, err := tx.Decisions("r")
		if err != nil {
			return err
		}
		if len(decisions) != 2 || decisions[0].By != journal.Person || decisions[0].Conversation != "" ||
			decisions[1].Conversation != "c-1" || decisions[1].Client != "codex-mcp-client" {
			t.Errorf("decisions = %+v", decisions)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// The table of changes is rebuilt to take roadmap edits: every change kept before is there as it
// was, in its order, and as guarded as before.
func TestTheRebuiltChangesKeepTheirRowsAndGuards(t *testing.T) {
	ctx, dir := context.Background(), dataDir(t)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	d, err := db.Open(db.Config{URL: "sqlite://" + filepath.Join(dir, File)}, driver.Driver)
	if err != nil {
		t.Fatal(err)
	}
	at := slices.IndexFunc(migrations(), func(m db.Migration) bool { return m.Name == "0018_roadmap" })
	if at < 0 {
		t.Fatal("no migration 0018_roadmap")
	}
	if _, err := (db.Migrator{DB: d, Migrations: migrations()[:at]}).Migrate(d.Context(ctx)); err != nil {
		t.Fatal(err)
	}
	const columns = "id, project_id, branch, base, base_branch, level, keys, created, content, commit_hash, created_at, state, reason, pull_url, pull_number, opened_at, landed, updated_at, kind, files, decisions"
	for _, statement := range []string{
		"insert into projects (id, path, autopilot, suspended, failures, account, reach) values ('p', '/work/p', 'off', '', 0, '', 'merge')",
		"insert into team_changes (" + columns + `) values
			('z', 'p', 'b', 'c', 'main', 'merge', '{"schema":1,"items":["forge"]}', 1, 'x', 'd', '2026-12-23T10:00:00Z', 'merged', 'r', 'u', 2, '2026-12-23T10:00:00Z', 'tip', '2026-12-23T10:00:00Z', 'team', '', ''),
			('a', 'p', 'b2', 'c', 'main', 'merge', '{"schema":1,"items":[]}', 0, '', 'e', '2026-12-23T11:00:00Z', 'waiting', '', 'u', 3, '2026-12-23T11:00:00Z', '', '2026-12-23T11:00:00Z', 'knowledge',
				'{"schema":1,"files":[{"path":"x.md","before":"YQ==","after":"Yg=="}]}', '{"schema":1,"decisions":[{"verdict":"accept","id":"x","path":"x.md","shown":"s"}]}')`,
	} {
		if _, err := d.Pool().ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}

	s, e := engineOn(t, dir)
	var ids []string
	if err := s.Read(ctx, func(tx nodes.Tx) error {
		team, err := tx.FileChanges("p", nodes.TeamSettings)
		if err != nil {
			return err
		}
		sets, err := tx.FileChanges("p", nodes.KnowledgeDecisions)
		if err != nil {
			return err
		}
		if len(team) != 1 || len(sets) != 1 || team[0].Text != "x" || !team[0].Created || team[0].Landed != "tip" || team[0].PullNumber != 2 ||
			len(sets[0].Files) != 1 || string(sets[0].Files[0].After) != "b" || len(sets[0].Decisions) != 1 || len(sets[0].Edits) != 0 {
			t.Errorf("%+v %+v", team, sets)
		}
		rows, err := s.db.Pool().QueryContext(ctx, "select id from team_changes order by rowid")
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return err
			}
			ids = append(ids, id)
		}
		return rows.Err()
	}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(ids, []string{"z", "a"}) {
		t.Errorf("order: %v", ids)
	}
	for _, statement := range []string{
		"delete from team_changes where id = 'z'",
		"update team_changes set reason = 'y' where id = 'z'",
		"update team_changes set commit_hash = 'y' where id = 'a'",
		"update team_changes set files = 'y' where id = 'a'",
		"update team_changes set kind = 'team' where id = 'a'",
		"update team_changes set edits = 'y' where id = 'a'",
		"update team_changes set state = 'sending' where id = 'a'",
		"insert into team_changes (" + columns + ") select 'second', " + strings.TrimPrefix(columns, "id, ") + " from team_changes where id = 'a'",
	} {
		if _, err := s.db.Pool().ExecContext(ctx, statement); err == nil {
			t.Errorf("let through: %s", statement)
		}
	}
	// A set of roadmap edits is a kind of its own beside the one under way, and is read back whole.
	edits := nodes.RoadmapEdit{Spec: "reel", Handle: "i-1", Text: "one", Phase: 3, Action: nodes.EditFile, Task: "t"}
	c := nodes.FileChange{ID: "r", Project: "p", Kind: nodes.RoadmapEdits, Level: reach.Merge, State: nodes.ChangeSending, Edits: []nodes.RoadmapEdit{edits}}
	if err := e.RecordFileChange(ctx, c, nodes.Anew{}); err != nil {
		t.Fatal(err)
	}
	if err := s.Read(ctx, func(tx nodes.Tx) error {
		got, err := tx.FileChange("r")
		if err == nil && (got.Kind != nodes.RoadmapEdits || len(got.Edits) != 1 || got.Edits[0] != edits) {
			t.Errorf("%+v", got)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// Records from before the tokens of trackers keep what a person set, and know of no token. A build that does not know
// the list of their addresses refuses the records: it would write the machine's row without it.
func TestRecordsFromBeforeTheTokensOfTrackersAreRead(t *testing.T) {
	ctx, dir := context.Background(), dataDir(t)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	before := slices.DeleteFunc(migrations(), func(m db.Migration) bool { return m.Name >= "0031" })
	d, err := db.Open(db.Config{URL: "sqlite://" + filepath.Join(dir, File)}, driver.Driver)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (db.Migrator{DB: d, Migrations: before}).Migrate(d.Context(ctx)); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Pool().ExecContext(ctx, "update machine set parallel = 5, telegram_chat = '7', spoken_language = 'uk'"); err != nil {
		t.Fatal(err)
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	s, e := engineOn(t, dir)
	read := func() (m nodes.Machine) {
		t.Helper()
		if err := s.Read(ctx, func(tx nodes.Tx) (err error) { m, err = tx.Machine(); return err }); err != nil {
			t.Fatal(err)
		}
		return m
	}
	if m := read(); m.Parallel != 5 || m.Chat != "7" || m.Spoken != "uk" || len(m.Trackers) != 0 {
		t.Fatalf("%+v", m)
	}
	const one, other = "https://team.youtrack.cloud", "https://api.clickup.com"
	for _, err := range []error{e.KeepTracker(ctx, one, ""), e.KeepTracker(ctx, other, "taras"), e.KeepTracker(ctx, one, "olena")} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if m := read(); !slices.Equal(m.Trackers, []nodes.TrackerToken{{Address: one, As: "olena"}, {Address: other, As: "taras"}}) || m.Parallel != 5 {
		t.Errorf("%+v", m)
	}
	var kept string
	if err := s.db.Pool().QueryRowContext(ctx, "select trackers from machine").Scan(&kept); err != nil ||
		kept != `{"schema":1,"items":[{"address":"`+one+`","as":"olena"},{"address":"`+other+`","as":"taras"}]}` {
		t.Errorf("%s %v", kept, err)
	}
	if err := e.DropTracker(ctx, one); err != nil {
		t.Fatal(err)
	}
	if m := read(); !slices.Equal(m.Trackers, []nodes.TrackerToken{{Address: other, As: "taras"}}) {
		t.Errorf("%+v", m)
	}
	if _, err := open(ctx, dir, before, hooks{}); !errors.Is(err, ErrNewer) {
		t.Error("an older build opened the records", err)
	}
}

// Records from before a board was set up on the page keep their changes, their guards and the yes that stands. A build
// from before knows no change of the board and refuses the records: it would send one as a change of the team's file.
func TestRecordsFromBeforeTheSetupOfABoardAreRead(t *testing.T) {
	ctx, dir := context.Background(), dataDir(t)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	before := slices.DeleteFunc(migrations(), func(m db.Migration) bool { return m.Name >= "0032" })
	d, err := db.Open(db.Config{URL: "sqlite://" + filepath.Join(dir, File)}, driver.Driver)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (db.Migrator{DB: d, Migrations: before}).Migrate(d.Context(ctx)); err != nil {
		t.Fatal(err)
	}
	const columns = "id, project_id, branch, base, base_branch, level, keys, created, content, commit_hash, created_at, state, reason, pull_url, pull_number, opened_at, landed, updated_at, kind, files, decisions, edits"
	row := func(id, state, kind string) string {
		return "('" + id + "', 'p', 'b', 'c', 'main', 'merge', '{\"schema\":1,\"items\":[]}', 0, 'x', 'd', '2026-12-23T10:00:00Z', '" + state + "', '', '', 0, '', '', '2026-12-23T10:00:00Z', '" + kind + "', '', '', '')"
	}
	for _, statement := range []string{
		"insert into projects (id, path, autopilot, suspended, failures, account, reach, board_digest, board_since, board_leads) values ('p', '/work/p', 'off', '', 0, '', 'merge', 'abc', 7, '{\"schema\":1,\"columns\":[\"Open\"]}')",
		"insert into team_changes (" + columns + ") values " + row("z", "merged", "team") + ", " + row("a", "waiting", "spec"),
	} {
		if _, err := d.Pool().ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}

	s, e := engineOn(t, dir)
	project := func() (p nodes.Project) {
		t.Helper()
		if err := s.Read(ctx, func(tx nodes.Tx) (err error) { p, err = tx.Project("p"); return err }); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if p := project(); p.BoardDigest != "abc" || p.BoardSince != 7 || p.Conversations != "one" {
		t.Errorf("%+v", p)
	}
	place := nodes.TrackerPlace{Address: "https://team.youtrack.cloud", Name: "Bookshelf", Short: "BOOK", By: "1-7", Login: "olena"}
	if err := e.AskPlace(ctx, "/work/p", place); err != nil {
		t.Fatal(err)
	}
	if got, err := placeIn(ctx, s, "/work/p"); err != nil || got.State != nodes.PlaceAsked || got.Short != "BOOK" || got.By != "1-7" || project().BoardDigest != "abc" {
		t.Errorf("%+v %v", got, err)
	}
	c := nodes.FileChange{ID: "n", Project: "p", Kind: nodes.BoardText, Level: reach.Merge, State: nodes.ChangeSending, Created: true, Text: "schema: 1\n"}
	if err := e.RecordFileChange(ctx, c, nodes.Anew{}); err != nil {
		t.Fatal(err)
	}
	if err := s.Read(ctx, func(tx nodes.Tx) error {
		for kind, id := range map[nodes.ChangeKind]string{nodes.TeamSettings: "z", nodes.SpecEdits: "a", nodes.BoardText: "n"} {
			got, err := tx.FileChanges("p", kind)
			if err != nil {
				return err
			}
			if len(got) != 1 || got[0].ID != id || got[0].Text == "" {
				t.Errorf("%s: %+v", kind, got)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		"delete from team_changes where id = 'z'",
		"update team_changes set reason = 'y' where id = 'z'",
		"update team_changes set content = 'y' where id = 'n'",
		"update team_changes set kind = 'team' where id = 'n'",
		"insert into team_changes (" + columns + ") values " + row("m", "sending", "board"),
		"insert into team_changes (" + columns + ") values " + row("m", "merged", "another"),
	} {
		if _, err := s.db.Pool().ExecContext(ctx, statement); err == nil {
			t.Errorf("let through: %s", statement)
		}
	}
	if _, err := open(ctx, dir, before, hooks{}); !errors.Is(err, ErrNewer) {
		t.Error("an older build opened the records", err)
	}
}

func placeIn(ctx context.Context, s *Store, folder string) (place nodes.TrackerPlace, err error) {
	err = s.Read(ctx, func(tx nodes.Tx) (err error) { place, err = nodes.PlaceOf(tx, folder); return err })
	return place, err
}

// AC-10: a place that a project had goes to its folder, that of a disconnected project too, and a build from before,
// which would look for it at the project and ask for a second one, refuses the records.
func TestRecordsFromBeforeThePlaceOfAFolderAreRead(t *testing.T) {
	ctx, dir := context.Background(), dataDir(t)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	before := slices.DeleteFunc(migrations(), func(m db.Migration) bool { return m.Name >= "0033" })
	d, err := db.Open(db.Config{URL: "sqlite://" + filepath.Join(dir, File)}, driver.Driver)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (db.Migrator{DB: d, Migrations: before}).Migrate(d.Context(ctx)); err != nil {
		t.Fatal(err)
	}
	place := func(state, short string) string {
		return `{"schema":1,"state":"` + state + `","address":"https://team.youtrack.cloud","name":"Bookshelf","short":"` + short + `","template":"scrum","by":"1-7","login":"olena","id":"","at":"2026-12-28T10:00:00Z"}`
	}
	if _, err := d.Pool().ExecContext(ctx, `insert into projects (id, path, autopilot, suspended, failures, account, reach, board_digest, board_place, disconnected) values
		('p', '/work/p', 'off', '', 0, 'olena', 'merge', 'abc', ?, 0), ('q', '/work/q', 'off', '', 0, '', 'merge', '', ?, 1), ('r', '/work/r', 'off', '', 0, '', 'merge', '', '', 0)`,
		place("asked", "BOOK"), place("made", "SHELF")); err != nil {
		t.Fatal(err)
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}

	s, e := engineOn(t, dir)
	for folder, want := range map[string]nodes.TrackerPlace{
		"/work/p": {State: nodes.PlaceAsked, Short: "BOOK"}, "/work/q": {State: nodes.PlaceMade, Short: "SHELF"}, "/work/r": {},
	} {
		if got, err := placeIn(ctx, s, folder); err != nil || got.State != want.State || got.Short != want.Short || want.State != "" && got.Login != "olena" {
			t.Errorf("%s: %+v %v", folder, got, err)
		}
	}
	if err := s.Read(ctx, func(tx nodes.Tx) error {
		p, err := tx.Project("p")
		if p.Account != "olena" || p.BoardDigest != "abc" {
			t.Errorf("%+v", p)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	// One that a folder with no project has is there after a restart.
	if err := e.AskPlace(ctx, "/work/new", nodes.TrackerPlace{Address: "https://team.youtrack.cloud", Name: "New", Short: "NEW", By: "1-7", Login: "olena"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, e = engineOn(t, dir)
	if got, err := placeIn(ctx, s, "/work/new"); err != nil || got.State != nodes.PlaceAsked || got.Short != "NEW" {
		t.Errorf("after a restart: %+v %v", got, err)
	}
	// It is settled by what is read of it, and so is one from before a record said whose tracker it is.
	for _, folder := range []string{"/work/new", "/work/p"} {
		asked, err := placeIn(ctx, s, folder)
		if err != nil {
			t.Fatal(err)
		}
		if err := e.DropPlace(ctx, folder, asked, "no", journal.Person); err != nil {
			t.Fatal(err)
		}
		if got, err := placeIn(ctx, s, folder); err != nil || got.State != "" {
			t.Errorf("dropped: %+v %v", got, err)
		}
	}
	if _, err := open(ctx, dir, before, hooks{}); !errors.Is(err, ErrNewer) {
		t.Error("an older build opened the records", err)
	}
}
