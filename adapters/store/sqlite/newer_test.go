package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A newer Reel that was killed may have left the name of its migration in the journal of the
// database alone. An older build has to see it there, and to leave every byte as it was.
func TestAnOlderBuildRefusesRecordsOfANewerOne(t *testing.T) {
	ctx, dir := context.Background(), dataDir(t)
	s, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	newer := raw(t, dir, "pragma wal_autocheckpoint = 0")
	run(t, newer, "insert into migrations (migration, batch) values ('0098_first_new', 2), ('0099_second_new', 2)")

	before := filesOf(t, dir, File, File+"-wal")
	_, err = Open(ctx, dir)
	if !errors.Is(err, ErrNewer) {
		t.Fatalf("err = %v", err)
	}
	for _, word := range []string{"newer Reel (0099_second_new)", filepath.Join(dir, "backups")} {
		if !strings.Contains(err.Error(), word) {
			t.Errorf("%q does not say %q", err, word)
		}
	}
	for name, content := range filesOf(t, dir, File, File+"-wal") {
		if content != before[name] {
			t.Errorf("%s was written", name)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "backups")); !os.IsNotExist(err) {
		t.Errorf("backups: %v", err)
	}
}

// raw is a connection to the database past the adapter, kept open, so that what it writes stays in
// the journal.
func raw(t *testing.T, dir string, first ...string) *sql.DB {
	t.Helper()
	d, err := sql.Open("sqlite", filepath.Join(dir, File))
	if err != nil {
		t.Fatal(err)
	}
	d.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = d.Close() })
	run(t, d, first...)
	return d
}

func run(t *testing.T, d *sql.DB, statements ...string) {
	t.Helper()
	for _, s := range statements {
		if _, err := d.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
}

func filesOf(t *testing.T, dir string, names ...string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, name := range names {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		out[name] = string(b)
	}
	return out
}

// The files as a killed newer Reel leaves them, with nobody else on them: the check is then the
// last connection to close, which is when a journal would be written back or removed.
func TestARefusalLeavesAKilledNewerReelsFilesAsTheyWere(t *testing.T) {
	for name, files := range map[string][]string{
		"with the index of the journal": {File, File + "-wal", File + "-shm"},
		"without it":                    {File, File + "-wal"},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, dir := context.Background(), dataDir(t)
			s, err := Open(ctx, dir)
			if err != nil {
				t.Fatal(err)
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			newer := raw(t, dir, "pragma wal_autocheckpoint = 0")
			run(t, newer, "insert into migrations (migration, batch) values ('0099_second_new', 2)")
			left := dataDir(t)
			if err := os.MkdirAll(left, 0o700); err != nil {
				t.Fatal(err)
			}
			copyFiles(t, dir, left, files...)

			before := filesOf(t, left, File, File+"-wal")
			if _, err := Open(ctx, left); !errors.Is(err, ErrNewer) || !strings.Contains(err.Error(), "0099_second_new") {
				t.Fatalf("err = %v", err)
			}
			for file, content := range filesOf(t, left, File, File+"-wal") {
				if content != before[file] {
					t.Errorf("%s was written", file)
				}
			}
		})
	}
}
