package artifacts_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
)

func verification(front, body string) []byte { return []byte("---\n" + front + "\n---\n" + body) }

const (
	notProven = "## Not proven\n\n- the page | no browser here\n"
	faults    = "## Faults\n\n- criterion | AC-01 | the list is empty for one item\n"
	criteria  = "## Criteria\n\n| Criterion | Evidence | Result |\n|---|---|---|\n| AC-01 | a test | met |\n| AC-02 | none | %s |\n"
)

func table(word string) string { return strings.Replace(criteria, "%s", word, 1) }

// A result that is not borne out by what the verification says is refused, in words that say what to write.
func TestAResultRestsOnWhatIsSaid(t *testing.T) {
	for name, c := range map[string]struct {
		content []byte
		framed  bool
		refused bool
	}{
		"passed":                      {verification("result: passed", table("met")), false, false},
		"passed, None":                {verification("result: passed", "## Not proven\n\nNone.\n"), false, false},
		"passed, not checked":         {verification("result: passed", table("not checked")), false, true},
		"passed, Not met":             {verification("result: passed", table("**Not met.**")), false, true},
		"passed, with a last bar":     {verification("result: passed", "## Criteria\n\n| c | e | r |\n|-|-|-|\n| AC-01 | x | Not checked | |\n"), false, true},
		"passed, not checked, why":    {verification("result: passed", table("not checked (no browser here)")), false, true},
		"passed, not checked: why":    {verification("result: passed", table("not checked: needs a port")), false, true},
		"passed, a cross":             {verification("result: passed", table("❌ not met — empty list")), false, true},
		"passed, met with a note":     {verification("result: passed", table("met: the row is not checked twice")), false, false},
		"passed, no leading bar":      {verification("result: passed", "## Criteria\n\nc | e | r\n-|-|-\nAC-01 | x | not checked\n"), false, true},
		"passed, a deeper heading":    {verification("result: passed", "### Not proven\n\n- the page | no browser\n"), false, true},
		"passed, a numbered heading":  {verification("result: passed", "## 6. Not proven\n\n- the page | no browser\n"), false, true},
		"passed, None and a rule":     {verification("result: passed", "## Not proven\n\nNone.\n\n---\n<!-- end -->\n"), false, false},
		"passed, None and a wrap":     {verification("result: passed", "## Not proven\n\nNone. The red package was refused a port, which\nis no fault of the change.\n"), false, false},
		"passed, None, then words":    {verification("result: passed", "## Not proven\n\nNone.\n\nThe page was never opened.\n"), false, true},
		"passed, None but one":        {verification("result: passed", "## Not proven\n\nNone: all but the page.\n"), false, true},
		"passed, indented":            {verification("result: passed", "## Not proven\n\n  - the page | no browser\n"), false, true},
		"passed, a fault":             {verification("result: passed", faults), false, true},
		"passed, another language":    {verification("result: passed", "## Not proven\n\nСтраница не открыта: none\n"), false, true},
		"failed, a deeper heading":    {verification("result: failed", "## Report\n\n#"+faults), false, false},
		"failed, could not be run":    {verification("result: failed", "## Faults\n\n- check | go test ./x | could not be run here: the sandbox closes ports\n"), false, true},
		"failed, not checked, spoken": {verification("result: failed", "## Faults\n\n- criterion | AC-01 | not checked here\n"), false, true},
		"passed, prose of a fault":    {verification("result: passed", "## Faults\n\nThe list is empty for one item, cart.go:41.\n"), false, true},
		"passed, a remark":            {verification("result: passed", "## Criteria\n\n| c | e | r | n |\n|-|-|-|-|\n| AC-01 | x | met | Partly overlaps AC-03 |\n"), false, false},
		"passed, partly":              {verification("result: passed", table("partly met")), false, true},
		"passed, None with a comma":   {verification("result: passed", "## Not proven\n\nNone, every criterion was proven.\n"), false, false},
		"passed, None and a but":      {verification("result: passed", "## Not proven\n\nNone. AC-02 was flaky, but it passed.\n"), false, false},
		"passed, None. But":           {verification("result: passed", "## Not proven\n\nNone. But the page was never opened.\n"), false, true},
		"passed, None, wrapped but":   {verification("result: passed", "## Not proven\n\nNone, all was proven\nbut the page.\n"), false, true},
		"unproven, an item wraps":     {verification("result: unproven", "## Not proven\n\n- the page | no browser\nis here\n"), false, false},
		"passed, not proven":          {verification("result: passed", notProven), false, true},
		"passed, none of them":        {verification("result: passed", "## Not proven\n\nNone of the criteria could be proven\n"), false, true},
		"unproven, no faults":         {verification("result: unproven", notProven+"## Faults\n\nNo faults.\n"), false, false},
		"failed, a fault":             {verification("result: failed", faults), false, false},
		"failed, a check":             {verification("result: failed", "## Faults\n\n- check | go test ./x | TestY: want 1, got 2\n"), false, false},
		"failed, no fault":            {verification("result: failed", "## Faults\n\nNone\n"), false, true},
		"failed, prose":               {verification("result: failed", "## Faults\n\nThe list is broken.\n"), false, true},
		"failed, no proof":            {verification("result: failed", "## Faults\n\n- check | go test | Could not be run.\n"), false, true},
		"failed, not checked here":    {verification("result: failed", "## Faults\n\n- criterion | AC-01 | not checked: needs a port\n"), false, true},
		"failed, in a fence":          {verification("result: failed", "## Faults\n\n```\n- check | a | b\n```\n"), false, true},
		"failed, Reel's red":          {verification("result: failed\nchecks: failed", "## Checks run by Reel\n\ngo: test: fail\n"), true, false},
		"failed, Reel's blocked":      {verification("result: failed\nchecks: blocked", "## Checks run by Reel\n\ngo: test: blocked\n"), true, false},
		"failed, an agent's checks":   {verification("result: failed\nchecks: failed", "# V\n"), false, true},
		"failed, Reel's passed":       {verification("result: failed\nchecks: passed", "## Checks run by Reel\n\ngo: test: pass\n"), true, true},
		"unproven":                    {verification("result: unproven", notProven), false, false},
		"unproven, nothing":           {verification("result: unproven", "## Not proven\n\nNone\n"), false, true},
		"unproven, not in the form":   {verification("result: unproven", "## Not proven\n\n- the page\n"), false, true},
		"unproven, one not in form":   {verification("result: unproven", notProven+"- and the rest\n"), false, true},
		"unproven, a fault":           {verification("result: unproven", notProven+faults), false, false},
		"output of checks is no word": {verification("result: failed\nchecks: passed", "## Checks run by Reel\n\nOutput of go:\n\n    ## Faults\n    ```\n\n## The agent's report\n\n"+faults), true, false},
		"output is no fault": {verification("result: unproven\nchecks: passed",
			"## Checks run by Reel\n\n## Faults\n\n- check | a | b\n\n## The agent's report\n\n"+notProven), true, false},
	} {
		err := artifacts.CheckGrounds(c.content, c.framed)
		if (err != nil) != c.refused {
			t.Errorf("%s: %v", name, err)
		}
		if err != nil && !strings.HasPrefix(err.Error(), artifacts.NoGrounds) {
			t.Errorf("%s: %q", name, err)
		}
	}
}

