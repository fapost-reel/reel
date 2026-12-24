package process_test

import (
	"slices"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/process"
)

// A route built now has the stage that writes a verification marked for the project's access, and
// only that one, and the mark is part of what a run would follow.
func TestANewRouteIsMarkedForTheAccess(t *testing.T) {
	for class, route := range build(t, nil, nil).Routes {
		before := route
		before.Stages = slices.Clone(route.Stages)
		marked := false
		for i, s := range route.Stages {
			if s.Access != (s.Output == artifacts.Verification) {
				t.Errorf("%s: %s %v", class, s.Name, s.Access)
			}
			marked = marked || s.Output == artifacts.Verification
			before.Stages[i].Access = false
		}
		if marked && process.VersionOf(before) == route.Version {
			t.Errorf("%s: the mark does not change the version %s", class, route.Version)
		}
	}
}
