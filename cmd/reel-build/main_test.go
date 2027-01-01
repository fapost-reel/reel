package main

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/adapters/builds/local"
	"github.com/fapost-reel/reel/adapters/forge/github"
	"github.com/fapost-reel/reel/domain/builds"
)

const sha = "1111111111111111111111111111111111111111"

// world answers for git, make and, by its server, GitHub.
type world struct {
	github string
	ghFail error
	mac    error
	broken error
	// tests, where given, is what "make mac" does in place of answering mac.
	tests func(out io.Writer) error
	ran   []string
}

func (w *world) run(_ context.Context, dir string, out io.Writer, name string, args ...string) ([]byte, error) {
	what := filepath.Base(name) + " " + args[0]
	w.ran = append(w.ran, what)
	switch what {
	case "git show":
		return []byte(sha + " 2026-12-25T15:40:00+02:00\n"), nil
	case "git remote":
		return []byte(githubs + "\n"), nil
	case "git config":
		return []byte(namedLogin + "\n"), nil
	case "make build":
		if w.broken != nil {
			return nil, w.broken
		}
		if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o700); err != nil {
			return nil, err
		}
		return nil, os.WriteFile(filepath.Join(dir, "bin", "reel"), []byte("program"), 0o700)
	case "make -n":
		return []byte("scripts/in-turn go test ./cmd/reel/ \\\n\t./adapters/project/git/ ./internal/turn/ && \\\n"), nil
	case "make mac":
		if w.tests != nil {
			return nil, w.tests(out)
		}
		return nil, w.mac
	}
	return nil, nil
}

// forge asks a server of the test, which answers as the world says then.
func (w *world) forge(t *testing.T) *github.Forge {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, _ *http.Request) {
		if w.ghFail != nil {
			out.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		io.WriteString(out, cmp.Or(w.github, "{}"))
	}))
	t.Cleanup(server.Close)
	program, _ := fakeGH(t, bothAccounts)
	return &github.Forge{BaseURL: server.URL, GH: program}
}

func green(status, conclusion string) string {
	return `{"check_runs":[{"id":1,"name":"checks","head_sha":"` + sha + `","status":"` + status + `","conclusion":"` + conclusion + `"}]}`
}

func place(t *testing.T, w *world, data, kind string) error {
	t.Helper()
	return run(context.Background(), []string{kind, "--data", data}, maker{repo: "/repo", run: w.run, out: io.Discard, forge: w.forge(t)})
}

