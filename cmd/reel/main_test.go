package main

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/daemon"
	"github.com/fapost-reel/reel/adapters/store/sqlite"
)

func TestUsage(t *testing.T) {
	sandbox(t)
	for name, c := range map[string]struct {
		args []string
		code int
	}{
		"nothing":             {nil, 2},
		"an unknown command":  {[]string{"start"}, 2},
		"the old open":        {[]string{"open"}, 2},
		"the old project add": {[]string{"project", "add", "."}, 2},
		"an unknown flag":     {[]string{"serve", "--prot", "1"}, 2},
		"a port that is none": {[]string{"serve", "--port", "70000"}, 2},
		"a word too many":     {[]string{"serve", "now"}, 2},
		"help":                {[]string{"help"}, 0},
		"help of a command":   {[]string{"serve", "-h"}, 0},
		"version":             {[]string{"version"}, 0},
	} {
		if code, _, stderr := reel(c.args...); code != c.code {
			t.Errorf("%s: exit %d, want %d: %s", name, code, c.code, stderr)
		}
	}
	_, stdout, _ := reel("help")
	if !strings.Contains(stdout, "reel serve") || !strings.Contains(stdout, "--no-open") || strings.Contains(stdout, "reel open") || strings.Contains(stdout, "project add") {
		t.Errorf("help says %q", stdout)
	}
	for _, old := range [][]string{{"open"}, {"project", "add", "."}} {
		if _, _, stderr := reel(old...); !strings.Contains(stderr, "unknown command") {
			t.Errorf("%v: %q", old, stderr)
		}
	}
}

// The database is opened only under the lock: a serve that does not get it makes none, and says
// that the daemon that holds it does not answer.
func TestTheDatabaseWaitsForTheLock(t *testing.T) {
	data := sandbox(t)
	ctx, cancel := context.WithCancel(context.Background())
	held, done := make(chan struct{}), make(chan error, 1)
	// A daemon that holds the lock and has no database, and never comes to serve.
	go func() {
		done <- daemon.Serve(ctx, daemon.Options{Dir: data,
			Build: func(ctx context.Context, _ string) (http.Handler, func() error, error) {
				close(held)
				<-ctx.Done()
				return nil, nil, ctx.Err()
			}})
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	select {
	case <-held:
	case err := <-done:
		done <- err
		t.Fatal(err)
	}
	before := startsWithin
	startsWithin = 200 * time.Millisecond
	t.Cleanup(func() { startsWithin = before })
	if code, _, stderr := reel("serve", "--data", data, "--port", "0", "--assets", page(t)); code != 1 || !strings.Contains(stderr, "does not answer") {
		t.Errorf("serve beside it: %d %q", code, stderr)
	}
	if _, err := os.Stat(filepath.Join(data, sqlite.File)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the database was opened without the lock: %v", err)
	}
}

// AC-10: one command starts Reel and opens its page, and given again it opens the page of the
// daemon that runs and starts no other.
func TestServeAgainOpensThePage(t *testing.T) {
	data := sandbox(t)
	o := browsers(t)
	s := start(t, data)
	first := o.wait(t, 1)[0]
	enter(t, first)

	code, stdout, stderr := reel("serve", "--data", data)
	links := o.all()
	if code != 0 || len(links) != 2 || !strings.Contains(stdout, "already runs") || strings.Contains(stdout+stderr, "code=") {
		t.Fatalf("serve again: %d %q %q %d", code, stdout, stderr, len(links))
	}
	// The link is the running daemon's own: it lets in there.
	client, origin := enter(t, links[1])
	if origin != first[:strings.Index(first, "/enter")] {
		t.Errorf("the second link leads to %s", origin)
	}
	res, err := client.Get(origin + "/")
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Errorf("the page answers %d", res.StatusCode)
	}

	code, stdout, stderr = reel("serve", "--data", data, "--no-open")
	if code != 0 || len(o.all()) != 2 || !strings.Contains(stdout, "already runs") {
		t.Errorf("serve --no-open again: %d %q %q %d", code, stdout, stderr, len(o.all()))
	}

	// Without a browser the person gets the link in their own terminal.
	o.mu.Lock()
	o.fail = errors.New("no browser here")
	o.mu.Unlock()
	code, stdout, stderr = reel("serve", "--data", data)
	if code != 1 || !strings.Contains(stderr, "no browser here") || strings.Count(stdout+stderr, "code=") != 1 || !strings.Contains(stdout, o.all()[2]) {
		t.Errorf("serve again without a browser: %d %q %q", code, stdout, stderr)
	}
	s.stop()

	// The first one serves on when the browser cannot be started.
	s = start(t, data)
	link := o.wait(t, 4)[3]
	for deadline := time.Now().Add(5 * time.Second); !strings.Contains(s.out.String(), link); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("serve said %q", s.out.String())
		}
	}
	enter(t, link)
}

// A daemon that is only just starting holds the lock and has no socket yet: it is waited for.
func TestServeWaitsForADaemonThatStarts(t *testing.T) {
	data := sandbox(t)
	o := browsers(t)
	ctx, cancel := context.WithCancel(context.Background())
	held, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		done <- daemon.Serve(ctx, daemon.Options{Dir: data,
			Build: func(context.Context, string) (http.Handler, func() error, error) {
				close(held)
				<-release
				return http.NotFoundHandler(), nil, nil
			}})
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	<-held
	time.AfterFunc(300*time.Millisecond, func() { close(release) })
	code, stdout, stderr := reel("serve", "--data", data)
	if code != 0 || len(o.all()) != 1 || !strings.Contains(stdout, "already runs") {
		t.Errorf("%d %q %q %d", code, stdout, stderr, len(o.all()))
	}
}

// The link lets in whoever has it: it goes to the browser on standard input and into no argument,
// output or log.
func TestTheLinkIsNoArgument(t *testing.T) {
	const link = "http://reel.localhost:4747/enter?code=ONCE"
	c := browserCommand(link)
	if strings.Contains(strings.Join(c.Args, " "), "ONCE") {
		t.Errorf("the arguments are %q", c.Args)
	}
	script, err := io.ReadAll(c.Stdin)
	if err != nil || string(script) != `open location "`+link+`"` {
		t.Errorf("the script is %q, %v", script, err)
	}

	data := sandbox(t)
	o := browsers(t)
	s := start(t, data)
	o.wait(t, 1)
	_, stdout, stderr := reel("serve", "--data", data)
	o.wait(t, 2)
	s.stop()
	if said := s.out.String() + s.errs.String() + stdout + stderr; strings.Contains(said, "code=") || strings.Contains(said, "/enter") {
		t.Errorf("the link is in %q", said)
	}
}

type oneFolder string

func (f oneFolder) Choose(context.Context) (string, error) { return string(f), nil }

// The window the program is wired with is the one the page's button asks.
func TestThePageAsksTheProgramsWindow(t *testing.T) {
	before := folders
	t.Cleanup(func() { folders = before })
	folders = oneFolder("/chosen/")
	data := sandbox(t)
	start(t, data, "--no-open")
	v := visit(t, data)
	req, err := http.NewRequest(http.MethodPost, v.origin+"/projects/folder", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", v.origin)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-CSRF-TOKEN", v.get("/").token)
	res, err := v.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	said, err := io.ReadAll(res.Body)
	if err != nil || !strings.Contains(strings.ReplaceAll(string(said), `\/`, "/"), `"path":"/chosen/"`) {
		t.Errorf("%d %s %v", res.StatusCode, said, err)
	}
}
