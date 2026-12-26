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

func TestTheBodyCallsNobody(t *testing.T) {
	t.Parallel()
	text := []byte("# " + strings.ReplaceAll(loud, "\n", " ") + "\n\n## Goal\n\n" + loud + "\n## Other\n")
	body := pullBody(bodyParts{
		brief: text, changes: loud, verification: []byte("---\nresult: passed\n---\n" + loud), knowledge: loud,
		run: "run-1", leftOut: []string{"@left/#13", "<b>x</b>"},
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
		if strings.Count(read, line) < 4 {
			t.Errorf("%q is read %d times", line, strings.Count(read, line))
		}
	}
	// What the agent names the work with goes the same way.
	one := strings.Join(strings.Fields(loud), " ")
	report := "---\ntitle: \"" + one + "\"\ngoal: \"" + one + "\"\n---\nk\n"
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
	if read := strings.ReplaceAll(body, "\u200b", ""); !strings.Contains(read, "## What\n\n"+one+"\n") {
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
	body := pullBody(bodyParts{brief: []byte("## Goal\nx\n"), changes: "```go\n" + strings.Repeat("é\n", 70_000), run: "run-1", knowledge: "k"})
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
	body := pullBody(bodyParts{brief: []byte("## Goal\n~~~~\nopen\n```\n"), changes: "  ```\nopen", run: "r", knowledge: "k"})
	want := "## What\n\n~~~~\nopen\n```\n~~~~\n\n## Changes\n\n```\nopen\n```\n\n## Knowledge\n\nk\n\nReel run r\n"
	if body != want {
		t.Errorf("%q", body)
	}
}

// Secrets that got as far as an artifact are not published.
func TestTheBodyHoldsNoKey(t *testing.T) {
	t.Parallel()
	key := "ghp_" + strings.Repeat("a1", 20)
	body := pullBody(bodyParts{brief: []byte("# " + key), changes: key, run: "r"})
	if strings.Contains(body+pullTitle([]byte("# "+key), "", "t"), key) {
		t.Error("the key is sent")
	}
	report := "---\ntitle: \"Uses " + key + "\"\ngoal: \"Holds " + key + "\"\n---\nk\n"
	body = pullBody(bodyParts{knowledge: report, run: "r"})
	title := pullTitle(nil, report, "t")
	if strings.Contains(body+title, key) || !strings.HasPrefix(title, "Uses ") || !strings.Contains(body, "## What\n\nHolds ") {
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
		// A report that is nothing but front matter has no Knowledge section.
		text := "NO_DURABLE_KNOWLEDGE"
		if name != "no newline at all" {
			report += text + "\n"
		}
		if got := pullTitle(brief, report, "task"); got != c.title {
			t.Errorf("%s: the title %q", name, got)
		}
		want := "## What\n\n" + c.goal + "\n\n## Knowledge\n\n" + text + "\n\nReel run r\n"
		if name == "no newline at all" {
			want = "## What\n\n" + c.goal + "\n\nReel run r\n"
		}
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
	for _, want := range []string{"## Route\n\n- Hotfix route: no plan and no review.\n- Class lowered from T2 to T1: see #12 by @octocat"} {
		if !strings.Contains(read, want) {
			t.Errorf("lacks %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "@octocat") || strings.Contains(body, "#12") || strings.Contains(body, "class: T2") || pullBody(parts) != body {
		t.Errorf("%s", body)
	}
	parts.notes = nil
	if got := pullBody(parts); strings.Contains(got, "## Route") {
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
	body := pullBody(bodyParts{brief: text, changes: pinned, verification: []byte("---\nresult: passed\n---\n" + pinned),
		knowledge: pinned, run: "run-1", deferred: []string{pinned}, leftOut: []string{"!5"}, defuse: defuse})
	title := defuse(pullTitle([]byte("# Draft: /merge !5 closes ABC-1 #2 @x\n"), "", "t"))
	for text, sum := range map[string]string{
		body:  "6a7079226c1cb11237ff34da7a9dd06f1b2f65c6d631cf7ec6cde734159742d2",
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
	body := pullBody(bodyParts{changes: pinned, run: "run-1", defuse: defuse})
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
	for _, want := range []string{"## Proof", "- AC-02: proven only by the check `checks` of this pull request; Reel merges only once it passed",
		"Accepted by the person:\n- AC-05: \"I looked,"} {
		if !strings.Contains(body, want) {
			t.Errorf("no %q in\n%s", want, body)
		}
	}
	for _, call := range calls {
		if found := call.FindString(body); found != "" {
			t.Errorf("%q in\n%s", found, body)
		}
	}
	if body := pullBody(bodyParts{run: "r", verification: []byte("---\nresult: passed\n---\nok\n")}); strings.Contains(body, "## Proof") {
		t.Errorf("%s", body)
	}
}
