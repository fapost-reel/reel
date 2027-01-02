package local

import (
	"io"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/builds"
)

// What the parent knows of unfit builds and cut off starts is kept, and said of each build that is read. A file that cannot be read
// is told, keeps no build from being read, and is written anew.
func TestTheUnfitBuildsAreKept(t *testing.T) {
	f := Folder{Data: t.TempDir()}
	dir := f.Dir("abc")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := Describe(dir, builds.Build{Commit: "abc"}); err != nil {
		t.Fatal(err)
	}
	for want := 1; want <= 2; want++ {
		if n, err := f.Cut("abc"); n != want || err != nil {
			t.Fatal(n, err)
		}
	}
	for _, why := range []string{"first", "it broke"} {
		if err := f.Mark(builds.Unfit{Commit: "abc", Why: why, At: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	list, err := f.Unfit()
	b, readErr := f.Read("abc")
	if err != nil || readErr != nil || len(list) != 1 || b.Unfit != "it broke" {
		t.Fatal(list, err, b.Unfit, readErr)
	}
	if err := f.Clear("abc"); err != nil {
		t.Fatal(err)
	}
	if n, err := f.Cut("abc"); n != 1 || err != nil {
		t.Error("cuts are not cleared", n, err)
	}
	if err := os.WriteFile(filepath.Join(f.Data, fallenName), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Unfit(); err == nil {
		t.Error("an unreadable file is not said")
	}
	if b, err := f.Read("abc"); err != nil || b.Unfit != "" {
		t.Error(b, err)
	}
	if err := f.Mark(builds.Unfit{Commit: "abc", Why: "again"}); err != nil {
		t.Fatal(err)
	}
	if list, err := f.Unfit(); err != nil || len(list) != 1 {
		t.Error(list, err)
	}
}

// Why a build ended is told by its own words, a fatal error of Go too, and never with a link that lets a browser in.
func TestWhyABuildEndedHasNoLink(t *testing.T) {
	for said, want := range map[string]string{
		"fatal error: concurrent map writes\ngoroutine 1\n":                    "fatal error: concurrent map writes",
		"it broke\nOpen http://reel.localhost:4747/enter?code=SECRET\n":        "it broke",
		"reel: no page at http://reel.localhost:4747/enter?code=SECRET\nbye\n": "bye",
	} {
		o := &output{}
		if _, err := io.WriteString(o.tee(nil), said); err != nil {
			t.Fatal(err)
		}
		if got := o.reason(); got != want {
			t.Errorf("%s: %q", strconv.Quote(said), got)
		}
	}
}
