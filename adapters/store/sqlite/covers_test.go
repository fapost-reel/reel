package sqlite

import (
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

// The mark of a stage that reads covers is kept with the route a run pinned, and a route
// kept before it is read and written as it was.
func TestTheCoversMarkOfAStageIsStored(t *testing.T) {
	t.Parallel()
	route := processtest.Route(process.T1)
	for i := range route.Stages {
		route.Stages[i].Covers = i == 2
	}
	kept := encodeRoute(route)
	got, err := decodeRoute(kept)
	if err != nil || !got.Stages[2].Covers || got.Stages[0].Covers || strings.Count(kept, `"covers":true`) != 1 {
		t.Errorf("%+v, %v\n%s", got.Stages, err, kept)
	}
	before := `{"schema":1,"class":"T1","version":"T1/old","stages":[{"name":"verify","inputs":["brief"],"output":"verification",` +
		`"max_attempts":2,"executor":{"runtime":"claude-code","provider":"subscription","model":"sonnet"},"instruction_version":"v","acts_outside":false,"checks":true,"stacks":true}]}`
	r, err := decodeRoute(before)
	if err != nil || r.Stages[0].Covers || encodeRoute(r) != before {
		t.Errorf("%+v, %v\n%s", r, err, encodeRoute(r))
	}
}
