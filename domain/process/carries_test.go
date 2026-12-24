package process_test

import (
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
)

// Each stage of a new route that writes a verification carries a green result, and the mark is part of
// what versions the route: a run begun before is another version.
func TestANewRouteCarriesAGreenResult(t *testing.T) {
	for class, route := range build(t, nil, nil).Routes {
		for _, s := range route.Stages {
			if s.Carries != (s.Output == artifacts.Verification) {
				t.Errorf("%s: %s %v", class, s.Name, s.Carries)
			}
		}
	}
}
