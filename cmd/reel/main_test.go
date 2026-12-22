package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/daemon"
	"github.com/fapost-reel/reel/adapters/store/sqlite"
)

type output struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (o *output) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.b.Write(p)
}

func (o *output) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.b.String()
}

// reel runs one command to its end.
func reel(args ...string) (code int, stdout, stderr string) {
	var out, errs output
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	code = run(ctx, args, &out, &errs)
	return code, out.String(), errs.String()
}

// sandbox keeps the test away from the real data directory: with another home, a forgotten
// --data cannot reach it. It gives a data directory short enough for a unix socket.
func sandbox(t *testing.T) string {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	d, err := os.MkdirTemp("/tmp", "reel")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(d) })
	return filepath.Join(d, "data")
}

// page stands for a built page, so that no Node is needed.
func page(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	manifest := `{"resources/js/app.ts":{"file":"assets/app.js","isEntry":true}}`
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

// serving starts "reel serve" and stops it when the test ends.
func serving(t *testing.T, data string) {
	t.Helper()
	var out, errs output
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	go func() {
		done <- run(ctx, []string{"serve", "--data", data, "--port", "0", "--assets", page(t)}, &out, &errs)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case code := <-done:
			if code != 0 {
				t.Errorf("serve ended with %d: %s", code, errs.String())
			}
		case <-time.After(10 * time.Second):
			t.Error("serve does not stop")
		}
	})
	for deadline := time.Now().Add(10 * time.Second); !strings.Contains(out.String(), "http://reel.localhost:"); {
		select {
		case code := <-done:
			done <- code
			t.Fatalf("serve ended with %d: %s", code, errs.String())
		case <-time.After(5 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			t.Fatalf("serve said nothing: %s", errs.String())
		}
	}
}

func TestUsage(t *testing.T) {
	sandbox(t)
	for name, c := range map[string]struct {
		args []string
		code int
	}{
		"nothing":                   {nil, 2},
		"an unknown command":        {[]string{"start"}, 2},
		"an unknown flag":           {[]string{"serve", "--prot", "1"}, 2},
		"a port that is none":       {[]string{"serve", "--port", "70000"}, 2},
		"a word too many":           {[]string{"open", "now"}, 2},
		"a project without a path":  {[]string{"project", "add"}, 2},
		"an unknown project action": {[]string{"project", "remove", "x"}, 2},
		"help":                      {[]string{"help"}, 0},
		"help of a command":         {[]string{"serve", "-h"}, 0},
		"version":                   {[]string{"version"}, 0},
	} {
		if code, _, stderr := reel(c.args...); code != c.code {
			t.Errorf("%s: exit %d, want %d: %s", name, code, c.code, stderr)
		}
	}
	if _, stdout, _ := reel("help"); !strings.Contains(stdout, "project add") {
		t.Errorf("help says %q", stdout)
	}
}

func TestProjectsAreAdded(t *testing.T) {
	data := sandbox(t)
	if code, _, stderr := reel("project", "add", t.TempDir(), "--data", data); code != 1 || !strings.Contains(stderr, "reel serve") {
		t.Errorf("without a daemon: %d %q", code, stderr)
	}
	serving(t, data)

	work := t.TempDir()
	repo := func(name string) string {
		if err := os.MkdirAll(filepath.Join(work, name, ".git"), 0o700); err != nil {
			t.Fatal(err)
		}
		return filepath.Join(work, name)
	}
	first, second := repo("first"), repo("second")
	if err := os.Symlink(first, filepath.Join(work, "link")); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(work, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(work)

	// The flag is read on either side of the path, so that it cannot silently be lost.
	if code, stdout, stderr := reel("project", "add", "first/../first/", "--data", data); code != 0 || !strings.Contains(stdout, first) {
		t.Errorf("a relative path: %d %q %q", code, stdout, stderr)
	}
	if code, _, stderr := reel("project", "add", "--data", data, second); code != 0 {
		t.Errorf("the flag first: %d %q", code, stderr)
	}
	for path, why := range map[string]string{
		first:                     "already",
		filepath.Join("link"):     "already",
		work:                      "git repository",
		file:                      "not a directory",
		filepath.Join(work, "no"): "not a directory",
	} {
		code, _, stderr := reel("project", "add", path, "--data", data)
		if code != 1 || !strings.Contains(stderr, why) || strings.Contains(stderr, "constraint") {
			t.Errorf("%s: %d %q, want %q", path, code, stderr, why)
		}
	}
}

// The database is opened only under the lock: a serve that does not get it makes none.
func TestTheDatabaseWaitsForTheLock(t *testing.T) {
	data := sandbox(t)
	ctx, cancel := context.WithCancel(context.Background())
	ready, done := make(chan string, 1), make(chan error, 1)
	// A daemon that holds the lock and has no database.
	go func() {
		done <- daemon.Serve(ctx, daemon.Options{Dir: data, Ready: func(origin string) { ready <- origin },
			Build: func(context.Context, string) (http.Handler, func() error, error) {
				return http.NotFoundHandler(), nil, nil
			}})
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	select {
	case <-ready:
	case err := <-done:
		done <- err
		t.Fatal(err)
	}
	if code, _, stderr := reel("serve", "--data", data, "--port", "0", "--assets", page(t)); code != 1 || !strings.Contains(stderr, "already runs") {
		t.Errorf("serve beside it: %d %q", code, stderr)
	}
	if _, err := os.Stat(filepath.Join(data, sqlite.File)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the database was opened without the lock: %v", err)
	}
}

func TestOneServeAndOpen(t *testing.T) {
	data := sandbox(t)
	before := browser
	t.Cleanup(func() { browser = before })
	var opened []string
	var fail error
	browser = func(link string) error { opened = append(opened, link); return fail }

	if code, _, stderr := reel("open", "--data", data); code != 1 || !strings.Contains(stderr, "reel serve") || len(opened) != 0 {
		t.Errorf("open without a daemon: %d %q %q", code, stderr, opened)
	}
	serving(t, data)
	if code, _, stderr := reel("serve", "--data", data, "--port", "0"); code != 1 || !strings.Contains(stderr, "already runs") {
		t.Errorf("a second serve: %d %q", code, stderr)
	}

	code, stdout, stderr := reel("open", "--data", data)
	if code != 0 || len(opened) != 1 || strings.Contains(stdout+stderr, "code=") {
		t.Fatalf("open: %d %q %q %q", code, stdout, stderr, opened)
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	link := strings.Replace(opened[0], "reel.localhost", "127.0.0.1", 1)
	req, err := http.NewRequest(http.MethodGet, link, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = strings.TrimPrefix(opened[0][:strings.Index(opened[0], "/enter")], "http://")
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusSeeOther {
		t.Errorf("the link answers %d", res.StatusCode)
	}

	fail = errors.New("no browser here")
	code, stdout, stderr = reel("open", "--data", data)
	if code != 1 || !strings.Contains(stderr, "no browser here") || strings.Count(stdout+stderr, "code=") != 1 || !strings.Contains(stdout, opened[1]) {
		t.Errorf("open without a browser: %d %q %q", code, stdout, stderr)
	}
}

// The link lets in whoever has it, and the arguments of a program are open to the whole machine.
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
}
