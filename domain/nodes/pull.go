package nodes

import "context"

// The two ways a run that was to be merged ends.
const (
	PullMerged = "pull.merged"
	PullLeft   = "pull.left"
)

// Pull records how the pull request of a run that was to be merged ended: merged, or left open
// with the reason. The first word stands.
func (e *Engine) Pull(ctx context.Context, run string, merged bool, reason string) error {
	kind := PullLeft
	if merged {
		kind = PullMerged
	}
	return e.once(ctx, run, kind, reason, PullMerged, PullLeft)
}
