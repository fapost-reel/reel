package builds_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/builds"
)

func at(day int) time.Time { return time.Date(2026, 12, day, 0, 0, 0, 0, time.UTC) }

func checked(commit string, day int) builds.Build {
	return builds.Build{Commit: commit, At: at(day), GitHub: builds.Passed, Mac: builds.Passed}
}

var state = builds.State{Version: 1, Current: "bbb", Previous: "aaa"}

// Only a build whose checks both passed may take over; what could not be asked is not passed.
func TestOnlyACheckedBuildMayBeSwitchedTo(t *testing.T) {
	for name, c := range map[string]struct {
		github, mac builds.Check
		missing     string
	}{
		"GitHub unknown":      {builds.Unknown, builds.Passed, "GitHub"},
		"GitHub failed":       {builds.Failed, builds.Passed, "GitHub"},
		"GitHub not recorded": {"", builds.Passed, "GitHub"},
		"the Mac failed":      {builds.Passed, builds.Failed, "Mac"},
		"the Mac not run":     {builds.Passed, "", "Mac"},
	} {
		b := builds.Build{Commit: "ccc", At: at(3), GitHub: c.github, Mac: c.mac}
		missing := builds.Missing(b)
		if len(missing) != 1 || !strings.Contains(missing[0], c.missing) {
			t.Errorf("%s: %q", name, missing)
		}
		if _, err := builds.MaySwitch(state, []builds.Build{checked("bbb", 2), b}, "ccc"); err == nil || !strings.Contains(err.Error(), c.missing) {
			t.Errorf("%s: %v", name, err)
		}
	}
	list := []builds.Build{checked("bbb", 2), checked("ccc", 3)}
	if got := builds.Missing(list[1]); len(got) != 0 {
		t.Error(got)
	}
	if b, err := builds.MaySwitch(state, list, "ccc"); err != nil || b.Commit != "ccc" {
		t.Error(b, err)
	}
	for _, commit := range []string{"bbb", "ddd", ""} {
		if _, err := builds.MaySwitch(state, list, commit); err == nil {
			t.Errorf("%q may be switched to", commit)
		}
	}
	busy := state
	busy.Trying = &builds.Trying{Commit: "ccc"}
	if _, err := builds.MaySwitch(busy, list, "ccc"); err == nil || !strings.Contains(err.Error(), "under way") {
		t.Error(err)
	}
}

// The newest build made of a later commit than the current one is offered, checked or not; an
// older one is not.
func TestTheNewestNewerBuildIsOffered(t *testing.T) {
	list := []builds.Build{checked("aaa", 1), checked("bbb", 2)}
	if b, ok := builds.Offer(state, list); ok {
		t.Error("offered", b.Commit)
	}
	unchecked := builds.Build{Commit: "ddd", At: at(4), GitHub: builds.Unknown, Mac: builds.Passed}
	list = append(list, checked("ccc", 3), unchecked)
	if b, ok := builds.Offer(state, list); !ok || b.Commit != "ddd" {
		t.Error(b.Commit, ok)
	}
}

func TestTheCurrentThePreviousAndTheThreeNewestAreKept(t *testing.T) {
	var list []builds.Build
	for i, commit := range []string{"aaa", "bbb", "old", "ccc", "ddd", "eee", "trying"} {
		list = append(list, checked(commit, i+1))
	}
	s := state
	got := builds.Kept(s, list)
	slices.Sort(got)
	if want := []string{"aaa", "bbb", "ddd", "eee", "trying"}; !slices.Equal(got, want) {
		t.Error(got)
	}
	s.Trying = &builds.Trying{Commit: "old"}
	if got := builds.Kept(s, list); !slices.Contains(got, "old") {
		t.Error("the build that is being tried is not kept", got)
	}
}

// Going back: without migrations an ordinary switch, with them and nothing done since the copy is
// put back, and with work done it is refused.
func TestGoingBack(t *testing.T) {
	plain := state
	plain.Back = builds.Back{Event: 10}
	if back, err := builds.GoBack(plain, 50); err != nil || back {
		t.Error(back, err)
	}
	migrated := state
	migrated.Back = builds.Back{Copy: "reel-1.db", Event: 10}
	if back, err := builds.GoBack(migrated, 10); err != nil || !back {
		t.Error(back, err)
	}
	if _, err := builds.GoBack(migrated, 11); err == nil {
		t.Error("work done since would be lost")
	}
	if _, err := builds.GoBack(builds.State{Current: "bbb"}, 0); err == nil {
		t.Error("there is nothing to go back to")
	}
}

func TestTheStateOfASwitch(t *testing.T) {
	s, err := state.Try("ccc", false)
	if err != nil || s.Trying == nil || s.Trying.Commit != "ccc" || s.Current != "bbb" {
		t.Fatal(s, err)
	}
	if _, err := s.Try("ddd", false); err == nil {
		t.Error("two switches at once")
	}
	done := s.Confirm("reel-1.db", 7)
	if done.Current != "ccc" || done.Previous != "bbb" || done.Trying != nil || done.Back != (builds.Back{Copy: "reel-1.db", Event: 7}) || done.Failed != nil {
		t.Errorf("%+v", done)
	}
	gave := s.GiveUp("it did not answer", at(5))
	if gave.Current != "bbb" || gave.Previous != "aaa" || gave.Trying != nil || gave.Failed == nil || gave.Failed.Commit != "ccc" ||
		gave.Failed.Why != "it did not answer" {
		t.Errorf("%+v", gave)
	}
	back, err := state.Try("aaa", true)
	if err != nil {
		t.Fatal(err)
	}
	// Gone back, there is nothing further back: the newer build is offered again instead.
	if got := back.Confirm("", 3); got.Current != "aaa" || got.Previous != "" {
		t.Errorf("%+v", got)
	}
}
