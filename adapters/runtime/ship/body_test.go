package ship

import (
	"crypto/sha256"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	forges "github.com/fapost-reel/reel/adapters/forge"
	"github.com/fapost-reel/reel/adapters/forge/github"
	"github.com/fapost-reel/reel/adapters/forge/gitlab"
	"github.com/fapost-reel/reel/domain/forge"
)

// What GitHub would act on, in the source of a text: a mention, a reference, markup that hides or
// rewrites, a link to an issue.
var calls = []*regexp.Regexp{
	regexp.MustCompile(`(^|[^A-Za-z0-9])@[A-Za-z0-9]`),
	regexp.MustCompile(`#[0-9]`),
	regexp.MustCompile(`(?i)GH-[0-9]`),
	regexp.MustCompile(`<[A-Za-z!/?]`),
	regexp.MustCompile(`&(#|[A-Za-z]+;)`),
	regexp.MustCompile(`(?i)/(issues|pull|pulls|discussions)/[0-9]`),
}

const loud = "@octocat and @org/team, (@dev) `@code` closes #1, Fixes: #22, resolves owner/repo#3, GH-4, gh-5\n" +
	"close https://github.com/owner/repo/issues/6 and https://github.com/owner/repo/pull/7\n" +
	"# heading @h #8\n| table | @t |\n|---|---|\n| #9 | x |\n\n```\n@in-code #10\n```\n" +
	"<!-- hidden -->\n<details><summary>x</summary></details>\n&#64;entity &commat;other &#35;11 \\@escaped \\#12\n"

// pullBody is the description of the pull request as Reel writes it.
func pullBody(p bodyParts) string { return p.described(pullText(p)) }

func TestTheBodyCallsNobody(t *testing.T) {
	t.Parallel()
	text := []byte("# " + strings.ReplaceAll(loud, "\n", " ") + "\n\n## Goal\n\n" + loud + "\n## Other\n")
	one := strings.Join(strings.Fields(loud), " ")
	knows := "## Checked\n- " + one + "\n\n## Not checked\n- " + one + "\n\n## Left for a person\n\n" + loud
	body := pullBody(bodyParts{
		brief: text, changes: "## Found and fixed outside the scope\n\n" + loud, knowledge: knows,
		verification: judgedBy("- accepted | AC-05 | " + one), notes: []string{one}, deferred: []string{one},
		dismissed: []string{one}, waived: []string{one}, run: "run-1", leftOut: []string{"@left/#13", "<b>x</b>"},
	})
	title := pullTitle(text, "", "task")
	message := title
	for _, s := range []string{body, message} {
		for _, call := range calls {
			if found := call.FindString(s); found != "" {
				t.Errorf("%s: %q in\n%s", call, found, s)
			}
		}
	}
	// Only invisible breaks were put in: what is read is what was written.
	read := strings.ReplaceAll(body, "\u200b", "")
	for _, line := range strings.Split(strings.TrimSpace(loud), "\n") {
		if strings.Count(read, line) < 3 {
			t.Errorf("%q is read %d times", line, strings.Count(read, line))
		}
	}
	// What the agent names the work with goes the same way.
	report := "---\ntitle: \"" + one + "\"\ngoal: \"" + one + "\"\nwhy: \"" + one + "\"\nknowledge: \"" + one + "\"\n---\n"
	body = pullBody(bodyParts{brief: text, knowledge: report, run: "run-1"})
	reported := pullTitle(text, report, "task")
	for _, s := range []string{body, reported} {
		if !strings.Contains(s, "octocat") {
			t.Errorf("the report's words are not there:\n%s", s)
		}
		for _, call := range calls {
			if found := call.FindString(s); found != "" {
				t.Errorf("%s: %q in\n%s", call, found, s)
			}
		}
	}
	if read := strings.ReplaceAll(body, "\u200b", ""); !strings.HasPrefix(read, one+"\n\n**Why.** "+one+"\n\n**Knowledge.** "+one+"\n") {
		t.Errorf("the goal is not what was written:\n%s", read)
	}
	if utf8.RuneCountInString(reported) > 200 {
		t.Errorf("title %q", reported)
	}
	if got := neutral("a@example.com and x#y, a < b, R&D"); got != "a@example.com and x#y, a < b, R&D" {
		t.Errorf("garbled for nothing: %q", got)
	}
	if strings.ContainsAny(title, "\r\n") || utf8.RuneCountInString(title) > 200 {
		t.Errorf("title %q", title)
	}
	if long := pullTitle([]byte("# "+strings.Repeat("ä @x ", 200)), "", "task"); utf8.RuneCountInString(long) > 200 || !utf8.ValidString(long) {
		t.Errorf("a long title of %d", utf8.RuneCountInString(long))
	}
	if got := pullTitle([]byte("no heading"), "", "the-task"); got != "the-task" {
		t.Errorf("title %q", got)
	}
}

