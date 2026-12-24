package jigformat

import (
	"strings"
	"testing"
)

func pattern(t *testing.T, value string) IssuePattern {
	t.Helper()
	p, err := ParseIssuePattern(value)
	if err != nil {
		t.Fatalf("%q: %v", value, err)
	}
	return p
}

// The table of Jig's task-issue.test.ts.
func TestAnIssueIsReadFromTheStartOfAnID(t *testing.T) {
	for _, c := range []struct{ pattern, id, want string }{
		{"", "PROJ-12-fix-login", ""},
		{"''", "PROJ-12-fix-login", ""},
		{"'[A-Z][A-Z0-9]*-[0-9]+'", "SRD-2455-fix-login", "SRD-2455"},
		{"'[A-Z][A-Z0-9]*-[0-9]+'", "SRD-77", "SRD-77"},
		{"'[A-Z][A-Z0-9]*-[0-9]+'", "SRD-2455x-fix", ""},
		{"'[A-Z][A-Z0-9]*-[0-9]+'", "release-0-25-1", ""},
		{"'[A-Z][A-Z0-9]*-[0-9]+'", "fix-SRD-1", ""},
		{"[0-9]+", "123-fix-login", "123"},
		{"[0-9]+", "45_cache", "45"},
		{`"[0-9]+"`, "45.1", "45"},
		{"[0-9]+", "release-0-25-1", ""},
		{"[0-9]+", "123abc-fix", ""},
		// The longest match, as awk's.
		{"AB|ABC-[0-9]+", "ABC-12-x", "ABC-12"},
		{"[[:upper:]]+-[[:digit:]]+", "AB-1", "AB-1"},
		// A match of nothing is no issue.
		{"[0-9]*", "fix", ""},
		{"x?", "-y", ""},
		// ^ is the start of the id and not of a line in it.
		{"[0-9]+", "x\n12", ""},
	} {
		if got := pattern(t, c.pattern).Of(c.id); got != c.want {
			t.Errorf("%s of %q = %q, want %q", c.pattern, c.id, got, c.want)
		}
	}
}

func TestAPatternThatCannotBeRead(t *testing.T) {
	// \d is a letter d to Jig, so Reel reads it as nothing rather than otherwise than Jig. An
	// unbalanced group would leave its second half free of the start.
	for _, value := range []string{"[0-9", "'[A-Z'", `[A-Z]+-\d+`, "a)|(b", "(?i)x", "+"} {
		if _, err := ParseIssuePattern(value); err == nil {
			t.Errorf("%q was read", value)
		}
	}
	p, err := IssuePatternOf([]byte("git.base_branch: main\ntask.issue_pattern: '[A-Z]+-[0-9]+' # ours\n"))
	if err != nil || p.Of("SRD-1-x") != "SRD-1" || p.IsZero() || p.String() != "[A-Z]+-[0-9]+" {
		t.Errorf("%v %q %v", p.IsZero(), p.String(), err)
	}
	if p, err := IssuePatternOf(nil); err != nil || !p.IsZero() {
		t.Errorf("no file: %v", err)
	}
}

func TestWhatAPersonTypedIsANumberOrALink(t *testing.T) {
	letters, numbers := pattern(t, "[A-Z]+-[0-9]+"), pattern(t, "[0-9]+")
	for _, c := range []struct {
		p          IssuePattern
		text, want string
	}{
		{letters, "SRD-12", "SRD-12"},
		{letters, "  SRD-12\n", "SRD-12"},
		{letters, "#SRD-12", "SRD-12"},
		{letters, "SRD-12-fix", ""},
		{letters, "srd-12", ""},
		{letters, "fix SRD-12", ""},
		{letters, "", ""},
		{letters, "https://t.example.com/issue/SRD-12", "SRD-12"},
		{letters, "https://t.example.com/issue/SRD-12/", "SRD-12"},
		{letters, "https://t.example.com/issue/SRD-12-fix-the-login", "SRD-12"},
		// A part that is the number goes before one that only begins with it.
		{letters, "https://t.example.com/SRD-12/ABC-1-board", "SRD-12"},
		{letters, "https://t.example.com/OLD-1/SRD-12", "SRD-12"},
		{letters, "https://t.example.com/agile/7?b=x&issue=SRD-12&x=ABC-9", "SRD-12"},
		{letters, "https://t.example.com/board#SRD-12", "SRD-12"},
		{letters, "https://t.example.com/board#/issue/SRD-12", "SRD-12"},
		{letters, "https://SRD-1.example.com/board", ""},
		{numbers, "123", "123"},
		{numbers, "#123", "123"},
		{numbers, "https://github.com/o/r/issues/123", "123"},
		{numbers, "https://t.example.com/v2/browse/123-title?x=4", "123"},
		// Nothing that cannot begin a task's id.
		{pattern(t, ".*"), "a b", ""},
		{pattern(t, ".*"), "https://t.example.com/a%20b", ""},
		{pattern(t, "[0-9]+"), strings.Repeat("1", 41), ""},
		{IssuePattern{}, "SRD-12", ""},
	} {
		if got := c.p.In(c.text); got != c.want {
			t.Errorf("%s in %q = %q, want %q", c.p.String(), c.text, got, c.want)
		}
	}
}

