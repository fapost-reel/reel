package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
)

// The builds of these tests: what there is today is the older one, and the newer one adds to it.
func older() []db.Migration { return migrations() }

func newer(more ...db.Migration) []db.Migration { return append(migrations(), more...) }

var (
	adds  = statements("0097_adds", "create table added (x integer)", "insert into projects (id, path, autopilot, suspended, failures) values ('migrated', '/work/migrated', 'off', '', 0)")
	fails = statements("0098_fails", "create table projects (x integer)")
)

// ticking gives every copy a moment of its own.
func ticking(from time.Time) func() time.Time {
	return func() time.Time { from = from.Add(time.Second); return from }
}

var day = time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)

// kept makes records of the older build with one project.
func kept(t *testing.T) string {
	t.Helper()
	ctx, dir := context.Background(), dataDir(t)
	s, err := open(ctx, dir, older(), hooks{})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	d := raw(t, dir)
	run(t, d, "insert into projects (id, path, autopilot, suspended, failures) values ('one', '/work/one', 'off', '', 0)")
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	return dir
}

// projectsIn are the projects and the newest migration a database holds.
func projectsIn(t *testing.T, path string) (projects []string, level string) {
	t.Helper()
	d, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	rows, err := d.Query("select id from projects order by id")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		projects = append(projects, id)
	}
	if err := d.QueryRow("select max(migration) from migrations").Scan(&level); err != nil {
		t.Fatal(err)
	}
	return projects, level
}

func latest() string { list := migrations(); return list[len(list)-1].Name }

func copiesIn(t *testing.T, dir string) (out []string) {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(dir, "backups"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		out = append(out, filepath.Join(dir, "backups", e.Name()))
	}
	return out
}

// asKept fails unless the database is that of kept, at the older level.
func asKept(t *testing.T, path string, ids ...string) {
	t.Helper()
	if ids == nil {
		ids = []string{"one"}
	}
	projects, level := projectsIn(t, path)
	if !slices.Equal(projects, ids) || level != latest() {
		t.Errorf("%s: projects %v at %s", filepath.Base(path), projects, level)
	}
}

func TestACopyIsMadeBeforeTheFirstPendingMigration(t *testing.T) {
	ctx := context.Background()

	fresh := dataDir(t)
	s, err := open(ctx, fresh, newer(adds), hooks{})
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	if got := copiesIn(t, fresh); got != nil {
		t.Errorf("a fresh database: %v", got)
	}

	dir := kept(t)
	// A row that is still in the journal of the database is in the copy too.
	writer := raw(t, dir, "pragma wal_autocheckpoint = 0")
	run(t, writer, "insert into projects (id, path, autopilot, suspended, failures) values ('two', '/work/two', 'off', '', 0)")
	s, err = open(ctx, dir, older(), hooks{})
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	if got := copiesIn(t, dir); got != nil {
		t.Errorf("nothing to migrate: %v", got)
	}
	s, err = open(ctx, dir, newer(adds), hooks{now: ticking(day)})
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	copies := copiesIn(t, dir)
	if len(copies) != 1 {
		t.Fatalf("copies = %v", copies)
	}
	asKept(t, copies[0], "one", "two")
	c, ok, err := LastCopy(dir)
	if err != nil || !ok || c.Path != copies[0] || c.Size == 0 || !c.At.Equal(day.Add(time.Second)) {
		t.Errorf("last copy = %+v %v %v", c, ok, err)
	}
}

