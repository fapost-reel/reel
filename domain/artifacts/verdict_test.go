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

func TestAVerdictWithALabelIsRead(t *testing.T) {
	for _, line := range []string{
		"- F4 (level key vs. flow) | repaired | …",
		"- F4 | repaired | x",
		"- **F4** (level key) | repaired | x",
		"- F4, level key | repaired | x",
		"- F4: the key | repaired | x",
		"- **F4:** | repaired | x",
		"- **F4**: the key | repaired | x",
		"- F4 - the key | repaired | x",
		"- F4 — the key | repaired | x",
		"- F4 (src/cart.go:42) | repaired | x",
		"- F4 (unit of the node) | repaired | x",
		"- F4 (the fixture) | repaired | x",
		"- F4: OpenAPI, utf8 | repaired | x",
		"- F4 | repaired | Repaired.",
		"- F4 | repaired | unit test of the fixed path passes",
		"- F4 | repaired | the item is not lost; fixed in b.go. It does not fail. Repaired in c.go too",
		"- F4 | repaired | the test fails without the repair, and the item is not lost",
	} {
		got, err := artifacts.ParseReview(judged("passed", line))
		if err != nil || len(got.Verdicts) != 1 || got.Verdicts[0].ID != "F4" || !got.Verdicts[0].Repaired {
			t.Errorf("%s: %+v, %v", line, got.Verdicts, err)
		}
	}
	got, err := artifacts.ParseReview(judged("failed", "- F4 (level key) | not repaired | still"))
	if err != nil || len(got.Verdicts) != 1 || got.Verdicts[0].ID != "F4" || got.Verdicts[0].Repaired {
		t.Errorf("not repaired: %+v, %v", got.Verdicts, err)
	}
}

// The evidence of "repaired" may not deny it, whatever marks and words stand round the denial.
func TestAnEvidenceThatSaysTheOtherVerdictIsRefused(t *testing.T) {
	for _, evidence := range []string{
		"not repaired | x", "**Not repaired**", "**Not** repaired: the same input still loses an item", "not `repaired`, x", "not-repaired, x",
		"not_repaired", "— not repaired, x", "“not repaired”, x", "> not repaired", "❌ not repaired", "still not repaired", "is not repaired",
		"isn't repaired, x", "isn’t repaired", "F4 not repaired", "no, not repaired", "(not  repaired)", "Not fully repaired: b.go still loses",
		"not yet really fixed", "partly fixed", "only repaired in a.go", "unrepaired", "not | repaired", "the path of b.go was never fixed",
		"the item was not repaired before, now it is",
	} {
		got, err := artifacts.ParseReview(judged("passed", "- F4 | repaired | "+evidence))
		if err == nil || !strings.Contains(err.Error(), "evidence says the other one") {
			t.Errorf("%s: read as %+v, %v", evidence, got.Verdicts, err)
		}
	}
	if got, err := artifacts.ParseReview(judged("failed", "- F4 | not repaired | repaired")); err == nil {
		t.Errorf("read as %+v", got.Verdicts)
	}
	got, err := artifacts.ParseReview(judged("failed", "- F4 | not repaired | repaired only in a.go"))
	if err != nil || got.Verdicts[0].Repaired {
		t.Errorf("%+v, %v", got.Verdicts, err)
	}
}

// A label is of the finding when it only repeats its words: any other may say how the finding stands.
func TestALabelRepeatsTheFinding(t *testing.T) {
	x := artifacts.LedgerEntry{ID: "F4", Where: "src/cart.go:42", Summary: "the level key is read as a flow; the nil check is missing"}
	for label, want := range map[string]bool{
		"": true, "level key vs. flow": true, "Level Key and Flow": true, "missing nil check": true, "src/cart.go:42": true,
		"NotRepaired": false, "nothing changed": false, "doesnt work": false, "unverified": false, "in part": false,
		"first path": false, "key & its twin": false, "and its twin": false, "see finding five": false, "to be checked": false, "level key, untested": false,
	} {
		if got := (artifacts.Verdict{ID: "F4", Label: label}).Names(x); got != want {
			t.Errorf("%q: %v", label, got)
		}
	}
}

const verdictForm = "- F4 | repaired | what shows it"

// Whatever can be read two ways is refused, so that an open finding is never read as repaired.
// Each line is whole but for the one fault.
func TestAVerdictThatCanBeReadTwoWaysIsRefused(t *testing.T) {
	lines := []string{
		"- **F4, level key:** …",
		"- F4, F5 | repaired | x",
		"- F4-F6 | repaired | x",
		"- F4 - F6 | repaired | x",
		"- F4 and 5 | repaired | x",
		"- F4 (and 5) | repaired | x",
		"- F4/5 | repaired | x",
		"- F4: 5 | repaired | x",
		"- F4: see also: 5 | repaired | x",
		"- F4.5 | repaired | x",
		"- F4 (v4.5) | repaired | x",
		"- F4 (F5's test) | repaired | x",
		"- F4? | repaired | x",
		"- F4 (the key?) | repaired | x",
		"- F4 (half) | repaired | x",
		"- F4 (regression persists) | repaired | x",
		"- F4 (not_repaired) | repaired | x",
		"- F4 (isn't done) | repaired | x",
		"- F4 (не до конца) | repaired | x",
		"- F4 (not repaired) | repaired | x",
		"- f4 (the key) | repaired | x",
		"- F4 the key | repaired | x",
		"- F4 (only the first path) | repaired | x",
		"- F4 (unverified) | repaired | x",
		"- F4 (nothing changed) | repaired | x",
		"- F4 (reopen) | repaired | x",
		"- F4 (the key) | x",
		"- F4 (the key) | done | x",
		"- F4 (the key) | repaired |",
	}
	for _, line := range lines {
		got, err := artifacts.ParseReview(judged("passed", line))
		if err == nil || !strings.Contains(err.Error(), "not in the form") || !strings.Contains(err.Error(), verdictForm) {
			t.Errorf("%s: read as %+v, %v", line, got.Verdicts, err)
		}
	}
}

func TestARefusedLineIsQuotedWithItsForm(t *testing.T) {
	long := "- F4 (half) | repaired | " + strings.Repeat("é", 500)
	cut := string([]rune(long)[:300])
	for name, c := range map[string]struct {
		content []byte
		want    []string
	}{
		"a verdict": {judged("passed", long), []string{"a verdict that is not in the form", `"` + cut + `"`, verdictForm, "not repaired", "nothing but the number"}},
		"a finding judged twice": {judged("passed", "- F4 | repaired | a", "- F4 (the key) | repaired | b"),
			[]string{"a finding judged twice", `"- F4 (the key) | repaired | b"`, verdictForm, "not repaired", "nothing but the number"}},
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
