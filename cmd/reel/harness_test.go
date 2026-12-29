package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/container/docker"
	"github.com/fapost-reel/reel/adapters/desktop/launchd"
)

var (
	// personHome is the home of whoever runs the tests; the tests have another one.
	personHome = os.Getenv("HOME")
	// ownMachine makes what carries runs out as the program does.
	// It sends no message: a test tells nothing to the person at this Mac and asks neither Telegram nor Slack nor a tracker.
	ownMachine = func(made func(string) (*machine, string)) func(string) (*machine, string) {
		return func(data string) (*machine, string) {
			m, why := made(data)
			if m != nil {
				m.telegram, m.desktop, m.keeper, m.channel, m.tracker, m.boardSetup = nil, nil, nil, nil, nil, nil
			}
			return m, why
		}
	}(newMachine)
	// testMachines holds what a test puts in its place, by data directory.
	testMachines sync.Map
	// places bounds the daemons that run at a time: all of them at once are too slow for their
	// deadlines.
	places = make(chan struct{}, min(4, runtime.GOMAXPROCS(0)))
)

// TestMain keeps every test away from the person's own browser, screen and home, and hands each daemon
// the machine its test made. All of that is set once, so that tests can run side by side.
func TestMain(m *testing.M) {
	// As a parent or a build of switch_test.go.
	if as := os.Getenv(playVar); as != "" {
		os.Exit(play(as))
	}
	browser = func(string) error { return errors.New("a test opens no browser") }
	folders = noFolders{}
	// Refuses everything: launchctl changes the real Mac whatever HOME says.
	loginAgent = launchd.Agent{}
	newDocker = func(data string, launch docker.Launcher) *docker.Docker { return docker.At("", data, launch) }
	// No test copies the test binary into each of its data directories.
	running = func() (string, error) { return "", nil }
	newMachine = func(data string) (*machine, string) {
		if made, ok := testMachines.Load(data); ok {
			return made.(func(string) *machine)(data), ""
		}
		return ownMachine(data)
	}
	// With another home, a forgotten --data cannot reach the real data directory.
	home, err := os.MkdirTemp("", "reel-home")
	if err == nil {
		err = os.Setenv("HOME", home)
	}
	if err == nil {
		err = os.WriteFile(filepath.Join(home, ".gitconfig"), []byte("[user]\n\tname = Ada Person\n\temail = ada@example.invalid\n"), 0o600)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	preparedDir = home
	code := m.Run()
	_ = os.RemoveAll(home)
	os.Exit(code)
}

type noFolders struct{}

func (noFolders) Choose(context.Context) (string, error) {
	return "", errors.New("a test opens no window")
}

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
	ctx, cancel := context.WithTimeout(context.Background(), patience)
	defer cancel()
	code = run(ctx, args, &out, &errs)
	return code, out.String(), errs.String()
}

// sandbox gives a test a data directory of its own, short enough for a unix socket, and one of the
// places for a daemon until the test ends.
func sandbox(t *testing.T) string {
	t.Helper()
	places <- struct{}{}
	// Registered first, so it runs last: after the daemon has stopped.
	t.Cleanup(func() { <-places })
	return filepath.Join(shortDir(t), "data")
}

// shortDir holds a data directory whose socket's path fits. Where even the folder for temporary files
// is too long for it, as in a node, it is /tmp: a sandbox that closes it refuses the test, which says
// more than a path that does not fit.
func shortDir(t *testing.T) string {
	t.Helper()
	d, err := os.MkdirTemp("", "reel")
	if err == nil && len(filepath.Join(d, "data", "reel.sock")) >= len(syscall.RawSockaddrUnix{}.Path) {
		_ = os.Remove(d)
		d, err = os.MkdirTemp("/tmp", "reel")
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(d) })
	return d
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

// server is a "reel serve" of a test.
type server struct {
	out, errs output
	stop      func()
}

// start runs "reel serve" with what follows and waits until it serves. It is stopped when the test
// ends, if the test did not stop it.
func start(t *testing.T, data string, args ...string) *server {
	t.Helper()
	s := &server{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	args = append([]string{"serve", "--data", data, "--port", "0", "--assets", page(t)}, args...)
	go func() { done <- run(ctx, args, &s.out, &s.errs) }()
	s.stop = sync.OnceFunc(func() {
		cancel()
		select {
		case code := <-done:
			if code != 0 {
				t.Errorf("serve ended with %d: %s", code, s.errs.String())
			}
		case <-time.After(patience):
			t.Error("serve does not stop")
		}
	})
	t.Cleanup(s.stop)
	for deadline := time.Now().Add(patience); !strings.Contains(s.out.String(), "http://reel.localhost:"); {
		select {
		case code := <-done:
			done <- code
			t.Fatalf("serve ended with %d: %s", code, s.errs.String())
		case <-time.After(5 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			t.Fatalf("serve said nothing: %s", s.errs.String())
		}
	}
	return s
}

// opened are the links a browser was asked to open.
type opened struct {
	mu    sync.Mutex
	links []string
	fail  error
}

func (o *opened) all() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return slices.Clone(o.links)
}

// wait returns the links once there are n of them.
func (o *opened) wait(t *testing.T, n int) []string {
	t.Helper()
	for deadline := time.Now().Add(patience); ; time.Sleep(5 * time.Millisecond) {
		if got := o.all(); len(got) >= n {
			return got
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d links were opened, want %d", len(o.all()), n)
		}
	}
}

// browsers stands in for the person's browser for the length of a test.
func browsers(t *testing.T) *opened {
	t.Helper()
	before := browser
	t.Cleanup(func() { browser = before })
	o := &opened{}
	browser = func(link string) error {
		o.mu.Lock()
		defer o.mu.Unlock()
		o.links = append(o.links, link)
		return o.fail
	}
	return o
}

// enter follows a one-time link as a browser does and gives the client that holds the cookie.
func enter(t *testing.T, link string) (client *http.Client, origin string) {
	t.Helper()
	i := strings.Index(link, "/enter?code=")
	if i < 0 {
		t.Fatalf("the link is %q", link)
	}
	origin = link[:i]
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	// The name is not looked up: the daemon listens on the loopback address.
	transport := &http.Transport{DisableKeepAlives: true}
	transport.DialContext = dialLoopback
	client = &http.Client{Jar: jar, Transport: transport, Timeout: patience,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Get(link)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("the link answers %d", res.StatusCode)
	}
	client.CheckRedirect = nil
	return client, origin
}
