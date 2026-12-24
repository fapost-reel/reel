package process_test

import (
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
)

// A route built now has the stage that writes a verification run every stack, and only that one.
func TestANewRouteRunsEveryStack(t *testing.T) {
	for class, route := range build(t, nil, nil).Routes {
		for _, s := range route.Stages {
			if s.Stacks != (s.Output == artifacts.Verification) {
				t.Errorf("%s: %s %v", class, s.Name, s.Stacks)
			}
		}
	}
}
