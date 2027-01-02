package builds_test

import (
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/builds"
)

// A first fall is answered at once; the next ones wait longer each time, up to an hour, until a build has lived for an hour.
func TestFallsAreCountedUntilABuildLivesLong(t *testing.T) {
	var f builds.Falls
	if !f.Fell(time.Second) || f.Fell(time.Second) {
		t.Fatal("the first fall alone is tried again at once")
	}
	for _, want := range []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour, time.Hour} {
		if got := f.Pause(); got != want {
			t.Fatal(got, want)
		}
		// The pause itself is no life of a build.
		if f.Fell(time.Second) {
			t.Fatal("a pause reset the count")
		}
	}
	if !f.Fell(time.Hour) || f.Pause() != time.Minute {
		t.Error("an hour of life does not begin anew")
	}
}

// The way back by itself is only from a build of main, to one that is there and not unfit, where the records did not change.
func TestWhereAFallenBuildGoesBack(t *testing.T) {
	now := builds.State{Current: "bbb", Previous: "aaa"}
	current, previous := ofMain("bbb", 3, "aaa"), ofMain("aaa", 2, "000")
	list := []builds.Build{previous, current}
	if commit, ok := builds.FallBack(now, current, list); !ok || commit != "aaa" {
		t.Fatal(commit, ok)
	}
	unfit := previous
	unfit.Unfit = "it broke"
	migrated, switching := now, now
	migrated.Back.Copy, switching.Trying = "reel-copy.db", &builds.Trying{Commit: "ccc"}
	for name, c := range map[string]struct {
		s       builds.State
		current builds.Build
		list    []builds.Build
	}{
		"a release":       {now, released("bbb", 3, "0.2.0"), list},
		"previous unfit":  {now, current, []builds.Build{unfit, current}},
		"previous gone":   {now, current, []builds.Build{current}},
		"after migration": {migrated, current, list},
		"a switch":        {switching, current, list},
		"nothing before":  {builds.State{Current: "bbb"}, current, list},
	} {
		if commit, ok := builds.FallBack(c.s, c.current, c.list); ok {
			t.Errorf("%s: goes back to %s", name, commit)
		}
	}
}

// An unfit build of main is offered where there is no fit one, and a person may still take it.
func TestAnUnfitBuildIsOfferedLast(t *testing.T) {
	old, new := ofMain("ccc", 3, "bbb"), ofMain("ddd", 4, "bbb")
	new.Unfit = "it broke"
	list := []builds.Build{checked("bbb", 2), old, new}
	if b, ok := builds.OfferMain(state, list); !ok || b.Commit != "ccc" {
		t.Error(b, ok)
	}
	if b, ok := builds.OfferMain(state, []builds.Build{checked("bbb", 2), new}); !ok || b.Commit != "ddd" {
		t.Error(b, ok)
	}
	if _, err := builds.MayMoveToMain(state, list, "ddd"); err != nil {
		t.Error(err)
	}
}
