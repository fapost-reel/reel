package verify

import (
	"slices"
	"testing"
)

// The cases of Jig's test verify-map.
func TestTheMapIsReadAsJigReadsIt(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		"a/** x\n":             "",
		"# only a comment\n\n": "",
		"a/** x\nb/**\n":       "2: no decision for b/**",
		"a/** - x\n":           "1: '-' and 'ALL' stand alone: - x",
		"a/** ALL ALL\n":       "1: '-' and 'ALL' stand alone: ALL ALL",
		"a/** -\r\n":           "",
		"a/** -  # why\n":      "",
	} {
		if got := checkMap(text); got != want {
			t.Errorf("checkMap(%q) = %q, want %q", text, got, want)
		}
	}
	got := decide("src/*/x.sh  a:: b::\nsrc/** -\r\n\n*.md ALL\n", []string{"src/a/b/x.sh", "src/q.sh", "README.md", "other", ""})
	want := []decision{{"src/a/b/x.sh", "a:: b::"}, {"src/q.sh", "-"}, {"README.md", "ALL"}, {"other", "?"}}
	if !slices.Equal(got, want) {
		t.Errorf("decide = %q", got)
	}
	for _, c := range []struct {
		pattern, text string
		match         bool
	}{
		{"a[0-9].sh", "a7.sh", true}, {"a[!0-9].sh", "a7.sh", false}, {"a?c", "a/c", true}, {`a\*c`, "a*c", true},
		{`a\*c`, "abc", false}, {"[[:alpha:]]x", "qx", true}, {"a[", "a[", true}, {"a.c", "abc", false}, {"a*", "a\nb", true},
		{"[]a]", "]", true},
	} {
		if fnmatch(c.pattern, c.text) != c.match {
			t.Errorf("fnmatch(%q, %q) = %v", c.pattern, c.text, !c.match)
		}
	}
}
