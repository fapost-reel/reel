package artifacts_test

import (
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
)

// judged is a review of nothing new with the lines of its verdicts, failed or passed as told.
func judged(result string, lines ...string) []byte {
	return report(result, "0", "## Findings\nNone\n## Each repaired finding\n"+strings.Join(lines, "\n")+"\n")
}

// The second part of a line is the verdict, whatever is written beside it.
func TestAVerdictIsItsFieldAlone(t *testing.T) {
	for _, words := range []string{"F4 | %s | x", "**F4** | **%s** | x", "F4 (level key vs. flow) | %s | …", "F4, level key | %s | x", "F4: the key | %s | x",
		"F4 - the key | %s | x", "F4 (src/cart.go:42) | %s | x", "F4 (не до конца) | %s | x", "F4 (first path only) | %s | x",
		"F4 | %s | repaired", "F4 | %s | not repaired | x", "F4 | %s | repaired only in a.go, b.go still loses an item", "F4 | %s | a.go is repaired, b.go is not",
		"F4 | %s | no item is lost: fixed by the lock", "F4 | %s | the test does not fail with the fixed path"} {
		for verdict, result := range map[string]string{"repaired": "passed", "not repaired": "failed", "Not repaired": "failed"} {
			line := "- " + strings.Replace(words, "%s", verdict, 1)
			got, err := artifacts.ParseReview(judged(result, line))
			if err != nil || len(got.Verdicts) != 1 || got.Verdicts[0].ID != "F4" || got.Verdicts[0].Repaired != (verdict == "repaired") {
				t.Errorf("%s: %+v, %v", line, got.Verdicts, err)
			}
		}
	}
	got, _ := artifacts.ParseReview(judged("passed", "- F4 (the key) | repaired | only  in a.go | x"))
	if len(got.Verdicts) != 1 || got.Verdicts[0].Evidence != "only in a.go | x" {
		t.Errorf("the evidence is not kept as it was written: %+v", got.Verdicts)
	}
}

// What is no verdict is refused with the form to follow, and never read as repaired.
func TestALineThatIsNoVerdictIsRefused(t *testing.T) {
	for _, line := range []string{
		"- **F4, level key:** …",
		"- F4: repaired, fine",
		"- F4 | | x",
		"- F4 | done | x",
		"- F4 | repaired? | x",
		"- F4 | partly repaired | x",
		"- F4 | not_repaired | x",
		"- F4 | repaired, but not in b.go | x",
		"- F4 | x | repaired",
		"- F4 | repaired",
		"- F4 | repaired |",
		"- F4, F5 | repaired | x",
		"- F4 (as f5) | repaired | x",
		"- F4-F6 | repaired | x",
		"- F4/5 | repaired | x",
		"- F4.5 | repaired | x",
		"- F4? | repaired | x",
		"- f4 | repaired | x",
		"| F4 | repaired | x |",
		"- Finding F4 | repaired | x",
		"- | repaired | x",
	} {
		got, err := artifacts.ParseReview(judged("passed", line))
		if err == nil || !strings.Contains(err.Error(), "not in the form") || !strings.Contains(err.Error(), "| repaired | what shows it") {
			t.Errorf("%s: read as %+v, %v", line, got.Verdicts, err)
		}
	}
}

// A finding has one verdict: a second one, however it is written, is not passed over.
func TestAFindingJudgedTwiceIsRefused(t *testing.T) {
	for _, second := range []string{"- F4 | repaired | b", "- F4 (the key) | not repaired | b", "- Finding F4 | not repaired | b", "  - F4 | not repaired | b",
		"  - F4 | not  repaired | b", "| Finding F4 | not repaired | b |", "  | F4 | not repaired | b |"} {
		for _, result := range []string{"passed", "failed"} {
			if got, err := artifacts.ParseReview(judged(result, "- F4 | repaired | a", second)); err == nil {
				t.Errorf("%s: read as %+v", second, got.Verdicts)
			}
		}
	}
	// What stands below a verdict is its detail.
	if got, err := artifacts.ParseReview(judged("passed", "- F4 | repaired | a", "  F4 | the old line | b", "```", "- F4 | not repaired | b", "```")); err != nil || len(got.Verdicts) != 1 {
		t.Errorf("%+v, %v", got.Verdicts, err)
	}
}

func TestARefusedLineIsQuotedWithItsForm(t *testing.T) {
	long := "- F4 | half | " + strings.Repeat("é", 500)
	cut := string([]rune(long)[:300])
	for name, c := range map[string]struct {
		content []byte
		want    []string
	}{
		"a verdict": {judged("passed", long), []string{"a verdict that is not in the form", `"` + cut + `"`, "- F4 | repaired | what shows it", "- F4 | not repaired | what shows it", "under ## Each repaired finding, outside a block of code"}},
		"a finding judged twice": {judged("passed", "- F4 | repaired | a", "- F4 (the key) | repaired | b"),
			[]string{"a finding judged twice", `"- F4 (the key) | repaired | b"`, "- F4 | repaired | what shows it"}},
		"a finding": {report("failed", "1", "## Findings\n- P1: "+strings.Repeat("é", 500)+"\n"),
			[]string{"a finding that is not in the form", `"- P1: ` + strings.Repeat("é", 294) + `"`, "- P1 | src/cart.go:42 | what is wrong"}},
	} {
		_, err := artifacts.ParseReview(c.content)
		if err == nil {
			t.Errorf("%s: read", name)
			continue
		}
		for _, want := range c.want {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s: not told %q: %v", name, want, err)
			}
		}
	}
}
