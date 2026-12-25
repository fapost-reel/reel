package main

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/adapters/builds/local"
	"github.com/fapost-reel/reel/domain/builds"
)

const sha = "1111111111111111111111111111111111111111"

// world answers for git, make, go and gh.
type world struct {
	github string
	ghFail error
	mac    error
	broken error
	ran    []string
}

func (w *world) run(_ context.Context, dir string, _ io.Writer, name string, args ...string) ([]byte, error) {
	what := filepath.Base(name) + " " + args[0]
	w.ran = append(w.ran, what)
	switch what {
	case "git show":
		return []byte(sha + " 2026-12-25T15:40:00+02:00\n"), nil
	case "git remote":
		return []byte("git@example.invalid:o/r.git\n"), nil
	case "make build":
		if w.broken != nil {
			return nil, w.broken
		}
		if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o700); err != nil {
			return nil, err
		}
		return nil, os.WriteFile(filepath.Join(dir, "bin", "reel"), []byte("program"), 0o700)
	case "jig gh":
		return []byte(w.github), w.ghFail
	case "go test":
		return nil, w.mac
	}
	return nil, nil
}

func green(status, conclusion string) string {
	return `{"check_runs":[{"id":1,"name":"checks","head_sha":"` + sha + `","status":"` + status + `","conclusion":"` + conclusion + `"}]}`
}

func place(t *testing.T, w *world, data, kind string) error {
	t.Helper()
	return run(context.Background(), []string{kind, "--data", data}, maker{repo: "/repo", run: w.run, out: io.Discard})
}

// Passed only where GitHub said so of exactly this commit and the tests of the Mac passed. What
// could not be asked is unknown, and running again asks only what is missing.
func TestWhatABuildHasPassed(t *testing.T) {
	data := t.TempDir()
	folder := local.Folder{Data: data}
	read := func() builds.Build {
		b, err := folder.Read(sha)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	w := &world{ghFail: errors.New("signed out")}
	if err := place(t, w, data, "next"); err != nil {
		t.Fatal(err)
	}
	if b := read(); b.GitHub != builds.Unknown || b.Mac != builds.Passed {
		t.Fatalf("%+v", b)
	}
	for _, said := range []string{green("in_progress", ""), `{"check_runs":[]}`, strings.Replace(green("completed", "success"), sha, "2222", 1)} {
		w = &world{github: said}
		if err := place(t, w, data, "next"); err != nil {
			t.Fatal(err)
		}
		if b := read(); b.GitHub != builds.Unknown {
			t.Errorf("%s: %s", said, b.GitHub)
		}
		if slices.Contains(w.ran, "make build") || slices.Contains(w.ran, "go test") {
			t.Errorf("done again: %q", w.ran)
		}
	}
	w = &world{github: green("completed", "success")}
	if err := place(t, w, data, "next"); err != nil {
		t.Fatal(err)
	}
	if b := read(); len(builds.Missing(b)) != 0 {
		t.Fatalf("%+v", b)
	}
}

func TestABuildThatCannotBeMadeLeavesNothing(t *testing.T) {
	data := t.TempDir()
	if err := place(t, &world{broken: errors.New("no")}, data, "next"); err == nil {
		t.Fatal("it was placed")
	}
	if entries, err := os.ReadDir(local.Folder{Data: data}.Builds()); err != nil || len(entries) != 0 {
		t.Error(entries, err)
	}
}

// The first build becomes the current one, only once it has passed; from then on the button on the
// page switches.
func TestStableIsMadeOnce(t *testing.T) {
	data := t.TempDir()
	folder := local.Folder{Data: data}
	failed := &world{github: green("completed", "success"), mac: errors.New("a test failed")}
	if err := place(t, failed, data, "stable"); err == nil {
		t.Fatal("an unchecked build is stable")
	}
	if _, ok, err := folder.Load(); ok || err != nil {
		t.Fatal(ok, err)
	}
	if err := place(t, &world{github: green("completed", "success")}, data, "stable"); err != nil {
		t.Fatal(err)
	}
	if s, ok, err := folder.Load(); !ok || err != nil || s.Current != sha {
		t.Fatal(s, ok, err)
	}
	again := &world{}
	if err := place(t, again, data, "stable"); err == nil || !strings.Contains(err.Error(), "button") || len(again.ran) != 0 {
		t.Error(err, again.ran)
	}
}

// Every package with tests that Linux leaves out is tested on this Mac before a build may take over.
func TestTheMacTestsMissNoPackage(t *testing.T) {
	root := filepath.Join("..", "..")
	found := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == "node_modules" || path != root && strings.HasPrefix(d.Name(), ".") && d.Name() != "..") {
			return filepath.SkipDir
		}
		if !strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil || !strings.HasSuffix(d.Name(), "_darwin_test.go") && !strings.Contains(string(content), "\n//go:build darwin") && !strings.HasPrefix(string(content), "//go:build darwin") {
			return err
		}
		found++
		dir, err := filepath.Rel(root, filepath.Dir(path))
		if err != nil {
			return err
		}
		covered := slices.ContainsFunc(macTests, func(pattern string) bool {
			base := strings.TrimSuffix(strings.TrimPrefix(pattern, "./"), "/...")
			return dir == base || strings.HasPrefix(dir, base+"/")
		})
		if !covered {
			t.Errorf("the tests of %s run neither on GitHub nor before a switch", dir)
		}
		return nil
	})
	if err != nil || found == 0 {
		t.Fatal(found, err)
	}
}