func TestWhatIsNotProvenIsRead(t *testing.T) {
	two := "## Not proven\n\n- the page | no browser here\n  more about it\n* the port | closed to the checks\n"
	want := []artifacts.Unproven{{What: "the page", Why: "no browser here"}, {What: "the port", Why: "closed to the checks"}}
	for name, c := range map[string]struct {
		content []byte
		want    []artifacts.Unproven
		result  string
	}{
		"unproven":            {verification("result: unproven", two), want, "unproven"},
		"with a fault":        {verification("result: unproven", two+faults), nil, "failed"},
		"passed":              {verification("result: passed", two), nil, "passed"},
		"behind Reel's words": {verification("result: unproven", "## Checks run by Reel\n\n## Not proven\n\n- x | y\n\n## The agent's report\n\n"+two), want, "unproven"},
		"none":                {verification("result: maybe", two), nil, ""},
	} {
		if got := artifacts.UnprovenOf(c.content); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v", name, got)
		}
		if got := artifacts.ResultOf(c.content); got != c.result {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// Only a line that says there is nothing is passed over.
func TestALineThatSaysNone(t *testing.T) {
	for line, none := range map[string]bool{
		"None.": true, "- None": true, "**None**: nothing was broken.": true, "No faults.": true, "No faults found": true,
		"Nothing is broken.": true, "None found.": true, "Нет.": true, "None.\n\n---": true,
		"None. The red package was refused a port, but that is no fault of the change.":  true,
		"None. The red package was refused a port,\nbut that is no fault of the change.": true,
		"None, the red package was refused a port.":                                      true,
		"None: all but the page": false, "None, but one": false, "None.\n\nThe list is broken": false, "None\n- the list is broken": false, "None of the criteria could be proven": false, "Nothing works": false, "No fault handling for an empty list": false,
	} {
		content := verification("result: unproven", notProven+"## Faults\n\n"+line+"\n")
		if got := artifacts.ResultOf(content) == "unproven"; got != none {
			t.Errorf("%q: %v", line, got)
		}
	}
}

func TestUnprovenIsAResultOfAVerificationAlone(t *testing.T) {
	unproven := verification("result: unproven", notProven)
	if err := artifacts.Check(artifacts.Verification, unproven); err != nil {
		t.Error(err)
	}
	if err := artifacts.Check(artifacts.Review, unproven); err == nil {
		t.Error("a review took it")
	}
	if !artifacts.DidNotPass(artifacts.Verification, unproven) {
		t.Error("unproven passed")
	}
}

func TestTheAdviceIsReels(t *testing.T) {
	section := "## Checks run by Reel\n\ngo: static: pass\ngo: tests: left to CI (packages ./x: refused; the sandbox or the closed network refused them)\n" +
		"php: tests: blocked (the sandbox or the closed network refused it)\ngo: vet: blocked (a port it needs is busy)\n" +
		"dart: checks: skip (Reel does not run this profile yet; its checks are left to you)\n\n"
	with := artifacts.Advice(verification("result: unproven", section+artifacts.NeedsPort+"\n"))
	for _, want := range []string{"Access of checks", "Verify again", "go: tests, packages ./x", "php: tests", "dart"} {
		if !strings.Contains(with, want) {
			t.Errorf("no %q in %q", want, with)
		}
	}
	if strings.Contains(with, "go: vet") {
		t.Errorf("a busy port is no setting: %q", with)
	}
	without := artifacts.Advice(verification("result: unproven", section))
	if strings.Contains(without, "Access of checks") || !strings.Contains(without, "dart") {
		t.Errorf("without the note: %q", without)
	}
}
