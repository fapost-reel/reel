package daemon

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

// post asks a socket of the data folder and returns the status and the body.
func post(t *testing.T, dir, name, path string) (int, string) {
	t.Helper()
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		at, err := pathOf(dir, name)
		if err != nil {
			return nil, err
		}
		return (&net.Dialer{}).DialContext(ctx, "unix", at)
	}}}
	res, err := client.Post("http://reel"+path, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, strings.TrimSpace(string(body))
}

func noTools() http.Handler { return http.NotFoundHandler() }

// The follower's command is on the socket of the person's commands alone: a daemon that was not
// given it does not know it, and neither the page nor the tools' socket does.
func TestStopIsOnTheSocketAlone(t *testing.T) {
	plain := start(t, Options{Tools: noTools})
	if status, _ := post(t, plain.dir, socketName, "/stop"); status != http.StatusNotFound {
		t.Error("a daemon that was given none answers", status)
	}
	if _, err := Connect(plain.dir).StopIfIdle(context.Background()); !errors.Is(err, ErrNoStop) {
		t.Error(err)
	}

	var asked atomic.Int32
	var busy atomic.Bool
	var fails atomic.Bool
	d := start(t, Options{Tools: noTools, Stop: func(context.Context) ([]string, error) {
		asked.Add(1)
		switch {
		case fails.Load():
			return nil, errors.New("the records cannot be read")
		case busy.Load():
			return []string{"dialog"}, nil
		}
		return nil, nil
	}})
	if status, _ := post(t, d.dir, toolsSocketName, "/stop"); status != http.StatusNotFound {
		t.Error("the tools' socket answers", status)
	}
	// Behind the door it is the application's address, whatever that makes of it.
	if got := d.do(request{method: "POST", path: "/stop", origin: str(d.origin)}); got.status != http.StatusUnauthorized {
		t.Error("the page without the token:", got.status)
	}
	d.do(request{method: "POST", path: "/stop", origin: str(d.origin), token: d.enter()})
	if asked.Load() != 0 {
		t.Fatal("it was asked")
	}
	busy.Store(true)
	if got, err := Connect(d.dir).StopIfIdle(context.Background()); err != nil || !slices.Equal(got, []string{"dialog"}) {
		t.Error(got, err)
	}
	busy.Store(false)
	if status, body := post(t, d.dir, socketName, "/stop"); status != http.StatusOK || body != `{"underWay":[]}` {
		t.Error(status, body)
	}
	fails.Store(true)
	if _, err := Connect(d.dir).StopIfIdle(context.Background()); err == nil || !strings.Contains(err.Error(), "cannot be read") {
		t.Error(err)
	}
}

// A token handed to the daemon lets in what an earlier daemon on the port let in; without one each
// makes its own.
func TestAGivenToken(t *testing.T) {
	d := start(t, Options{Token: "handed-down"})
	if got := d.enter(); got != "handed-down" {
		t.Error(got)
	}
	if got := d.do(request{path: "/", token: "handed-down"}); got.status != http.StatusOK {
		t.Error(got.status)
	}
	own := start(t, Options{})
	if got := own.enter(); got == "" || got == "handed-down" {
		t.Error(got)
	}
	if got := own.do(request{path: "/", token: ""}); got.status != http.StatusUnauthorized {
		t.Error(got.status)
	}
}
