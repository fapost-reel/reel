package release_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/release"
)

// The last release is the greatest number, not the greatest name, whatever stands before it, and
// tags of several prefixes are said, so that nobody picks one of them unasked.
func TestTagsByNumber(t *testing.T) {
	names := func(tags []release.Tag) (out []string) {
		for _, tag := range tags {
			out = append(out, tag.Name)
		}
		return out
	}
	given := []release.Tag{{Name: "v0.9.0"}, {Name: "v0.10.0"}, {Name: "v0.0.0"}, {Name: "v1.0.0-rc1"}, {Name: "v1.2"},
		{Name: "nightly"}, {Name: "v1.2.3.4"}, {Name: "v01.0.0"}, {Name: "v0.2.11"}}
	tags, prefixes := release.Ranked(given)
	if got := names(tags); !slices.Equal(got, []string{"v0.10.0", "v0.9.0", "v0.2.11"}) || !slices.Equal(prefixes, []string{"v"}) {
		t.Errorf("%v of %v", got, prefixes)
	}
	if tags[0].Number != "0.10.0" {
		t.Errorf("%+v", tags[0])
	}
	tags, prefixes = release.Ranked([]release.Tag{{Name: "web-3.0.0"}, {Name: "api-1.2.0"}, {Name: "api-1.10.0"}})
	if got := names(tags); !slices.Equal(got, []string{"web-3.0.0", "api-1.10.0", "api-1.2.0"}) || !slices.Equal(prefixes, []string{"api-", "web-"}) {
		t.Errorf("%v of %v", got, prefixes)
	}
	if tags, prefixes = release.Ranked([]release.Tag{{Name: "2.0.0"}, {Name: "release/10.0.0"}}); tags[0].Number != "10.0.0" || !slices.Equal(prefixes, []string{"", "release/"}) {
		t.Errorf("%v of %q", tags, prefixes)
	}
}

// Every commit of the line is a row, however it came: a merge of either forge, a squash, or a commit
// pushed as it is.
func TestWhatCameIntoTheBranch(t *testing.T) {
	at := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	two := []string{"a", "b"}
	for name, c := range map[string]struct {
		subject, body string
		parents       []string
		want          release.Landed
	}{
		"github merge": {"Merge pull request #122 from fapost-reel/task/attach-and-detach", "Attach Reel in Jig's place\n\nMore.\n", two,
			release.Landed{Title: "Attach Reel in Jig's place", Request: 122, Branch: "task/attach-and-detach"}},
		"github merge titled": {"Take only a release as stable (#126)", "What it does.\n", two,
			release.Landed{Title: "Take only a release as stable", Request: 126}},
		"gitlab merge": {"Merge branch 'task/pay-twice' into 'main'", "Pay once\n\nSee merge request shop/web!41\n", two,
			release.Landed{Title: "Pay once", Request: 41, Branch: "task/pay-twice"}},
		"merge by hand": {"Merge branch 'hotfix'", "# Conflicts:\n#\tgo.mod\n", two,
			release.Landed{Title: "Merge branch 'hotfix'", Branch: "hotfix"}},
		"squash": {"Say which program is missing (#134)", "- one\n- two\n", []string{"a"},
			release.Landed{Title: "Say which program is missing", Request: 134}},
		"gitlab squash": {"Pay once", "See merge request shop/web!42\n", []string{"a"},
			release.Landed{Title: "Pay once", Request: 42}},
		"direct": {"Fix a typo of #7 in the readme", "Body (#9)\n", []string{"a"},
			release.Landed{Title: "Fix a typo of #7 in the readme"}},
		"root":     {"Start", "", nil, release.Landed{Title: "Start"}},
		"no words": {"", "", []string{"a"}, release.Landed{}},
	} {
		sha := strings.Repeat("c", 40)
		c.want.Commit, c.want.At = sha, at
		got := release.Land(release.Commit{SHA: sha, Parents: c.parents, Subject: c.subject, Body: c.body, At: at})
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
}

// The line that says what a release describes is read as Jig reads it.
func TestTheTrailerOfARelease(t *testing.T) {
	for message, want := range map[string]string{
		"Release 1.2.0\n\nRelease-Notes-Through: ABCdef12\n":                                     "abcdef12",
		"Release-Notes-Through:\tabc \r\nRelease-Notes-Through: def\n":                           "abc",
		"Release 1.2.0\n\nWritten as Release-Notes-Through: abc\n  Release-Notes-Through: abc\n": "",
		"Release-Notes-Through: not-a-commit\n":                                                  "",
	} {
		if got := release.Through(message); got != want {
			t.Errorf("%q: %q, want %q", message, got, want)
		}
	}
}
