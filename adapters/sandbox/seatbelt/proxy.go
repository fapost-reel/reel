// Package seatbelt runs the processes of nodes under macOS Seatbelt. The proxy is the part that
// needs no macOS: the profile filters the network by port only, so the names are checked here.
package seatbelt

import (
	"bufio"
	"errors"
	"io"
	"net"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	headerLimit = 16 << 10
	headerWait  = 30 * time.Second
	dialWait    = 20 * time.Second
)

type dialer func(network, address string) (net.Conn, error)

// gate guards the names that only one process reaches. ask says why the other end of a connection
// is not it, "" when it is, and nobody is it without ask.
type gate struct {
	own     []string
	ask     func(client net.Conn, host string) (why string)
	refused func(host, why string) // may be nil
}

// proxy answers CONNECT for port 443 of exactly the listed hosts and 403 for everything else.
type proxy struct {
	listener net.Listener
	hosts    []string
	gate     gate
	dial     dialer

	mu     sync.Mutex
	open   map[net.Conn]bool
	closed bool
}

func startProxy(hosts []string, dial dialer) (*proxy, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	return serveProxy(listener, hosts, gate{}, dial), nil
}

// serveProxy is a proxy on a listener that is there.
func serveProxy(listener net.Listener, hosts []string, own gate, dial dialer) *proxy {
	if dial == nil {
		dial = (&net.Dialer{Timeout: dialWait}).Dial
	}
	own.own = slices.Clone(own.own)
	p := &proxy{listener: listener, hosts: slices.Clone(hosts), gate: own, dial: dial, open: map[net.Conn]bool{}}
	go p.serve()
	return p
}

// gone says whether the proxy is closed.
func (p *proxy) gone() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.closed
}

func (p *proxy) addr() string { return p.listener.Addr().String() }

// Close drops the listener and every tunnel: nothing of the attempt keeps a way out.
func (p *proxy) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil
	}
	p.closed = true
	err := p.listener.Close()
	for c := range p.open {
		err = errors.Join(err, c.Close())
	}
	return err
}

// keep registers a connection so that Close finds it, or closes it if that is already over.
func (p *proxy) keep(c net.Conn) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		c.Close()
		return false
	}
	p.open[c] = true
	return true
}

func (p *proxy) drop(c net.Conn) {
	p.mu.Lock()
	delete(p.open, c)
	p.mu.Unlock()
	c.Close()
}

func (p *proxy) serve() {
	for {
		client, err := p.listener.Accept()
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil {
			time.Sleep(10 * time.Millisecond)
			continue
		}
		if p.keep(client) {
			go p.handle(client)
		}
	}
}

func (p *proxy) handle(client net.Conn) {
	defer p.drop(client)
	client.SetDeadline(time.Now().Add(headerWait))
	request := bufio.NewReaderSize(client, headerLimit)
	first, ok := readHeader(request)
	if !ok {
		return
	}
	method, rest, _ := strings.Cut(first, " ")
	target, _, _ := strings.Cut(rest, " ")
	// Exact names only: a suffix match would let a lookalike domain through.
	host, port, err := net.SplitHostPort(target)
	if method != "CONNECT" || err != nil || port != "443" || !p.opens(client, host) {
		io.WriteString(client, "HTTP/1.1 403 Forbidden\r\n\r\n")
		return
	}
	upstream, err := p.dial("tcp", net.JoinHostPort(host, port))
	if err != nil {
		io.WriteString(client, "HTTP/1.1 502 Bad Gateway\r\n\r\n")
		return
	}
	if !p.keep(upstream) {
		return
	}
	defer p.drop(upstream)
	if _, err := io.WriteString(client, "HTTP/1.1 200 Connection established\r\n\r\n"); err != nil {
		return
	}
	client.SetDeadline(time.Time{})
	done := make(chan struct{}, 2)
	// The reader holds whatever came along with the header.
	go func() { io.Copy(upstream, request); done <- struct{}{} }()
	go func() { io.Copy(client, upstream); done <- struct{}{} }()
	<-done
}

// opens says whether the host is reached by whoever is at the other end of client. A name that is
// both is guarded.
func (p *proxy) opens(client net.Conn, host string) bool {
	if !slices.Contains(p.gate.own, host) {
		return slices.Contains(p.hosts, host)
	}
	if p.gate.ask == nil {
		return false
	}
	why := p.gate.ask(client, host)
	// Told before the answer, so that it is there when the program learns of the refusal.
	if why != "" && p.gate.refused != nil {
		p.gate.refused(host, why)
	}
	return why == ""
}

// readHeader returns the request line of a header that ends within the limit.
func readHeader(r *bufio.Reader) (first string, ok bool) {
	for total := 0; total <= headerLimit; {
		line, err := r.ReadSlice('\n')
		if err != nil {
			return "", false
		}
		total += len(line)
		if string(line) == "\r\n" {
			return first, first != ""
		}
		if first == "" {
			first = strings.TrimRight(string(line), "\r\n")
		}
	}
	return "", false
}
