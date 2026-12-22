package daemon

import (
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// foreign is another program on the IPv6 loopback, on a port that is free on IPv4.
func foreign(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skipf("this machine has no IPv6 loopback: %v", err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return l.Addr().(*net.TCPAddr).Port
}

// A browser may try ::1 first for a name under localhost, and would hand whoever listens there the
// cookie.
func TestNobodyElseGetsTheOtherLoopback(t *testing.T) {
	port := foreign(t)
	if why := fails(t, Options{Dir: dataDir(t), Port: port}); !strings.Contains(why, "busy") || !strings.Contains(why, "--port") {
		t.Errorf("a port taken on ::1: %q", why)
	}
	l, err := net.Listen("tcp4", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatalf("the refused daemon still holds its IPv4 port: %v", err)
	}
	_ = l.Close()

	d := start(t, Options{})
	token := d.enter()
	for name, c := range map[string]struct {
		q    request
		want int
	}{
		"without the token": {request{path: "/"}, http.StatusUnauthorized},
		"a stranger":        {request{path: "/", host: "[::1]:" + d.port, token: token}, http.StatusForbidden},
		"with the token":    {request{path: "/", token: token}, http.StatusOK},
	} {
		c.q.at = "::1"
		if got := d.do(c.q); got.status != c.want {
			t.Errorf("on ::1 %s: %d, want %d", name, got.status, c.want)
		}
	}
}

func TestLoopbackListeners(t *testing.T) {
	// failing answers an IPv6 listen with why, the first times it is asked.
	failing := func(why error, times int, asked *[]string) listener {
		return func(network, address string) (net.Listener, error) {
			*asked = append(*asked, network)
			if network == "tcp6" {
				if times > 0 {
					times--
					return nil, &net.OpError{Op: "listen", Err: why}
				}
				// Stands for ::1, so that this runs where there is none.
				return net.Listen("tcp4", "127.0.0.1:0")
			}
			return net.Listen(network, address)
		}
	}
	for name, c := range map[string]struct {
		why    error
		times  int
		port   bool
		want   int // listeners
		tries  int
		logged string
	}{
		"both":                             {want: 2, tries: 1},
		"a taken port is chosen again":     {why: syscall.EADDRINUSE, times: 2, want: 2, tries: 3},
		"not for ever":                     {why: syscall.EADDRINUSE, times: 1000, tries: 10},
		"a fixed port is not changed":      {why: syscall.EADDRINUSE, times: 1000, port: true, tries: 1},
		"no address":                       {why: syscall.EADDRNOTAVAIL, times: 1000, want: 1, tries: 1, logged: "IPv6"},
		"no family":                        {why: syscall.EAFNOSUPPORT, times: 1000, want: 1, tries: 1, logged: "IPv6"},
		"another failure is not passed by": {why: syscall.EACCES, times: 1000, tries: 1},
	} {
		log := &buffer{}
		var asked []string
		port := 0
		if c.port {
			l, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			port = l.Addr().(*net.TCPAddr).Port
			_ = l.Close()
		}
		list, err := loopback(failing(c.why, c.times, &asked), port, slog.New(slog.NewTextHandler(log, nil)))
		tries := strings.Count(strings.Join(asked, " "), "tcp6")
		if len(list) != c.want || (err != nil) != (c.want == 0) || tries != c.tries {
			t.Errorf("%s: %d listeners, %v, %d tries", name, len(list), err, tries)
		}
		if !strings.Contains(log.String(), c.logged) || c.logged == "" && log.Len() > 0 {
			t.Errorf("%s: logged %q", name, log.String())
		}
		for _, l := range list {
			_ = l.Close()
		}
	}
}
