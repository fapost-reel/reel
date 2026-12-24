package nodes_test

import (
	"context"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/nodes"
)

// stopped is a reading during which the caller gives up, as at the daemon's stop.
type stopped struct{ stop context.CancelFunc }

func (s stopped) Reading(ctx context.Context, _, _, _, _ string) (nodes.Reading, error) {
	s.stop()
	return nodes.Reading{}, ctx.Err()
}

// A reading that was cut off is not told as one that ran out of its time.
func TestACancelledReadingIsNoTimeout(t *testing.T) {
	h, f := mirrored(t, nodes.Stops)
	h.reading(nodes.Stops)
	h.send(clean())
	f.files.FailReview(context.Canceled)
	h.send(clean())
	h.goTo("verify")
	f.files.FailReview(nil)
	ctx, stop := context.WithCancel(h.ctx)
	defer stop()
	h.engine.Reader = stopped{stop}
	h.must(h.engine.Recover(ctx, nil))
	said := h.journaled(nodes.ReviewNotWritten)
	if reason := said[len(said)-1].Reason; !strings.Contains(reason, "cannot be taken") {
		t.Errorf("%q", reason)
	}
}
