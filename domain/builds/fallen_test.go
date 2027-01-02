package builds_test

import (
	"strings"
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

// The way back by itself is only from a build of main, to one that is there and not unfit.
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
	// A migration is no reason against it: ReturnsByItself is asked besides.
	if commit, ok := builds.FallBack(migrated, current, list); !ok || commit != "aaa" {
		t.Error("after migration", commit, ok)
	}
	for name, c := range map[string]struct {
		s       builds.State
		current builds.Build
		list    []builds.Build
	}{
		"a release":      {now, released("bbb", 3, "0.2.0"), list},
		"previous unfit": {now, current, []builds.Build{unfit, current}},
		"previous gone":  {now, current, []builds.Build{current}},
		"a switch":       {switching, current, list},
		"nothing before": {builds.State{Current: "bbb"}, current, list},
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

// A copy is put back with nobody asked only where nothing was done since, and that is known.
func TestWhenACopyIsPutBackByItself(t *testing.T) {
	migrated := builds.State{Back: builds.Back{Copy: "reel-1.db", Event: 7, Settled: "f1"}}
	unknown := migrated
	unknown.Back.Settled = ""
	for name, c := range map[string]struct {
		s       builds.State
		last    int64
		settled string
		says    string
	}{
		"nothing done":   {migrated, 7, "f1", ""},
		"no copy":        {builds.State{}, 100, "anything", ""},
		"an event":       {migrated, 8, "f1", "has worked since"},
		"changed":        {migrated, 7, "f2", "changed since"},
		"not known then": {unknown, 7, "f1", "not known"},
		"not known now":  {unknown, 7, "", "not known"},
		"not read now":   {migrated, 7, "", "changed since"},
	} {
		err := c.s.ReturnsByItself(c.last, c.settled)
		if c.says == "" && err != nil || c.says != "" && (err == nil || !strings.Contains(err.Error(), c.says)) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
