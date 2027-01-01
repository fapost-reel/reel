// Package reeltest sets up the interface on a real database for its tests, and reads its pages as
// a browser gets them. Product code does not import it.
package reeltest

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	delivery "github.com/fapost-reel/reel/adapters/delivery/laravel"
	"github.com/fapost-reel/reel/adapters/store/files"
	"github.com/fapost-reel/reel/adapters/store/sqlite"
	jig "github.com/fapost-reel/reel/adapters/tasks/jig"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

// Env is a Reel with one project and no agent: what a stage writes is what a test says.
type Env struct {
	*testing.T
	Ctx     context.Context
	Dir     string
	Store   *sqlite.Store
	Engine  *nodes.Engine
	Content nodes.Content
	Project nodes.Project

	url    string
	client *http.Client
}

// New opens a database in a directory of its own and adds a project to it.
func New(t *testing.T) *Env {
	t.Helper()
	e := Empty(t)
	e.Project = e.AddProject("app")
	return e
}

// Empty is New before any project was added.
func Empty(t *testing.T) *Env {
	t.Helper()
	e := &Env{T: t, Ctx: context.Background(), Dir: t.TempDir()}
	s, err := sqlite.Open(e.Ctx, e.Dir)
	e.Must(err)
	t.Cleanup(func() { _ = s.Close() })
	e.Store, e.Content = s, files.New(e.Dir)
	e.Engine = &nodes.Engine{
		Version: "reel-test", Store: s, Content: e.Content, Tasks: jig.Tasks{Now: time.Now},
		Source: processtest.New(), Now: time.Now,
	}
	return e
}

// AddProject adds a project in an empty folder of the given name.
func (e *Env) AddProject(name string) nodes.Project {
	e.Helper()
	dir, err := filepath.EvalSymlinks(e.TempDir())
	e.Must(err)
	root := filepath.Join(dir, name)
	e.Must(os.Mkdir(root, 0o700))
	p, err := e.Engine.AddProject(e.Ctx, root)
	e.Must(err)
	e.Must(e.Engine.SetTrust(e.Ctx, p.ID, "", true))
	p.Trust = nodes.TrustYes
	return p
}

func (e *Env) Must(err error) {
	e.Helper()
	if err != nil {
		e.Fatal(err)
	}
}

// Start creates a T1 task and starts a manual run of it.
func (e *Env) Start(task string) nodes.Run {
	e.Helper()
	e.Must(e.Engine.CreateTask(e.Ctx, e.Project.ID, nodes.NewTask{ID: task, Title: "A small change", Goal: "It changes.", Class: process.T1}))
	r, err := e.Engine.StartManual(e.Ctx, e.Project.ID, task, "abc")
	e.Must(err)
	return r
}

// Node is the newest node of a run.
func (e *Env) Node(run string) (n nodes.Node) {
	e.Helper()
	e.Must(e.Store.Read(e.Ctx, func(tx nodes.Tx) error {
		list, err := tx.Nodes(run)
		if err == nil {
			n = list[len(list)-1]
		}
		return err
	}))
	return n
}

// Claim starts an attempt at the node a run is at.
func (e *Env) Claim(run string) nodes.Attempt {
	e.Helper()
	a, err := e.Engine.Claim(e.Ctx, e.Node(run).ID)
	e.Must(err)
	e.Must(e.Engine.Started(e.Ctx, a.ID))
	return a
}

// Finish ends an attempt with what a stage wrote.
func (e *Env) Finish(attempt string, kind artifacts.Kind, content []byte, usage ...journal.Measurement) {
	e.Helper()
	e.Must(e.Engine.Finish(e.Ctx, attempt, executors.Result{
		Status: executors.Completed, Model: "sonnet-5", RuntimeVersion: "test", TreeHash: "tree",
		Kind: kind, Artifact: content, Usage: usage,
	}))
}

// Deps is what the interface is built with: the real store and a built page of two files.
func (e *Env) Deps() delivery.Deps {
	return delivery.Deps{
		Store: e.Store, Engine: e.Engine, Content: e.Content, Assets: Assets(),
		Log: slog.New(slog.NewTextHandler(e.Output(), &slog.HandlerOptions{Level: slog.LevelWarn})),
	}
}

