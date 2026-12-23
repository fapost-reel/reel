package daemon

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	delivery "github.com/fapost-reel/reel/adapters/delivery/laravel"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/nodes"
)

// fails serves with options that must not work and returns why.
func fails(t *testing.T, o Options) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	if o.Build == nil {
		o.Build = func(context.Context, string) (http.Handler, func() error, error) {
			return &app{}, func() error { return nil }, nil
		}
	}
	err := Serve(ctx, o)
	if err == nil {
		t.Errorf("the daemon served on %s, port %d", o.Dir, o.Port)
		return ""
	}
	return err.Error()
}

func TestOneDaemonPerDataDirectory(t *testing.T) {
	d := start(t, Options{})
	if why := fails(t, Options{Dir: d.dir}); !strings.Contains(why, "already runs") {
		t.Errorf("a second daemon: %q", why)
	}
	// The refused one has not taken the socket of the first away.
	d.link()

	port, _ := strconv.Atoi(d.port)
	if why := fails(t, Options{Dir: dataDir(t), Port: port}); !strings.Contains(why, "--port") {
		t.Errorf("a busy port: %q", why)
	}

	if err := d.stop(); err != nil {
		t.Errorf("stopping: %v", err)
	}
	if !d.closed.Load() {
		t.Error("what Build opened was not closed")
	}
	sock := filepath.Join(d.dir, socketName)
	if _, err := os.Lstat(sock); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the socket is still there: %v", err)
	}

	// What a daemon that crashed leaves behind does not stand in the way of the next.
	left, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	left.(*net.UnixListener).SetUnlinkOnClose(false)
	_ = left.Close()
	next := start(t, Options{Dir: d.dir})
	next.link()
}

func TestTheDataDirectoryIsItsOwnersOnly(t *testing.T) {
	d := start(t, Options{})
	for path, want := range map[string]fs.FileMode{d.dir: 0o700, filepath.Join(d.dir, socketName): 0o600} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != want {
			t.Errorf("%s has the mode %o, want %o", path, info.Mode().Perm(), want)
		}
	}

	loose := dataDir(t)
	if err := os.Mkdir(loose, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(loose, 0o750); err != nil {
		t.Fatal(err)
	}
	built := false
	why := fails(t, Options{Dir: loose, Build: func(context.Context, string) (http.Handler, func() error, error) {
		built = true
		return &app{}, func() error { return nil }, nil
	}})
	if !strings.Contains(why, "chmod 700") || built {
		t.Errorf("a directory others may read: %q, built %v", why, built)
	}

	long := filepath.Join(dataDir(t), strings.Repeat("long", 30))
	if why := fails(t, Options{Dir: long}); !strings.Contains(why, "too long") {
		t.Errorf("a long path: %q", why)
	}
	if _, err := Connect(long).Open(context.Background()); err == nil || !strings.Contains(err.Error(), "too long") {
		t.Errorf("a client on a long path: %v", err)
	}
}

func TestAClientSaysWhatIsWrong(t *testing.T) {
	ctx := context.Background()
	if _, err := Connect(dataDir(t)).Open(ctx); err == nil || !strings.Contains(err.Error(), "reel serve") {
		t.Errorf("without a daemon: %v", err)
	}
}

type buffer struct {
	mu sync.Mutex
	bytes.Buffer
}

func (b *buffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.Buffer.Write(p)
}