// issueSubject of Jig, with the ships of task-issue.test.ts.
func TestTheSubjectNamesTheIssueOnce(t *testing.T) {
	for _, c := range []struct{ line, issue, want string }{
		{"Fix the login form", "SRD-2455", "SRD-2455 Fix the login form"},
		{"Fix the login form", "123", "Fix the login form (#123)"},
		{"Fix the login form for SRD-2455", "SRD-2455", "Fix the login form for SRD-2455"},
		{"Follow up on SRD-2450", "SRD-245", "SRD-245 Follow up on SRD-2450"},
		{"XSRD-1 is another", "SRD-1", "SRD-1 XSRD-1 is another"},
		{"XSRD-1, then SRD-1.", "SRD-1", "XSRD-1, then SRD-1."},
		{"Fix (#12)", "12", "Fix (#12)"},
		{"Fix 12 things", "12", "Fix 12 things (#12)"},
		{"Fix", "", "Fix"},
		{"", "SRD-1", ""},
		{"Fix\r", "SRD-1", "SRD-1 Fix"},
	} {
		if got := IssueSubject(c.line, c.issue); got != c.want {
			t.Errorf("%q with %q = %q, want %q", c.line, c.issue, got, c.want)
		}
	}
}

func TestTheIssueLineOfARoadmap(t *testing.T) {
	for _, c := range []struct {
		roadmap, issue, invalid string
		conflict                bool
	}{
		{"# Roadmap\nIssue: PROJ-12\n", "PROJ-12", "", false},
		{"Issue: PROJ-12 \r\nIssue:\tPROJ-12\n", "PROJ-12", "", false},
		{"Issue: PROJ-12\nIssue: PROJ-13\n", "", "", true},
		{"Issue: PROJ-12 and more\n", "", "Issue: PROJ-12 and more", false},
		{"Issue:PROJ-12\n", "", "Issue:PROJ-12", false},
		// The key alone says nothing, which Jig refuses too.
		{"Issue:\n", "", "Issue:", false},
		{" Issue: PROJ-12\nissue: X-1\n", "", "", false},
	} {
		issue, invalid, conflict := SharedIssue([]byte(c.roadmap))
		if issue != c.issue || invalid != c.invalid || conflict != c.conflict {
			t.Errorf("%q = %q %q %v", c.roadmap, issue, invalid, conflict)
		}
	}
}

// The six cases of the Issue: line.
func TestAnIDCarriesTheIssueOfItsSpecification(t *testing.T) {
	letters := pattern(t, "[A-Z]+-[0-9]+")
	const shared = "Issue: PROJ-12\n"
	for _, c := range []struct {
		p           IssuePattern
		unreadable  bool
		roadmap, id string
		says        string // "" is taken
	}{
		{letters, false, shared + "Issue: PROJ-13\n", "PROJ-12-a", "Issue: lines that disagree"},
		{letters, false, "Issue: a b\n", "PROJ-12-a", `not ` + "`Issue: <issue>`" + `: "Issue: a b"`},
		{IssuePattern{}, false, shared, "PROJ-12-a", "not a whole issue by task.issue_pattern"},
		{letters, false, "Issue: \r\n", "PROJ-12-a", "is not `Issue: <issue>`"},
		{letters, false, "Issue: PROJ-12x\n", "PROJ-12-a", "not a whole issue by task.issue_pattern"},
		{letters, false, shared, "sandbox-switch", "the items of rel share PROJ-12, and sandbox-switch carries none; file it as PROJ-12-sandbox-switch"},
		{letters, false, shared, "PROJ-99-x", "PROJ-99-x carries PROJ-99"},
		{pattern(t, "[A-Z]+-[0-9]+$"), false, shared, "a", "cannot carry it: PROJ-12-a is no id"},
		{letters, false, shared, "PROJ-12-sandbox-switch", ""},
		{letters, false, "# Roadmap\n", "a", ""},
		{IssuePattern{}, true, shared, "a", ""},
		{IssuePattern{}, true, shared + "Issue: PROJ-13\n", "a", "disagree"},
	} {
		err := RefuseSharedIssue(c.p, c.unreadable, "rel", c.id, []byte(c.roadmap))
		if c.says == "" && err != nil || c.says != "" && (err == nil || !strings.Contains(err.Error(), c.says)) {
			t.Errorf("%q with %s: %v, want %q", c.roadmap, c.id, err, c.says)
		}
	}
}
