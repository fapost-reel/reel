package git

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/knowledge"
)

func TestEveryScalarIsReadAsText(t *testing.T) {
	t.Parallel()
	block := "id: convention-x\ndomains: [scripts, tests]\npaths:\n  - \"scripts/**\"\n  - 'tests/**'\nsummary: \"Text with a colon: inside.\"\ncount: 0123\nflag: true\nempty:\nnil: ~\nnested: {a: b}\nfolded: >-\n  one\n  two\nanswer: \"a,b\""
	for name, block := range map[string]string{"LF": block, "CRLF lines, already cut": strings.ReplaceAll(block, "\r\n", "\n")} {
		got := frontmatter([]byte(block))
		scalars := map[string]string{"id": "convention-x", "summary": "Text with a colon: inside.", "count": "0123", "flag": "true",
			"empty": "", "nil": "~", "folded": "one two", "answer": "a,b"}
		if len(got.Refused)+len(got.Unquoted) != 0 || !maps.Equal(got.Scalars, scalars) {
			t.Errorf("%s: %q, %+v", name, got.Scalars, got)
		}
		if !slices.Equal(got.Lists["domains"], []string{"scripts", "tests"}) || !slices.Equal(got.Lists["paths"], []string{"scripts/**", "tests/**"}) {
			t.Errorf("%s: %q", name, got.Lists)
		}
	}
	for _, empty := range []string{"", "# only a comment", "\n\n"} {
		if got := frontmatter([]byte(empty)); len(got.Refused)+len(got.Unquoted)+len(got.Scalars)+len(got.Lists) != 0 {
			t.Errorf("%q: %+v", empty, got)
		}
	}
}

func TestAValueThatOnlyWantsQuotesIsReadWhole(t *testing.T) {
	t.Parallel()
	alias := func(glob string) string { return "YAML reads '" + glob + "' as an alias" }
	reserved := func(c string) string { return "Plain value cannot start with reserved character " + c }
	for _, c := range []struct {
		block, key string
		list       []string
		scalar     string
		faults     []knowledge.Fault
	}{
		{"paths: [*.md]", "paths", []string{"*.md"}, "", []knowledge.Fault{{Line: 2, Reason: alias("*.md")}}},
		{"paths: [*.md, *.ts] # c", "paths", []string{"*.md", "*.ts"}, "", []knowledge.Fault{{Line: 2, Reason: alias("*.md")}}},
		{"paths: [**]", "paths", []string{"**"}, "", []knowledge.Fault{{Line: 2, Reason: alias("**")}}},
		{"paths:\n  - **/*.ts # why", "paths", []string{"**/*.ts"}, "", []knowledge.Fault{{Line: 3, Reason: alias("**/*.ts")}}},
		{"paths:\n- *.md\n- [x]/y", "paths", nil, "", nil},
		{"paths:\n- *.md", "paths", []string{"*.md"}, "", []knowledge.Fault{{Line: 3, Reason: alias("*.md")}}},
		{"summary: *x", "summary", nil, "*x", []knowledge.Fault{{Line: 2, Reason: alias("*x")}}},
		{"summary: @home and more", "summary", nil, "@home and more", []knowledge.Fault{{Line: 2, Reason: reserved("@")}}},
		{"summary: %it's", "summary", nil, "%it's", []knowledge.Fault{{Line: 2, Reason: reserved("%")}}},
		{"summary: `x`", "summary", nil, "`x`", []knowledge.Fault{{Line: 2, Reason: reserved("`")}}},
		{"summary: |\n  *not a value\n  - @neither", "summary", nil, "*not a value\n- @neither\n", nil},
		{"summary: \"*x, @y\"", "summary", nil, "*x, @y", nil},
	} {
		got := frontmatter([]byte(c.block))
		if c.list == nil && c.scalar == "" {
			if len(got.Refused) == 0 {
				t.Errorf("%q: %+v", c.block, got)
			}
			continue
		}
		if len(got.Refused) != 0 || !slices.Equal(got.Unquoted, c.faults) || !slices.Equal(got.Lists[c.key], c.list) || got.Scalars[c.key] != c.scalar {
			t.Errorf("%q: %+v", c.block, got)
		}
	}
}