func TestSecretsStayInMemory(t *testing.T) {
	log := &buffer{}
	d := start(t, Options{Log: slog.New(slog.NewTextHandler(log, &slog.HandlerOptions{Level: slog.LevelDebug}))})
	link := d.link()
	code := link.Query().Get("code")
	entry := d.do(request{path: link.RequestURI()})
	token := tokenOf(entry.header)
	if len(token) < 20 || token == code {
		t.Fatalf("the token is %d characters long", len(token))
	}
	bodies := []string{entry.body, entry.header.Get("Location"), link.String()}
	for _, q := range []request{
		{path: "/", token: token},
		{path: "/", token: "wrong"},
		{path: link.RequestURI()},
		{path: "/", token: token, origin: str("http://evil.test")},
	} {
		got := d.do(q)
		bodies = append(bodies, got.body)
		if set := got.header.Get("Set-Cookie"); set != "" {
			t.Errorf("%s sets a cookie again", q.path)
		}
	}
	err := filepath.WalkDir(d.dir, func(path string, e fs.DirEntry, err error) error {
		if err != nil || !e.Type().IsRegular() {
			return err
		}
		content, err := os.ReadFile(path)
		bodies = append(bodies, string(content))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range append(bodies, log.String()) {
		if strings.Contains(text, token) {
			t.Errorf("the token is in %q", text)
		}
	}
	if strings.Contains(log.String(), code) {
		t.Errorf("the code is in the log: %q", log.String())
	}
	// A token lives as long as its daemon.
	if err := d.stop(); err != nil {
		t.Fatal(err)
	}
	next := start(t, Options{Dir: d.dir})
	if next.enter() == token {
		t.Error("two starts share a token")
	}
	if got := next.do(request{path: "/", token: token}); got.status != http.StatusUnauthorized {
		t.Errorf("the token of the daemon before: %d", got.status)
	}
}

// The tests below put the real application behind the door.

type real struct {
	*daemon
	env     *reeltest.Env
	handler http.Handler
}

func startReal(t *testing.T) real {
	t.Helper()
	r := real{env: reeltest.New(t)}
	r.daemon = start(t, Options{Build: func(ctx context.Context, origin string) (http.Handler, func() error, error) {
		handler, stop, err := delivery.Build(ctx, r.env.Deps(), origin)
		r.handler = handler
		return handler, stop, err
	}})
	return r
}

// browse goes through /enter as a browser does, under the daemon's own name, and keeps cookies.
func (r real) browse() *http.Client {
	r.t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		r.t.Fatal(err)
	}
	// The name is dialled as the loopback address, so that it need not resolve.
	dial := func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, "127.0.0.1:"+r.port)
	}
	client := &http.Client{Jar: jar, Timeout: 10 * time.Second, Transport: &http.Transport{DialContext: dial, DisableKeepAlives: true}}
	res, err := client.Get(r.link().String())
	if err != nil {
		r.t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		r.t.Fatalf("the way in ends with %d", res.StatusCode)
	}
	return client
}

func (r real) cookies(client *http.Client) string {
	u, err := url.Parse(r.origin)
	if err != nil {
		r.t.Fatal(err)
	}
	var out []string
	for _, c := range client.Jar.Cookies(u) {
		out = append(out, c.Name+"="+c.Value)
	}
	return strings.Join(out, "; ")
}

// socket is as much of a WebSocket client as these tests need: text frames, not fragmented.
type socket struct {
	t    *testing.T
	conn net.Conn
	in   *bufio.Reader
}