func TestTheBodyIsBounded(t *testing.T) {
	t.Parallel()
	body := pullBody(bodyParts{brief: []byte("## Goal\nx\n"), changes: "## Found and fixed outside the scope\n```go\n" + strings.Repeat("é\n", 70_000), run: "run-1"})
	if n := utf8.RuneCountInString(body); n > 60_000 || !utf8.ValidString(body) {
		t.Errorf("%d characters", n)
	}
	if !strings.HasSuffix(body, "\n```\n\n_The text was cut at 60000 characters._\n\nReel run run-1\n") {
		t.Errorf("ends %q", body[max(0, len(body)-120):])
	}
}

// A fence left open by one part would turn the parts after it into code.
func TestAnOpenFenceIsClosed(t *testing.T) {
	t.Parallel()
	body := pullBody(bodyParts{brief: []byte("## Goal\n~~~~\nopen\n```\n"), knowledge: "## Left for a person\n\n```\nopen", run: "r"})
	want := "~~~~\nopen\n```\n~~~~\n\n**Left for a person**\n\n```\nopen\n```\n\nReel run r\n"
	if body != want {
		t.Errorf("%q", body)
	}
}

// Secrets that got as far as an artifact are not published.
func TestTheBodyHoldsNoKey(t *testing.T) {
	t.Parallel()
	key := "ghp_" + strings.Repeat("a1", 20)
	body := pullBody(bodyParts{brief: []byte("# " + key), changes: "## Found and fixed outside the scope\n" + key,
		knowledge: "## Checked\n- " + strings.Repeat("x", 490) + " " + key, run: "r"})
	// An item is redacted before it is cut, which would leave half a key that nothing knows.
	if strings.Contains(body+pullTitle([]byte("# "+key), "", "t"), "ghp_") {
		t.Error("the key is sent")
	}
	report := "---\ntitle: \"Uses " + key + "\"\ngoal: \"Holds " + key + "\"\n---\nk\n"
	body = pullBody(bodyParts{knowledge: report, run: "r"})
	title := pullTitle(nil, report, "t")
	if strings.Contains(body+title, key) || !strings.HasPrefix(title, "Uses ") || !strings.HasPrefix(body, "Holds ") {
		t.Errorf("the key of the report: %q\n%s", title, body)
	}
}

// The agent that consolidates names the work and its goal in the project's language; the brief's
// words are sent only for what it left out.
func TestTheReportNamesTheWork(t *testing.T) {
	t.Parallel()
	brief := []byte("# Из brief\n\n## Goal\n\nЦель из brief.\n")
	for name, c := range map[string]struct{ report, title, goal string }{
		"both":            {"---\ntitle: \"Count a run once\"\ngoal: \"A run is counted once.\"\n---\n", "Count a run once", "A run is counted once."},
		"no front matter": {"", "Из brief", "Цель из brief."},
		"blank values":    {"---\ntitle: \"  \"\ngoal:\n---\n", "Из brief", "Цель из brief."},
		"only a title":    {"---\ntitle: \"Count a run once\"\n---\n", "Count a run once", "Цель из brief."},
		"only a goal":     {"---\ngoal: \"A run is counted once.\"\n---\n", "Из brief", "A run is counted once."},
		"quotes and a #": {"---\ntitle: \"Close 'Runs' # and C#\"\ngoal: \"The \"Runs\" list closes.\"\n---\n",
			"Close 'Runs' # and C#", "The \"Runs\" list closes."},
		"a line break":      {"---\ntitle: \"Count\ra run\u2028once\"\n---\n", "Count a run once", "Цель из brief."},
		"a block scalar":    {"---\ntitle: >\n  Count a run once\ngoal: |\n  Once.\n---\n", "Из brief", "Цель из brief."},
		"carriage returns":  {"---\r\ntitle: \"T\"\r\ngoal: \"G.\"\r\n---\r\n", "T", "G."},
		"no newline at all": {"---\ntitle: \"T\"\ngoal: \"G.\"\n---", "T", "G."},
	} {
		report := c.report
		// The text of the report itself is not sent.
		if name != "no newline at all" {
			report += "NO_DURABLE_KNOWLEDGE\n"
		}
		if got := pullTitle(brief, report, "task"); got != c.title {
			t.Errorf("%s: the title %q", name, got)
		}
		want := c.goal + "\n\nReel run r\n"
		if got := pullBody(bodyParts{brief: brief, knowledge: report, run: "r"}); got != want {
			t.Errorf("%s: the body %q", name, got)
		}
	}
}