func TestAFaultRefusesTheDocumentByItsLine(t *testing.T) {
	t.Parallel()
	fault := func(line int, reason string) knowledge.Fault { return knowledge.Fault{Line: line, Reason: reason} }
	item := "an item of a list is not plain text"
	for block, want := range map[string][]knowledge.Fault{
		"paths: [!gen/**, b]":        {fault(2, "YAML reads a leading '!' as a tag: !gen/**")},
		"paths:\n  - !!gen/**":       {fault(3, "YAML reads a leading '!' as a tag: !!gen/**")},
		"paths: [&gen/**, b]":        {fault(2, "YAML reads a leading '&' as an anchor: &gen/**")},
		"paths:\n  - &gen/**":        {fault(3, "YAML reads a leading '&' as an anchor: &gen/**")},
		"paths: [a: b, x]":           {fault(2, item)},
		"paths: [[a]]":               {fault(2, item)},
		"id: &a x\npaths: [*a]":      {fault(2, "YAML reads a leading '&' as an anchor: &a"), fault(3, "YAML reads '*a' as the value of another key")},
		"id: a\nid: b":               {fault(3, "Map keys must be unique")},
		"- id\n- status":             {fault(0, "not a map of text, lists and maps")},
		"just text":                  {fault(0, "not a map of text, lists and maps")},
		"id: a\npaths: [y, z":        {fault(3, "did not find expected ',' or ']'")},
		"id: a\npaths: [y, z\nk: v":  {fault(4, "did not find expected ',' or ']'")},
		"summary: Terms: a, b":       {fault(2, "mapping values are not allowed in this context")},
		"id: a\nid: b\npaths: [y, z": {fault(3, "Map keys must be unique"), fault(4, "did not find expected ',' or ']'")},
		"a: x: y\nb: !t z\nc: \"open": {
			fault(2, "mapping values are not allowed in this context"), fault(3, "YAML reads a leading '!' as a tag: !t"),
			fault(4, "found unexpected end of stream")},
		"a: 1\n...\nb: 2": {fault(0, "yaml: expected single document, found multiple")},
	} {
		got := frontmatter([]byte(block))
		slices.SortFunc(got.Refused, func(a, b knowledge.Fault) int { return a.Line - b.Line })
		if !slices.Equal(got.Refused, want) || len(got.Scalars)+len(got.Lists) != 0 {
			t.Errorf("%q: %+v, want %+v", block, got.Refused, want)
		}
	}
}

// A refused document is read line by line, and no content ends the daemon.
func TestNoContentIsLostOrEndsTheDaemon(t *testing.T) {
	t.Parallel()
	for _, block := range []string{"\x00\x01", "? ?\n: :", strings.Repeat("[", 20000), "a: &a [*a]", "<<: *x", "%YAML 9\n", "\"", "&", "*", "!", "- - - -", "{", "}"} {
		frontmatter([]byte(block))
	}
	r, commit := newRepo(t, map[string]string{
		".ai/knowledge/GLOSSARY.md": "g\n", ".ai/knowledge/ARCHITECTURE.md": "a\n", ".ai/knowledge/RULES.md": "r\n",
		".ai/knowledge/a.md": "---\nid: a\nstatus: active\nsummary: Terms: a, b\npaths:\n  - x\n---\n",
	})
	got, err := knowledge.Resolve(baseAt(t, r, commit), knowledge.Selectors{Files: []string{"x"}})
	if err != nil || len(got.Required) != 1 || len(got.Warnings) != 1 {
		t.Errorf("%+v, %v", got, err)
	}
}

// Where the YAML reader and the line reader of Jig answer differently, as Jig lists it. The line
// reader's answers are with the line reader's tests.
func TestTheReadersDifferWhereJigSaysSo(t *testing.T) {
	t.Parallel()
	for block, want := range map[string]struct {
		key     string
		value   string
		items   []string
		refused bool
	}{
		`summary: "a # b"`:            {key: "summary", value: "a # b"},
		"summary: Text with: a colon": {refused: true},
		"summary: 'quoted'":           {key: "summary", value: "quoted"},
		"id: first\nid: second":       {refused: true},
		`paths: ["a,b", c]`:           {key: "paths", items: []string{"a,b", "c"}},
		"paths: [a, b":                {refused: true},
		"paths:\n- a\n- b":            {key: "paths", items: []string{"a", "b"}},
		"paths:\n    - a\n    - b":    {key: "paths", items: []string{"a", "b"}},
		"paths: [*.md]":               {key: "paths", items: []string{"*.md"}},
		"paths: [!gen/**, b]":         {refused: true},
		"paths: [a#b, c]":             {key: "paths", items: []string{"a#b", "c"}},
	} {
		got := frontmatter([]byte(block))
		refused := len(got.Refused) > 0
		if refused != want.refused || !refused && (got.Scalars[want.key] != want.value || !slices.Equal(got.Lists[want.key], want.items)) {
			t.Errorf("%q: %+v", block, got)
		}
	}
}
