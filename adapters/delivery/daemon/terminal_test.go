package daemon

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	delivery "github.com/fapost-reel/reel/adapters/delivery/laravel"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/terminal"
	"github.com/fapost-reel/reel/domain/executors"
)

// talk is a conversation that says one thing and waits to be closed.
type talk struct {
	executors.Conversation
	output *io.PipeReader
	agent  *io.PipeWriter
	closed atomic.Bool
}

func (c *talk) Read(p []byte) (int, error)  { return c.output.Read(p) }
func (c *talk) Write(p []byte) (int, error) { return len(p), nil }
func (c *talk) Resize(int, int) error       { return nil }
func (c *talk) Notices() <-chan string      { return nil }
func (c *talk) Done() <-chan struct{}       { return nil }
func (c *talk) Close(context.Context) error {
	c.closed.Store(true)
	return c.agent.Close()
}

// talking is the real daemon and interface with an agent of the test's, which it counts.
type talking struct {
	real
	started atomic.Int32
	last    atomic.Pointer[talk]
}

func startTalking(t *testing.T) *talking {
	t.Helper()
	r := &talking{real: real{env: reeltest.New(t)}}
	r.daemon = start(t, Options{Build: func(ctx context.Context, origin string) (http.Handler, func() error, error) {
		deps := r.env.Deps()
		deps.Talk = func(context.Context, terminal.What) (executors.Conversation, error) {
			r.started.Add(1)
			c := &talk{}
			c.output, c.agent = io.Pipe()
			r.last.Store(c)
			return c, nil
		}
		return delivery.Build(ctx, deps, origin)
	}})
	return r
}

// ask posts for a ticket as the page does, but for what a case changes, and returns the status and
// the ticket.
func (r *talking) ask(client *http.Client, origin string, token bool) (int, string) {
	t := r.env.T
	t.Helper()
	res, err := client.Get(r.origin + "/")
	r.env.Must(err)
	html, err := io.ReadAll(res.Body)
	r.env.Must(err)
	_ = res.Body.Close()
	found := regexp.MustCompile(`name="csrf-token" content="([^"]*)"`).FindSubmatch(html)
	if found == nil {
		t.Fatalf("no token on the page: %s", html)
	}
	req, err := http.NewRequest(http.MethodPost, r.origin+"/projects/"+r.env.Project.ID+"/tasks/dialog", strings.NewReader(`{"title":"t","id":"","goal":""}`))
	r.env.Must(err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Origin", origin)
	if token {
		req.Header.Set("X-CSRF-TOKEN", string(found[1]))
	}
	res, err = client.Do(req)
	r.env.Must(err)
	defer func() { _ = res.Body.Close() }()
	var ticket struct{ ID, Error string }
	_ = json.NewDecoder(res.Body).Decode(&ticket)
	return res.StatusCode, ticket.ID
}

// terminal asks for the socket of a ticket. An empty origin or cookie is not sent.
func (r *talking) terminal(id, origin, cookies string) (*websocket.Conn, int) {
	t := r.env.T
	t.Helper()
	header := http.Header{}
	if origin != "" {
		header.Set("Origin", origin)
	}
	if cookies != "" {
		header.Set("Cookie", cookies)
	}
	dial := func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, "127.0.0.1:"+r.port)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, res, err := websocket.Dial(ctx, r.origin+"/terminals/"+id, &websocket.DialOptions{
		HTTPClient: &http.Client{Transport: &http.Transport{DialContext: dial}}, HTTPHeader: header,
	})
	if err != nil {
		if res == nil {
			t.Fatal(err)
		}
		return nil, res.StatusCode
	}
	t.Cleanup(func() { _ = conn.CloseNow() })
	return conn, res.StatusCode
}

func frameOf(t *testing.T, conn *websocket.Conn) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, data, err := conn.Read(ctx)
	if err != nil {
		return "closed: " + err.Error()
	}
	return string(data)
}

// AC-04 on the real daemon: the terminal opens for the person's own page, and for nothing else.
func TestOnlyThePageOpensATerminal(t *testing.T) {
	r := startTalking(t)
	client := r.browse()
	cookies := r.cookies(client)

	// The control, so that the refusals below say something.
	status, id := r.ask(client, r.origin, true)
	conn, upgraded := r.terminal(id, r.origin, cookies)
	if status != http.StatusOK || conn == nil {
		t.Fatalf("the page gets no terminal: %d, %d", status, upgraded)
	}
	if got := frameOf(t, conn); got != `{"type":"started"}` || r.started.Load() != 1 {
		t.Fatalf("%s, started %d", got, r.started.Load())
	}
	used := id

	for name, q := range map[string]struct {
		origin string
		token  bool
	}{
		"another origin":  {"http://evil.test", true},
		"another port":    {"http://reel.localhost:1", true},
		"without a token": {r.origin, false},
	} {
		if status, id := r.ask(client, q.origin, q.token); status != http.StatusForbidden || id != "" {
			t.Errorf("a ticket for %s: %d %q", name, status, id)
		}
	}

	_, fresh := r.ask(client, r.origin, true)
	for name, q := range map[string]struct {
		id, origin, cookies string
		want                int
	}{
		"without the cookie":  {fresh, r.origin, "", http.StatusUnauthorized},
		"with another cookie": {fresh, r.origin, "reel_" + r.port + "=guess", http.StatusUnauthorized},
		"from another origin": {fresh, "http://evil.test", cookies, http.StatusForbidden},
		"from another port":   {fresh, "http://reel.localhost:1", cookies, http.StatusForbidden},
		"with no origin":      {fresh, "", cookies, http.StatusForbidden},
		"an invented ticket":  {"AAAAAAAAAAAAAAAAAAAAAAAAAA", r.origin, cookies, http.StatusNotFound},
		"a used ticket":       {used, r.origin, cookies, http.StatusNotFound},
	} {
		if got, status := r.terminal(q.id, q.origin, q.cookies); got != nil || status != q.want {
			t.Errorf("%s: %d, want %d", name, status, q.want)
		}
	}
	if n := r.started.Load(); n != 1 {
		t.Errorf("a refused request started an agent: %d", n)
	}
	// What was refused at the door did not use the ticket up.
	if got, status := r.terminal(fresh, r.origin, cookies); got == nil {
		t.Errorf("the ticket is gone: %d", status)
	}
}

// Reel stopping ends the terminal with its reason and waits for the cleaning.
func TestStoppingTheDaemonEndsItsTerminals(t *testing.T) {
	r := startTalking(t)
	client := r.browse()
	_, id := r.ask(client, r.origin, true)
	conn, status := r.terminal(id, r.origin, r.cookies(client))
	if conn == nil {
		t.Fatal(status)
	}
	frameOf(t, conn)
	said := make(chan string, 1)
	go func() {
		got := frameOf(t, conn)
		frameOf(t, conn)
		said <- got
	}()
	if err := r.stop(); err != nil {
		t.Fatal(err)
	}
	if got := <-said; got != `{"type":"ended","why":"Reel stopped."}` {
		t.Error(got)
	}
	if !r.last.Load().closed.Load() {
		t.Error("the daemon stopped before the conversation was closed")
	}
}
