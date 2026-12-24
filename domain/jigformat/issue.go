package jigformat

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// The tracker issue a task carries is read as Jig 1.4.0 reads it: from the start of its id, by the
// project's task.issue_pattern (issueFromId and spec/issue of jig.mjs).

// IssuePattern reads the issue at the start of a task id. The zero value is a project without one.
type IssuePattern struct {
	text  string
	start *regexp.Regexp
}

// ParseIssuePattern reads the value of task.issue_pattern, a POSIX expression with one pair of
// quotes around it or none. "" is no pattern. \d, which Jig takes for the letter d, is refused.
func ParseIssuePattern(value string) (IssuePattern, error) {
	value = unquote(value)
	if value == "" {
		return IssuePattern{}, nil
	}
	// Alone first: "a)|(b" would close the group and leave its second half free of the start.
	_, err := regexp.CompilePOSIX(value)
	if err != nil {
		return IssuePattern{}, fmt.Errorf("task.issue_pattern is %q, which cannot be read: %w", value, err)
	}
	start, err := regexp.CompilePOSIX("^(" + value + ")")
	if err != nil {
		return IssuePattern{}, fmt.Errorf("task.issue_pattern is %q, which cannot be read: %w", value, err)
	}
	return IssuePattern{value, start}, nil
}

// IssuePatternOf is the pattern a config file sets.
func IssuePatternOf(config []byte) (IssuePattern, error) {
	value, _ := split(config).configValue("task.issue_pattern")
	return ParseIssuePattern(value)
}

// IsZero reports a project without a pattern.
func (p IssuePattern) IsZero() bool { return p.start == nil }

// String is the expression as it is read.
func (p IssuePattern) String() string { return p.text }

// Of is the issue an id begins with, "" when it names none. It ends where the id does, or before
// "-", "_" or ".".
func (p IssuePattern) Of(id string) string {
	if p.start == nil {
		return ""
	}
	at := p.start.FindStringIndex(id)
	// ^ is the start of a line to a POSIX expression.
	if at == nil || at[0] != 0 || at[1] < 1 || at[1] < len(id) && !strings.ContainsRune("-_.", rune(id[at[1]])) {
		return ""
	}
	return id[:at[1]]
}

var issueStart = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// maxIssue leaves room in a task's id for a name behind the number.
const maxIssue = 40

// In is the number in what a person typed, a number or a link to the issue, "" when there is none
// that can begin a task's id.
func (p IssuePattern) In(text string) string {
	text = strings.TrimSpace(text)
	fits := func(n string) string {
		if len(n) > maxIssue || !issueStart.MatchString(n) {
			return ""
		}
		return n
	}
	link, err := url.Parse(text)
	if err != nil || link.Host == "" || link.Scheme != "https" && link.Scheme != "http" {
		n := strings.TrimPrefix(text, "#")
		if p.Of(n) != n {
			return ""
		}
		return fits(n)
	}
	// A part that is the number goes before one that only begins with it.
	among := func(parts []string) string {
		for _, whole := range []bool{true, false} {
			for _, part := range parts {
				if n := fits(p.Of(part)); n != "" && (!whole || n == part) {
					return n
				}
			}
		}
		return ""
	}
	backwards := func(path string) []string {
		parts := strings.Split(path, "/")
		slices.Reverse(parts)
		return parts
	}
	var values []string
	for pair := range strings.SplitSeq(link.RawQuery, "&") {
		_, value, _ := strings.Cut(pair, "=")
		if value, err := url.QueryUnescape(value); err == nil {
			values = append(values, value)
		}
	}
	for _, parts := range [][]string{backwards(link.Path), values, backwards(link.Fragment)} {
		if n := among(parts); n != "" {
			return n
		}
	}
	return ""
}

// IssueSubject is the first line of a commit or the title of a pull request with the issue in it: as
// it was when it names the issue already, as a whole word. A number goes behind the line as (#12),
// anything else before it.
func IssueSubject(line, issue string) string {
	bare := strings.TrimSuffix(line, "\r")
	if issue == "" || bare == "" {
		return line
	}
	number := strings.Trim(issue, "0123456789") == ""
	ref := issue
	if number {
		ref = "#" + issue
	}
	word := regexp.MustCompile(`(^|[^A-Za-z0-9_])` + regexp.QuoteMeta(ref) + `($|[^A-Za-z0-9_])`)
	switch {
	case word.MatchString(bare):
		return line
	case number:
		return bare + " (" + ref + ")"
	}
	return ref + " " + bare
}

// A blank as awk takes it.
var issueLine = regexp.MustCompile(`^Issue:` + space + `+([^ \t\n\v\f\r]+)` + space + `*$`)

// SharedIssue is what the "Issue:" lines of a specification's roadmap say its items share: one
// issue, a line that names none (invalid), or two that disagree.
func SharedIssue(roadmap []byte) (issue, invalid string, conflict bool) {
	for line := range strings.SplitSeq(string(roadmap), "\n") {
		if !strings.HasPrefix(line, "Issue:") {
			continue
		}
		m := issueLine.FindStringSubmatch(line)
		if m == nil {
			return "", strings.TrimRight(line, " \t\n\v\f\r"), false
		}
		conflict = conflict || issue != "" && issue != m[1]
		if issue == "" {
			issue = m[1]
		}
	}
	if conflict {
		return "", "", true
	}
	return issue, "", false
}

// RefuseSharedIssue is why a task with the id may not be filed for the specification: its items
// share an issue that the id does not carry, or its roadmap says so in a way that cannot be read.
// With an unreadable pattern the issue itself is not checked.
func RefuseSharedIssue(p IssuePattern, unreadable bool, spec, id string, roadmap []byte) error {
	at := ".ai/specs/" + spec + "/roadmap.md"
	issue, invalid, conflict := SharedIssue(roadmap)
	switch {
	case conflict:
		return errors.New(at + " has Issue: lines that disagree; keep one")
	case invalid != "":
		return fmt.Errorf("%s has an Issue: line that is not `Issue: <issue>`: %q", at, invalid)
	case issue == "" || unreadable:
		return nil
	case p.Of(issue) != issue:
		return fmt.Errorf("%s says Issue: %s, which is not a whole issue by task.issue_pattern (is it set, in .ai/config.yaml?)", at, issue)
	}
	own, share := p.Of(id), "the items of "+spec+" share "+issue
	switch {
	case own == issue:
		return nil
	case own != "":
		return fmt.Errorf("%s, and %s carries %s", share, id, own)
	}
	named := issue + "-" + id
	if p.Of(named) != issue {
		return fmt.Errorf("%s, and %s cannot carry it: %s is no id by task.issue_pattern", share, id, named)
	}
	return fmt.Errorf("%s, and %s carries none; file it as %s", share, id, named)
}
