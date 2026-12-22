package laravel

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/bootstrap"
)

// Reverb is a server of its own on a port of its own. Browsers reach it only through the handler
// Build returns, which stands behind the daemon's door; its port answers nobody else.

// proxyHeader carries what only the proxy knows.
const proxyHeader = "X-Reel-Proxy"

const (
	reverbStarts = 10 * time.Second
	reverbPause  = time.Second
)

type inner struct{ address, secret string }

// newInner picks a free port for Reverb on the loopback interface.
func newInner() (inner, int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return inner{}, 0, err
	}
	port := l.Addr().(*net.TCPAddr).Port
	if err := l.Close(); err != nil {
		return inner{}, 0, err
	}
	return inner{address: fmt.Sprintf("127.0.0.1:%d", port), secret: rand.Text()}, port, nil
}

// guard refuses a connection that did not come through the proxy. Only the publishing API, which
// Reverb itself guards with the application's secret, goes without the header.
func (in inner) guard() web.Middleware {
	return web.MiddlewareFunc(func(r *web.Request, next web.Next) *web.Response {
		if !strings.HasPrefix(r.URL.Path, "/apps/") && subtle.ConstantTimeCompare([]byte(r.Header.Get(proxyHeader)), []byte(in.secret)) != 1 {
			return web.Abort(http.StatusForbidden)
		}
		return next(r)
	})
}

// proxy passes a browser's WebSocket on to Reverb. What a client sent under the header's name is
// replaced, and the page's cookies stay outside.
func (in inner) proxy(log *slog.Logger) http.Handler {
	target := &url.URL{Scheme: "http", Host: in.address}
	return &httputil.ReverseProxy{
		// Rewrite runs after the hop-by-hop headers are gone, so a client cannot have the
		// header removed by naming it in Connection.
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(target)
			r.Out.Header.Del("Cookie")
			r.Out.Header.Set(proxyHeader, in.secret)
		},
		ErrorLog: slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
}

// ready waits until the port refuses as Reverb behind the guard does.
func (in inner) ready(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, reverbStarts)
	defer cancel()
	client := &http.Client{Timeout: time.Second, Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}}
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+in.address+"/app/"+bootstrap.ReverbKey, nil)
		if err != nil {
			return err
		}
		res, err := client.Do(req)
		if err == nil {
			_ = res.Body.Close()
			if res.StatusCode == http.StatusForbidden {
				return nil
			}
			err = fmt.Errorf("it answered %s", res.Status)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("reverb did not start on %s: %w", in.address, err)
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// supervise keeps a server running until the context ends: one that stops is logged and started
// again after a pause.
func supervise(ctx context.Context, log *slog.Logger, pause time.Duration, run func(context.Context) error) {
	for {
		err := run(ctx)
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			err = errors.New("it returned")
		}
		log.Error("reverb stopped; starting it again", "error", err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(pause):
		}
	}
}

// reverbStart runs Reverb in this process until the context ends.
func reverbStart(app *laravel.App) func(context.Context) error {
	return func(ctx context.Context) error {
		return app.Call(ctx, console.New(nil, io.Discard, io.Discard), "reverb:start")
	}
}