func TestNoCopyMeansNoMigration(t *testing.T) {
	dir := kept(t)
	if err := os.WriteFile(filepath.Join(dir, "backups"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if s, err := open(context.Background(), dir, newer(adds), hooks{}); err == nil {
		_ = s.Close()
		t.Fatal("it migrated with no copy")
	}
	asKept(t, filepath.Join(dir, File))
}

// The first of two migrations goes through and the second fails: the records are between levels.
func TestAFailedMigrationPutsTheRecordsBack(t *testing.T) {
	dir := kept(t)
	_, err := open(context.Background(), dir, newer(adds, fails), hooks{})
	var failed *MigrationError
	if !errors.As(err, &failed) {
		t.Fatalf("err = %v", err)
	}
	asKept(t, filepath.Join(dir, File))
	asKept(t, failed.Copy)
	// The broken database stays beside, marked.
	if !strings.Contains(filepath.Base(failed.Failed), "failed") || filepath.Dir(failed.Failed) != dir {
		t.Errorf("failed = %q", failed.Failed)
	}
	if projects, level := projectsIn(t, failed.Failed); level != "0097_adds" || len(projects) != 2 {
		t.Errorf("the broken one: %v at %s", projects, level)
	}
	for _, word := range []string{"0098_fails", failed.Copy, failed.Failed} {
		if !strings.Contains(err.Error(), word) {
			t.Errorf("%q does not say %q", err, word)
		}
	}
	// The older build opens what was put back.
	s, err := open(context.Background(), dir, older(), hooks{})
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
}

// Repeated failures of the same records make one copy, so that they push no older one out.
func TestRepeatedFailuresMakeOneCopy(t *testing.T) {
	ctx, dir := context.Background(), kept(t)
	now := ticking(day)
	fail := func() {
		t.Helper()
		if _, err := open(ctx, dir, newer(adds, fails), hooks{now: now}); err == nil {
			t.Fatal("it did not fail")
		}
	}
	fail()
	fail()
	fail()
	if got := copiesIn(t, dir); len(got) != 1 {
		t.Fatalf("copies = %v", got)
	}
	d := raw(t, dir)
	run(t, d, "update projects set autopilot = 'stops'")
	_ = d.Close()
	fail()
	if got := copiesIn(t, dir); len(got) != 2 {
		t.Errorf("after a change: %v", got)
	}
	failed, _ := filepath.Glob(filepath.Join(dir, "reel-failed-*.db"))
	if len(failed) != 1 {
		t.Errorf("broken databases kept: %v", failed)
	}
}

func TestTwentyCopiesAreKeptAndTheOneInUseStays(t *testing.T) {
	ctx, dir := context.Background(), kept(t)
	now := ticking(day)
	change := func(i int) {
		d := raw(t, dir)
		run(t, d, fmt.Sprintf("update projects set failures = %d", i))
		_ = d.Close()
	}
	for i := range 22 {
		change(i + 1)
		_, _ = open(ctx, dir, newer(fails), hooks{now: now})
	}
	copies := copiesIn(t, dir)
	if len(copies) != 20 {
		t.Fatalf("copies = %v", copies)
	}
	// A clock that was set back makes the copy of now the oldest by its name. It is the one a
	// return needs, and stays.
	change(100)
	_, err := open(ctx, dir, newer(fails), hooks{now: ticking(day.Add(-24 * time.Hour))})
	var failed *MigrationError
	if !errors.As(err, &failed) {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(failed.Copy); err != nil {
		t.Errorf("the copy a return needs: %v", err)
	}
	var got int
	d := raw(t, dir)
	if err := d.QueryRow("select failures from projects").Scan(&got); err != nil || got != 100 {
		t.Errorf("put back %d, %v", got, err)
	}
}

// killed runs an open and ends it where the hook says, as a kill would.
func killed(t *testing.T, dir string, list []db.Migration, at string) (reached bool) {
	t.Helper()
	func() {
		defer func() {
			if recover() != nil {
				reached = true
			}
		}()
		s, err := open(context.Background(), dir, list, hooks{step: func(step string) {
			if step == at {
				panic("killed")
			}
		}})
		if err == nil {
			_ = s.Close()
		}
	}()
	return reached
}

func TestAKillAtAnyStepOfAReturnIsFinished(t *testing.T) {
	for _, at := range []string{"migrating", "return", "aside-wal", "aside", "cleared", "copied", "placed", "returned"} {
		t.Run(at, func(t *testing.T) {
			dir := kept(t)
			if !killed(t, dir, newer(adds, fails), at) {
				t.Fatal("that step is never reached")
			}
			s, err := open(context.Background(), dir, older(), hooks{})
			if err != nil {
				t.Fatal(err)
			}
			_ = s.Close()
			asKept(t, filepath.Join(dir, File))
			for _, name := range []string{"migrating.json", File + ".restoring"} {
				if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
					t.Errorf("%s is left: %v", name, err)
				}
			}
		})
	}
}

// The build is killed after one migration went through: the next start puts the copy back before it
// migrates again, so that a second failure does not return to half of the way.
func TestAKillDuringAMigrationPutsTheCopyBackAtTheNextStart(t *testing.T) {
	dir := kept(t)
	dies := db.Migration{Name: "0098_dies", Run: func(context.Context) error { panic("killed") }}
	func() {
		defer func() { _ = recover() }()
		_, _ = open(context.Background(), dir, newer(adds, dies), hooks{})
	}()
	if _, level := projectsIn(t, filepath.Join(dir, File)); level != "0097_adds" {
		t.Fatalf("killed at %s", level)
	}
	_, err := open(context.Background(), dir, newer(adds, fails), hooks{})
	if err == nil {
		t.Fatal("it did not fail")
	}
	asKept(t, filepath.Join(dir, File))
}

// The broken database's journal holds pages that would be read into the copy put in its place.
func TestTheJournalOfABrokenDatabaseIsNotApplied(t *testing.T) {
	ctx, dir := context.Background(), kept(t)
	if !killed(t, dir, newer(fails), "migrating") {
		t.Fatal("not reached")
	}
	broken := filepath.Join(t.TempDir(), "broken")
	if err := os.MkdirAll(broken, 0o700); err != nil {
		t.Fatal(err)
	}
	copyFiles(t, dir, broken, File)
	raw(t, broken, "pragma journal_mode = wal", "pragma wal_autocheckpoint = 0",
		"insert into projects (id, path, autopilot, suspended, failures) values ('lost', '/work/lost', 'off', '', 0)")
	// What a kill leaves: a database with a journal that was never written back.
	copyFiles(t, broken, dir, File, File+"-wal", File+"-shm")

	s, err := open(ctx, dir, older(), hooks{})
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	asKept(t, filepath.Join(dir, File))
}

func copyFiles(t *testing.T, from, to string, names ...string) {
	t.Helper()
	for _, name := range names {
		in, err := os.Open(filepath.Join(from, name))
		if err != nil {
			t.Fatal(err)
		}
		out, err := os.Create(filepath.Join(to, name))
		if err != nil {
			t.Fatal(err)
		}
		_, err = io.Copy(out, in)
		if err := errors.Join(err, in.Close(), out.Close()); err != nil {
			t.Fatal(err)
		}
	}
}

// A database that is not in WAL mode yet, as one just put back, may be left with a journal that has to
// be rolled back. A connection that writes nothing cannot do that, and Reel still has to start.
func TestAJournalToRollBackDoesNotKeepReelFromItsRecords(t *testing.T) {
	ctx, dir := context.Background(), kept(t)
	d := raw(t, dir, "pragma journal_mode = delete", "pragma cache_size = 1", "create table filler (x blob)")
	run(t, d, "begin", "update projects set failures = 7", "insert into filler values (randomblob(200000))")
	crashed := filepath.Join(t.TempDir(), "crashed")
	if err := os.MkdirAll(crashed, 0o700); err != nil {
		t.Fatal(err)
	}
	copyFiles(t, dir, crashed, File, File+"-journal")
	s, err := open(ctx, crashed, older(), hooks{})
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	asKept(t, filepath.Join(crashed, File))
}
