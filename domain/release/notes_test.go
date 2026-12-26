package release

import (
	"slices"
	"testing"
)

// Only a section headed by a version and saying something is notes: nothing written ahead of a
// release, under another heading, gets in.
func TestNotes(t *testing.T) {
	log := "# Changes\n\nWhat it says.\n- not of a version\n\n## Unreleased\n\n- not yet\n\n## 0.2.0\r\n\r\n- two\r\n\r\n### More\r\n\r\n- three\r\n\r\n" +
		"## Later, perhaps\n- no\n## 0.1.1\n\n\n## 0.1.0 \n\n- one\n"
	want := []Section{{"0.2.0", "- two\n\n### More\n\n- three"}, {"0.1.0", "- one"}}
	if got := Notes([]byte(log)); !slices.Equal(got, want) {
		t.Errorf("%q, not %q", got, want)
	}
	for _, none := range []string{"", "# Changes\n", "## v1.0.0\n- x\n", "##1.0.0\n- x\n", "### 1.0.0\n- x\n"} {
		if got := Notes([]byte(none)); len(got) != 0 {
			t.Errorf("%q: %q", none, got)
		}
	}
}
