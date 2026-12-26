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
		"check of a pull request: checks\ncheck of a pull request: build (linux)\n\n## The agent's report\n\n"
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
		err := artifacts.CheckGrounds(c.content, c.framed, c.agreed)
		switch {
		case c.refused == "" && err != nil:
			t.Errorf("%s: %v", name, err)
		case c.refused != "" && (err == nil || !strings.HasPrefix(err.Error(), artifacts.NoGrounds) || !strings.Contains(err.Error(), c.refused)):
			t.Errorf("%s: %v", name, err)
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
		if err := artifacts.CheckGrounds(content, true, false); err != nil {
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
