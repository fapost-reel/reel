package process_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/process"
)

// Every stage that writes a verification asks evidence that the work is ready, as it has the checks
// run; no other stage does, whatever a project calls it.
func TestEvidenceIsAskedWhereWorkIsVerified(t *testing.T) {
	t.Parallel()
	own := &process.File{Schema: ptr(1),
		Stages: map[string]process.StageFile{"prove": {Inputs: []string{"brief", "change"}, Output: ptr("verification")}},
		Routes: map[string][]string{"T1": {"analyze", "implement", "prove", "consolidate", "ship"}},
	}
	for _, p := range []process.Process{build(t, nil, nil), build(t, own, map[string]string{"prove.md": "# prove\n"})} {
		found := 0
		for _, routes := range []process.Routes{p.Routes, p.Depths[process.Lean], p.Depths[process.Hotfix]} {
			for class, route := range routes {
				for _, s := range append(slices.Clone(route.Stages), route.ReReview) {
					if s.Evidence != (s.Output == artifacts.Verification) {
						t.Errorf("%s %s: evidence %v", class, s.Name, s.Evidence)
					}
					// The gate of the knowledge stands where the work is verified, too.
					if s.Knowledge != (s.Output == artifacts.Verification) {
						t.Errorf("%s %s: knowledge %v", class, s.Name, s.Knowledge)
					}
					if s.Evidence {
						found++
					}
				}
			}
		}
		if found == 0 {
			t.Error("no route verifies")
		}
	}
}

// A run pins its route, so a route with the mark is another one than the same without.
func TestEvidenceChangesTheVersion(t *testing.T) {
	t.Parallel()
	route := build(t, nil, nil).Routes[process.T2]
	unmarked := route
	unmarked.Stages = slices.Clone(route.Stages)
	for i := range unmarked.Stages {
		unmarked.Stages[i].Evidence = false
	}
	if process.VersionOf(route) != route.Version || process.VersionOf(unmarked) == route.Version {
		t.Errorf("%s and %s", process.VersionOf(route), process.VersionOf(unmarked))
	}
}

// The forms hold what Reel reads, so a project that replaces a text whole still asks for it.
func TestTheFormsOfTheEvidenceStay(t *testing.T) {
	t.Parallel()
	p := build(t, nil, map[string]string{"analyze.md": "# mine\n", "plan.md": "# mine\n", "design.md": "# mine\n", "implement.md": "# mine\n"})
	for stage, want := range map[string][]string{
		"analyze":   {"| What can break | Test that shows it |"},
		"plan":      {"| What can break | Test that shows it |"},
		"design":    {"| What can break | Test that shows it |"},
		"implement": {"## Tests not seen red first\n", "- <path> | <why>"},
	} {
		s, at := p.Routes[process.T2].Stage(stage)
		if at < 0 {
			s, _ = p.Routes[process.T3].Stage(stage)
		}
		text := string(p.Instructions[s.InstructionVersion])
		for _, line := range want {
			if !strings.Contains(text, line) || !strings.Contains(text, "# mine") {
				t.Errorf("%s has no %q", stage, line)
			}
		}
	}
}
