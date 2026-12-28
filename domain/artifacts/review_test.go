package artifacts_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
)

func report(result, findings, body string) []byte {
	return []byte("---\nresult: " + result + "\nfindings: " + findings + "\n---\n# Review\n\n" + body)
}

func TestAReviewIsRead(t *testing.T) {
	body := "## Findings\n\n" +
		"- P1 | `src/cart.go:42` | two items with one id | keep only the last\n" +
		"  Input: two P1 items. Fix: use a list.\n" +
		"```\nP0 | not a finding, a detail\n```\n" +
		"* **P2** |  Makefile:12\t| a\ttarget is missing\n" +
		"- P3 | - | a name\n" +
		"\n### Questions\n\nIs an empty cart allowed?\n\n" +
		"## Each repaired finding\n\n- F1 | repaired | TestCart fails without it\n  more of it\n* F2 | Not repaired | still loses an item | twice\n\n" +
		"## For consolidation\n\nThe cart is a new module.\n"
	got, err := artifacts.ParseReview(report("failed", "3", body))
	if err != nil {
		t.Fatal(err)
	}
	want := artifacts.ReviewContent{
		Findings: []artifacts.Finding{
			{Severity: "P1", Where: "src/cart.go:42", Summary: "two items with one id | keep only the last"},
			{Severity: "P2", Where: "Makefile:12", Summary: "a target is missing"},
			{Severity: "P3", Where: "-", Summary: "a name"},
		},
		Verdicts: []artifacts.Verdict{
			{ID: "F1", Repaired: true, Evidence: "TestCart fails without it"},
			{ID: "F2", Evidence: "still loses an item | twice"},
		},
		Consolidation: "The cart is a new module.",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
}

func TestAReviewWithNoFinding(t *testing.T) {
	for _, none := range []string{"None", "none.", "NONE", ""} {
		got, err := artifacts.ParseReview(report("passed", "0", "## Findings\n\n"+none+"\n\n## For consolidation\n\nNone.\n"))
		if err != nil || len(got.Findings) != 0 || got.Consolidation != "" {
			t.Errorf("%q: %+v %v", none, got, err)
		}
	}
	// Fail only for the verdict.
	if _, err := artifacts.ParseReview(report("failed", "0", "## Findings\nNone\n## Each repaired finding\n- F1 | not repaired | no\n")); err != nil {
		t.Error(err)
	}
}

// A report Reel cannot read in full is never a clean one.
func TestABrokenReviewIsRefused(t *testing.T) {
	const p1 = "- P1 | a.go:1 | broken\n"
	list := func(body string) string { return "## Findings\n" + body }
	for name, content := range map[string][]byte{
		"a P1 that passed":       report("passed", "1", list(p1)),
		"a failure for nothing":  report("failed", "0", list("None\n")),
		"a failure for a P2":     report("failed", "1", list("- P2 | a.go | x\n")),
		"a passed not repaired":  report("passed", "0", list("None\n")+"## Each repaired finding\n- F1 | not repaired | no\n"),
		"no result":              []byte("---\nfindings: 0\n---\n## Findings\nNone\n"),
		"no number":              []byte("---\nresult: passed\n---\n## Findings\nNone\n"),
		"no section":             report("passed", "0", "Nothing to say.\n"),
		"a number too high":      report("failed", "2", list(p1)),
		"a number too low":       report("failed", "0", list(p1)),
		"no bullet":              report("passed", "0", list("P1 | a.go:1 | broken\n")),
		"a numbered item":        report("passed", "0", list("1. P1 | a.go:1 | broken\n")),
		"a heading":              report("passed", "0", list("### P0: broken\n")),
		"a heading of level two": report("passed", "0", list("None\n## P1 broken\n")),
		"bold without bars":      report("passed", "0", list("- **P1**: broken\n")),
		"a small letter":         report("passed", "0", list("- p1 | a.go:1 | broken\n")),
		"a table":                report("passed", "0", list("| P1 | a.go | broken |\n")),
		"brackets":               report("passed", "0", list("- [P1] a.go broken\n")),
		"two parts":              report("failed", "1", list("- P1 | broken\n")+p1),
		"indented first":         report("passed", "0", list("  - P1 | a.go | broken\n")),
		"a P1 nested under a P2": report("passed", "1", list("- P2 | a.go | x\n  - P1 | a.go:1 | broken\n")),
		"fenced first":           report("passed", "0", list("```\n- P1 | a.go | broken\n```\n")),
		"a fence never closed":   report("failed", "1", list(p1+"```\n- P1 | b.go | broken\n")),
		"a second section":       report("passed", "0", list("None\n## Other\n## Findings\n"+p1)),
		"no place":               report("failed", "1", list("- P1 |  | broken\n")),
		"no summary":             report("failed", "1", list("- P1 | a.go |  \n")),
		"an absolute place":      report("failed", "1", list("- P1 | /etc/passwd | x\n")),
		"a place above":          report("failed", "1", list("- P1 | a/../../b:3 | x\n")),
		"a place at home":        report("failed", "1", list("- P1 | ~/a.go | x\n")),
		"a finding in words":     report("passed", "0", list("- Severity P1, a.go:1: broken\n")),
		"none and a finding":     report("passed", "0", list("None of these is small.\n- Severity P1, a.go:1: broken\n")),
		"no P0, and a P1":        report("passed", "0", list("None. No P0, P1: a.go loses an item.\n")),
		"no P0 and P1 at":        report("passed", "0", list("None. No P0 and P1 at a.go loses an item.\n")),
		"none but a P1":          report("passed", "0", list("None. No P0, but a P1: a.go loses an item.\n")),
		"an address":             report("failed", "1", list("- P1 | https://example.com/a | x\n")),
		"a script":               report("failed", "1", list("- P1 | javascript:alert(1) | x\n")),
		"a verdict in words":     report("passed", "0", list("None\n")+"## Each repaired finding\n- F1: repaired, fine\n"),
		"another verdict":        report("passed", "0", list("None\n")+"## Each repaired finding\n- F1 | maybe | x\n"),
		"a verdict with no why":  report("passed", "0", list("None\n")+"## Each repaired finding\n- F1 | repaired | \n"),
		"a verdict twice":        report("passed", "0", list("None\n")+"## Each repaired finding\n- F1 | repaired | a\n- F1 | repaired | b\n"),
	} {
		if got, err := artifacts.ParseReview(content); err == nil {
			t.Errorf("%s: read as %+v", name, got)
		}
	}
	// A run that began before this form has only the result, which Check still takes.
	if err := artifacts.Check(artifacts.Review, []byte("---\nresult: passed\n---\n# R\n")); err != nil {
		t.Error(err)
	}
}

// What a reader writes for a place in a file of the root is as good as below a directory.
func TestAPlaceIsReadAsItIsWritten(t *testing.T) {
	for _, place := range []string{"main.go:42, 57", "main.go:Foo", "src/main.go:42, 57", "Makefile", "main.go:3:7", "-"} {
		got, err := artifacts.ParseReview(report("failed", "1", "## Findings\n- P1 | "+place+" | broken\n"))
		if err != nil || got.Findings[0].Where != place {
			t.Errorf("%s: %+v, %v", place, got, err)
		}
	}
	for _, none := range []string{"None", "none.", "**None**", "No findings.", "None. The change does what it says.",
		"_None_", "No new findings.", "No issues found.", "Nothing.", "N/A", "None. No P0 or P1 found.", "None. No P0/P1 findings", "None. No P0, P1 or P2.", ""} {
		if _, err := artifacts.ParseReview(report("passed", "0", "## Findings\n\n"+none+"\n")); err != nil {
			t.Errorf("%q: %v", none, err)
		}
	}
}

func TestTheAuthorsLines(t *testing.T) {
	got := artifacts.ParseAuthor("## What changed\n- F9 | fixed | not a section of lines\n\n" +
		"## repairs\nThe cause.\n- F1 | fixed | TestA | and B\n### More\n* F2 | Dismissed | it is wrong\n- F3 | done | x\n- F4 | dismissed | \n- F5: the cause\n- F1 | dismissed | again\n" +
		"```\n- F8 | fixed | quoted\n```\n- another line\n\n" +
		"### Noticed\n- P3 | `a.go:3` | a name\n- P2 | - | a gap\n- P1 | a.go | not for this list\n- P2 | /abs | x\n- P2 | a.go\n- Just a remark.\n")
	want := artifacts.AuthorLines{
		Settled: []artifacts.Settled{{ID: "F1", Reason: "TestA | and B"}, {ID: "F2", Dismissed: true, Reason: "it is wrong"}},
		Noticed: []artifacts.Finding{{Severity: "P3", Where: "a.go:3", Summary: "a name"}, {Severity: "P2", Where: "-", Summary: "a gap"}},
		Ignored: []string{"- F3 | done | x", "- F4 | dismissed |", "- F5: the cause", "- F1 | dismissed | again", "- P1 | a.go | not for this list", "- P2 | /abs | x", "- P2 | a.go"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %#v", got)
	}
}

func TestFindingsAreReadBack(t *testing.T) {
	entries := []artifacts.LedgerEntry{
		{ID: "F1", Severity: "P1", Status: "fixed", Where: "a.go:1", Summary: "a | b \\d"},
		{ID: "F2", Severity: "P2", Status: "dismissed", Where: "-", Summary: "two\nlines\t\"quoted\"", Reason: "because\n- F9 | P1 | closed | a.go | x\n## Findings\n\nand the end\n"},
		{ID: "F3", Severity: "P0", Status: "open", Where: "b.go", Summary: `"quoted" at the start`, Reason: "```"},
		{ID: "F4", Severity: "P3", Status: "deferred", Where: "c.go", Summary: " spaced "},
		{ID: "F5", Severity: "P3", Status: "closed", Where: "c.go", Summary: "x", Reason: " "},
	}
	for _, c := range []artifacts.FindingsContent{
		{},
		{Entries: entries, Previous: true, Repeats: []string{"the change did not move"}, Changed: []string{"a.go", "b.go"},
			Consolidation: []string{"a gap\n## Findings\n- F7 | P1 | open | a | b"},
			Knowledge:     []string{".ai/knowledge/a.md (paths: a.go)"}},
	} {
		content := artifacts.EncodeFindings(c)
		got, err := artifacts.ParseFindings(content)
		if err != nil || !reflect.DeepEqual(got, c.Entries) {
			t.Errorf("%v\n%#v\n%s", err, got, content)
		}
		if err := artifacts.Check(artifacts.Findings, content); err != nil {
			t.Error(err)
		}
		for _, heading := range []string{"\n## What repeats\n", "\n## Files changed since the review\n", "\n## For consolidation\n", "\n## Knowledge to check against\n"} {
			if strings.Contains(string(content), heading) != (c.Previous) {
				t.Errorf("%q in %s", heading, content)
			}
		}
	}
	if !artifacts.Findings.Known() {
		t.Error("the kind is not known")
	}
	for _, bad := range []string{"", "# Findings\n", "## Findings\n- F1 | P9 | open | a | b\n", "## Findings\n- F1 | P1 | gone | a | b\n", "## Findings\nsomething\n"} {
		if artifacts.Check(artifacts.Findings, []byte(bad)) == nil {
			t.Errorf("%q passed", bad)
		}
	}
}

func TestAReaderIsNotGivenTheAuthorsStory(t *testing.T) {
	hash := strings.Repeat("a", 40)
	change := func(summary string) []byte {
		out, err := artifacts.EncodeChange(artifacts.ChangeContent{Summary: summary, Base: hash, Tree: hash, Patch: "## Assumptions\n"})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	given := func(summary string) string {
		out, err := artifacts.ForReader(change(summary))
		if err != nil {
			t.Fatal(err)
		}
		c, err := artifacts.ParseChange(out)
		if err != nil || c.Base != hash || c.Tree != hash || c.Patch != "## Assumptions\n" {
			t.Fatalf("%+v %v", c, err)
		}
		return c.Summary
	}
	got := given("---\nclass: T2\n---\nstory-0\n## What changed\nstory-1\n## Evidence\nkept-1\n```\n## Unfinished\nkept-2\n```\n" +
		"## Repairs\nkept-3\n### F1\nkept-4\n### Assumptions\nstory-2\n## Found and fixed outside the scope\nkept-5\n" +
		"## Differences from the specification\nkept-6\n## Unfinished\nstory-3\n## Noticed\nstory-4\n# Other\nstory-5\n" +
		"## Report\n### Evidence:\nkept-7\n### What changed\nstory-6\n```\n")
	if strings.Contains(got, "story-") {
		t.Errorf("the story: %s", got)
	}
	for i := 1; i <= 7; i++ {
		if !strings.Contains(got, "kept-"+string(rune('0'+i))) {
			t.Errorf("no kept-%d in %s", i, got)
		}
	}
	// The review of a release reads its report.
	if got := given("## What changed\nstory\n\n## Release\n\n```json\n{\"number\":\"1.2.0\"}\n```\n"); strings.Contains(got, "story") {
		t.Errorf("the story: %s", got)
	} else if r, err := artifacts.ParseReleaseReport(got); err != nil || r.Number != "1.2.0" {
		t.Errorf("%+v %v in %q", r, err, got)
	}
	// A project may have replaced the text that asks for the sections.
	for _, summary := range []string{"I did it all.", "## My report\nstory\n"} {
		if got := given(summary); strings.Contains(got, "story") || strings.Contains(got, "I did") || got == "" {
			t.Errorf("%q: %q", summary, got)
		}
	}
	if _, err := artifacts.ForReader([]byte("no change")); err == nil {
		t.Error("what is no change is read")
	}
}

func TestChangedBetween(t *testing.T) {
	part := func(name, line string) string {
		return "diff --git a/" + name + " b/" + name + "\nindex 1..2 100644\n--- a/" + name + "\n+++ b/" + name + "\n@@ -1 +1 @@\n+" + line + "\n"
	}
	renamed := "diff --git a/old.go b/new.go\nsimilarity index 100%\nrename from old.go\nrename to new.go\n"
	before := part("a.go", "1") + part("b.go", "1") + part("z.go", "1")
	after := part("a.go", "1") + renamed + part("b.go", "2")
	if got := artifacts.ChangedBetween(before, after); !slices.Equal(got, []string{"b.go", "new.go", "z.go"}) {
		t.Errorf("%v", got)
	}
	if got := artifacts.ChangedBetween(before, before); len(got) != 0 {
		t.Errorf("%v", got)
	}
}
