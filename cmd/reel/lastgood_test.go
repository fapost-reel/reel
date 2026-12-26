package main

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/adapters/store/sqlite"
)

// build stands for the program of one build of Reel.
func build(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "reel")
	if err := os.WriteFile(path, []byte(content), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

// runsAs makes the program at path the running one, for the length of a test. The tests that set it
// do not run beside each other.
func runsAs(t *testing.T, path string) {
	t.Helper()
	before := running
	t.Cleanup(func() { running = before })
	running = func() (string, error) { return path, nil }
}

// spoil makes the next migration of the database fail: its first one is forgotten, and finds its
// tables there already. The last one may rebuild a table, which succeeds a second time.
func spoil(t *testing.T, data string) {
	t.Helper()
	d, err := sql.Open("sqlite", filepath.Join(data, sqlite.File))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.Exec("delete from migrations where migration = (select min(migration) from migrations)"); err != nil {
		t.Fatal(err)
	}
}

func kept(t *testing.T, data string) (content string, info os.FileInfo) {
	t.Helper()
	b, err := os.ReadFile(lastGood(data))
	if err != nil {
		t.Fatal(err)
	}
	info, err = os.Stat(lastGood(data))
	if err != nil {
		t.Fatal(err)
	}
	return string(b), info
}

func TestTheLastProgramThatServedIsKept(t *testing.T) {
	data := sandbox(t)
	runsAs(t, build(t, "build one"))
	start(t, data, "--no-open").stop()
	content, first := kept(t, data)
	if content != "build one" || first.Mode().Perm() != 0o700 {
		t.Fatalf("kept %q with mode %v", content, first.Mode())
	}
	// The same build is not written again.
	start(t, data, "--no-open").stop()
	if _, again := kept(t, data); !os.SameFile(first, again) {
		t.Error("the same build was written again")
	}
	runsAs(t, build(t, "build two"))
	start(t, data, "--no-open").stop()
	if content, _ := kept(t, data); content != "build two" {
		t.Errorf("kept %q", content)
	}

	// A build whose migration fails never takes its place, and names it.
	spoil(t, data)
	runsAs(t, build(t, "build three"))
	code, _, stderr := reel("serve", "--data", data, "--port", "0", "--assets", page(t), "--no-open")
	if code != 1 || !strings.Contains(stderr, lastGood(data)) || !strings.Contains(stderr, "put back") {
		t.Errorf("serve = %d %q", code, stderr)
	}
	if content, _ := kept(t, data); content != "build two" {
		t.Errorf("after a failure: %q", content)
	}
}

// The first start of a build that keeps a program may be the one that fails: there is none to name.
func TestAFailedMigrationWithNoProgramKeptSaysSo(t *testing.T) {
	data := sandbox(t)
	start(t, data, "--no-open").stop()
	spoil(t, data)
	code, _, stderr := reel("serve", "--data", data, "--port", "0", "--assets", page(t), "--no-open")
	if code != 1 || !strings.Contains(stderr, "No Reel that worked on them is kept") || strings.Contains(stderr, lastGood(data)) {
		t.Errorf("serve = %d %q", code, stderr)
	}
}

// A program that cannot say where it is still serves.
func TestAProgramThatCannotBeFoundStillServes(t *testing.T) {
	data := sandbox(t)
	before := running
	t.Cleanup(func() { running = before })
	running = func() (string, error) { return "", errors.New("gone") }
	s := start(t, data, "--no-open")
	s.stop()
	if said := s.errs.String(); !strings.Contains(said, "no copy of this program is kept") {
		t.Errorf("%q", said)
	}
}
