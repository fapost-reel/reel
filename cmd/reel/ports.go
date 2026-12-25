package main

import (
	"net/url"
	"strconv"
	"sync/atomic"
)

// ownPorts are the ports the daemon listens on, which no check of a project reaches: the page's and
// Reverb's. The proxies are the sandbox's to close.
type ownPorts struct {
	page, reverb atomic.Int64
	// beside gives the ports of the other line, asked each time, and reports false where it runs and
	// its ports are not known. nil is no other line. It is set before any run is led.
	beside func() (ports []int, known bool)
}

// serving takes the page's port from the origin it is served at.
func (p *ownPorts) serving(origin string) {
	if u, err := url.Parse(origin); err == nil {
		if port, err := strconv.Atoi(u.Port()); err == nil {
			p.page.Store(int64(port))
		}
	}
}

func (p *ownPorts) inner(port int) { p.reverb.Store(int64(port)) }

// list is both and those of the other line, or none while one is not known.
func (p *ownPorts) list() []int {
	page, reverb := int(p.page.Load()), int(p.reverb.Load())
	if page == 0 || reverb == 0 {
		return nil
	}
	ports := []int{page, reverb}
	if p.beside == nil {
		return ports
	}
	others, known := p.beside()
	if !known {
		return nil
	}
	return append(ports, others...)
}
