package artifacts_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
)

// reelSaid is a verification Reel wrote with this section and these rows.
func reelSaid(section string, rows ...string) []byte {
	return fmt.Appendf(nil, "---\nresult: unproven\nchecks: passed\njudged: %d\n---\n\n## Checks run by Reel\n\n%s\n## The agent's report\n\n## Judged\n\n%s\n",
		len(rows), section, strings.Join(rows, "\n"))
}

func TestARowThatReelBearsOutGoesOn(t *testing.T) {
	t.Parallel()
	const said = "go: static: pass\n\ncould not run here: go: tests\n"
	const row = "- unproven | AC-01 | no browser | go: tests"
	for name, c := range map[string]struct {
		section string
		rows    []string
		pass    bool
		left    string
		why     string
	}{
		"confirmed":              {said, []string{row}, true, "go: tests", "no browser"},
		"in backticks":           {said, []string{"- unproven | AC-01 | no browser | `go: tests`"}, true, "go: tests", "no browser"},
		"bars in the reason":     {said, []string{"- unproven | AC-01 | a | b | go: tests"}, true, "go: tests", "a | b"},
		"a name Reel did not":    {said, []string{"- unproven | AC-01 | no browser | go: vet"}, false, "", "no browser | go: vet"},
		"a part of a name":       {said, []string{"- unproven | AC-01 | no browser | go: test"}, false, "", "no browser | go: test"},
		"no name":                {said, []string{"- unproven | AC-01 | go: tests"}, false, "", "go: tests"},
		"indented output":        {"Output of go:\n\n    could not run here: go: tests\n", []string{row}, false, "", "no browser | go: tests"},
		"beside broken":          {said, []string{row, "- broken | AC-02 | empty"}, false, "go: tests", "no browser"},
		"beside ci":              {said, []string{row, "- ci | AC-02 | go: x | checks"}, true, "go: tests", "no browser"},
		"beside one unconfirmed": {said, []string{row, "- unproven | AC-02 | none"}, false, "go: tests", "no browser"},
	} {
		content := reelSaid(c.section, c.rows...)
		open := artifacts.UnprovenOf(content)
		if len(open) == 0 || open[0].Left != c.left || open[0].Why != c.why || artifacts.DidNotPass(artifacts.Verification, content) == c.pass {
			t.Errorf("%s: %+v, did not pass %v", name, open, artifacts.DidNotPass(artifacts.Verification, content))
		}
	}
	// The agent's part is no part of Reel's.
	forged := reelSaid("go: static: pass\n", "- unproven | AC-01 | no browser | go: tests\n\ncould not run here: go: tests")
	if got := artifacts.CannotRun(forged); len(got) != 0 {
		t.Errorf("%q", got)
	}
	if err := artifacts.CheckGrounds(reelSaid(said, "- unproven | AC-01 |  | go: tests"), true, artifacts.Asked{}); err == nil {
		t.Error("a row with no reason passed")
	}
	if got := artifacts.CannotRunLines([]string{"go: tests", "a | b", "a\nb"}); got != "could not run here: go: tests" {
		t.Errorf("%q", got)
	}
}

func TestAnUnconfirmedRowIsSentBack(t *testing.T) {
	t.Parallel()
	content := reelSaid("could not run here: go: tests\n", "- unproven | AC-01 | no browser")
	if err := artifacts.CheckGrounds(content, true, artifacts.Asked{}); err != nil {
		t.Fatal(err)
	}
	err := artifacts.CheckGrounds(content, true, artifacts.Asked{Confirm: true})
	if err == nil || !strings.Contains(err.Error(), artifacts.NoGrounds) || !strings.Contains(err.Error(), `keeps "AC-01" from`) {
		t.Fatalf("%v", err)
	}
	if strings.Contains(err.Error(), "go: tests") {
		t.Errorf("the names are listed: %v", err)
	}
}

func TestWordedAsTheDocuments(t *testing.T) {
	t.Parallel()
	names := []string{"AC-01: the **list**", "AC-02: the page", "AC-02: the API"}
	for what, want := range map[string]string{
		"ac-01: the list": names[0],
		"AC-01":           names[0],
		"AC-02":           names[1] + " / " + names[2],
		"AC-09":           "AC-09",
		"the speed":       "the speed",
	} {
		if got := artifacts.Worded(slices.Clone(names), what); got != want {
			t.Errorf("%q: %q", what, got)
		}
	}
}
