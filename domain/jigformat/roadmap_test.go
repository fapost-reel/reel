package jigformat

import (
	"slices"
	"strings"
	"testing"
)

const roadmap = "# Roadmap\n" +
	"\n" +
	"- [ ] `early` — before any phase\n" +
	"## Phase 0 — Discovery\r\n" +
	"\r\n" +
	"- [ ] `corpus` — S2 corpus,\r\n" +
	"  and a  second line\r\n" +
	"\tand a third (after: `corpus` — not an item)\r\n" +
	"* [x] `done` -- finished\n" +
	"  * [ ] `corpus` - nested, the same task\n" +
	"- [X] `corpus` — checked already\n" +
	"- [ ] fog: `corpus` — not filed\n" +
	"- [ ] `corpus-2` — a longer id\n" +
	"- [ ] `corpus` without a dash\n" +
	"- [ ] `jig spec remove` — a command, not an id\n" +
	"- [ ] `<task-id>` — a template\n" +
	"- [ ] plan it — `corpus` — later\n" +
	"prose - [ ] `corpus` — not a checkbox\n" +
	"- [y] `corpus` — not a checkbox\n" +
	"\n" +
	"  an indented paragraph after a blank line\n" +
	"## Phase 12: more\n" +
	"- [ ] `last` — no final newline\n" +
	"## Waves\n" +
	"1. corpus\n" +
	"- [ ] `loose` — after the phases"

func TestRoadmapRoundTrip(t *testing.T) {
	for _, in := range append(slices.Clone(hand), roadmap) {
		if got := string(ParseRoadmap([]byte(in)).Bytes()); got != in {
			t.Errorf("ParseRoadmap(%q).Bytes() = %q", in, got)
		}
	}
}

func TestRoadmapItems(t *testing.T) {
	want := []RoadmapItem{
		{Phase: -1, Task: "early", Text: "`early` — before any phase"},
		{Phase: 0, Task: "corpus", Text: "`corpus` — S2 corpus, and a  second line and a third (after: `corpus` — not an item)"},
		{Phase: 0, Checked: true, Task: "done", Text: "`done` -- finished"},
		{Phase: 0, Task: "corpus", Text: "`corpus` - nested, the same task"},
		{Phase: 0, Checked: true, Task: "corpus", Text: "`corpus` — checked already"},
		{Phase: 0, Fog: true, Text: "fog: `corpus` — not filed"},
		{Phase: 0, Task: "corpus-2", Text: "`corpus-2` — a longer id"},
		{Phase: 0, Text: "`corpus` without a dash"},
		{Phase: 0, Text: "`jig spec remove` — a command, not an id"},
		{Phase: 0, Text: "`<task-id>` — a template"},
		{Phase: 0, Text: "plan it — `corpus` — later"},
		{Phase: 12, Task: "last", Text: "`last` — no final newline"},
		{Phase: -1, Task: "loose", Text: "`loose` — after the phases"},
	}
	got := ParseRoadmap([]byte(roadmap)).Items()
	if len(got) != len(want) {
		t.Fatalf("%d items: %+v", len(got), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("item %d: got %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestRoadmapCheck(t *testing.T) {
	r := ParseRoadmap([]byte(roadmap))
	if n := r.Check("corpus"); n != 2 {
		t.Errorf("Check(corpus) = %d, want 2", n)
	}
	want := []byte(roadmap)
	for _, line := range []string{"- [ ] `corpus` — S2", "* [ ] `corpus` - nested"} {
		want[strings.Index(roadmap, line)+len("- [")] = 'x'
	}
	if got := string(r.Bytes()); got != string(want) {
		t.Errorf("got %q, want %q", got, want)
	}
	if n := r.Check("loose"); n != 1 {
		t.Errorf("Check(loose) = %d", n)
	}
	if got := r.Bytes(); len(got) != len(roadmap) || got[len(got)-1] == '\n' {
		t.Errorf("the last line changed: %q", got)
	}
}

func TestRoadmapCheckNothing(t *testing.T) {
	for _, task := range []string{"", "done", "absent", "corp", "<task-id>", "jig"} {
		r := ParseRoadmap([]byte(roadmap))
		if n := r.Check(task); n != 0 {
			t.Errorf("Check(%q) = %d", task, n)
		}
		if got := string(r.Bytes()); got != roadmap {
			t.Errorf("Check(%q) changed the file: %q", task, got)
		}
	}
}

// Read by Jig 1.4.0 from the same text: it counts these as items and starts a phase at a "##" line
// only. An item missed here would never be checked off.
func TestRoadmapGrammarAsJigReadsIt(t *testing.T) {
	r := ParseRoadmap([]byte("## Phase 1 - A\n-  [ ] two spaces\n- [ ]tight\n# Top\n- [ ] after top\n" +
		"##  Phase 3: C\n- [ ] three\n## Phase 4x\n- [ ] four\n## Other\n- [ ] other\n"))
	want := []RoadmapItem{
		{Phase: 1, Text: "two spaces"}, {Phase: 1, Text: "tight"}, {Phase: 1, Text: "after top"},
		{Phase: 3, Text: "three"}, {Phase: 4, Text: "four"}, {Phase: -1, Text: "other"},
	}
	if got := r.Items(); !slices.Equal(got, want) {
		t.Errorf("Items() = %+v, want %+v", got, want)
	}
}

// The task id may end its line, with the goal on the next one. The blank after the dash, a CR
// included, is what makes it an id.
func TestRoadmapTaskAtTheEndOfALine(t *testing.T) {
	for _, in := range []string{"- [ ] `x` — \n  goal\n", "- [ ] `x` —\r\n  goal\r\n"} {
		r := ParseRoadmap([]byte(in))
		if n := r.Check("x"); n != 1 {
			t.Errorf("%q: Check(x) = %d, want 1", in, n)
		}
		if got, want := string(r.Bytes()), strings.Replace(in, "[ ]", "[x]", 1); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}