// dialSocket asks address for a WebSocket as the page does; the socket is nil unless the answer
// is 101.
func (r real) dialSocket(address, cookies string) (*socket, int) {
	r.t.Helper()
	conn, err := net.DialTimeout("tcp", address, 5*time.Second)
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(func() { _ = conn.Close() })
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	_, err = io.WriteString(conn, "GET /app/reel?protocol=7 HTTP/1.1\r\nHost: "+r.host+"\r\nOrigin: "+r.origin+
		"\r\nCookie: "+cookies+"\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n"+
		"Sec-WebSocket-Version: 13\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n\r\n")
	if err != nil {
		r.t.Fatal(err)
	}
	in := bufio.NewReader(conn)
	res, err := http.ReadResponse(in, nil)
	if err != nil {
		r.t.Fatal(err)
	}
	if res.StatusCode != http.StatusSwitchingProtocols {
		return nil, res.StatusCode
	}
	return &socket{r.t, conn, in}, res.StatusCode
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

// write sends a text frame; a client's is masked, here with zeroes.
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

// inner is where the handler sends a WebSocket on to. The proxy itself is asked, through what
// net/http makes public, so that nothing is guessed; another shape of the handler fails here.
func (r real) inner() string {
	r.t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/app/reel", nil)
	mux, ok := r.handler.(*http.ServeMux)
	if !ok {
		r.t.Fatalf("the handler is a %T", r.handler)
	}
	found, _ := mux.Handler(req)
	proxy, ok := found.(*httputil.ReverseProxy)
	if !ok {
		r.t.Fatalf("/app is served by a %T", found)
	}
	out := &httputil.ProxyRequest{In: req, Out: req.Clone(context.Background())}
	proxy.Rewrite(out)
	return out.Out.URL.Host
}

// AC-06: the port Reverb listens on inside the daemon lets in nobody who did not pass the door,
// the browser's cookie or not.
func TestInnerPortIsClosed(t *testing.T) {
	r := startReal(t)
	cookies := r.cookies(r.browse())
	inner := r.inner()
	host, port, err := net.SplitHostPort(inner)
	if err != nil || host != "127.0.0.1" || port == r.port {
		t.Fatalf("Reverb is at %q", inner)
	}
	// Something listens there, so a refusal below is Reverb's answer and not an empty port.
	for name, sent := range map[string]string{"a stranger": "", "the browser's cookies": cookies} {
		if _, status := r.dialSocket(inner, sent); status != http.StatusForbidden {
			t.Errorf("%s on the inner port: %d", name, status)
		}
	}
	res, err := http.Post("http://"+inner+"/apps/reel/events", "application/json",
		strings.NewReader(`{"name":"journal","channel":"private-projects.x","data":"{}"}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized && res.StatusCode != http.StatusForbidden {
		t.Errorf("an unsigned message on the inner port: %d", res.StatusCode)
	}
	if _, status := r.dialSocket("127.0.0.1:"+r.port, cookies); status != http.StatusSwitchingProtocols {
		t.Errorf("through the door: %d", status)
	}
}

// AC-03: an event the engine writes reaches a page that came in through /enter and listens on its
// project's private channel.
func TestANewEventReachesThePage(t *testing.T) {
	r := startReal(t)
	client := r.browse()
	ws, status := r.dialSocket("127.0.0.1:"+r.port, r.cookies(client))
	if status != http.StatusSwitchingProtocols {
		t.Fatal(status)
	}
	var hello struct {
		Socket string `json:"socket_id"`
	}
	r.env.Must(json.Unmarshal([]byte(ws.read().Data), &hello))

	res, err := client.Get(r.origin + "/")
	r.env.Must(err)
	html, err := io.ReadAll(res.Body)
	r.env.Must(err)
	_ = res.Body.Close()
	found := regexp.MustCompile(`name="csrf-token" content="([^"]*)"`).FindSubmatch(html)
	if found == nil {
		t.Fatalf("no token on the page: %s", html)
	}
	channel := "private-projects." + r.env.Project.ID
	form := url.Values{"socket_id": {hello.Socket}, "channel_name": {channel}}
	req, err := http.NewRequest(http.MethodPost, r.origin+"/broadcasting/auth", strings.NewReader(form.Encode()))
	r.env.Must(err)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", r.origin)
	req.Header.Set("X-CSRF-TOKEN", string(found[1]))
	res, err = client.Do(req)
	r.env.Must(err)
	var auth struct{ Auth string }
	r.env.Must(json.NewDecoder(res.Body).Decode(&auth))
	_ = res.Body.Close()
	ws.write(map[string]any{"event": "pusher:subscribe", "data": map[string]string{"channel": channel, "auth": auth.Auth}})
	if f := ws.read(); f.Event != "pusher_internal:subscription_succeeded" {
		t.Fatalf("%d %+v", res.StatusCode, f)
	}

	r.env.Must(r.env.Engine.SetAutopilot(r.env.Ctx, r.env.Project.ID, nodes.Stops))
	f := ws.read()
	var m struct{ Project string }
	r.env.Must(json.Unmarshal([]byte(f.Data), &m))
	if f.Event != "journal" || f.Channel != channel || m.Project != r.env.Project.ID {
		t.Errorf("%+v", f)
	}
}

// AC-06 on the real handler: page, file, change and WebSocket.
func TestTheApplicationNeedsTheToken(t *testing.T) {
	r := startReal(t)
	page := "/projects/" + r.env.Project.ID
	const file = "/build/assets/app-1a2b.js"
	for name, q := range map[string]request{
		"the home page": {path: "/"},
		"a page":        {path: page},
		"a file":        {path: file},
		"a change":      {method: "POST", path: page + "/autopilot", origin: str(r.origin)},
		"a websocket":   {path: "/app/reel?protocol=7", upgrade: true, origin: str(r.origin)},
	} {
		if got := r.do(q); got.status != http.StatusUnauthorized {
			t.Errorf("%s without the token: %d", name, got.status)
		}
	}
	r.env.Must(r.env.Store.Read(r.env.Ctx, func(tx nodes.Tx) error {
		p, err := tx.Project(r.env.Project.ID)
		if p.Autopilot != nodes.Off {
			t.Errorf("a refused change moved the switch to %s", p.Autopilot)
		}
		return err
	}))
	client := r.browse()
	for _, path := range []string{page, file} {
		res, err := client.Get(r.origin + path)
		r.env.Must(err)
		_ = res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Errorf("%s with the token: %d", path, res.StatusCode)
		}
	}
}

