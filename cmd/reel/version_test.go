package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	root "github.com/fapost-reel/reel"
	"github.com/fapost-reel/reel/adapters/builds/local"
	"github.com/fapost-reel/reel/adapters/delivery/daemon"
	"github.com/fapost-reel/reel/domain/builds"
	"github.com/fapost-reel/reel/internal/buildinfo"
)

// installed makes the folder of a build and has the program of this test stand in it.
func installed(t *testing.T) (dir string) {
	t.Helper()
	dir = t.TempDir()
	must(t, os.WriteFile(filepath.Join(dir, "reel"), []byte("program"), 0o700))
	must(t, local.Describe(dir, builds.Build{Commit: "abc"}))
	was, built := running, ownBuild
	t.Cleanup(func() { running, ownBuild = was, built })
	running = func() (string, error) { return filepath.Join(dir, "reel"), nil }
	ownBuild = func() (buildinfo.Build, bool) { return buildinfo.Build{Commit: "abc1234", At: time.Now()}, true }
	return dir
}

// A build is said to be a release only where "make stable" wrote so beside it; without that the
// number carries a "+".
func TestReelVersion(t *testing.T) {
	dir := installed(t)
	if _, out, _ := reel("version"); out != buildinfo.Version()+"\n" {
		t.Errorf("%q", out)
	}
	must(t, local.DescribeRelease(dir, builds.Release{Version: "0.2.0"}))
	if _, out, _ := reel("version"); out != "0.2.0 (abc1234)\n" {
		t.Errorf("%q", out)
	}
}

// The other line is told the version, and the number of the release as soon as it is written beside
// the program that runs.
func TestAboutSaysTheRelease(t *testing.T) {
	dir := installed(t)
	data := sandbox(t)
	start(t, data, "--no-open")
	about := func() daemon.About {
		t.Helper()
		got, err := daemon.Connect(data).About(context.Background())
		must(t, err)
		return got
	}
	if got := about(); got.Version != buildinfo.Version() || got.Release != "" {
		t.Fatalf("%+v", got)
	}
	must(t, local.DescribeRelease(dir, builds.Release{Version: "0.2.0"}))
	if got := about(); got.Release != "0.2.0" || got.Version != buildinfo.Version() {
		t.Fatalf("%+v", got)
	}
}

// Next says stable's release, and nothing more than the commit of a stable of an earlier build.
func TestWhatNextSaysOfStable(t *testing.T) {
	got := stableOf(daemon.About{Build: "abc1234", Version: root.Version() + "+abc1234", Release: "0.2.0", Address: "a"})
	if !got.Runs || got.Release != "0.2.0" || got.Version != root.Version()+"+abc1234" || got.Build != "abc1234" {
		t.Errorf("%+v", got)
	}
	var old daemon.About
	must(t, json.Unmarshal([]byte(`{"line":"stable","build":"abc1234","address":"a"}`), &old))
	if got := stableOf(old); got.Release != "" || got.Version != "" || got.Build != "abc1234" {
		t.Errorf("%+v", got)
	}
}