// What the engine notes about the route goes out made as harmless as the rest, the same on a
// repeat, and only when there is something to say.
func TestTheBodySaysWhatTheRouteLeftOut(t *testing.T) {
	t.Parallel()
	parts := bodyParts{brief: []byte("## Goal\nx\n"), changes: "---\nclass: T2\n---\nDone.\n", run: "r", knowledge: "k",
		notes: []string{"Hotfix route: no plan and no review.", "Class lowered from T2 to T1: see #12 by @octocat"}}
	body := pullBody(parts)
	read := strings.ReplaceAll(body, "\u200b", "")
	for _, want := range []string{"**Route**\n- Hotfix route: no plan and no review.\n- Class lowered from T2 to T1: see #12 by @octocat"} {
		if !strings.Contains(read, want) {
			t.Errorf("lacks %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "@octocat") || strings.Contains(body, "#12") || strings.Contains(body, "class: T2") || pullBody(parts) != body {
		t.Errorf("%s", body)
	}
	parts.notes = nil
	if got := pullBody(parts); strings.Contains(got, "**Route**") {
		t.Errorf("an empty section:\n%s", got)
	}
}

// Every shape GitLab acts on, in and out of fenced code.
// GitHub is sent every byte as before: these are the sums of the texts before GitLab came.
func TestTheTextForGitHubIsUntouched(t *testing.T) {
	t.Parallel()
	r := &Runtime{Forge: forges.Forges{GitHub: &github.Forge{}, GitLab: &gitlab.Forge{}}}
	repository := forge.Repository{Host: "github.com", Owner: "o", Name: "n", Kind: github.Kind}
	defuse := func(s string) string { return r.defused(repository, s) }
	text := []byte("# " + pinned + "\n\n## Goal\n\n" + pinned)
	parts := bodyParts{brief: text, changes: "## Found and fixed outside the scope\n" + pinned, verification: judgedBy("- accepted | AC-05 | ok"),
		knowledge: "## Left for a person\n" + pinned, run: "run-1", deferred: []string{pinned}, leftOut: []string{"!5"}}
	plain := pullBody(parts)
	parts.defuse = defuse
	body := pullBody(parts)
	if body != plain {
		t.Errorf("GitHub's text is touched: %q", body)
	}
	title := defuse(pullTitle([]byte("# Draft: /merge !5 closes ABC-1 #2 @x\n"), "", "t"))
	for text, sum := range map[string]string{
		body:  "32b1078d9f49d1b4c6429f12fe5b258c8f1db8d69de96847653b967b4ab977a3",
		title: "c86abdbb6fb6399cec2116747fe4a8e6a2fb1e782e5622b083024dd0b20618cd",
	} {
		if got := fmt.Sprintf("%x", sha256.Sum256([]byte(text))); got != sum {
			t.Errorf("%s: %q", got, text)
		}
	}
	// Nor is anything else touched, at the level commit among it, where there is no repository.
	if got := r.defused(repository, pinned); got != pinned {
		t.Errorf("%q", got)
	}
	if got := (&Runtime{}).defused(forge.Repository{}, pinned); got != pinned {
		t.Errorf("%q", got)
	}
}

// What GitLab would act on, outside fenced code: a quick action at the start of a line, references,
// what closes an issue, and the beginning of a draft.
func TestTheTextForGitLabActsOnNothing(t *testing.T) {
	t.Parallel()
	r := &Runtime{Forge: forges.Forges{GitHub: &github.Forge{}, GitLab: &gitlab.Forge{}}}
	repository := forge.Repository{Host: "gitlab.com", Owner: "g", Name: "p", Kind: gitlab.Kind}
	defuse := func(s string) string { return r.defused(repository, s) }
	body := pullBody(bodyParts{knowledge: "## Left for a person\n" + pinned, run: "run-1", defuse: defuse})
	var fenced, open []string
	lines(body, func(line string, inside bool) {
		if inside {
			fenced = append(fenced, line)
		} else {
			open = append(open, line)
		}
	})
	outside := strings.Join(open, "\n")
	for _, act := range []string{`(?m)^/[a-z]`, `(^|[^A-Za-z0-9])@[A-Za-z0-9]`, `[#!&$%][0-9]`, `~["A-Za-z0-9]`, `(?i)GL-[0-9]`,
		`\[issue:[0-9]`, `/(merge_requests|work_items)/[0-9]`, `(Closes|and) [A-Z]+-[0-9]`} {
		if found := regexp.MustCompile(act).FindString(outside); found != "" {
			t.Errorf("%s: %q in\n%s", act, found, outside)
		}
	}
	if !slices.Contains(fenced, "/usr/bin/x 2>&1 $1 !2") {
		t.Errorf("fenced code changed: %q", fenced)
	}
	// A block in a list ends where the list does, so that GitLab reads the last line here as text.
	for _, text := range []string{"~~~\n/merge\n~~~", "- x\n  ```\n  code\n/merge", "- x\n  ```\n  code\n/assign @ada\n  ```",
		// GitLab takes carriage returns out before it looks for actions.
		"done\n\r/merge\nmore", "/\rmerge", "/mer\rge", "~~~\n\r/merge\n~~~", "~~~\n/mer\rge\n~~~",
		"- x\n  ```\n  code\n/merge\v\nmore", "~~~\n/merge\f\n~~~", "~~~\n/merge\u00a0x\n~~~", "~~~\n/merge;\n~~~"} {
		if got := defuse(text); regexp.MustCompile(`(?m)^/[a-z]`).MatchString(strings.ReplaceAll(got, "\r", "")) {
			t.Errorf("an action stands in %q", got)
		}
	}
	// What is read is what was written, and a second time changes nothing.
	if read := strings.ReplaceAll(body, "\u200b", ""); !strings.Contains(read, strings.TrimSpace(pinned)) {
		t.Errorf("%s", read)
	}
	if again := defuse(defuse(pinned)); again != defuse(pinned) {
		t.Errorf("%q", again)
	}
	for _, title := range []string{"Draft: x", "[Draft] x", "(draft) x"} {
		if got := defuse(title); got == title {
			t.Errorf("%q stays", title)
		}
	}
}

const pinned = "/merge\n/approve me\n  /assign\nsee !5 &6 %7 $8 ~bug GL-9 [issue:10] @ada #11 {x}\nCloses ABC-12 and DEF-13\n" +
	"https://gitlab.example/g/p/-/merge_requests/14 and /work_items/15\n```sh\n/usr/bin/x 2>&1 $1 !2\n```\n~~~\n/merge\n~~~\nDraft: no title\n"

// The text of the pull request names each criterion that waits for a check, and each the person accepted with
// their words.
func TestTheBodyNamesWhatWasNotProvenHere(t *testing.T) {
	t.Parallel()
	body := pullBody(bodyParts{run: "r", verification: judgedBy("- ci | AC-02 | go: tests | checks", `- accepted | AC-05 | "I looked, @ada"`)})
	for _, want := range []string{"**Not checked**\n- AC-02: proven only by the check `checks` of this pull request; Reel merges only once it passed",
		"**Accepted by the person**\n- AC-05: \"I looked,"} {
		if !strings.Contains(body, want) {
			t.Errorf("no %q in\n%s", want, body)
		}
	}
	for _, call := range calls {
		if found := call.FindString(body); found != "" {
			t.Errorf("%q in\n%s", found, body)
		}
	}
	if body := pullBody(bodyParts{run: "r", verification: []byte("---\nresult: passed\n---\nok\n")}); strings.Contains(body, "**") {
		t.Errorf("%s", body)
	}
}

// The whole text: what changed, why, what was checked and what was not, the knowledge in a line. No
// report of a stage is put into it, and no section stands empty.
func TestTheWholeText(t *testing.T) {
	t.Parallel()
	parts := bodyParts{
		brief: []byte("# T\n\n## Goal\n\nFrom the brief.\n"),
		knowledge: "---\ntitle: \"T\"\ngoal: \"An item without a title joins no wave.\"\nwhy: \"The guard never held.\"\n" +
			"knowledge: \"Written in features/a.md.\"\n---\n## Checked\n\n- `TestA` covers it\n  and fails without.\n- The old tests pass.\n\n" +
			"## Not checked\n\n- The full set.\n\n## Left for a person\n\nNone.\n",
		changes:      "## What changed\n\n| a table |\n\n## Found and fixed outside the scope\n\nNone\n",
		verification: []byte("---\nresult: passed\n---\nA long report.\n"),
		run:          "r",
	}
	want := "An item without a title joins no wave.\n\n**Why.** The guard never held.\n\n" +
		"**Checked**\n- `TestA` covers it and fails without.\n- The old tests pass.\n\n**Not checked**\n- The full set.\n\n" +
		"**Knowledge.** Written in features/a.md.\n\nReel run r\n"
	if got := pullBody(parts); got != want {
		t.Errorf("%q, want %q", got, want)
	}
	// Nothing said and a word of another language that ends as "none" does.
	parts.knowledge = "## Checked\n- None.\n\n## Not checked\n- полный набор: none\n"
	want = "From the brief.\n\n**Not checked**\n- полный набор: none\n\nReel run r\n"
	if got := pullBody(parts); got != want {
		t.Errorf("%q, want %q", got, want)
	}
}

// What a person has to see before the merge is put by Reel from its own records, whatever the report
// leaves unsaid.
func TestWhatMustBeSeenIsSaidByReel(t *testing.T) {
	t.Parallel()
	body := pullBody(bodyParts{
		brief: []byte("## Goal\nx\n"), knowledge: "---\ngoal: \"g\"\n---\nNothing to say.\n",
		changes:      "## Found and fixed outside the scope\nA guard at a.go:1, TestB.\n",
		verification: judgedBy("- ci | AC-02 | go: tests | checks", "- accepted | AC-05 | I looked"),
		deferred:     []string{"F1 P2 later"}, dismissed: []string{"F2 P1 wrong"}, waived: []string{"hooks.ship set aside"},
		notes: []string{"The design was approved by Reel."}, leftOut: []string{"coverage.out"}, run: "r",
	})
	for _, want := range []string{"**Not checked**\n- AC-02:", "**Accepted by the person**\n- AC-05: I looked",
		"**Found and fixed outside the scope**\n\nA guard at a.go:1, TestB.", "**Deferred findings**\n- F1 P2 later",
		"**Dismissed findings**\n- F2 P1 wrong", "**Hook waivers**\n- hooks.ship set aside",
		"**Route**\n- The design was approved by Reel.", "**Left out**\n- coverage.out"} {
		if !strings.Contains(body, want) {
			t.Errorf("no %q in\n%s", want, body)
		}
	}
}

// What the consolidation leaves for a person, a text of a document among it, is sent whole.
func TestWhatIsLeftForAPersonIsSent(t *testing.T) {
	t.Parallel()
	left := "Accept the rule:\n\n```\n### Retries\n\nAt most two.\n```"
	body := pullBody(bodyParts{knowledge: "## Left for a person\n\n" + left + "\n\n## Checked\nNone\n", run: "r"})
	if want := "**Left for a person**\n\n" + left + "\n\nReel run r\n"; body != want {
		t.Errorf("%q, want %q", body, want)
	}
}

// A text of a document written there as it is, headings and all, arrives whole: the section is the
// report's last, and only a heading of the form ends it.
func TestAWholeDocumentIsLeftForAPerson(t *testing.T) {
	t.Parallel()
	left := "Add this decision:\n\n# Retry twice\n\n## Context\n\nIt failed.\n\n| a | b |\n|---|---|\n| 1 | 2 |"
	body := pullBody(bodyParts{knowledge: "## Left for a person\n\n" + left + "\n\n## Supersedes\n- old | new\n", run: "r"})
	if want := "**Left for a person**\n\n" + left + "\n\nReel run r\n"; body != want {
		t.Errorf("%q, want %q", body, want)
	}
}

// What the verification says nobody checked is told where the knowledge report says nothing of it.
func TestNotCheckedOfTheVerificationIsTold(t *testing.T) {
	t.Parallel()
	parts := bodyParts{
		verification: []byte("---\nresult: passed\n---\n## Not checked\n\n- The page in a browser.\n" + strings.Repeat("- "+strings.Repeat("y", 2000)+"\n", 14)),
		knowledge:    "---\ngoal: \"g\"\n---\n## Checked\n- a\n", run: "r",
	}
	body := pullBody(parts)
	for _, want := range []string{"**Not checked**\n- The page in a browser.\n- y", "- and 3 more in the run"} {
		if !strings.Contains(body, want) {
			t.Errorf("no %q in\n%.300s", want, body)
		}
	}
	if len(body) > 8000 {
		t.Errorf("%d bytes", len(body))
	}
	parts.knowledge += "## Not checked\n- The full set.\n"
	if body = pullBody(parts); !strings.Contains(body, "**Not checked**\n- The full set.") || strings.Contains(body, "browser") {
		t.Errorf("%s", body)
	}
}

// A report from before these fields, or none, as for notes written again, still says what was done.
func TestAReportWithoutTheFieldsStillSaysWhatWasDone(t *testing.T) {
	t.Parallel()
	parts := bodyParts{
		brief:        []byte("# T\n\n## Goal\n\nThe thing is there.\n"),
		verification: judgedBy("- proven | AC-01 | TestA passes"),
		documents:    []string{".ai/knowledge/RULES.md"}, run: "r",
	}
	want := "The thing is there.\n\n**Checked**\n- AC-01: TestA passes\n\n**Knowledge.** .ai/knowledge/RULES.md\n\nReel run r\n"
	for _, report := range []string{"", "NO_DURABLE_KNOWLEDGE\n", "---\ntitle: \"T\"\n---\nk\n"} {
		parts.knowledge = report
		if got := pullBody(parts); got != want {
			t.Errorf("%q: %q, want %q", report, got, want)
		}
	}
	if got := pullBody(bodyParts{run: "r"}); got != "\n\nReel run r\n" {
		t.Errorf("%q", got)
	}
}

// Long words of an agent leave room for what a person has to see.
func TestLongWordsPushNothingOut(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("word ", 14_000)
	items := strings.Repeat("- "+strings.Repeat("y", 2000)+"\n", 40)
	body := pullBody(bodyParts{
		brief:        []byte("## Goal\n" + long + "\n"),
		knowledge:    "---\nwhy: \"" + long + "\"\n---\n## Checked\n" + items + "\n## Not checked\n" + items + "\n## Left for a person\n" + long,
		changes:      "## Found and fixed outside the scope\n" + long + "\n## Release\n```json\n{\"number\":\"1.0.0\",\"section\":\"" + long + "\"}\n```\n",
		through:      "Release-Notes-Through: abc",
		verification: judgedBy("- ci | AC-02 | go: tests | checks", "- accepted | AC-05 | I looked"),
		deferred:     []string{"F1 P2 later"}, waived: []string{"set aside"}, notes: []string{"a note"}, leftOut: []string{"a.out"}, run: "r",
	})
	if n := utf8.RuneCountInString(body); n > 60_000 {
		t.Errorf("%d characters", n)
	}
	for _, want := range []string{"**Why.** word", "- AC-02:", "- AC-05: I looked", "- F1 P2 later", "- set aside", "- a note", "- a.out",
		"- and 28 more in the run", "Release-Notes-Through: abc\n\nReel run r\n"} {
		if !strings.Contains(body, want) {
			t.Errorf("no %q in %d characters", want, len(body))
		}
	}
	if got := strings.Count(body, "- and 28 more in the run"); got != 2 {
		t.Errorf("%d lists are bounded", got)
	}
}
