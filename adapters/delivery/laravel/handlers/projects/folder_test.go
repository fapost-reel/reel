package projects_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	delivery "github.com/fapost-reel/reel/adapters/delivery/laravel"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/nodes"
)

// window stands in for the machine's window. With no answer it stays open until its context ends,
// as the real one does.
type window struct {
	answer        func() (string, error)
	calls, closed atomic.Int32
}

func (w *window) Choose(ctx context.Context) (string, error) {
	w.calls.Add(1)
	if w.answer != nil {
		return w.answer()
	}
	<-ctx.Done()
	w.closed.Add(1)
	return "", ctx.Err()
}

type chosen struct {
	Path  string `json:"path"`
	Error string `json:"error"`
}

// ask is the page's request, with its token and no body. It runs beside the test.
type ask func(context.Context) (chosen, error)

func asking(e *reeltest.Env, client *http.Client, url, page string) ask {
	e.Helper()
	found := regexp.MustCompile(`<meta name="csrf-token" content="([^"]*)">`).FindStringSubmatch(page)
	if found == nil {
		e.Fatal("the page has no token")
	}
	return func(ctx context.Context) (out chosen, err error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, url+"/projects/folder", nil)
		if err != nil {
			return out, err
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("X-CSRF-TOKEN", html.UnescapeString(found[1]))
		res, err := client.Do(req)
		if err != nil {
			return out, err
		}
		defer func() { _ = res.Body.Close() }()
		raw, err := io.ReadAll(res.Body)
		if err == nil && res.StatusCode != http.StatusOK {
			err = fmt.Errorf("status %d: %s", res.StatusCode, raw)
		}
		if err == nil {
			err = json.Unmarshal(raw, &out)
		}
		return out, err
	}
}

// opened serves the interface with a window and gives the request of its page.
func opened(t *testing.T, e *reeltest.Env, w *window) ask {
	t.Helper()
	d := e.Deps()
	if w != nil {
		d.Folders = w
	}
	url := e.Serve(d)
	return asking(e, e.Client(), url, e.Get("/").HTML)
}

func until(t *testing.T, what string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !done(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal(what)
		}
	}
}

// later sends the request beside the test and ends it before the server closes, which waits for it.
func later(t *testing.T, a ask) (context.CancelFunc, <-chan chosen) {
	ctx, cancel := context.WithCancel(context.Background())
	out, done := make(chan chosen, 1), make(chan struct{})
	go func() {
		defer close(done)
		got, err := a(ctx)
		if err != nil {
			got.Error = "request: " + err.Error()
		}
		out <- got
	}()
	t.Cleanup(func() { cancel(); <-done })
	return cancel, out
}

func now(t *testing.T, a ask) chosen {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	got, err := a(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestWhatTheWindowSaysReachesThePage(t *testing.T) {
	for name, test := range map[string]struct {
		path string
		err  error
		want []string
	}{
		"a cancel":  {},
		"a failure": {err: errors.New("osascript: -1713"), want: []string{"cannot be opened", "Type the path"}},
		"too long":  {err: fmt.Errorf("macos: %w", context.DeadlineExceeded), want: []string{"in time", "Choose…"}},
	} {
		t.Run(name, func(t *testing.T) {
			e := reeltest.Empty(t)
			w := &window{answer: func() (string, error) { return test.path, test.err }}
			got := now(t, opened(t, e, w))
			if got.Path != test.path || (got.Error == "") != (test.want == nil) || strings.Contains(got.Error, "1713") {
				t.Errorf("%+v", got)
			}
			for _, part := range test.want {
				if !strings.Contains(got.Error, part) {
					t.Errorf("%q says no %q", got.Error, part)
				}
			}
		})
	}
}

func TestWithoutAWindowThePathIsTyped(t *testing.T) {
	got := now(t, opened(t, reeltest.Empty(t), nil))
	if got.Path != "" || !strings.Contains(got.Error, "Type the path") {
		t.Errorf("%+v", got)
	}
}

func TestOneWindowAtATimeAndItClosesWithThePage(t *testing.T) {
	e := reeltest.Empty(t)
	w := &window{}
	a := opened(t, e, w)
	leave, _ := later(t, a)
	until(t, "no window opened", func() bool { return w.calls.Load() == 1 })

	// Another tab has cookies of the same browser.
	if got := now(t, a); got.Path != "" || !strings.Contains(got.Error, "already open") {
		t.Errorf("a second request: %+v", got)
	}
	if w.calls.Load() != 1 {
		t.Fatalf("%d windows", w.calls.Load())
	}

	leave()
	until(t, "the window stays after the page left", func() bool { return w.closed.Load() == 1 })
	until(t, "no new window can be opened", func() bool {
		later(t, a)
		time.Sleep(50 * time.Millisecond)
		return w.calls.Load() == 2
	})
}

// The daemon stops by ending the context it built the interface with, and then closes it.
func TestTheWindowClosesWithTheApplication(t *testing.T) {
	for name, end := range map[string]func(cancel context.CancelFunc, stop func() error) error{
		"its context ends": func(cancel context.CancelFunc, _ func() error) error { cancel(); return nil },
		"it is closed":     func(_ context.CancelFunc, stop func() error) error { return stop() },
	} {
		t.Run(name, func(t *testing.T) {
			e := reeltest.Empty(t)
			w := &window{}
			d := e.Deps()
			d.Folders = w
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			server := httptest.NewUnstartedServer(nil)
			url := "http://" + server.Listener.Addr().String()
			handler, stop, err := delivery.Build(ctx, d, url)
			e.Must(err)
			server.Config.Handler = handler
			server.Start()
			t.Cleanup(func() {
				server.Close()
				e.Must(stop())
			})
			jar, err := cookiejar.New(nil)
			e.Must(err)
			client := &http.Client{Jar: jar, Timeout: 10 * time.Second}
			res, err := client.Get(url + "/")
			e.Must(err)
			page, err := io.ReadAll(res.Body)
			e.Must(err)
			_ = res.Body.Close()

			_, answered := later(t, asking(e, client, url, string(page)))
			until(t, "no window opened", func() bool { return w.calls.Load() == 1 })
			e.Must(end(cancel, stop))
			select {
			case got := <-answered:
				if got.Path != "" || got.Error != "" || w.closed.Load() != 1 {
					t.Errorf("%+v, closed %d", got, w.closed.Load())
				}
			case <-time.After(5 * time.Second):
				t.Fatal("the request goes on")
			}
		})
	}
}

// The path the window gives is one POST /projects takes, whatever stands in the folder's name.
func TestAChosenFolderIsAddedAsItIs(t *testing.T) {
	e := reeltest.Empty(t)
	folder := filepath.Join(t.TempDir(), "a \"b\" п\ny\n")
	e.Must(os.MkdirAll(filepath.Join(folder, ".git"), 0o700))
	got := now(t, opened(t, e, &window{answer: func() (string, error) { return folder + "/", nil }}))
	if got.Path != folder+"/" {
		t.Fatalf("%q, want %q", got.Path, folder+"/")
	}
	body, err := json.Marshal(map[string]string{"path": got.Path})
	e.Must(err)
	if page := e.Post("/", "/projects", string(body)); page.Component != "Settings" {
		t.Fatalf("%s: %s", page.Component, page.Props["errors"])
	}
	e.Must(e.Store.Read(e.Ctx, func(tx nodes.Tx) error {
		all, err := tx.Projects()
		if len(all) != 1 || all[0].Path != folder {
			t.Errorf("%+v", all)
		}
		return err
	}))
}
