package artifacts

import (
	"strings"
	"testing"
)

func TestAReportSpeaksNoMoreOfWhatWasLeftOut(t *testing.T) {
	t.Parallel()
	left := []string{".ai/knowledge/adr/20270101-new.md", ".ai/knowledge/domains/pay/RULES.md"}
	ids := []string{"adr-20270101-new"}
	const head = "---\ntitle: T\ngoal: Say what 20270101-new.md says.\nwhy: It was asked.\nknowledge: Wrote it.\n---\n"
	const before = "New.md is a word here: 20270101-new.md\n\n## Supersedes\n\nadr-old -> adr-20270101-new\n"
	for name, c := range map[string]struct{ said, want string }{
		"an item by its path":      {"- Accept .ai/knowledge/adr/20270101-new.md: it waits.\n- Run it.\n", "- Run it.\n"},
		"by its path in a folder":  {"- Accept [it](../adr/20270101-new.md).\n- Run it.\n", "- Run it.\n"},
		"by its name and its id":   {"- See `20270101-new.md`.\n- Accept adr-20270101-new.\n- Run it.\n", "- Run it.\n"},
		"on a later line of it":    {"- Accept what waits,\n  20270101-new.md.\n- Run it.\n", "- Run it.\n"},
		"with what is set in":      {"- Accept 20270101-new.md:\n  - it waits;\n\n  it is new.\n\n      jig\n- Run it.\n", "- Run it.\n"},
		"with a block of code":     {"- Accept by\n```\njig accept adr-20270101-new\n\n- x\n```\n- Run it.\n", "- Run it.\n"},
		"one of several set in":    {"- Accept:\n  - 20270101-new.md\n  - other.md\n", "- Accept:\n  - other.md\n"},
		"a row":                    {"| a | b |\n|---|---|\n| 20270101-new.md | x |\n| other.md | y |\n", "| a | b |\n|---|---|\n| other.md | y |\n"},
		"a heading and its part":   {"### adr-20270101-new\n\nIt waits.\n\n#### Why\n\nSo.\n\n### Else\n\nRun it.\n", "### Else\n\nRun it.\n"},
		"a paragraph":              {"Accept 20270101-new.md\nsoon.\n\nRun it.\n", "Run it.\n"},
		"the rules of its domain":  {"- domains/pay/RULES.md has more.\n- RULES.md has more.\n", "- RULES.md has more.\n"},
		"another of a longer name": {"- adr-20270101-new-way.md and adr/20270101-newer.md and x20270101-new.md stay.\n", "- adr-20270101-new-way.md and adr/20270101-newer.md and x20270101-new.md stay.\n"},
		"another folder's file":    {"- src/20270101-new.md stays.\n", "- src/20270101-new.md stays.\n"},
		"nothing of it":            {"- Run it.\n\n  Twice.\n", "- Run it.\n\n  Twice.\n"},
	} {
		for _, section := range []string{"Checked", "Not checked", "Left for a person"} {
			t.Run(name+" under "+section, func(t *testing.T) {
				t.Parallel()
				got := WithoutKnowledge(head+before+"\n## "+section+"\n\n"+c.said+"\n## Repairs\n\n- F1 | fixed | 20270101-new.md\n", left, ids)
				want := "---\ntitle: T\ngoal: \"\"\nwhy: It was asked.\nknowledge: \"\"\n---\n" + before + "\n## " + section + "\n\n" + c.want
				if flat(got) != flat(want+"\n## Repairs\n\n- F1 | fixed | 20270101-new.md\n") {
					t.Errorf("says\n%s\nwant\n%s", got, want)
				}
			})
		}
	}
}

// flat is a text without its empty lines and the blanks at the ends of the others.
func flat(text string) string {
	var out []string
	for line := range strings.SplitSeq(text, "\n") {
		if line = strings.TrimRight(line, " "); line != "" {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}
