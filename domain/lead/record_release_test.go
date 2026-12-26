package lead_test

import (
	"testing"
	"testing/synctest"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/nodes"
)

// shippedRelease is a release of 1.1.0 that was sent, said yes to and merged.
func shippedRelease(t *testing.T) (p *preparing, r nodes.Run, stop func()) {
	t.Helper()
	p, r, _, stop = sendingRelease(t, func(p *preparing, r nodes.Run) {
		p.outbox.state.Head = release
		p.raises(r.Task, artifacts.VersionChange{Known: true, File: "VERSION", Old: "1.0.0", New: "1.1.0"})
		p.releasesBy(p.agent.do)
	})
	p.yes(r)
	settle()
	p.mergedUnasked(r.ID)
	return p, r, stop
}

// What Reel says of the last release it merged carries the commit it sent, its number and the tags
// it was of.
func TestTheRecordOfAReleaseSaysWhatItWas(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, _, stop := shippedRelease(t)
		defer stop()
		_, err := p.leading().ReadRelease(p.ctx, p.project, nil, nil)
		p.must(err)
		got := p.origin.known
		if got.Through != base || got.Request != 1 || got.Sent != release || got.Number != "1.1.0" || got.Prefix == nil || *got.Prefix != "v" {
			t.Errorf("%+v", got)
		}
	})
}
