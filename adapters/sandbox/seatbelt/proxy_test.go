package seatbelt

import (
	"bufio"
	"errors"
	"io"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestProxyExactHosts(t *testing.T) {
	t.Parallel()
	// The upstream echoes, so that a tunnel is told from an answer of the proxy itself.
	upstream, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { upstream.Close() })
	go func() {
		for {
			c, err := upstream.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); io.Copy(c, c) }()
		}
	}()
	dialed := make(chan string, 16)
	p, err := startProxy([]string{"api.example.invalid"}, func(_, address string) (net.Conn, error) {
		dialed <- address
		return net.Dial("tcp", upstream.Addr().String())
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.Close() })

	ask := func(request string) (net.Conn, *bufio.Reader, string) {
		t.Helper()
		c, err := net.Dial("tcp", p.addr())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		c.SetDeadline(time.Now().Add(5 * time.Second))
		io.WriteString(c, request)
		r := bufio.NewReader(c)
		line, _ := r.ReadString('\n')
		return c, r, line
	}

	for _, target := range []string{
		"CONNECT api.example.invalid:80", "CONNECT api.example.invalid:8443", "CONNECT api.example.invalid",
		"CONNECT api.example.invalid.evil.invalid:443", "CONNECT evilapi.example.invalid:443",
		"CONNECT example.invalid:443", "CONNECT sub.api.example.invalid:443", "CONNECT api.example.invalid.:443",
		"CONNECT API.EXAMPLE.INVALID:443", "CONNECT 127.0.0.1:443", "GET api.example.invalid:443",
	} {
		if _, _, line := ask(target + " HTTP/1.1\r\n\r\n"); !strings.Contains(line, " 403 ") {
			t.Errorf("%s: answered %q, want 403", target, line)
		}
	}
	if len(dialed) != 0 {
		t.Fatalf("a refused request was dialed: %s", <-dialed)
	}

	// The listed host on 443 goes through, bytes sent along with the header included.
	c, r, line := ask("CONNECT api.example.invalid:443 HTTP/1.1\r\nHost: x\r\n\r\nearly\n")
	if !strings.Contains(line, " 200 ") {
		t.Fatalf("the listed host was answered %q", line)
	}
	r.ReadString('\n')
	if echo, _ := r.ReadString('\n'); echo != "early\n" {
		t.Fatalf("echo %q", echo)
	}
	if got := <-dialed; got != "api.example.invalid:443" {
		t.Fatalf("dialed %q", got)
	}

	// A header without end is cut off.
	if _, _, line := ask("CONNECT api.example.invalid:443 HTTP/1.1\r\nX: " + strings.Repeat("a", 64<<10) + "\r\n\r\n"); strings.Contains(line, " 200 ") {
		t.Error("an oversized header was accepted")
	}

	// Closing drops the live tunnel and the listener.
	p.Close()
	if _, err := r.ReadByte(); err == nil {
		t.Error("the tunnel outlived the proxy")
	}
	c.Close()
	// Asked of the listener: the freed port may be somebody else's by now.
	if _, err := p.listener.Accept(); !errors.Is(err, net.ErrClosed) {
		t.Errorf("the proxy still listens: %v", err)
	}
}

// Who a guarded name is for is told by ask alone, and a name in both lists is guarded.
func TestProxyGuardsItsOwnNames(t *testing.T) {
	t.Parallel()
	type told struct{ host, why string }
	refused := make(chan told, 8)
	var why atomic.Value
	why.Store("not the command")
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	// Nothing is dialled: an answer of 502 is one that was let through.
	none := func(string, string) (net.Conn, error) { return nil, errors.New("no network in a test") }
	p := serveProxy(listener, []string{"own.example.invalid", "free.example.invalid"}, gate{
		own:     []string{"own.example.invalid"},
		ask:     func(net.Conn, string) string { return why.Load().(string) },
		refused: func(host, why string) { refused <- told{host, why} },
	}, none)
	t.Cleanup(func() { p.Close() })
	nobody, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	unasked := serveProxy(nobody, nil, gate{own: []string{"own.example.invalid"}}, none)
	t.Cleanup(func() { unasked.Close() })

	want := func(p *proxy, target, status string) {
		t.Helper()
		c, err := net.Dial("tcp", p.addr())
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(5 * time.Second))
		io.WriteString(c, "CONNECT "+target+" HTTP/1.1\r\n\r\n")
		if line, _ := bufio.NewReader(c).ReadString('\n'); !strings.Contains(line, " "+status+" ") {
			t.Errorf("%s: answered %q, want %s", target, line, status)
		}
	}
	want(p, "own.example.invalid:443", "403")
	want(p, "own.example.invalid:80", "403") // no port of anybody's, and nothing to tell
	want(p, "free.example.invalid:443", "502")
	if got := <-refused; got != (told{"own.example.invalid", "not the command"}) || len(refused) != 0 {
		t.Errorf("told %v and %d more", got, len(refused))
	}
	why.Store("")
	want(p, "own.example.invalid:443", "502")
	if len(refused) != 0 {
		t.Errorf("told of the command: %v", <-refused)
	}
	// With nobody to ask, the name is nobody's.
	want(unasked, "own.example.invalid:443", "403")
}
