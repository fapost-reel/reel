package artifacts_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
)

func verification(front, body string) []byte { return []byte("---\n" + front + "\n---\n" + body) }

// rows is a verification an agent wrote alone, with the count of its rows.
func rows(result string, list ...string) []byte {
	return verification(fmt.Sprintf("result: %s\njudged: %d", result, len(list)), "## Judged\n\n"+strings.Join(list, "\n")+"\n")
}

const (
	proven   = "- proven | AC-01 | the test of the cart passes and fails without the change"
	broken   = "- broken | AC-02 | the list is empty for one item"
	unproven = "- unproven | AC-03 | no browser here"
	inCI     = "- ci | AC-04 | go: tests, packages ./x | checks"
	accepted = `- accepted | AC-05 | "leave it, I looked myself"`
	section  = "## Checks run by Reel\n\ngo: tests: left to CI (packages ./x: not judged here; the sandbox or the closed network refused them)\n\n" +
		"check seen in CI: checks\ncheck seen in CI: build (linux)\n\n## The agent's report\n\n"
)

// framed is a verification Reel wrote, with names it left to CI and saw on pull requests.
func framed(result string, list ...string) []byte {
	return verification(fmt.Sprintf("result: %s\nchecks: passed\njudged: %d", result, len(list)), section+"## Judged\n\n"+strings.Join(list, "\n")+"\n")
}

