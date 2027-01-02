// Package daemon runs what "reel serve" is: one process per data directory that serves the page
// behind the door on localhost and gives a way in on a unix socket.
package daemon

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"time"
)

// Host is the name the page is served under. A cookie does not tell ports apart, so under a bare
// address every local server would be sent the token.
const Host = "reel.localhost"

// Options say what a daemon serves.
type Options struct {
	Dir  string // data directory
	Port int    // 0 lets the system choose, for tests
	// Build makes what is behind the door for an origin such as http://reel.localhost:4747. What
	// it returns is closed when the daemon stops, and its context ends then. It takes over the
	// connection of a WebSocket, so closing those is its part.
	Build func(ctx context.Context, origin string) (http.Handler, func() error, error)
	// Tools makes what is behind the tools socket, once Build has returned. Without it there is no
	// such socket. No door stands before it and it must give no way into the page: the data directory
	// lets the caller in.
	Tools func() http.Handler
	Log   *slog.Logger
	Ready func(origin string) // called once it serves; may be nil
	// About answers the other line over the socket; nil does not know the question. It is asked only
	// after Build returned.
	About func(context.Context) (About, error)
	// Token is that of the page, handed down by who started this daemon; empty, one is made.
	Token string
	// Stop answers the follower over the socket: what is under way, else nothing and the daemon ends.
	// nil does not know the question. It is asked only after Build returned.
	Stop func(context.Context) (underWay []string, err error)
	// Back goes back to the build before, for "reel back"; nil does not know the question. It is asked
	// only after Build returned.
	Back func(context.Context) error

	now    func() time.Time // for tests
	listen listener         // for tests
}

type listener = func(network, address string) (net.Listener, error)

const (
	// grace is what a request is given to end when the daemon stops.
	grace      = 5 * time.Second
	readHeader = 10 * time.Second
)

// Serve serves until ctx ends.
func Serve(ctx context.Context, o Options) (err error) {
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.now == nil {
		o.now = time.Now
	}
	if o.listen == nil {
		o.listen = net.Listen
	}
	sock, err := socketPath(o.Dir)
	if err != nil {
		return err
	}
	toolsSock, err := pathOf(o.Dir, toolsSocketName)
	if err != nil && o.Tools != nil {
		return err
	}
	if err := ownerOnly(o.Dir); err != nil {
		return err
	}
	// The lock comes first: whoever holds it may take a socket that was left behind for its own,
	// and nobody else opens the database.
	unlock, err := lockDir(o.Dir)
	if err != nil {
		return err
	}
	defer unlock()

	web, err := loopback(o.listen, o.Port, o.Log)
	if err != nil {
		return err
	}
	// A server that has taken a listener closes it itself; closing it twice does no harm.
	defer func() {
		for _, l := range web {
			_ = l.Close()
		}
	}()
	host := net.JoinHostPort(Host, strconv.Itoa(web[0].Addr().(*net.TCPAddr).Port))
	origin := "http://" + host

	built, cancel := context.WithCancel(ctx)
	handler, closer, err := o.Build(built, origin)
	if err != nil {
		cancel()
		return err
	}
	defer func() {
		cancel()
		if closer != nil {
			err = errors.Join(err, closer())
		}
	}()
	d := newDoor(origin, host, handler, o.now)
	if o.Token != "" {
		d.token = o.Token
	}

	commands, err := listenSocket(sock)
	if err != nil {
		return err
	}
	// Closing it removes the socket, while the lock is still held.
	defer commands.Close()

	// A listener of its own and a server of its own: no route of the door's socket is on it.
	var toolsListener net.Listener
	var toolsHandler http.Handler
	if o.Tools != nil {
		toolsHandler = o.Tools()
		if toolsListener, err = listenSocket(toolsSock); err != nil {
			return err
		}
		defer toolsListener.Close()
	}

	errorLog := slog.NewLogLogger(o.Log.Handler(), slog.LevelError)
	// The server would answer "OPTIONS *" itself, past the door.
	page := &http.Server{Handler: d, ReadHeaderTimeout: readHeader, ErrorLog: errorLog, DisableGeneralOptionsHandler: true}
	control := &http.Server{Handler: commandsOf(d, o.About, o.Stop, o.Back), ReadHeaderTimeout: readHeader, ErrorLog: errorLog}
	served := len(web) + 1
	servers := []*http.Server{control, page}
	if toolsListener != nil {
		served++
		servers = append(servers, &http.Server{Handler: toolsHandler, ReadHeaderTimeout: readHeader, ErrorLog: errorLog, DisableGeneralOptionsHandler: true})
	}
	failed := make(chan error, served)
	for _, l := range web {
		go func() { failed <- page.Serve(l) }()
	}
	go func() { failed <- control.Serve(commands) }()
	if toolsListener != nil {
		go func() { failed <- servers[len(servers)-1].Serve(toolsListener) }()
	}
	o.Log.Info("reel serves", "origin", origin)
	if o.Ready != nil {
		o.Ready(origin)
	}

	select {
	case <-ctx.Done():
	case err = <-failed:
		served--
	}
	last, done := context.WithTimeout(context.Background(), grace)
	defer done()
	for _, s := range servers {
		if s.Shutdown(last) != nil {
			_ = s.Close()
		}
	}
	for range served {
		<-failed
	}
	return err
}
