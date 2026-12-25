package jigformat

import (
	"fmt"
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

// counted is a roadmap with what Jig's counting tells apart. The expected counts and handles below
// are those `jig spec list --json` of Jig 1.4.0 gave for the same bytes.
const counted = "- [ ] `.x` — before the first phase\n" +
	"## Phase 1 — Первая\r\n\r\n" +
	"- [ ] Кириллица — цель (after: Проверка — зачем)\r\n" +
	"- [ ] Кириллица — цель (after: Проверка — зачем)\n" +
	"- [x] `t-1` — done\n" +
	"- [X] capital\n" +
	"- [ ] see [x] inside\n" +
	"- [ ] fog: туман\tс табом\n" +
	"- [ ] <placeholder>\n" +
	"- [ ] `t-2` —\n  goal on the next line\n" +
	"## Phase 1 — again\n" +
	"- [ ] Кириллица — цель (after: Проверка — зачем)\n" +
	"## Phase 2 -- Empty\n" +
	"## Notes\n" +
	"- [ ] `-d` - dash id\n" +
	"##\r\n" +
	"- [ ] after a bare heading\n" +
	"## Waves\n1. Кириллица; t-2\n2. capital\n"

// tally is a section as one line: its number and title, the counts, and each item's handle with
// what it is.
func tally(sections []Section) (out []string) {
	for _, s := range sections {
		line := fmt.Sprintf("%d %q %d/%d filed %d fog %d:", s.Phase, s.Title, s.Done, s.Total, s.Filed, s.Fog)
		for _, i := range s.Items {
			line += fmt.Sprintf(" %s,%s,%t,%t", i.Handle, i.Task, i.Checked, i.Done)
		}
		out = append(out, line)
	}
	return out
}

func TestRoadmapCountsAsJigDoes(t *testing.T) {
	want := []string{
		`-1 "" 0/1 filed 1 fog 0: i-ef5080bf891a,.x,false,false`,
		`1 "Первая" 3/8 filed 0 fog 1: i-67a8f5981b95,,false,false i-67a8f5981b95-2,,false,false i-a180dcfa3c3f,t-1,true,true` +
			` i-586521ed3758,,true,true i-5da023ec2c46,,true,true i-4b1abcdc01c0,,false,false i-e5df52360103,,false,false i-bbd824eb9bee,,false,false`,
		`1 "again" 0/1 filed 0 fog 0: i-67a8f5981b95-3,,false,false`,
		`2 "Empty" 0/0 filed 0 fog 0:`,
		`-1 "Notes" 0/1 filed 1 fog 0: i-340a3608a1a9,-d,false,false`,
		`-1 "" 0/1 filed 0 fog 0: i-6206a84d50f3,,false,false`,
	}
	got := tally(ParseRoadmap([]byte(counted)).Count(nil))
	if !slices.Equal(got, want) {
		t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// A task known to have merged makes its unchecked item done, and no longer filed.
func TestRoadmapCountsAMergedTask(t *testing.T) {
	in := "## Phase 1\n- [ ] `a` — x\n- [ ] `axb` — y\n- [ ] fog: `a` — z\n- [ ] no id\n"
	got := ParseRoadmap([]byte(in)).Count(map[string]bool{"a": true, "a.b": true, "": true})[0]
	if got.Done != 1 || got.Filed != 1 || got.Fog != 1 || got.Total != 4 || !got.Items[0].Done || got.Items[0].Checked {
		t.Errorf("%+v", got)
	}
}

// Ported from Jig's spec-list cases: `x` and `X` are done, a numbered line is no item, and only a
// backticked id with a dash after it is filed.
func TestRoadmapCountsNothingButItems(t *testing.T) {
	for in, want := range map[string]string{
		"- [x] a\n- [X] b\n1. [x] c\n- [ ] plain\n":                                                  "2/3 filed 0",
		"- [ ] `a` — y\n- [ ] `a` - y\n- [ ] `a` -- y\n- [ ] `a`— y\n- [ ] `a` y\n- [ ] `a b` — y\n": "0/6 filed 3",
		"# Roadmap\n\nprose\n": "",
	} {
		got := ""
		for _, s := range ParseRoadmap([]byte(in)).Count(nil) {
			got += fmt.Sprintf("%d/%d filed %d", s.Done, s.Total, s.Filed)
		}
		if got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
