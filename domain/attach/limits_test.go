package attach

import (
	"strings"
	"testing"
)

// Each fact has its sentence, and nothing is said where there is none.
func TestALimitIsSaidWhereThereIsOne(t *testing.T) {
	for name, c := range map[string]struct {
		facts Facts
		says  []string
		not   string
	}{
		"nothing":   {},
		"no checks": {facts: Facts{Unchecked: true}, says: []string{"Merging by itself: Reel has no checks to run here. It asks you before each merge. Only the autopilot without stops merges such work unasked"}},
		"a profile": {facts: Facts{Unrun: []string{"dart", "jvm", "own"}}, says: []string{"Reel does not run the checks of dart, jvm and 1 more."}, not: "no checks"},
		// Where a run never gets to its merge, nothing is said of that.
		"one missing": {facts: Facts{Broken: []string{"go"}, Unrun: []string{"dart"}}, says: []string{"Runs that change code: Such a run stops at its checks: what .ai/profiles should hold for go is missing"}, not: "merge"},
		"a map":       {facts: Facts{Maps: []string{".ai/verify/go.map"}, Unrun: []string{"dart"}}, says: []string{"Runs that change code: Such a run stops at its checks: Reel cannot read .ai/verify/go.map"}, not: "merge"},
		"a clone":     {facts: Facts{Lacking: true}, says: []string{"Runs of the autopilot: This folder was cloned with --filter"}},
		"submodules":  {facts: Facts{Modules: []string{"a", "b"}}, says: []string{"Submodules: A run of the autopilot finds an empty folder in place of a and b."}},
		"LFS":         {facts: Facts{Large: []string{"one\ntwo\x1b[2J.bin"}}, says: []string{`in place of "one\ntwo\x1b[2J.bin".`}, not: "\x1b"},
		"history":     {facts: Facts{History: 3435973837}, says: []string{"The history takes 3.2 GB,"}},
		"uncounted":   {facts: Facts{History: 3435973837, AtMost: true}, says: []string{"The history takes up to 3.2 GB,"}},
	} {
		got := c.facts.Limits()
		if len(got) != len(c.says) {
			t.Errorf("%s: %+v", name, got)
			continue
		}
		for i, l := range got {
			if text := l.What + ": " + l.Why + " " + l.Way; !strings.Contains(text, c.says[i]) || c.not != "" && strings.Contains(text, c.not) || l.Way == "" || l.Unknown {
				t.Errorf("%s: %s", name, text)
			}
		}
	}
}
