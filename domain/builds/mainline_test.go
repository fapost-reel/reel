package builds_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/builds"
)

// ofMain is a build that "make main" made while holds ran.
func ofMain(commit string, day int, holds string) builds.Build {
	return builds.Build{Commit: commit, At: at(day), GitHub: builds.Passed, Mac: builds.Unknown, Main: &builds.Main{Holds: holds}}
}

// A build of main is taken by the press that says so and by no other, and only after the build it was made to follow.
func TestABuildOfMainIsTakenByItsOwnPressAlone(t *testing.T) {
	red, broken := ofMain("red", 5, "bbb"), ofMain("mac", 5, "bbb")
	red.GitHub, broken.Mac = builds.Unknown, builds.Failed
	list := []builds.Build{released("bbb", 2, "0.1.0"), ofMain("ccc", 3, "bbb"), ofMain("other", 4, "aaa"), checked("next", 6), released("rel", 7, "0.2.0"), red, broken}
	if _, err := builds.MaySwitch(state, list, "ccc"); err == nil || !strings.Contains(err.Error(), "not a release") {
		t.Error("taken as a release:", err)
	}
	if b, err := builds.MayMoveToMain(state, list, "ccc"); err != nil || b.Commit != "ccc" {
		t.Error(b, err)
	}
	for commit, why := range map[string]string{"other": "another build", "next": "another build", "rel": "another build", "bbb": "another build",
		"gone": "no such build", "red": "GitHub", "mac": "this Mac failed"} {
		if _, err := builds.MayMoveToMain(state, list, commit); err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("%s: %v", commit, err)
		}
	}
	busy := state
	busy.Trying = &builds.Trying{Commit: "ccc"}
	if _, err := builds.MayMoveToMain(busy, list, "ccc"); err == nil || !strings.Contains(err.Error(), "under way") {
		t.Error(err)
	}
}

func TestTheNewestBuildOfMainIsOfferedAndKept(t *testing.T) {
	list := []builds.Build{released("bbb", 1, "0.1.0"), ofMain("old", 2, "bbb"), ofMain("new", 3, "bbb"), ofMain("other", 9, "aaa")}
	if b, ok := builds.OfferMain(state, list); !ok || b.Commit != "new" {
		t.Error(b.Commit, ok)
	}
	if b, ok := builds.Unreleased(state, list); ok {
		t.Error("said to run in next alone:", b.Commit)
	}
	for day := 10; day < 16; day++ {
		list = append(list, checked("n"+string(rune('a'+day)), day))
	}
	if kept := builds.Kept(state, list); !slices.Contains(kept, "new") {
		t.Error(kept)
	}
	if b, ok := builds.OfferMain(state, list[:1]); ok {
		t.Error("offered", b.Commit)
	}
}

// Releases are hidden only from a Mac that runs main: one whose build of main did not start is still offered the next release.
func TestReleasesAreOfferedUntilMainRuns(t *testing.T) {
	release, main := []builds.Build{released("bbb", 2, "0.1.0")}, []builds.Build{ofMain("bbb", 2, "aaa")}
	for name, c := range map[string]struct {
		chosen bool
		list   []builds.Build
		on     bool
	}{
		"main runs": {true, main, true}, "main did not start": {true, release, false}, "no choice": {false, main, false},
		"the build is not there": {true, nil, false},
	} {
		if on := builds.OnMain(c.chosen, state, c.list); on != c.on {
			t.Errorf("%s: %v", name, on)
		}
	}
	// The way back: a release made after the build that runs, and no earlier one.
	list := append(main, released("old", 1, "0.9.0"))
	if b, ok := builds.Offer(state, list); ok {
		t.Error("offered", b.Commit)
	}
	if b, ok := builds.Offer(state, append(list, released("new", 3, "0.10.0"))); !ok || b.Commit != "new" {
		t.Error(b.Commit, ok)
	}
}
