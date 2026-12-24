package artifacts

import (
	"slices"
	"testing"
)

func TestTheReplacementsOfAReportAreRead(t *testing.T) {
	for summary, want := range map[string][][2]string{
		"NO_DURABLE_KNOWLEDGE\n":                                                      nil,
		"## Supersedes\n\nNone.\n\n## Next\n- a | b\n":                                nil,
		"## Supersedes\n- adr-1 | adr-2\n- `adr-3` | `adr-4`\n- adr-1 | adr-2\n":      {{"adr-1", "adr-2"}, {"adr-3", "adr-4"}},
		"# R\n\n## Supersedes\n\nReplaced in this task:\n\n- adr-1 | adr-2\n":         {{"adr-1", "adr-2"}},
		"## Supersedes\n```\n- not | this\n```\n":                                     nil,
		"## Differences\n\n- adr-1 by adr-2\n## Supersedes\n\n- none\n## Knowledge\n": nil,
	} {
		got, err := ParseReplaced(summary)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%q: %v %v, want %v", summary, got, err, want)
		}
	}
	// A replacement that is passed over in silence is worse than a report written again.
	for _, line := range []string{"- adr-1 by adr-2", "- adr-1 -> adr-2", "adr-1 | adr-2", "- adr-1 | adr-2 | more", "- adr-1 | ", "1. adr-1"} {
		if got, err := ParseReplaced("## Supersedes\n" + line + "\n"); err == nil {
			t.Errorf("%q: %v", line, got)
		}
	}
}
