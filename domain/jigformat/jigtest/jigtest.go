// Package jigtest is the one copy of an installed Jig that tests take the program Jig from, so that
// they do not depend on the repository being developed with it. testdata/README.md says what the copy
// is. Product code does not import it.
//
// The package starts no program: it gives paths and contents, and a test that cannot have them fails.
package jigtest

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Version is the Jig of the copy.
const Version = "1.7.0"

// folder is the package's folder below the module's root.
const folder = "domain/jigformat/jigtest"

// dotted are the folders of the copy that a project has under a dot: under their own names a runtime
// would take the skills and the instructions in them for the repository's.
var dotted = map[string]string{"ai": ".ai", "claude": ".claude", "codex": ".codex"}

// testdata is the path of the package's test data. The module is found by its go.mod, above the
// folder the test runs in: the file of a source does not say where it is in a build with -trimpath.
func testdata(t testing.TB) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return filepath.Join(dir, filepath.FromSlash(folder), "testdata")
		} else if !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}
		up := filepath.Dir(dir)
		if up == dir {
			t.Fatal("no go.mod above the test's folder")
		}
		dir = up
	}
}

func read(t testing.TB, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(testdata(t), filepath.FromSlash(name)))
	if err != nil {
		t.Fatal("the copy of Jig: ", err)
	}
	return b
}

// program is the path of a program of the copy.
func program(t testing.TB, name string) string {
	t.Helper()
	// Go's cache of test results knows the files a test opens, not those Jig reads: reading the
	// version and the program has another copy run the test again.
	read(t, "jig/ai/scripts/VERSION")
	read(t, "jig/ai/scripts/jig.mjs")
	return filepath.Join(testdata(t), "jig", "ai", "scripts", name)
}

// Launcher is the path of the copy's `jig`.
func Launcher(t testing.TB) string {
	t.Helper()
	return program(t, "jig")
}

// Module is the path of the copy's `jig.mjs`, for a test that runs it with a node of its choice.
func Module(t testing.TB) string {
	t.Helper()
	return program(t, "jig.mjs")
}

// ProfileLibrary is `lib/profile.sh`, which the script of a profile sources.
func ProfileLibrary(t testing.TB) []byte {
	t.Helper()
	return read(t, "jig/ai/scripts/lib/profile.sh")
}

// Manifest is the copy's `.ai/manifest`.
func Manifest(t testing.TB) []byte {
	t.Helper()
	return read(t, "jig/ai/manifest")
}

// Instructions is an AGENTS.md with Jig's section between lines of the project's own.
func Instructions(t testing.TB) []byte {
	t.Helper()
	return read(t, "agents-section.md")
}

// Install puts the whole installed Jig into the project's folder, each file under its name there and
// with its mode, over what is there.
func Install(t testing.TB, project string) {
	t.Helper()
	write := func(name string, content []byte, mode fs.FileMode) {
		t.Helper()
		at := filepath.Join(project, filepath.FromSlash(name))
		err := os.MkdirAll(filepath.Dir(at), 0o755)
		if err == nil {
			err = os.WriteFile(at, content, mode)
		}
		// A file that was there keeps its mode through WriteFile.
		if err == nil {
			err = os.Chmod(at, mode)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	root := filepath.Join(testdata(t), "jig")
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		write(inProject(filepath.ToSlash(rel)), content, info.Mode().Perm())
		return nil
	})
	if err != nil {
		t.Fatal("the copy of Jig: ", err)
	}
	write("AGENTS.md", Instructions(t), 0o644)
}

// inProject is the name in a project of a file of the copy: its top folder takes its dot back.
func inProject(rel string) string {
	top, rest, _ := strings.Cut(rel, "/")
	return dotted[top] + "/" + rest
}
