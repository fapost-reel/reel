package artifacts

import (
	"slices"
	"strings"
	"testing"
)

func TestTheCriteriaOfADocument(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		text string
		want []string
	}{
		"a table of criteria": {
			"# Spec\n\n## Acceptance\n\n| Criterion | Check |\n|---|---|\n| The word changes | a test |\n| It is said \\| once | read |\n\n## Out of scope\n\n- not this\n",
			[]string{"The word changes", "It is said | once"},
		},
		"a table numbered apart": {
			"## Acceptance\n\n| Id | Criterion | Check |\n|:--|:--:|--:|\n| AC-01 | It opens | test |\n| 2 | It closes | test |\n| 3. | It stays |\n",
			[]string{"AC-01: It opens", "2: It closes", "3.: It stays"},
		},
		"the older brief": {
			"# T\n\n## Goal\n\nx\n\n## Acceptance criteria\n\n- It is done\n-  And  this  too,\n  on a second line\n1. A third\n* a fourth\n",
			[]string{"It is done", "And this too, on a second line", "A third", "a fourth"},
		},
		"another heading and case": {"## CRITERIA\n\n- one\n### Detail\n\n- two\n# Next\n\n- three\n", []string{"one", "two"}},
		"code is no list": {
			"## Acceptance\n\n```\n- not this\n## not a heading\n```\n\n- this\n",
			[]string{"this"},
		},
		"a heading inside code opens nothing": {"~~~\n## Acceptance\n~~~\n\n- not this\n", nil},
		"no such section":                     {"## Goal\n\n- not this\n", nil},
		"an empty section":                    {"## Acceptance\n\nNone.\n", nil},
		"a word that only starts alike":       {"## Acceptance tests\n\n- not this\n", nil},
		"windows lines":                       {strings.ReplaceAll("## Acceptance\n\n- one\n", "\n", "\r\n"), []string{"one"}},
		// As the draft of the older form is carried into what and why.
		"a plain line in a brief": {"The goal.\n\nAcceptance criteria:\n- It opens\n- It closes\n", []string{"It opens", "It closes"}},
		"a bold line":             {"**Acceptance criteria**\n\n- one\n\n## Next\n\n- two\n", []string{"one"}},
		"a colon in the bold":     {"**Acceptance:**\n- one\n", []string{"one"}},
		"a colon after the bold":  {"__Criteria__:\n- one\n", []string{"one"}},
		"a deeper heading":        {"### Acceptance criteria\n\n- one\n#### Detail\n- two\n### Next\n- three\n", []string{"one", "two"}},
		"the deepest heading":     {"###### Criteria\n- one\n## Next\n- two\n", []string{"one"}},
		"a heading with a colon":  {"## Acceptance:\n- one\n", []string{"one"}},
		"a bold line in a section": {
			"## Acceptance\n\n**Criteria:**\n\n### Detail\n\n- one\n", []string{"one"},
		},
		"another line after a plain one": {
			"Acceptance criteria:\n- It opens\nin one press\n- It closes\nOut of scope:\n- A dark theme\n", []string{"It opens", "It closes"},
		},
		"a paragraph after a plain one": {"Acceptance criteria:\n\n- It opens\n\nLeave out these.\n- A dark theme\n", []string{"It opens"}},
		"a word in prose":               {"Acceptance\n- not this\n", nil},
		"another line of prose":         {"Acceptance tests:\n- not this\n**Acceptance** is near\n- nor this\n", nil},
		"a number in bold": {
			"## Acceptance\n\n| Id | Criterion |\n|---|---|\n| **AC-01** | It opens |\n| `2` | It closes |\n| **It stays** | read |\n",
			[]string{"AC-01: It opens", "2: It closes", "**It stays**"},
		},
	} {
		if got := Criteria([]byte(c.text)); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}
