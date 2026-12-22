package nodes

import (
	"fmt"

	"github.com/fapost-reel/reel/domain/executors"
)

// failuresToSuspend is how many failed autopilot runs in a row stop the autopilot.
const failuresToSuspend = 3

// suspendsAt reports whether a failure of this kind would hit every next task the same way.
func suspendsAt(kind executors.ErrorKind) bool {
	return kind == executors.Configuration || kind == executors.Authentication
}

// runFailed counts a failed autopilot run.
func (p *Project) runFailed() {
	p.Failures++
	if p.Failures >= failuresToSuspend && p.Suspended == "" {
		p.Suspended = fmt.Sprintf("%d runs failed in a row", p.Failures)
	}
}