// Passed only where GitHub said so of exactly this commit; next runs no tests of the Mac, and what
// "make stable" found of them stays. What could not be asked is unknown, and running again asks only
// what is missing.
func TestWhatABuildHasPassed(t *testing.T) {
	data := t.TempDir()
	folder := local.Folder{Data: data}
	read := func() builds.Build {
		b, err := folder.Read(sha)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	var said bytes.Buffer
	next := func(w *world) {
		t.Helper()
		said.Reset()
		if err := run(context.Background(), []string{"next", "--data", data}, maker{repo: "/repo", run: w.run, out: &said, forge: w.forge(t)}); err != nil {
			t.Fatal(err)
		}
		if slices.Contains(w.ran, "make mac") || slices.Contains(w.ran, "make -n") {
			t.Errorf("next tested: %q", w.ran)
		}
	}
	w := &world{ghFail: errors.New("signed out")}
	next(w)
	if b := read(); b.GitHub != builds.Unknown || b.Mac != builds.Unknown || !slices.Contains(w.ran, "make build") {
		t.Fatalf("%+v %q", b, w.ran)
	}
	if !strings.Contains(said.String(), "were not run") || !strings.Contains(said.String(), "make stable") || strings.Contains(said.String(), "tests on this Mac is not known") {
		t.Error(said.String())
	}
	for _, answer := range []string{green("in_progress", ""), `{"check_runs":[]}`, strings.Replace(green("completed", "success"), sha, "2222", 1)} {
		w = &world{github: answer}
		next(w)
		if b := read(); b.GitHub != builds.Unknown {
			t.Errorf("%s: %s", answer, b.GitHub)
		}
		if slices.Contains(w.ran, "make build") {
			t.Errorf("done again: %q", w.ran)
		}
	}
	next(&world{github: green("completed", "success")})
	for _, result := range []builds.Check{builds.Passed, builds.Failed} {
		b := read()
		b.Mac = result
		if err := local.Describe(folder.Dir(sha), b); err != nil {
			t.Fatal(err)
		}
		next(&world{})
		if b := read(); b.Mac != result || b.GitHub != builds.Passed {
			t.Errorf("%s: %+v", result, b)
		}
	}
}

func TestABuildThatCannotBeMadeLeavesNothing(t *testing.T) {
	data := t.TempDir()
	if err := place(t, &world{broken: errors.New("no")}, data, "next"); err == nil {
		t.Fatal("it was placed")
	}
	if entries, err := os.ReadDir(local.Folder{Data: data}.Builds()); err != nil || len(entries) != 0 {
		t.Error(entries, err)
	}
}

// The first build becomes the current one, only once it has passed, and what it did pass is not
// asked again; from then on the button on the page switches.
func TestStableIsMadeOnce(t *testing.T) {
	o := newOrigin(t)
	release := o.release("0.1.0")
	data := t.TempDir()
	folder := local.Folder{Data: data}
	o.github = "failure"
	if err := o.make(data, "stable"); err == nil || !strings.Contains(err.Error(), "make stable") {
		t.Fatal("an unchecked build is stable:", err)
	}
	if _, ok, err := folder.Load(); ok || err != nil {
		t.Fatal(ok, err)
	}
	if b, err := folder.Read(release); err != nil || b.Mac != builds.Passed || b.GitHub != builds.Failed || builds.Number(b) != "0.1.0" {
		t.Fatalf("%+v %v", b, err)
	}
	o.github, o.ran = "success", nil
	if err := o.make(data, "stable"); err != nil {
		t.Fatal(err)
	}
	if s, ok, err := folder.Load(); !ok || err != nil || s.Current != release {
		t.Fatal(s, ok, err)
	}
	if o.did("make build") || o.did("make mac") {
		t.Errorf("done again: %q", o.ran)
	}
	o.ran = nil
	if err := o.make(data, "stable"); err != nil || o.did("make build") || !strings.Contains(o.said.String(), "0.1.0 is stable already") {
		t.Error(err, o.ran, o.said.String())
	}
}

// The tests take minutes: what is tested is said at once, and now and then what is waited for and for
// how long.
func TestTheTestsSayHowFarTheyAre(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := &world{tests: func(out io.Writer) error {
			fmt.Fprint(out, "ok  \tgithub.com/fapost-reel/reel/cmd/")
			time.Sleep(35 * time.Second)
			fmt.Fprint(out, "reel\t35.0s\n")
			time.Sleep(30 * time.Second)
			fmt.Fprint(out, "FAIL\tgithub.com/fapost-reel/reel/adapters/project/git\t30.0s\nFAIL")
			return errors.New("exit status 1")
		}}
		var out bytes.Buffer
		if (maker{run: w.run, out: &out}).tested(context.Background(), t.TempDir()) {
			t.Error("tests that failed passed")
		}
		want := `Testing on this Mac, which takes several minutes: ./cmd/reel/ ./adapters/project/git/ ./internal/turn/
still testing after 30s: ./cmd/reel/ (0 of 3 done)
ok  	github.com/fapost-reel/reel/cmd/reel	35.0s
still testing after 1m0s: ./adapters/project/git/ (1 of 3 done)
FAIL	github.com/fapost-reel/reel/adapters/project/git	30.0s
FAIL
The tests of this Mac failed after 1m5s
`
		if out.String() != want {
			t.Errorf("said:\n%s\nwant:\n%s", out.String(), want)
		}
	})
}
