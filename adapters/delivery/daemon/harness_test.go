package daemon

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// dataDir is short: a path of a unix socket is limited, and t.TempDir on macOS is past it. Where even
// the folder for temporary files is too long, as in a node, it is /tmp: a sandbox that closes it
// refuses the test, which says more than a path that does not fit.
func dataDir(t *testing.T) string {
	t.Helper()
	d, err := os.MkdirTemp("", "reel")
	if err == nil {
		if _, long := socketPath(filepath.Join(d, "data")); long != nil {
			_ = os.Remove(d)
			d, err = os.MkdirTemp("/tmp", "reel")
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(d) })
	return filepath.Join(d, "data")
}

// app is what stands behind the door: it counts what got through, and a request to upgrade gets the
// connection itself and one line back.
type app struct{ reached atomic.Int32 }

func (a *app) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.reached.Add(1)
	if r.Header.Get("Upgrade") == "" {
		_, _ = io.WriteString(w, "app "+r.URL.Path)
		return
	}
	conn, rw, err := http.NewResponseController(w).Hijack()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer conn.Close()
	_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n")
	_ = rw.Flush()
	line, _ := rw.ReadString('\n')
	_, _ = rw.WriteString("echo " + line)
	_ = rw.Flush()
}

type daemon struct {
	t                       *testing.T
	dir, origin, host, port string
	app                     *app
	stop                    func() error
	closed                  atomic.Bool
}

// start serves the fake app and waits until the daemon says it is ready.
func start(t *testing.T, o Options) *daemon {
	t.Helper()
	d := &daemon{t: t, app: &app{}}
	if o.Dir == "" {
		o.Dir = dataDir(t)
	}
	d.dir = o.Dir
	if o.Build == nil {
		o.Build = func(context.Context, string) (http.Handler, func() error, error) {
			return d.app, func() error { d.closed.Store(true); return nil }, nil
		}
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	ready := make(chan string, 1)
	o.Ready = func(origin string) { ready <- origin }
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Serve(ctx, o) }()
	var stopped bool
	d.stop = func() error {
		if stopped {
			return nil
		}
		stopped = true
		cancel()
		select {
		case err := <-done:
			return err
		case <-time.After(10 * time.Second):
			t.Fatal("the daemon does not stop")
			return nil
		}
	}
	select {
	case d.origin = <-ready:
	case err := <-done:
		t.Fatalf("the daemon did not start: %v", err)
	}
	t.Cleanup(func() { _ = d.stop() })
	u, err := url.Parse(d.origin)
	if err != nil {
		t.Fatal(err)
	}
	d.host, d.port = u.Host, u.Port()
	return d
}

type request struct {
	method, path, host, token string
	// at is the address to connect to; the IPv4 loopback when empty.
	at string
	// origin is sent when it is not nil, empty included.
	origin  *string
	upgrade bool
}

func str(s string) *string { return &s }

type answer struct {
	status int
	header http.Header
	body   string
	echo   string
}

// do writes the request on a connection of its own, so that the test decides every byte of Host and
// Origin and does not depend on reel.localhost resolving.
func (d *daemon) do(q request) answer {
	d.t.Helper()
	if q.at == "" {
		q.at = "127.0.0.1"
	}
	conn, err := net.Dial("tcp", net.JoinHostPort(q.at, d.port))
	if err != nil {
		d.t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if q.method == "" {
		q.method = "GET"
	}
	if q.host == "" {
		q.host = d.host
	}
	var b strings.Builder
	b.WriteString(q.method + " " + q.path + " HTTP/1.1\r\nHost: " + q.host + "\r\nContent-Length: 0\r\nAccept: text/html\r\n")
	if q.origin != nil {
		b.WriteString("Origin: " + *q.origin + "\r\n")
	}
	if q.token != "" {
		b.WriteString("Cookie: reel_" + d.port + "=" + q.token + "\r\n")
	}
	if q.upgrade {
		b.WriteString("Upgrade: websocket\r\nConnection: Upgrade\r\n\r\n")
	} else {
		b.WriteString("Connection: close\r\n\r\n")
	}
	if _, err := io.WriteString(conn, b.String()); err != nil {
		d.t.Fatal(err)
	}
	r := bufio.NewReader(conn)
	res, err := http.ReadResponse(r, &http.Request{Method: q.method})
	if err != nil {
		d.t.Fatal(err)
	}
	got := answer{status: res.StatusCode, header: res.Header}
	if res.StatusCode == http.StatusSwitchingProtocols {
		_, _ = io.WriteString(conn, "hello\n")
		got.echo, _ = r.ReadString('\n')
		return got
	}
	body, _ := io.ReadAll(res.Body)
	got.body = string(body)
	return got
}

// link asks for a one-time link over the socket, as "reel serve" does.
func (d *daemon) link() *url.URL {
	d.t.Helper()
	link, err := Connect(d.dir).Open(context.Background())
	if err != nil {
		d.t.Fatal(err)
	}
	u, err := url.Parse(link)
	if err != nil || u.Scheme+"://"+u.Host != d.origin || u.Path != "/enter" || u.Query().Get("code") == "" {
		d.t.Fatalf("the link is %q, %v", link, err)
	}
	return u
}

func tokenOf(header http.Header) string {
	for _, c := range (&http.Response{Header: header}).Cookies() {
		if strings.HasPrefix(c.Name, "reel_") {
			return c.Value
		}
	}
	return ""
}

// enter goes through the door the way a person does and returns the token of the cookie.
func (d *daemon) enter() string {
	d.t.Helper()
	got := d.do(request{path: d.link().RequestURI()})
	token := tokenOf(got.header)
	if got.status != http.StatusSeeOther || token == "" {
		d.t.Fatalf("entry answered %d with the token %q", got.status, token)
	}
	return token
}
