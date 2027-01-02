package builds_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/builds"
	"github.com/fapost-reel/reel/domain/release"
)

func at(day int) time.Time { return time.Date(2026, 12, day, 0, 0, 0, 0, time.UTC) }

func checked(commit string, day int) builds.Build {
	return builds.Build{Commit: commit, At: at(day), GitHub: builds.Passed, Mac: builds.Passed}
}

func released(commit string, day int, version string) builds.Build {
	b := checked(commit, day)
	b.Release = &builds.Release{Version: version}
	return b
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
		b := builds.Build{Commit: "ccc", At: at(3), GitHub: c.github, Mac: c.mac, Release: &builds.Release{Version: "0.2.0"}}
		missing := builds.Missing(b)
		if len(missing) != 1 || !strings.Contains(missing[0], c.missing) {
			t.Errorf("%s: %q", name, missing)
		}
		if _, err := builds.MaySwitch(state, []builds.Build{checked("bbb", 2), b}, "ccc"); err == nil || !strings.Contains(err.Error(), c.missing) {
			t.Errorf("%s: %v", name, err)
		}
	}
	list := []builds.Build{checked("bbb", 2), released("ccc", 3, "0.2.0")}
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

// Stable takes a release alone, whether it is checked or not.
func TestOnlyAReleaseMayBeSwitchedTo(t *testing.T) {
	list := []builds.Build{released("bbb", 2, "0.1.0"), checked("ccc", 3)}
	if _, err := builds.MaySwitch(state, list, "ccc"); err == nil || !strings.Contains(err.Error(), "not a release") {
		t.Error(err)
	}
	for _, current := range []builds.Build{released("bbb", 2, "0.1.0"), checked("bbb", 2)} {
		if b, ok := builds.Offer(state, []builds.Build{current, checked("ccc", 3)}); ok {
			t.Error("offered", b.Commit)
		}
	}
}

// The release with the highest number past the current one is offered, whatever the times of the
// commits and whatever builds of main came after it.
func TestTheHighestNewerReleaseIsOffered(t *testing.T) {
	list := []builds.Build{released("aaa", 1, "0.8.0"), released("bbb", 5, "0.9.0")}
	if b, ok := builds.Offer(state, list); ok {
		t.Error("offered", b.Commit)
	}
	unchecked := released("ddd", 3, "0.10.0")
	unchecked.GitHub = builds.Unknown
	list = append(list, released("ccc", 4, "0.9.1"), unchecked, checked("eee", 9))
	if b, ok := builds.Offer(state, list); !ok || b.Commit != "ddd" {
		t.Error(b.Commit, ok)
	}
	if _, err := builds.MaySwitch(state, list, "aaa"); err == nil || !strings.Contains(err.Error(), "not newer") {
		t.Error(err)
	}
	if b, err := builds.MaySwitch(state, list, "ccc"); err != nil || b.Commit != "ccc" {
		t.Error(b, err)
	}
}

// Where the current build carries no number, a release is newer by the time of its commit; and it is
// offered again after going back to such a build.
func TestPastABuildWithNoNumber(t *testing.T) {
	list := []builds.Build{released("old", 1, "0.3.0"), checked("bbb", 2), checked("eee", 9)}
	if b, ok := builds.Offer(state, list); ok {
		t.Error("offered", b.Commit)
	}
	if _, err := builds.MaySwitch(state, list, "old"); err == nil {
		t.Error("an older release may be switched to")
	}
	list = append(list, released("new", 3, "0.1.0"), released("two", 4, "0.2.0"))
	if b, ok := builds.Offer(state, list); !ok || b.Commit != "two" {
		t.Error(b.Commit, ok)
	}
	gone := builds.State{Current: "two", Previous: "bbb"}
	back, err := gone.Try("bbb", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := builds.GoBack(gone, 0); err != nil {
		t.Error("there is no way back to a build with no number", err)
	}
	if b, ok := builds.Offer(back.Confirm("", 0, ""), list); !ok || b.Commit != "two" {
		t.Error("not offered again", b.Commit, ok)
	}
}

// The release that is offered stays, however many builds of main came after it.
func TestTheOfferedReleaseIsKept(t *testing.T) {
	list := []builds.Build{released("bbb", 1, "0.1.0"), released("rel", 2, "0.2.0")}
	for i, commit := range []string{"ccc", "ddd", "eee", "fff"} {
		list = append(list, checked(commit, i+3))
	}
	if got := builds.Kept(state, list); !slices.Contains(got, "rel") {
		t.Error(got)
	}
}

// What the page says of a build of main that stable does not take, and of what a release brings.
func TestWhatIsSaidOfTheBuilds(t *testing.T) {
	list := []builds.Build{released("bbb", 2, "0.1.0"), released("ccc", 3, "0.2.0")}
	if b, ok := builds.Unreleased(state, list); ok {
		t.Error(b.Commit)
	}
	list = append(list, checked("ddd", 4))
	if b, ok := builds.Unreleased(state, list); !ok || b.Commit != "ddd" {
		t.Error(b.Commit, ok)
	}
	// A release made after it is the newest build of main.
	if b, ok := builds.Unreleased(state, append(list, released("eee", 5, "0.3.0"))); ok {
		t.Error(b.Commit)
	}
	if b, ok := builds.Unreleased(state, []builds.Build{checked("old", 1), released("bbb", 2, "0.1.0")}); ok {
		t.Error("an older build", b.Commit)
	}

	sections := []release.Section{{Version: "0.3.0", Text: "- three"}, {Version: "0.2.0", Text: "- two"}, {Version: "0.1.0", Text: "- one"}}
	offered := released("ccc", 3, "0.3.0")
	offered.Release.News = sections
	if got := builds.News(list[0], offered); !slices.Equal(got, sections[:2]) {
		t.Error(got)
	}
	if got := builds.News(checked("bbb", 2), offered); !slices.Equal(got, sections[:1]) {
		t.Error(got)
	}
	if builds.Number(offered) != "0.3.0" || builds.Number(checked("a", 1)) != "" {
		t.Error("the number of a build")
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
	done := s.Confirm("reel-1.db", 7, "f1")
	if done.Current != "ccc" || done.Previous != "bbb" || done.Trying != nil || done.Back != (builds.Back{Copy: "reel-1.db", Event: 7, Settled: "f1"}) || done.Failed != nil {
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
	if got := back.Confirm("", 3, "f1"); got.Current != "aaa" || got.Previous != "" {
		t.Errorf("%+v", got)
	}
}
