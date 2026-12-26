package process_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/process"
)

// The headings and the words Reel reads stand in the form, which goes with the kind of artifact: a project may
// replace the text of a stage whole.
func TestTheFormAsksWhatReelReads(t *testing.T) {
	for _, route := range build(t, nil, nil).Routes {
		if !slices.ContainsFunc(route.Stages, func(s process.Stage) bool { return s.Grounds }) {
			continue
		}
		p := build(t, nil, map[string]string{"verify.md": "# Verify\n\nMine.\n"})
		s, _ := p.Routes[route.Class].Stage("verify")
		text := string(p.Instructions[s.InstructionVersion])
		for _, want := range []string{"## Faults", "## Not proven", "## Criteria", "`unproven`", "`not checked`",
			"- check | <the check> | <what it showed>", "- criterion | <the criterion, risk or rule> | <what proves it is broken>", "- <what> | <why it cannot be proven here>"} {
			if !strings.Contains(text, want) {
				t.Errorf("%s: the form does not hold %q", route.Class, want)
			}
		}
	}
}

// Each stage of a new route that writes a verification holds it to say what its result rests on.
func TestANewRouteAsksWhatAResultRestsOn(t *testing.T) {
	for class, route := range build(t, nil, nil).Routes {
		for _, s := range route.Stages {
			if s.Grounds != (s.Output == artifacts.Verification) {
				t.Errorf("%s: %s %v", class, s.Name, s.Grounds)
			}
		}
	}
}