// Assets stands for the built page.
func Assets() fstest.MapFS {
	return fstest.MapFS{
		"manifest.json":       {Data: []byte(`{"resources/js/app.ts":{"file":"assets/app-1a2b.js","css":["assets/app-3c4d.css"],"isEntry":true}}`)},
		"assets/app-1a2b.js":  {Data: []byte("export {}\n")},
		"assets/app-3c4d.css": {Data: []byte("body {}\n")},
	}
}

// Serve builds the interface and serves it until the test ends, and returns its address.
func (e *Env) Serve(d delivery.Deps) string {
	e.Helper()
	server := httptest.NewUnstartedServer(nil)
	e.url = "http://" + server.Listener.Addr().String()
	handler, stop, err := delivery.Build(e.Ctx, d, e.url)
	e.Must(err)
	server.Config.Handler = handler
	server.Start()
	e.Cleanup(func() {
		server.Close()
		if err := stop(); err != nil {
			e.Error(err)
		}
	})
	e.Browser()
	return e.url
}

// Browser forgets the cookies of the one before.
func (e *Env) Browser() {
	jar, err := cookiejar.New(nil)
	e.Must(err)
	e.client = &http.Client{Jar: jar, Timeout: 10 * time.Second}
}

// URL is the address the interface is served at.
func (e *Env) URL() string { return e.url }

// CookiesFit makes a request fail whose answer sets a cookie no browser would take: it drops one of
// more than 4096 bytes without a word, and Go's client does not.
func (e *Env) CookiesFit() {
	e.client.CheckRedirect = func(req *http.Request, _ []*http.Request) error {
		for _, c := range e.client.Jar.Cookies(req.URL) {
			if size := len(c.Name) + len(c.Value); size > 4000 {
				return fmt.Errorf("the cookie %s has %d bytes", c.Name, size)
			}
		}
		return nil
	}
}

// Client is the browser's, with its cookies.
func (e *Env) Client() *http.Client { return e.client }

// Page is what Inertia hands the front end.
type Page struct {
	Status    int
	HTML      string
	Component string `json:"component"`
	// URL is the address the browser ends at.
	URL   string                     `json:"url"`
	Props map[string]json.RawMessage `json:"props"`
	// Version names the build of the page.
	Version string `json:"version"`
}

// Prop decodes one prop.
func (p Page) Prop(t testing.TB, name string, into any) {
	t.Helper()
	raw, ok := p.Props[name]
	if !ok {
		t.Fatalf("the page has no prop %q", name)
	}
	if err := json.Unmarshal(raw, into); err != nil {
		t.Fatalf("prop %q: %v\n%s", name, err, raw)
	}
}

var (
	data  = regexp.MustCompile(`(?s)<script[^>]*data-page="app"[^>]*>(.*?)</script>`)
	token = regexp.MustCompile(`<meta name="csrf-token" content="([^"]*)">`)
)

// Get loads a page in full. The header lines are "Name: value".
func (e *Env) Get(path string, header ...string) Page {
	e.Helper()
	return e.do(http.MethodGet, path, "", header)
}

// Post sends JSON as the page at from would, with its token, and follows the way back.
func (e *Env) Post(from, path, body string) Page {
	e.Helper()
	found := token.FindStringSubmatch(e.Get(from).HTML)
	if found == nil {
		e.Fatal("the page has no token")
	}
	return e.do(http.MethodPost, path, body, []string{
		"Content-Type: application/json", "Referer: " + e.url + from, "X-CSRF-TOKEN: " + html.UnescapeString(found[1]),
	})
}

// PostWithoutToken is a request another site would make the browser send.
func (e *Env) PostWithoutToken(path, body string) Page {
	e.Helper()
	return e.do(http.MethodPost, path, body, []string{"Content-Type: application/json"})
}

func (e *Env) do(method, path, body string, header []string) Page {
	e.Helper()
	req, err := http.NewRequestWithContext(e.Ctx, method, e.url+path, strings.NewReader(body))
	e.Must(err)
	for _, line := range header {
		name, value, _ := strings.Cut(line, ": ")
		req.Header.Set(name, value)
	}
	res, err := e.client.Do(req)
	e.Must(err)
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(res.Body)
	e.Must(err)
	page := Page{Status: res.StatusCode, HTML: string(raw)}
	// A request the page itself makes is answered with the page's data alone.
	if res.Header.Get("X-Inertia") != "" {
		e.Must(json.Unmarshal(raw, &page))
	} else if found := data.FindStringSubmatch(page.HTML); found != nil {
		e.Must(json.Unmarshal([]byte(found[1]), &page))
	}
	return page
}
