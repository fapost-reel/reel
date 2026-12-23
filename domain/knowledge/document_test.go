package knowledge

import (
	"slices"
	"testing"
)

// blockOf is the block of a document with closed front matter, "" for any other.
func blockOf(text string) string {
	block, _, closed := scanBlock([]byte(text))
	if !closed {
		return ""
	}
	return block
}

func TestTheBlockIsBetweenTheFences(t *testing.T) {
	for _, c := range []struct {
		text, block    string
		opened, closed bool
	}{
		{"---\nid: feature-x\nstatus: active\n---\n# Body\n", "id: feature-x\nstatus: active", true, true},
		{"# Just a heading.\n", "", false, false},
		{"---\nid: x\n", "id: x", true, false},
		{"---\nid: x\n---", "id: x", true, true},
		{"---\nid: x\n---\n# Body\n\na literal fence below\n\n---\n", "id: x", true, true},
		{"---\n---\n", "", true, true},
		{"---\n\nid: x\n\nnote: y\n\n\n---\n", "\nid: x\n\nnote: y", true, true},
		{"---\r\nid: x\r\n---\r\nbody\r\n", "id: x", true, true},
		{"", "", false, false},
	} {
		block, opened, closed := scanBlock([]byte(c.text))
		if block != c.block || opened != c.opened || closed != c.closed {
			t.Errorf("%q: %q, %v, %v", c.text, block, opened, closed)
		}
	}
	if d := load(Base{}, "nope.md"); d.closed {
		t.Error("a missing file has front matter")
	}
}

func TestAScalarIsReadAsBashReadsIt(t *testing.T) {
	for _, c := range []struct{ text, key, want string }{
		{"id: feature-x   # trailing comment", "id", "feature-x"},
		{`date: "2026-01-01"`, "date", "2026-01-01"},
		{`pair: "two words"`, "pair", "two words"},
		{`lone: "`, "lone", `"`},
		{"id: x", "supersedes", ""},
		{"domains: [core, scripts]", "domains", ""},
		{"spaced: value  # note", "spaced", "value"},
		{"tight: a#b", "tight", "a"},
		{"id: one\nid: two", "id", "one"},
		{"my_id: wrong\n  id: indented", "id", ""},
		{`summary: "a # b"`, "summary", `"a`},
		{"summary: Text with: a colon", "summary", "Text with: a colon"},
		{"summary: 'quoted'", "summary", "'quoted'"},
		{"id: first\nid: second", "id", "first"},
		{"paths: [a, b", "paths", ""},
		{"paths:\n- a\n- b", "paths", ""},
	} {
		if got := getScalar(blockOf("---\n"+c.text+"\n---\n"), c.key); got != c.want {
			t.Errorf("%q %s: %q, want %q", c.text, c.key, got, c.want)
		}
	}
	if got := getScalar(blockOf("# No frontmatter\nid: not-really-a-key\n"), "id"); got != "" {
		t.Errorf("%q", got)
	}
}

func TestAListIsReadAsBashReadsIt(t *testing.T) {
	for _, c := range []struct {
		text, key string
		want      []string
	}{
		{`domains: [core, scripts, "core-ext"]`, "domains", []string{"core", "scripts", "core-ext"}},
		{"paths:\n  - \"src/Flow/**\"\n  - scripts/knowledge*\nsupersedes: x", "paths", []string{"src/Flow/**", "scripts/knowledge*"}},
		{"id: x", "domains", nil},
		{"domains: []", "domains", nil},
		{`paths: [ "a/*", b#c , , d, ]tail`, "paths", []string{"a/*", "b#c", "d"}},
		{"paths:\n  - block\npaths: [inline]", "paths", []string{"inline"}},
		{"paths: [a, b", "paths", nil},
		{"domains: # note\n  - x # why\n  - \"y z\"\n  -  w  \n  -nope\n  - after", "domains", []string{"x", "y z", "w"}},
		{`paths: ["a,b", c]`, "paths", []string{`"a`, `b"`, "c"}},
		{"paths:\n- a\n- b", "paths", nil},
		{"paths:\n    - a\n    - b", "paths", nil},
		{"paths: [*.md]", "paths", []string{"*.md"}},
		{"paths: [!gen/**, b]", "paths", []string{"!gen/**", "b"}},
		{"paths: [a#b, c]", "paths", []string{"a#b", "c"}},
		{"other: 1\npaths: [a]\n\n", "paths", []string{"a"}},
	} {
		if got := getList(blockOf("---\n"+c.text+"\n---\n"), c.key); !slices.Equal(got, c.want) {
			t.Errorf("%q %s: %q, want %q", c.text, c.key, got, c.want)
		}
	}
	crlf := blockOf("---\r\nid: x\r\npaths:\r\n  - src/**\r\n---\r\n")
	if getScalar(crlf, "id") != "x" || !slices.Equal(getList(crlf, "paths"), []string{"src/**"}) {
		t.Errorf("%q", crlf)
	}
}
