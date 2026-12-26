package laravel_test

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	delivery "github.com/fapost-reel/reel/adapters/delivery/laravel"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/nodes"
)

// socket is as much of a WebSocket client as these tests need: text frames, not fragmented.
type socket struct {
	t    *testing.T
	conn net.Conn
	in   *bufio.Reader
}

// dial asks for a WebSocket and returns the status of the answer; the socket is nil unless it is
// 101.
func dial(t *testing.T, address, path string, header ...string) (*socket, int) {
	t.Helper()
	conn, err := net.DialTimeout("tcp", address, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	lines := append([]string{
		"GET " + path + " HTTP/1.1", "Host: " + address, "Origin: http://" + address, "Upgrade: websocket",
		"Sec-WebSocket-Version: 13", "Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==",
	}, header...)
	if !strings.Contains(strings.Join(header, "\n"), "Connection:") {
		lines = append(lines, "Connection: Upgrade")
	}
	if _, err := io.WriteString(conn, strings.Join(lines, "\r\n")+"\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	in := bufio.NewReader(conn)
	res, err := http.ReadResponse(in, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusSwitchingProtocols {
		return nil, res.StatusCode
	}
	return &socket{t, conn, in}, res.StatusCode
}

type frame struct{ Event, Channel, Data string }

func (s *socket) read() (f frame) {
	s.t.Helper()
	head := make([]byte, 2)
	if _, err := io.ReadFull(s.in, head); err != nil {
		s.t.Fatal(err)
	}
	length := uint64(head[1] & 0x7f)
	if size := map[uint64]int{126: 2, 127: 8}[length]; size != 0 {
		ext := make([]byte, 8)
		if _, err := io.ReadFull(s.in, ext[8-size:]); err != nil {
			s.t.Fatal(err)
		}
		length = binary.BigEndian.Uint64(ext)
	}
	body := make([]byte, length)
	if _, err := io.ReadFull(s.in, body); err != nil {
		s.t.Fatal(err)
	}
	if err := json.Unmarshal(body, &f); err != nil {
		s.t.Fatalf("%v: %q", err, body)
	}
	return f
}

// write sends a short text frame; a client's is masked, here with zeroes.
func (s *socket) write(v any) {
	s.t.Helper()
	body, err := json.Marshal(v)
	if err != nil {
		s.t.Fatal(err)
	}
	head := []byte{0x81, 0x80 | 126, byte(len(body) >> 8), byte(len(body)), 0, 0, 0, 0}
	if len(body) < 126 {
		head = []byte{0x81, 0x80 | byte(len(body)), 0, 0, 0, 0}
	}
	if _, err := s.conn.Write(append(head, body...)); err != nil {
		s.t.Fatal(err)
	}
}

func serve(t *testing.T, e *reeltest.Env) (address, inner string, stop func() error) {
	t.Helper()
	server := httptest.NewUnstartedServer(nil)
	address = server.Listener.Addr().String()
	handler, inner, stop, err := delivery.BuildForTest(e.Ctx, e.Deps(), "http://"+address)
	e.Must(err)
	server.Config.Handler = handler
	server.Start()
	t.Cleanup(func() {
		server.Close()
		_ = stop()
	})
	return address, inner, stop
}

// AC-06: Reverb's port answers only what came through the handler, which the daemon's door
// guards, and no client can bring or take away the proxy's mark.
func TestReverbsPortAnswersOnlyTheProxy(t *testing.T) {
	e := reeltest.New(t)
	address, inner, stop := serve(t, e)

	for _, header := range []string{"X-Other: 1", delivery.ProxyHeader + ": guessed", delivery.ProxyHeader + ": "} {
		for _, path := range []string{
			"/app/reel", "//app/reel", "/%61pp/reel", "/apps/../app/reel", "/apps/x/../../app/reel", "/apps/%2e%2e/app/reel",
		} {
			if _, status := dial(t, inner, path, header); status == http.StatusSwitchingProtocols {
				t.Errorf("%s with %q was let in", path, header)
			}
		}
	}
	for _, header := range [][]string{
		{delivery.ProxyHeader + ": guessed"},
		{"Connection: Upgrade, " + delivery.ProxyHeader, delivery.ProxyHeader + ": guessed"},
	} {
		if _, status := dial(t, address, "/app/reel", header...); status != http.StatusSwitchingProtocols {
			t.Errorf("through the handler with %q: %d", header, status)
		}
	}
	e.Must(stop())
	if conn, err := net.DialTimeout("tcp", inner, time.Second); err == nil {
		_ = conn.Close()
		t.Error("Reverb still listens after the application stopped")
	}
}

// listener is a page's socket that listens on private channels, through the same authorisation the
// page uses.
func listener(t *testing.T, e *reeltest.Env, channels ...string) *socket {
	t.Helper()
	address := strings.TrimPrefix(e.URL(), "http://")
	ws, status := dial(t, address, "/app/reel?protocol=7")
	if status != http.StatusSwitchingProtocols {
		t.Fatal(status)
	}
	var hello struct {
		Socket string `json:"socket_id"`
	}
	e.Must(json.Unmarshal([]byte(ws.read().Data), &hello))
	found := regexp.MustCompile(`name="csrf-token" content="([^"]*)"`).FindStringSubmatch(e.Get("/").HTML)
	if found == nil {
		t.Fatal("no token on the page")
	}
	for _, channel := range channels {
		form := url.Values{"socket_id": {hello.Socket}, "channel_name": {channel}}
		req, err := http.NewRequest(http.MethodPost, "http://"+address+"/broadcasting/auth", strings.NewReader(form.Encode()))
		e.Must(err)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("X-CSRF-TOKEN", found[1])
		res, err := e.Client().Do(req)
		e.Must(err)
		var auth struct{ Auth string }
		_ = json.NewDecoder(res.Body).Decode(&auth)
		_ = res.Body.Close()
		ws.write(map[string]any{"event": "pusher:subscribe", "data": map[string]string{"channel": channel, "auth": auth.Auth}})
		if f := ws.read(); f.Event != "pusher_internal:subscription_succeeded" {
			t.Fatalf("%s: %d %+v", channel, res.StatusCode, f)
		}
	}
	return ws
}

// AC-03: an event written to the journal reaches a page that listens on its project's channel, and the
// page of all projects, also when the project was added after that page was opened.
func TestANewEventReachesAListeningPage(t *testing.T) {
	e := reeltest.New(t)
	e.Serve(e.Deps())
	own, every := "private-projects."+e.Project.ID, "private-projects"
	ws := listener(t, e, own, every)
	next := func(channel, project string) {
		t.Helper()
		f := ws.read()
		var m struct {
			Project, Run string
			Seq          int64
		}
		e.Must(json.Unmarshal([]byte(f.Data), &m))
		if f.Event != "journal" || f.Channel != channel || m.Project != project || m.Run != "" || m.Seq == 0 {
			t.Errorf("%+v %+v", f, m)
		}
	}
	e.Must(e.Engine.SetAutopilot(e.Ctx, e.Project.ID, nodes.Stops))
	next(own, e.Project.ID)
	next(every, e.Project.ID)
	next(every, e.AddProject("later").ID)
}

// unreadable is a store whose records cannot be read.
type unreadable struct{ nodes.Store }

func (unreadable) Read(context.Context, func(nodes.Tx) error) error {
	return errors.New("the disk is gone")
}

// Without its place in the journal the page could not be told of what happens after it was read,
// so the daemon must not serve one.
func TestBuildFailsWhenTheJournalCannotBeRead(t *testing.T) {
	e := reeltest.New(t)
	d := e.Deps()
	d.Store = unreadable{d.Store}
	_, stop, err := delivery.Build(e.Ctx, d, "http://reel.localhost:4747")
	if stop != nil {
		t.Cleanup(func() { _ = stop() })
	}
	if err == nil || !strings.Contains(err.Error(), "the disk is gone") {
		t.Errorf("%v", err)
	}
}

func TestBuildWithoutABuiltPageSaysWhatToDo(t *testing.T) {
	e := reeltest.New(t)
	d := e.Deps()
	d.Assets = fstest.MapFS{".gitkeep": {}}
	_, _, err := delivery.Build(e.Ctx, d, "http://reel.localhost:4747")
	if err == nil || !strings.Contains(err.Error(), "make build") {
		t.Errorf("%v", err)
	}
}

// The page's files have hashes in their names and may be kept for good; nothing else is served
// from the build.
func TestBuiltFilesAreServed(t *testing.T) {
	e := reeltest.New(t)
	base := e.Serve(e.Deps())

	html := e.Get("/").HTML
	for _, tag := range []string{`<script type="module" src="/build/assets/app-1a2b.js">`, `<link rel="stylesheet" href="/build/assets/app-3c4d.css">`} {
		if !strings.Contains(html, tag) {
			t.Errorf("the page lacks %s:\n%s", tag, html)
		}
	}
	for path, status := range map[string]int{
		"/build/assets/app-1a2b.js": 200, "/build/assets/nope.js": 404, "/build/manifest.json": 404,
		"/build/assets/": 404, "/build/": 404,
	} {
		res, err := e.Client().Get(base + path)
		e.Must(err)
		_ = res.Body.Close()
		cached := strings.Contains(res.Header.Get("Cache-Control"), "immutable")
		if res.StatusCode != status || cached != (status == 200) {
			t.Errorf("%s: %d %q", path, res.StatusCode, res.Header.Get("Cache-Control"))
		}
	}
}

// The checks of an open project close the port Reverb was given, so whoever builds is told it.
func TestBuildTellsTheInnerPort(t *testing.T) {
	e := reeltest.New(t)
	d := e.Deps()
	told := 0
	d.Inner = func(port int) { told = port }
	_, stop, err := delivery.Build(e.Ctx, d, "http://reel.localhost:4747")
	if stop != nil {
		t.Cleanup(func() { _ = stop() })
	}
	if err != nil || told == 0 {
		t.Errorf("told %d, %v", told, err)
	}
}
