package claudecode

import (
	"context"

	"github.com/fapost-reel/reel/domain/verify"
)

// access is what the checks of an attempt reach: what the project asks for, but closed while Reel
// cannot say which ports are its own.
func (a *attempt) access() (access, note string, ports []int) {
	asked := a.request.Checks.Access
	if asked != "open" {
		return asked, "", nil
	}
	if a.runtime.OwnPorts != nil {
		ports = a.runtime.OwnPorts()
	}
	if len(ports) == 0 {
		return "closed", "The project asks for Open, but Reel does not know its own ports yet.", nil
	}
	return asked, "", ports
}

// alone waits until no other attempt holds what is named: all open checks share this machine's
// loopback, and two that take one port fail each other; two in one container share its databases.
// The wait ends with ctx.
func (a *attempt) alone(ctx context.Context, what, waiting string) (release func(), err error) {
	r := a.runtime
	r.slotsMu.Lock()
	if r.slots == nil {
		r.slots = map[string]chan struct{}{}
	}
	slot := r.slots[what]
	if slot == nil {
		slot = make(chan struct{}, 1)
		r.slots[what] = slot
	}
	r.slotsMu.Unlock()
	release = func() { <-slot }
	select {
	case slot <- struct{}{}:
		return release, nil
	default:
	}
	a.emit("checks", waiting)
	select {
	case slot <- struct{}{}:
		return release, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// checkAccess is what a request to the checks says of their access.
type checkAccess struct {
	access, note string
	ports        []int
}

func (c checkAccess) set(req *verify.Request, toCI bool) {
	req.Access, req.AccessNote, req.ToCI = c.access, c.note, toCI
}