// folderWindow counts how often the window for a folder would have been opened.
type folderWindow struct{ opened atomic.Int32 }

func (w *folderWindow) Choose(context.Context) (string, error) {
	w.opened.Add(1)
	return "", nil
}

// A window on the person's screen is opened by their own page and by nothing else.
func TestOnlyThePageOpensTheFolderWindow(t *testing.T) {
	env := reeltest.New(t)
	w := &folderWindow{}
	d := start(t, Options{Build: func(ctx context.Context, origin string) (http.Handler, func() error, error) {
		deps := env.Deps()
		deps.Folders = w
		return delivery.Build(ctx, deps, origin)
	}})
	r := real{daemon: d, env: env}
	client := r.browse()
	const path = "/projects/folder"
	token := strings.TrimPrefix(r.cookies(client), "reel_"+d.port+"=")
	token, _, _ = strings.Cut(token, ";")
	for name, test := range map[string]struct {
		q    request
		want int
	}{
		"another origin":    {request{method: "POST", path: path, token: token, origin: str("http://evil.test")}, http.StatusForbidden},
		"without a cookie":  {request{method: "POST", path: path, origin: str(r.origin)}, http.StatusUnauthorized},
		"without its token": {request{method: "POST", path: path, token: token, origin: str(r.origin)}, http.StatusForbidden},
	} {
		if got := d.do(test.q); got.status != test.want {
			t.Errorf("%s: %d, want %d", name, got.status, test.want)
		}
	}
	if n := w.opened.Load(); n != 0 {
		t.Fatalf("%d windows were opened", n)
	}

	// The same request from the page gets there, so the refusals above say something.
	res, err := client.Get(r.origin + "/")
	env.Must(err)
	html, err := io.ReadAll(res.Body)
	env.Must(err)
	_ = res.Body.Close()
	found := regexp.MustCompile(`name="csrf-token" content="([^"]*)"`).FindSubmatch(html)
	if found == nil {
		t.Fatalf("no token on the page: %s", html)
	}
	req, err := http.NewRequest(http.MethodPost, r.origin+path, nil)
	env.Must(err)
	req.Header.Set("Origin", r.origin)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-CSRF-TOKEN", string(found[1]))
	res, err = client.Do(req)
	env.Must(err)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK || w.opened.Load() != 1 {
		t.Errorf("from the page: %d, %d windows", res.StatusCode, w.opened.Load())
	}
}
