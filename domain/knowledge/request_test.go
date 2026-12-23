package knowledge_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/knowledge"
)

func TestTheListByPathsNamesOnlyWhatMayBeRead(t *testing.T) {
	b := base(project(files{
		"need.md":       feature("need", "paths: [src/**]", "summary: SECRET-NEED"),
		"wide.md":       feature("wide", "summary: In the catalog."),
		"listed.md":     feature("listed", "paths: [other/**, go.mod]", "summary: Listed."),
		"proposed.md":   "id: p\nstatus: proposed\npaths: [a]\nsummary: SECRET-PROPOSED\n",
		"rejected.md":   "id: r\nstatus: rejected\npaths: [a]\nsummary: SECRET-REJECTED\n",
		"superseded.md": "id: s\nstatus: superseded\npaths: [a]\nsummary: SECRET-SUPERSEDED\n",
		"staged.md":     feature("t", "load: stage", "stages: [verify]", "paths: [a]", "summary: SECRET-STAGE"),
		"sources/s.md":  "id: stub\ntype: convention\nstatus: active\npaths: [docs/**]\nsource: docs/style.md\nsummary: Style.\n",
		"sources/z.md":  "id: notes\ntype: convention\nstatus: active\npaths: [docs/**]\nsource: -notes.md\n",
		"sources/g.md":  "id: gone\ntype: convention\nstatus: active\npaths: [docs/**]\nsource: docs/gone.md\n",
	}, files{"docs/style.md": "STYLE\n", "-notes.md": "notes\n"}))
	c, err := knowledge.Resolve(b, knowledge.Selectors{Files: []string{"src/a.go"}})
	if err != nil {
		t.Fatal(err)
	}
	text, given := knowledge.Request(b, c)
	got := string(text)
	for _, want := range []string{
		"## File: " + dir + "RULES.md\n\n# R\n\n",
		"## File: " + dir + "need.md\n",
		"body of need.md",
		"## Other documents",
		"- `" + dir + "wide.md` (wide): In the catalog.\n",
		"- `" + dir + "listed.md` (feature): Listed. Paths: `other/**`, `go.mod`\n",
		"- `docs/style.md` (convention): Style. Paths: `docs/**`\n",
		"- `" + dir + "sources/g.md` (convention): missing source: docs/gone.md Paths: `docs/**`\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("lacks %q:\n%s", want, got)
		}
	}
	for _, not := range []string{"SECRET-PROPOSED", "SECRET-REJECTED", "SECRET-SUPERSEDED", "SECRET-STAGE", "sources/s.md", "STYLE", "listed.md\n\n"} {
		if strings.Contains(got, not) {
			t.Errorf("has %q:\n%s", not, got)
		}
	}
	// The list is in the order of the paths it names.
	if _, list, ok := strings.Cut(got, "## Other documents"); !ok || !(strings.Index(list, "-notes.md") < strings.Index(list, "listed.md") && strings.Index(list, "listed.md") < strings.Index(list, "sources/g.md") &&
		strings.Index(list, "sources/g.md") < strings.Index(list, "docs/style.md")) {
		t.Errorf("the list is out of order:\n%s", got)
	}
	// What is given whole is named once, and not again in a list.
	if strings.Count(got, "need.md") != 2 || strings.Count(got, "wide.md") != 1 {
		t.Errorf("a document is listed twice:\n%s", got)
	}
	want := []knowledge.Given{
		{Object: blob("# G\n"), Path: dir + "GLOSSARY.md", Reason: "global"},
		{Object: blob("# A\n"), Path: dir + "ARCHITECTURE.md", Reason: "global"},
		{Object: blob("# R\n"), Path: dir + "RULES.md", Reason: "global"},
		{Object: b.Tree[dir+"need.md"].Object, Path: dir + "need.md", Reason: "paths: src/**"},
	}
	if !slices.Equal(given, want) {
		t.Errorf("given %+v", given)
	}
}

func TestAChosenStubIsGivenItsSource(t *testing.T) {
	b := base(project(files{
		"sources/s.md": "id: stub\ntype: convention\nstatus: active\nload: always\nsource: docs/style.md\n",
	}, files{"docs/style.md": "STYLE\r\nrules\n"}))
	c, err := knowledge.Resolve(b, knowledge.Selectors{})
	if err != nil {
		t.Fatal(err)
	}
	text, given := knowledge.Request(b, c)
	if !strings.Contains(string(text), "## File: docs/style.md\n\nSTYLE\nrules\n") || strings.Contains(string(text), "sources/s.md") {
		t.Errorf("%s", text)
	}
	last := given[len(given)-1]
	if last != (knowledge.Given{Object: blob("STYLE\r\nrules\n"), Path: "docs/style.md", Reason: "load: always; linked by stub"}) {
		t.Errorf("%+v", last)
	}
}

func TestNothingToSayIsNothing(t *testing.T) {
	text, given := knowledge.Request(knowledge.Base{}, knowledge.Context{})
	if len(text) != 0 || len(given) != 0 {
		t.Errorf("%q, %v", text, given)
	}
}

// No stage agent reads an advice of Jig: what Reel says of a document is its path and its fault.
func TestAWarningOfARequestGivesNoOrder(t *testing.T) {
	b := base(project(files{"a.md": feature("a")}))
	b.YAML = func([]byte) knowledge.YAML {
		return knowledge.YAML{Refused: []knowledge.Fault{{Line: 3, Reason: "Map keys must be unique"}}}
	}
	c, err := knowledge.Resolve(b, knowledge.Selectors{})
	if err != nil {
		t.Fatal(err)
	}
	text, _ := knowledge.Request(b, c)
	want := dir + "a.md: invalid frontmatter, line 3: Map keys must be unique; a field may be missing or wrong\n"
	if got := string(text); !strings.Contains(got, "\n"+want) || strings.Contains(got, "jig ") || strings.Contains(got, "fix the document") {
		t.Errorf("%s", got)
	}
}
