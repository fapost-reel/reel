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

// alone waits until no other open checks run: all share this machine's loopback, and two that take
// one port fail each other. The wait ends with ctx.
func (a *attempt) alone(ctx context.Context) (release func(), err error) {
	r := a.runtime
	r.openOnce.Do(func() { r.openSlot = make(chan struct{}, 1) })
	release = func() { <-r.openSlot }
	select {
	case r.openSlot <- struct{}{}:
		return release, nil
	default:
	}
	a.emit("checks", "waiting for the checks of another open run to end")
	select {
	case r.openSlot <- struct{}{}:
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
