package seatbelt

// A command that reaches the loopback must not reach a proxy: that is a way off the machine, with
// another attempt's hosts. A profile is fixed when its command starts, so the ports of the proxies
// that may come are taken and closed to it beforehand, and a proxy beyond them waits.

import (
	"context"
	"fmt"
	"net"
	"slices"
	"time"
)

func listen() (net.Listener, error) { return net.Listen("tcp", "127.0.0.1:0") }

func port(l net.Listener) int { return l.Addr().(*net.TCPAddr).Port }

// reach marks the attempt as one that reaches the loopback, until it is stopped, and gives the ports
// its command may not: those of every proxy that is open and those taken for the ones to come.
func (s *Sandbox) reach(attempt string) ([]int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	// A port added while another command reaches the loopback would be open to that one.
	for len(s.reaching) == 0 && len(s.reserve) < s.spare {
		l, err := listen()
		if err != nil {
			return nil, fmt.Errorf("seatbelt: a port cannot be taken for a proxy: %w", err)
		}
		s.reserve = append(s.reserve, l)
	}
	s.reaching[attempt] = true
	// It runs again, so a Stop that failed before says nothing of it.
	delete(s.unended, attempt)
	var ports []int
	for _, l := range s.reserve {
		ports = append(ports, port(l))
	}
	s.live = slices.DeleteFunc(s.live, (*proxy).gone)
	for _, p := range s.live {
		ports = append(ports, port(p.listener))
	}
	return ports, nil
}

// left forgets that the attempt reaches the loopback; no process of it may be left.
func (s *Sandbox) left(attempt string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.forget(attempt)
}

// forget is left for one who holds s.mu.
func (s *Sandbox) forget(attempt string) {
	delete(s.unended, attempt)
	if s.reaching[attempt] {
		delete(s.reaching, attempt)
		close(s.freed)
		s.freed = make(chan struct{})
	}
}

// lookAgain forgets the attempts whose Stop failed and of which no process is left by now, by the
// proof of Stop: nobody else may ask again, and they would hold the proxies until Reel restarts. One
// with a process left, or one that no Stop has failed, stays.
func (s *Sandbox) lookAgain(ctx context.Context) {
	s.mu.Lock()
	if s.looking {
		s.mu.Unlock()
		return
	}
	s.looking = true
	asked := map[string]*int{}
	for attempt, failed := range s.unended {
		// A command that was killed and has not ended is one that is left.
		if !slices.ContainsFunc(s.commands[attempt], func(p *process) bool { return !p.over() }) {
			asked[attempt] = failed
		}
	}
	s.mu.Unlock()
	// The kernel is asked with nothing held.
	var gone []string
	for attempt := range asked {
		if alive, err := s.sweep(ctx, attempt, false); !alive && err == nil {
			gone = append(gone, attempt)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.looking = false
	for _, attempt := range gone {
		// Not one that ran or was stopped again in the meantime.
		if s.unended[attempt] == asked[attempt] {
			delete(s.commands, attempt)
			s.forget(attempt)
		}
	}
}

// wayOut starts the proxy of a command: on a port that was taken for it, or on any free one while no
// command reaches the loopback. Else it waits for that, as long as ctx lets it.
func (s *Sandbox) wayOut(ctx context.Context, hosts []string, own gate) (*proxy, error) {
	for {
		s.mu.Lock()
		var listener net.Listener
		var err error
		switch {
		case len(s.reserve) > 0:
			listener, s.reserve = s.reserve[0], s.reserve[1:]
		case len(s.reaching) == 0:
			listener, err = listen()
		}
		if listener != nil {
			p := serveProxy(listener, hosts, own, s.dial)
			s.live = append(slices.DeleteFunc(s.live, (*proxy).gone), p)
			s.mu.Unlock()
			return p, nil
		}
		freed := s.freed
		s.mu.Unlock()
		if err != nil {
			return nil, err
		}
		select {
		case <-freed:
		case <-time.After(time.Second):
			s.lookAgain(ctx)
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}