// Every item of `## Judged` is a row with a known word and no empty field, the count matches, and the result
// follows from the rows. The text of a field decides nothing.
func TestAResultRestsOnItsRows(t *testing.T) {
	for name, c := range map[string]struct {
		content        []byte
		framed, agreed bool
		refused        string
	}{
		"passed":                  {rows("passed", proven), false, false, ""},
		"None is a proof":         {rows("passed", "- proven | AC-01 | None"), false, false, ""},
		"but changes nothing":     {rows("passed", "- proven | AC-01 | passes, but not checked on Linux, nothing was proven"), false, false, ""},
		"a word in marks":         {rows("passed", "- **Proven** | AC-01 | x"), false, false, ""},
		"bars in the proof":       {rows("passed", "- proven | AC-01 | `a | b` prints 1"), false, false, ""},
		"a detail under a row":    {rows("passed", proven, "  - broken | indented | is a detail"), false, false, "judged"},
		"details not counted":     {verification("result: passed\njudged: 1", "## Judged\n\n"+proven+"\n  - broken | x | y\n\nProse.\n\n---\n"), false, false, ""},
		"a fence":                 {verification("result: passed\njudged: 1", "## Judged\n\n"+proven+"\n```\n- broken | a | b\n```\n"), false, false, ""},
		"a row in a fence only":   {verification("result: passed\njudged: 1", "## Judged\n\n```\n"+proven+"\n```\n"), false, false, "judged"},
		"None under Judged":       {verification("result: passed\njudged: 0", "## Judged\n\nNone\n"), false, false, "no row"},
		"**None.**":               {verification("result: passed\njudged: 1", "## Judged\n\n**None.**\n"), false, false, "judged"},
		"- None":                  {verification("result: passed\njudged: 1", "## Judged\n\n- None\n"), false, false, "does not begin with"},
		"no section":              {verification("result: passed\njudged: 0", "# V\n"), false, false, "no row"},
		"no count":                {verification("result: passed", "## Judged\n\n"+proven+"\n"), false, false, "judged"},
		"a wrong count":           {verification("result: passed\njudged: 2", "## Judged\n\n"+proven+"\n"), false, false, "judged"},
		"an unknown word":         {rows("passed", "- met | AC-01 | x"), false, false, "does not begin with proven"},
		"a numbered row":          {rows("passed", "1. proven | AC-01 | x"), false, false, "does not begin with `- `"},
		"two fields":              {rows("passed", "- proven | AC-01"), false, false, "three fields"},
		"an empty what":           {rows("passed", "- proven |  | x"), false, false, "empty field"},
		"an empty proof":          {rows("passed", "- proven | AC-01 | ** "), false, false, "empty field"},
		"failed":                  {rows("failed", proven, broken, unproven), false, false, ""},
		"unproven":                {rows("unproven", proven, unproven), false, false, ""},
		"broken and passed":       {rows("passed", broken), false, false, "rows make it `failed`"},
		"broken and unproven":     {rows("unproven", broken, unproven), false, false, "rows make it `failed`"},
		"unproven and passed":     {rows("passed", proven, unproven), false, false, "rows make it `unproven`"},
		"failed for nothing":      {rows("failed", proven), false, false, "rows make it `passed`"},
		"accepted":                {rows("passed", accepted), false, true, ""},
		"accepted by nobody":      {rows("passed", accepted), false, false, "no person agreed"},
		"ci":                      {framed("unproven", proven, inCI), true, false, ""},
		"ci in backticks":         {framed("unproven", "- ci | AC-04 | `go: tests, packages ./x` | `build (linux)`"), true, false, ""},
		"ci and passed":           {framed("passed", inCI), true, false, "rows make it `unproven`"},
		"ci with three fields":    {framed("unproven", "- ci | AC-04 | checks"), true, false, "four fields"},
		"ci with five fields":     {framed("unproven", inCI+" | and more"), true, false, "four fields"},
		"ci, not left":            {framed("unproven", "- ci | AC-04 | go: vet | checks"), true, false, `left these: "go: tests, packages ./x"`},
		"ci, not seen":            {framed("unproven", "- ci | AC-04 | go: tests, packages ./x | lint"), true, false, `"checks", "build (linux)"`},
		"ci without Reel":         {rows("unproven", inCI), false, false, "left nothing"},
		"ci, an agent's names":    {verification("result: unproven\njudged: 1", section+"## Judged\n\n"+inCI+"\n"), false, false, "left nothing"},
		"red checks need no rows": {verification("result: failed\nchecks: failed", "## Checks run by Reel\n\ngo: test: fail\n"), true, false, ""},
		"blocked need none":       {verification("result: failed\nchecks: blocked", "## Checks run by Reel\n\ngo: test: blocked\n"), true, false, ""},
		"an agent's own checks":   {verification("result: failed\nchecks: failed", "# V\n"), false, false, "judged"},
		"output is no row": {verification("result: passed\nchecks: passed\njudged: 1",
			"## Checks run by Reel\n\nOutput of go:\n\n    ## Judged\n    - broken | a | b\n    ```\n\n## The agent's report\n\n## Judged\n\n"+proven+"\n"), true, false, ""},
		"Reel's rows are none": {verification("result: passed\nchecks: passed\njudged: 1", "## Checks run by Reel\n\n## Judged\n\n"+proven+"\n"), true, false, "judged"},
	} {
		err := artifacts.CheckGrounds(c.content, c.framed, artifacts.Asked{Agreed: c.agreed})
		switch {
		case c.refused == "" && err != nil:
			t.Errorf("%s: %v", name, err)
		case c.refused != "" && (err == nil || !strings.HasPrefix(err.Error(), artifacts.NoGrounds) || !strings.Contains(err.Error(), c.refused)):
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A copied row of a press that was taken back is refused, by its label too; other words are of an agreement.
func TestTheWordsOfATakenBackPressHoldNoMore(t *testing.T) {
	asked := artifacts.Asked{Agreed: true, Names: []string{"AC-01: the list"}, TakenBack: []artifacts.Accepted{{What: "AC-01", Words: "enough for me"}}}
	for row, refused := range map[string]bool{
		"- accepted | AC-01 | enough for me":           true,
		"- accepted | AC-01: the list | enough for me": true,
		"- accepted | AC-01 | not needed":              false,
		"- accepted | AC-02 | enough for me":           false,
		"- proven | AC-01 | enough for me":             false,
	} {
		err := artifacts.CheckGrounds(rows("passed", row), false, asked)
		if refused != (err != nil) || err != nil && !strings.Contains(err.Error(), "took back") {
			t.Errorf("%s: %v", row, err)
		}
	}
}

// Work goes on when it passed, or when nothing but checks of the pull request is open, by valid rows.
func TestOnlyWhatCIProvesGoesOn(t *testing.T) {
	for name, c := range map[string]struct {
		content []byte
		on      bool
	}{
		"passed":            {rows("passed", proven), true},
		"passed, old form":  {verification("result: passed", "# V\n"), true},
		"failed":            {rows("failed", broken), false},
		"ci":                {framed("unproven", proven, inCI), true},
		"ci and unproven":   {framed("unproven", inCI, unproven), false},
		"ci and broken":     {framed("unproven", inCI, broken), false},
		"unproven":          {rows("unproven", unproven), false},
		"ci, a wrong count": {verification("result: unproven\njudged: 2", "## Judged\n\n"+inCI+"\n"), false},
		"ci and a bad row":  {framed("unproven", inCI, "- maybe | a | b"), false},
		"no result":         {verification("result: maybe", "# V\n"), false},
	} {
		if got := !artifacts.DidNotPass(artifacts.Verification, c.content); got != c.on {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestWhatTheRowsSayIsRead(t *testing.T) {
	content := framed("unproven", unproven, inCI, accepted)
	if got := artifacts.UnprovenOf(content); !slices.Equal(got, []artifacts.Unproven{{What: "AC-03", Why: "no browser here"}}) {
		t.Errorf("%v", got)
	}
	if got := artifacts.CIRows(content); !slices.Equal(got, []artifacts.CIRow{{What: "AC-04", Left: "go: tests, packages ./x", Check: "checks"}}) {
		t.Errorf("%v", got)
	}
	if got := artifacts.AcceptedRows(content); !slices.Equal(got, []artifacts.Accepted{{What: "AC-05", Words: `"leave it, I looked myself"`}}) {
		t.Errorf("%v", got)
	}
	if got := artifacts.UnprovenOf(rows("passed", unproven)); got != nil {
		t.Errorf("a result that says passed: %v", got)
	}
	for result, want := range map[string]string{"passed": "passed", "failed": "failed", "unproven": "unproven", "maybe": ""} {
		if got := artifacts.ResultOf(rows(result, broken)); got != want {
			t.Errorf("%s: %q", result, got)
		}
	}
}

// The names Reel writes are those a row is held to, as they are. One that a row cannot hold is left out, and a
// name of a check is no line of what was left.
func TestTheChecksReelSawAreNamed(t *testing.T) {
	names := []string{"checks", "build (linux)", "a_b*c", "two\nlines", "a | b", "x: y: left to CI (z)"}
	said := artifacts.SeenChecks(names)
	if strings.Contains(said, "lines") || strings.Contains(said, "a | b") {
		t.Fatalf("%q", said)
	}
	for _, name := range []string{"checks", "build (linux)", "a_b*c", "x: y: left to CI (z)"} {
		content := verification("result: unproven\nchecks: passed\njudged: 1", "## Checks run by Reel\n\ngo: tests: left to CI (refused)\n\n"+said+
			"\n\n## The agent's report\n\n## Judged\n\n- ci | AC-01 | go: tests | "+name+"\n")
		if err := artifacts.CheckGrounds(content, true, artifacts.Asked{}); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if got := artifacts.LeftToCI(content); !slices.Equal(got, []string{"go: tests"}) {
			t.Errorf("%s: left %v", name, got)
		}
	}
}

func TestUnprovenIsAResultOfAVerificationAlone(t *testing.T) {
	content := rows("unproven", unproven)
	if err := artifacts.Check(artifacts.Verification, content); err != nil {
		t.Error(err)
	}
	if err := artifacts.Check(artifacts.Review, content); err == nil {
		t.Error("a review took it")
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

// The row a verifying agent added of its own in the trial of 2026-12-28.
const fullSet = "- unproven | Полный набор проверок проекта и `make mac` | the full set is left to CI"

func openRows(named []string, list ...string) error {
	content := rows("unproven", list...)
	return artifacts.CheckGrounds(content, false, artifacts.Asked{Named: true, Names: named})
}

func TestNamesAreWhatTheDocumentsAsked(t *testing.T) {
	brief := []byte("# Task\n\n## Acceptance criteria\n\n- AC-01: the list is empty for no item\n- the page a | b opens\n")
	design := []byte("# Design\n\n## Acceptance\n\n- AC-01: the list is empty for no item\n\n## Risks\n\n| What can break | Test |\n|---|---|\n| **A lost** row \\| twice | `a_test.go` |\n")
	want := []string{"AC-01: the list is empty for no item", "the page a / b opens", "A lost row / twice"}
	if got := artifacts.Names(brief, design); !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
	if got := artifacts.Risks(design); !slices.Equal(got, []string{"A lost row | twice"}) {
		t.Errorf("%q", got)
	}
}

// A brief that asks in prose is stood for by its goal, whatever the other documents name.
func TestABriefInProseKeepsItsGoal(t *testing.T) {
	spec := []byte("# Spec\n\n## Acceptance criteria\n\n- AC-01: x\n")
	for name, c := range map[string]struct {
		brief []byte
		goal  bool
	}{
		"prose":          {[]byte("# Task\n\nМне нужно, чтобы список открывался.\n"), true},
		"its own titles": {[]byte("# Task\n\n## Acceptance\n\n- AC-09: y\n"), false},
	} {
		got := artifacts.Names(c.brief, spec)
		if slices.Contains(got, "The goal of the task") != c.goal {
			t.Errorf("%s: %q", name, got)
		}
	}
	if err := openRows(artifacts.Names([]byte("Prose.\n")), "- unproven | The goal of the task | no browser here"); err != nil {
		t.Error(err)
	}
}

func TestARowOfWhatNoDocumentNamedIsRefused(t *testing.T) {
	named := []string{"AC-01: the cart passes", "AC-02: корзина пуста"}
	err := openRows(named, fullSet)
	if err == nil {
		t.Fatal("the row of the full set was taken")
	}
	for _, want := range []string{artifacts.NoGrounds, "## Not checked", `"AC-01: the cart passes"`, `"AC-02: корзина пуста"`} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("no %q in %v", want, err)
		}
	}
	// A run begun before holds no row to a name.
	if err := artifacts.CheckGrounds(rows("unproven", fullSet), false, artifacts.Asked{Names: named}); err != nil {
		t.Error(err)
	}
	// Nor is a row of CI one of something unnamed: it is told so, and not to write `unproven`.
	err = artifacts.CheckGrounds(framed("unproven", "- ci | the full set | go: tests, packages ./x | checks"), true, artifacts.Asked{Named: true, Names: named})
	if err == nil || !strings.Contains(err.Error(), "## Not checked") {
		t.Error(err)
	}
}

func TestANamedCriterionIsKnownHoweverWritten(t *testing.T) {
	named := []string{"AC-01: the **cart** passes", "the page a / b opens", "AC-02 the list", "T1 routes wait"}
	for _, what := range []string{
		"AC-01: the cart passes", "ac-01:   the cart  PASSES", "`AC-01`: the cart passes", "AC-01", "AC-01: другими словами",
		"the page a / b opens", "AC-02: retold",
	} {
		if err := openRows(named, "- unproven | "+what+" | no browser here"); err != nil {
			t.Errorf("%s: %v", what, err)
		}
	}
	for _, what := range []string{"AC-03", "the page", "T1"} {
		if openRows(named, "- unproven | "+what+" | no browser here") == nil {
			t.Errorf("%s was taken", what)
		}
	}
}

// The box of a task list is no part of what its item asks.
func TestTheBoxOfATaskListIsNoPartOfAName(t *testing.T) {
	named := artifacts.Names([]byte("## Acceptance\n\n- [ ] The list opens\n- [x] AC-02: the sum\n- [X] The page loads\n"))
	if want := []string{"The list opens", "AC-02: the sum", "The page loads"}; !slices.Equal(named, want) {
		t.Errorf("%q", named)
	}
	for _, what := range []string{"The list opens", "[ ] The list opens", "AC-02"} {
		if err := openRows(named, "- unproven | "+what+" | no browser here"); err != nil {
			t.Errorf("%s: %v", what, err)
		}
	}
}

func TestATextMentionsACriterionByWholeWords(t *testing.T) {
	for name, c := range map[string]struct {
		text, what string
		named      bool
	}{
		"by its label":       {"Withdraw AC-01, it is not needed.", "AC-01: the list opens", true},
		"by its words":       {"Do not accept the **page** in a browser.", "the page in a browser", true},
		"a longer number":    {"Withdraw AC-10.", "AC-1", false},
		"after a longer one": {"AC-10 stays; take back AC-1", "AC-1", true},
		"another":            {"Withdraw AC-02.", "AC-01", false},
		"inside a word":      {"The pages are fine.", "page", false},
	} {
		if got := artifacts.Mentions(c.text, c.what); got != c.named {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// A label two names share may be left open, and a word on one of them covers no other.
func TestALabelOfTwoNamesIsOpenAndCoversNoOther(t *testing.T) {
	named := []string{"AC-01: the cart passes", "AC-01: the list opens"}
	if err := openRows(named, "- unproven | AC-01 | no browser here"); err != nil {
		t.Error(err)
	}
	// A brief and a plan word one criterion each in its own language.
	worded := artifacts.Names([]byte("## Acceptance criteria\n\n- AC-01: список открывается\n"), []byte("## Acceptance\n\n- AC-01: the list opens\n"))
	if err := openRows(worded, "- unproven | AC-01 | no browser here"); len(worded) != 2 || err != nil {
		t.Error(worded, err)
	}
	err := artifacts.CheckGrounds(rows("passed", "- accepted | AC-01: the list opens | fine"), false,
		artifacts.Asked{Named: true, Names: named, Accepted: []artifacts.Accepted{{What: "AC-01: the cart passes", Words: "fine"}}})
	if err == nil {
		t.Error("a word on one covered the other")
	}
}

func TestWhatAPersonAcceptedComesBackInTheirWords(t *testing.T) {
	const words = "Proven well enough for me, I accept it: seen | myself"
	asked := artifacts.Asked{Named: true, Names: []string{"AC-01: a", "AC-02: b"}, Accepted: []artifacts.Accepted{{What: "AC-01", Words: words}}}
	exact := "- accepted | AC-01 | " + words
	for name, c := range map[string]struct {
		content []byte
		ok      bool
	}{
		"its row":           {rows("passed", exact), true},
		"named at length":   {rows("passed", "- accepted | AC-01: a | "+words), true},
		"broken":            {rows("failed", "- broken | AC-01 | it shows nothing"), true},
		"other words":       {rows("passed", "- accepted | AC-01 | fine by me"), false},
		"proven instead":    {rows("passed", "- proven | AC-01 | the ports are open"), false},
		"lost":              {rows("passed", "- proven | AC-02 | a test"), false},
		"open beside":       {rows("unproven", exact, "- unproven | AC-01 | no browser"), false},
		"another is unsaid": {rows("passed", exact, "- accepted | AC-02 | "+words), false},
	} {
		err := artifacts.CheckGrounds(c.content, false, asked)
		if c.ok != (err == nil) {
			t.Errorf("%s: %v", name, err)
		}
		if name == "lost" && err != nil && !strings.Contains(err.Error(), "`"+exact+"`") {
			t.Errorf("the refusal does not give the row: %v", err)
		}
	}
	// A name the agent worded anew is told the row to write, not only that nobody agreed.
	err := artifacts.CheckGrounds(rows("passed", "- accepted | the first one | "+words), false, asked)
	if err == nil || !strings.Contains(err.Error(), "no person agreed") || !strings.Contains(err.Error(), "`"+exact+"`") {
		t.Error(err)
	}
	// After a conversation the other one may be accepted too.
	asked.Agreed = true
	if err := artifacts.CheckGrounds(rows("passed", exact, "- accepted | AC-02 | yes"), false, asked); err != nil {
		t.Error(err)
	}
}
