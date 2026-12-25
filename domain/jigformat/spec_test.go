package jigformat

import "testing"

// Ported from Jig's spec-list and spec-json-summary cases.
func TestSpecTitle(t *testing.T) {
	for in, want := range map[string]string{
		"# One\n\n# Two\n":                    "One",
		"text\n##Not\n#nospace\n#  Three\r\n": "Three",
		"## Idea\n":                           "",
		"":                                    "",
	} {
		if got := SpecTitle([]byte(in)); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestSpecSummary(t *testing.T) {
	for in, want := range map[string]string{
		"# One\n\nSummary: Makes the list say.\n\nDepth: easy\n":                          "Makes the list say.",
		"# M\n\nSummary:   First line.   \n   second line\nthird \"q\" line\n\nNot it.\n": `First line. second line third "q" line`,
		"# H\n\nSummary: Only this.\n## Idea\n":                                           "Only this.",
		"# H\n\nSummary: Only this.\n# Next\n":                                            "Only this.",
		"# None\n\nJust a body.\n":                                                        "",
		"# E\n\nSummary:\n\nBody.\n":                                                      "",
		"# G\n\nSummary:\n\nDepth: easy\n":                                                "",
		"# L\n\n## Idea\n\nSummary: quoted in the idea.\n":                                "",
		"# C\r\n\r\nSummary: First.\r\nSecond.\r\n\r\n## Idea\r\n":                        "First. Second.",
		"# T\n\nSummary: <what it is, in one paragraph>\n":                                "",
		"# T\n\nSummary: <a> and <b>\n":                                                   "<a> and <b>",
		"Summary:\nOn the next line.\n":                                                   "On the next line.",
	} {
		if got := SpecSummary([]byte(in)); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
