package daemon

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strconv"
	"syscall"
)

// attempts is how often a port that the system chose for IPv4 may turn out to be taken on IPv6.
const attempts = 10

// loopback listens on one port of both loopback addresses. A browser may try either one for a name
// under localhost, so whoever held the other would be sent the cookie. A machine without the IPv6
// loopback has only the first to give.
func loopback(listen listener, port int, log *slog.Logger) ([]net.Listener, error) {
	busy := func(p int) error {
		return fmt.Errorf("daemon: the port %d is busy; choose another with --port", p)
	}
	for tried := 1; ; tried++ {
		four, err := listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		if errors.Is(err, syscall.EADDRINUSE) {
			return nil, busy(port)
		}
		if err != nil {
			return nil, err
		}
		taken := four.Addr().(*net.TCPAddr).Port
		six, err := listen("tcp6", net.JoinHostPort("::1", strconv.Itoa(taken)))
		switch {
		case err == nil:
			return []net.Listener{four, six}, nil
		case errors.Is(err, syscall.EADDRNOTAVAIL), errors.Is(err, syscall.EAFNOSUPPORT):
			log.Warn("no IPv6 loopback, so only 127.0.0.1 is served", "error", err)
			return []net.Listener{four}, nil
		}
		_ = four.Close()
		switch {
		case !errors.Is(err, syscall.EADDRINUSE):
			return nil, err
		case port != 0:
			return nil, busy(port)
		case tried == attempts:
			return nil, fmt.Errorf("daemon: no port is free on both 127.0.0.1 and ::1 after %d tries; choose one with --port", attempts)
		}
	}
}
