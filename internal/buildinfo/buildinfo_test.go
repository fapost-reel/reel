package buildinfo

import (
	"os"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel"
	"github.com/fapost-reel/reel/domain/release"
)

// A build says its number with a "+": it does not promise to be that release.
func TestVersion(t *testing.T) {
	number := reel.Version()
	for want, got := range map[string]string{
		number + "+abc1234":         Build{Commit: "abc1234"}.Version(),
		number + "+abc1234.changed": Build{Commit: "abc1234", Changed: true}.Version(),
		number + "+unknown":         Build{}.Version(),
	} {
		if got != want {
			t.Errorf("%q, not %q", got, want)
		}
	}
	if got := Version(); !strings.HasPrefix(got, number+"+") {
		t.Errorf("Version() = %q", got)
	}
}

// What the next tag would release is a number, and one that has its notes.
func TestTheNumberInTheRepository(t *testing.T) {
	number := reel.Version()
	if !release.Valid(number) {
		t.Fatalf("VERSION holds %q, not X.Y.Z", number)
	}
	changelog, err := os.ReadFile("../../CHANGELOG.md")
	if err != nil {
		t.Fatal(err)
	}
	if number != "0.0.0" && !slices.ContainsFunc(release.Notes(changelog), func(s release.Section) bool { return s.Version == number }) {
		t.Errorf("CHANGELOG.md says nothing under \"## %s\"", number)
	}
}

func TestBuildOf(t *testing.T) {
	info := &debug.BuildInfo{Settings: []debug.BuildSetting{
		{Key: "vcs.revision", Value: "c0ec2d53c39c1de078a6e9623db3f31fde94adc9"},
		{Key: "vcs.time", Value: "2026-12-25T13:40:00Z"},
		{Key: "vcs.modified", Value: "true"},
	}}
	want := Build{Commit: "c0ec2d5", At: time.Date(2026, 12, 25, 13, 40, 0, 0, time.UTC), Changed: true}
	if got, ok := buildOf(info, true); !ok || got != want {
		t.Errorf("buildOf() = %+v, %v", got, ok)
	}
	for _, none := range []*debug.BuildInfo{nil, {}} {
		if got, ok := buildOf(none, true); ok {
			t.Errorf("buildOf(%v) = %+v", none, got)
		}
	}
}
