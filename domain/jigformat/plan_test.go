package jigformat

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// The roadmap of Jig's spec-plan.test.ts, byte for byte.
const waved = "# Roadmap — Plan\n\n## Phase 1 — First\n\n" +
	"- [x] `T-done` — Shipped thing — already merged\n" +
	"- [ ] `T-a` — Alpha work — goal\n" +
	"- [ ] Beta work — not filed yet (after: `T-a` — needs it)\n" +
	"- [ ] fog: Gamma area — unclear\n" +
	"- [ ] <placeholder>\n" +
	"- [ ] `.dot` — dot-led id is no task id\n\n" +
	"## Phase 02 -- Second\n" +
	"- [ ] `T-c` — Charlie — goal\n  wrapped line of Charlie\n" +
	"- [ ] Delta — goal\n" +
	"- [ ] Echo — in no wave\n" +
	"- [ ] Кириллица — goal\n" +
	"- [ ] ПРИВЕТ and [x] inside\n" +
	"## Waves\n\n" +
	"1. Shipped thing; `T-a`; beta WORK\n" +
	"2. Gamma area; Charlie;\n   Delta.\n" +
	"3. ghost; Delta; Кириллица; привет and [x] inside; T-c\n" +
	"4. Alpha work; <placeholder>\n" +
	"## Notes\n5. not a wave here"

func rows(p Plan) (out []string) {
	for _, w := range p.Waves {
		out = append(out, fmt.Sprintf("wave %d", w))
	}
	for _, x := range p.Problems {
		out = append(out, fmt.Sprintf("problem %d %s %s", x.Wave, x.Why, x.Entry))
	}
	for _, i := range p.Items {
		out = append(out, fmt.Sprintf("item %d %d %t %s %s %s", i.Phase, i.Wave, i.Checked, i.Task, i.Kind, i.Title))
	}
	return out
}

// The rows are what _spec_plan_parse of Jig writes for the roadmap, "-" being -1 or "".
func TestPlanParse(t *testing.T) {
	want := []string{
		"wave 1", "wave 2", "wave 3", "wave 4",
		"problem 3 unmatched ghost", "problem 2 repeated Delta", "problem 3 repeated Delta",
		"problem 3 unmatched привет and [x] inside", "problem 2 repeated Charlie", "problem 3 repeated T-c",
		"problem 1 repeated `T-a`", "problem 4 repeated Alpha work",
		"item 1 1 true T-done filed Shipped thing",
		"item 1 -1 false T-a filed Alpha work",
		"item 1 1 false  plain Beta work",
		"item 1 2 false  fog Gamma area",
		"item 1 -1 false  plain `.dot`",
		"item 2 -1 false T-c filed Charlie",
		"item 2 -1 false  plain Delta",
		"item 2 -1 false  plain Echo",
		"item 2 3 false  plain Кириллица",
		"item 2 -1 true  plain ПРИВЕТ and [x] inside",
	}
	p := ParseRoadmap([]byte(waved)).Plan()
	if got := rows(p); !p.HasWaves || !slices.Equal(got, want) {
		t.Errorf("got:\n%s", strings.Join(got, "\n"))
	}
	if ParseRoadmap([]byte("## Phase 1\n- [ ] a\n## Waves and more\n1. a\n")).Plan().HasWaves {
		t.Error("a section that only begins with Waves is no wave list")
	}
}

// A byte A0 inside a Cyrillic letter is no blank, and only A-Z fold.
func TestPlanParseBytes(t *testing.T) {
	p := ParseRoadmap([]byte("## Waves\n1. Рабочий\n2. ÀÉ\n## Phase 1\n- [ ] Рабочий\n- [ ] àé — x\n")).Plan()
	want := []string{"wave 1", "wave 2", "problem 2 unmatched ÀÉ", "item 1 1 false  plain Рабочий", "item 1 -1 false  plain àé"}
	if got := rows(p); !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
}

func TestItemParts(t *testing.T) {
	for in, want := range map[string]string{
		"`a` — Title — the goal (after: B — why; after: Phase 2 — more)": "Title|the goal|B,Phase 2",
		"fog: Area - unclear":       "Area|unclear|",
		"Only a title (after: `x`)": "Only a title||x",
		"`a` — ":                    "-||",
	} {
		title, goal, after := Parts(in)
		if got := title + "|" + goal + "|" + strings.Join(after, ","); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// An item with no title is shown as "-" but is named by no wave entry, "-" included, as in jig spec plan;
// an id still finds it.
func TestPlanEmptyTitleIsNotNamed(t *testing.T) {
	p := ParseRoadmap([]byte("## Phase 1\n- [ ] \n## Waves\n1.  - \n")).Plan()
	want := []string{"wave 1", "problem 1 unmatched -", "item 1 -1 false  plain -"}
	if got := rows(p); !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	p = ParseRoadmap([]byte("## Phase 1\n- [ ] `T-x` — \n## Waves\n1. T-x\n")).Plan()
	want = []string{"wave 1", "item 1 1 false T-x filed -"}
	if got := rows(p); !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// Ported from Jig's spec-plan-cmd-waves: a wave opens when every wave before it has merged, and a
// wave with an entry that names no item holds those after it.
func TestPlanDecide(t *testing.T) {
	plan := ParseRoadmap([]byte("## Phase 1\n- [ ] `a` — A\n- [ ] B\n- [ ] C\n- [ ] D\n- [ ] E\n- [ ] fog: F\n- [ ] `g` — G\n" +
		"## Waves\n1. a\n2. B; C; G\n3. D\n4. F\n")).Plan()
	decide := func(merged map[string]bool, states map[string]string) (string, string) {
		waves, next := plan.Decide(func(i Planned) (string, bool) {
			state := states[i.Title]
			if state == "" {
				state = "not-filed"
			}
			return state, merged[i.Title]
		})
		var w []string
		for _, n := range plan.Waves {
			w = append(w, waves[n])
		}
		return strings.Join(w, " "), strings.Join(next, " ")
	}
	states := map[string]string{"A": "active", "F": "fog", "G": "not-started"}
	for _, c := range []struct {
		merged      map[string]bool
		waves, next string
	}{
		{nil, "open waiting waiting waiting", "running wait wait wait unscheduled wait wait"},
		{map[string]bool{"A": true}, "merged open waiting waiting", "done file file wait unscheduled wait start"},
		{map[string]bool{"A": true, "B": true, "C": true, "G": true}, "merged merged open waiting", "done done done file unscheduled wait done"},
		{map[string]bool{"A": true, "B": true, "C": true, "D": true, "G": true}, "merged merged merged open", "done done done done unscheduled fog done"},
	} {
		if waves, next := decide(c.merged, states); waves != c.waves || next != c.next {
			t.Errorf("%v: %q %q", c.merged, waves, next)
		}
	}
	for state, want := range map[string]string{"no-workspace": "find", "abandoned": "abandoned", "archived": "unarchive", "unknown": "running"} {
		if _, next := decide(nil, map[string]string{"A": state}); !strings.HasPrefix(next, want+" ") {
			t.Errorf("%s: %q", state, next)
		}
	}

	plan = ParseRoadmap([]byte("## Phase 1\n- [ ] A\n- [ ] B\n## Waves\n1. A; ghost\n2. B\n")).Plan()
	if waves, next := decide(map[string]bool{"A": true}, nil); waves != "open waiting" || next != "done wait" {
		t.Errorf("a problem: %q %q", waves, next)
	}
}
