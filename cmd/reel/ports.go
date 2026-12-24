package main

import (
	"net/url"
	"strconv"
	"sync/atomic"
)

// ownPorts are the ports the daemon listens on, which no check of a project reaches: the page's and
// Reverb's. The proxies are the sandbox's to close.
type ownPorts struct{ page, reverb atomic.Int64 }

// serving takes the page's port from the origin it is served at.
func (p *ownPorts) serving(origin string) {
	if u, err := url.Parse(origin); err == nil {
		if port, err := strconv.Atoi(u.Port()); err == nil {
			p.page.Store(int64(port))
		}
	}
}

func (p *ownPorts) inner(port int) { p.reverb.Store(int64(port)) }

// list is both, or none while one is not known.
func (p *ownPorts) list() []int {
	page, reverb := int(p.page.Load()), int(p.reverb.Load())
	if page == 0 || reverb == 0 {
		return nil
	}
	return []int{page, reverb}
}
