package sqlite

import (
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

// The mark of a stage that asks evidence is kept with the route a run pinned.
func TestTheEvidenceOfAStageIsStored(t *testing.T) {
	t.Parallel()
	route := processtest.Route(process.T1)
	route.Stages[2].Evidence = true
	kept := encodeRoute(route)
	got, err := decodeRoute(kept)
	if err != nil || !got.Stages[2].Evidence || got.Stages[0].Evidence || strings.Count(kept, `"evidence":true`) != 1 {
		t.Errorf("%+v, %v\n%s", got.Stages, err, kept)
	}
}

// A route kept before evidence was asked says nothing of it, and its run goes on as it did.
func TestARouteKeptWithoutEvidenceAsksNone(t *testing.T) {
	t.Parallel()
	before := `{"schema":1,"class":"T1","version":"T1/old","stages":[{"name":"verify","inputs":["brief"],"output":"verification",` +
		`"max_attempts":2,"executor":{"runtime":"claude-code","provider":"subscription","model":"sonnet"},"instruction_version":"v","acts_outside":false,"checks":true}]}`
	r, err := decodeRoute(before)
	if err != nil || r.Stages[0].Evidence || !r.Stages[0].Checks {
		t.Fatalf("%+v, %v", r, err)
	}
	if got := encodeRoute(r); got != before {
		t.Errorf("written again it is another route:\n%s", got)
	}
}
