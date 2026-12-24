package sqlite

import (
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

// The mark of the access is kept with the route a run pinned, the setting with its project.
func TestTheAccessOfTheChecksIsStored(t *testing.T) {
	t.Parallel()
	route := processtest.Route(process.T1)
	for i := range route.Stages {
		route.Stages[i].Access = i == 2
	}
	kept := encodeRoute(route)
	got, err := decodeRoute(kept)
	if err != nil || !got.Stages[2].Access || got.Stages[0].Access || strings.Count(kept, `"access":true`) != 1 {
		t.Errorf("%+v, %v\n%s", got.Stages, err, kept)
	}
	f := newFixture(t)
	f.must(f.engine.SetCheckAccess(f.ctx, f.project.ID, nodes.Open))
	f.read(func(tx nodes.Tx) error {
		p, err := tx.Project(f.project.ID)
		if p.Access != nodes.Open {
			t.Errorf("kept %q", p.Access)
		}
		return err
	})
}
