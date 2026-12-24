package sqlite

import (
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

// The mark of a stage that carries a green result is kept with the route a run pinned, and a route
// kept before it has none.
func TestTheCarryOfAStageIsStored(t *testing.T) {
	t.Parallel()
	route := processtest.Route(process.T1)
	for i := range route.Stages {
		route.Stages[i].Carries = i == 2
	}
	kept := encodeRoute(route)
	got, err := decodeRoute(kept)
	if err != nil || !got.Stages[2].Carries || got.Stages[0].Carries || strings.Count(kept, `"carries":true`) != 1 {
		t.Errorf("%+v, %v\n%s", got.Stages, err, kept)
	}
	before := `{"schema":1,"class":"T1","version":"T1/old","stages":[{"name":"verify","inputs":["brief"],"output":"verification",` +
		`"max_attempts":2,"executor":{"runtime":"claude-code","provider":"subscription","model":"sonnet"},"instruction_version":"v","acts_outside":false,"checks":true,"proves":true}]}`
	r, err := decodeRoute(before)
	if err != nil || r.Stages[0].Carries || encodeRoute(r) != before {
		t.Errorf("%+v, %v", r, err)
	}
}
