package local

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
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

// What a build wrote to stdout is no reason it ended: the terminal and start.log get it all, and why is told from stderr alone.
func TestWhyABuildEndedComesFromStderr(t *testing.T) {
	const served, again = "Reel serves http://reel.localhost:4747", "Run `reel serve` again to open it."
	for stderr, want := range map[string]string{
		"":         "it ended with exit status 1",
		"it broke": "it ended with exit status 1: it broke",
	} {
		log := filepath.Join(t.TempDir(), "start.log")
		var out, errs bytes.Buffer
		script := `[ -z "$1" ] || echo "$1" >&2; echo "$2"; echo "$3"; exit 1`
		c, err := Run(Start{Program: "/bin/sh", Args: []string{"-c", script, "build", stderr, served, again}, Stdout: &out, Stderr: &errs, Log: log})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(c.Kill)
		<-c.Done
		if got := c.Why(); got != want {
			t.Errorf("%q: %q", stderr, got)
		}
		written, err := os.ReadFile(log)
		if err != nil || !strings.Contains(string(written), again) || !strings.Contains(string(written), stderr) ||
			!strings.Contains(out.String(), again) || !strings.Contains(errs.String(), stderr) {
			t.Errorf("%q: %v, log %q, stdout %q, stderr %q", stderr, err, written, out.String(), errs.String())
		}
	}
}
