package ship

import (
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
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
	title := pullTitle(text, "task")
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
	if got := neutral("a@example.com and x#y, a < b, R&D"); got != "a@example.com and x#y, a < b, R&D" {
		t.Errorf("garbled for nothing: %q", got)
	}
	if strings.ContainsAny(title, "\r\n") || utf8.RuneCountInString(title) > 200 {
		t.Errorf("title %q", title)
	}
	if long := pullTitle([]byte("# "+strings.Repeat("ä @x ", 200)), "task"); utf8.RuneCountInString(long) > 200 || !utf8.ValidString(long) {
		t.Errorf("a long title of %d", utf8.RuneCountInString(long))
	}
	if got := pullTitle([]byte("no heading"), "the-task"); got != "the-task" {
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
	if strings.Contains(body+pullTitle([]byte("# "+key), "t"), key) {
		t.Error("the key is sent")
	}
}
