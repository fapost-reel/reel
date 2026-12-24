package process_test

import (
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
)

// Each stage of a new route that writes a verification proves the tests of node, php and shell.
func TestANewRouteProvesEveryStack(t *testing.T) {
	for class, route := range build(t, nil, nil).Routes {
		for _, s := range route.Stages {
			if s.Proves != (s.Output == artifacts.Verification) {
				t.Errorf("%s: %s %v", class, s.Name, s.Proves)
			}
		}
	}
}
