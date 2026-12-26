package local

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/builds"
)

// The number of a release stands beside build.json, which a later "make next" writes anew.
func TestAReleaseStandsBesideTheBuild(t *testing.T) {
	folder := Folder{Data: t.TempDir()}
	b := builds.Build{Commit: "abc", At: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), GitHub: builds.Passed, Mac: builds.Passed}
	dir := folder.Dir("abc")
	program := filepath.Join(dir, "reel")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(program, []byte("program"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := Describe(dir, b); err != nil {
		t.Fatal(err)
	}
	if got, err := folder.Read("abc"); err != nil || got.Release != nil {
		t.Fatal(got.Release, err)
	}
	if number, ok := ReleaseBeside(program); ok {
		t.Error(number)
	}
	if err := DescribeRelease(dir, builds.Release{Version: "0.2.0"}); err != nil {
		t.Fatal(err)
	}
	if err := Describe(dir, b); err != nil {
		t.Fatal(err)
	}
	if got, err := folder.Read("abc"); err != nil || got.Release == nil || got.Release.Version != "0.2.0" {
		t.Fatal(got.Release, err)
	}
	link := filepath.Join(t.TempDir(), "reel")
	if err := os.Symlink(program, link); err != nil {
		t.Fatal(err)
	}
	if number, ok := ReleaseBeside(link); !ok || number != "0.2.0" {
		t.Error(number, ok)
	}
	// A program with no build.json beside it is no build, whatever lies there.
	stray := t.TempDir()
	if err := os.WriteFile(filepath.Join(stray, "release.json"), []byte(`{"version":"0.2.0"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if number, ok := ReleaseBeside(filepath.Join(stray, "reel")); ok {
		t.Error(number)
	}
	// A release that cannot be read leaves the build out, as a build.json that cannot.
	for _, broken := range []string{"{", `{"version":""}`, `{"version":"v0.2.0"}`, `{"version":"0.0.0"}`} {
		if err := os.WriteFile(filepath.Join(dir, "release.json"), []byte(broken), 0o600); err != nil {
			t.Fatal(err)
		}
		if list, err := folder.List(); err != nil || len(list) != 0 {
			t.Errorf("%s: %v %v", broken, list, err)
		}
		if number, ok := ReleaseBeside(program); ok {
			t.Errorf("%s: %s", broken, number)
		}
	}
}
