package artifacts

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Remark is the id under which an answer at the gate keeps the person's words on the whole design.
const Remark = "remark"

// GateQuestion is one question a design puts to the person at its gate.
type GateQuestion struct {
	Text, Context string
	Options       []string
	Recommended   string
}

// CheckLine is what a design says of one finding of its check.
type CheckLine struct {
	N        int
	Rejected bool
	Reason   string
}

// DesignContent is what Reel reads of a design.
type DesignContent struct {
	Questions []GateQuestion
	Settled   []CheckLine
}

const (
	gateHeading  = "gate questions"
	checkHeading = "design check"
)

// ParseDesign reads a design: the questions under `## Gate questions`, as Jig reads them, and the
// lines under `## Design check`. It refuses one that may be cut short or may have lost a question,
// which would read as a design that needs only a yes.
func ParseDesign(content []byte) (DesignContent, error) {
	var out DesignContent
	bad := func(format string, args ...any) (DesignContent, error) {
		return DesignContent{}, fmt.Errorf("artifacts: the design "+format, args...)
	}
	if !utf8.Valid(content) {
		return bad("is not text")
	}
	text := markdown(string(content))
	section, described := "", false
	seen := map[string]bool{}
	front := len(text) > 0 && strings.TrimSpace(text[0].text) == "---"
	for i, l := range text {
		line := strings.TrimSpace(l.text)
		if front {
			front = i == 0 || line != "---"
			continue
		}
		if !l.fenced && opensCode(l.text) {
			return bad("has a block of code that is never closed")
		}
		// A title of level one before the questions is text of the design like any other.
		if level, title := l.heading(); level == 2 || level == 1 && section != "" {
			switch {
			case level == 2 && title == gateHeading && section == "":
				section = gateHeading
			case level == 2 && title == checkHeading && section == gateHeading:
				section = checkHeading
			case section != "" || title == checkHeading:
				return bad("has %q out of place: after ## Gate questions only ## Design check stands", line)
			}
			continue
		}
		if l.fenced || line == "" {
			described = described || section == "" && line != ""
			continue
		}
		switch section {
		case "":
			described = true
		case gateHeading:
			var last *GateQuestion
			if n := len(out.Questions); n > 0 {
				last = &out.Questions[n-1]
			}
			rest, isQuestion := strings.CutPrefix(line, "###")
			option, isOption := strings.CutPrefix(line, "- ")
			recommended, isRecommended := strings.CutPrefix(line+" ", "Recommended: ")
			switch {
			case isQuestion && !strings.HasPrefix(rest, "#"):
				name := strings.TrimSpace(rest)
				if name == "" || name == Remark || seen[name] {
					return bad("has a question that is empty, repeated or named %s: %q", Remark, line)
				}
				seen[name] = true
				out.Questions = append(out.Questions, GateQuestion{Text: name})
			case last == nil && (isOption || isRecommended):
				return bad("has %q outside a question", line)
			case isOption:
				last.Options = append(last.Options, strings.TrimSpace(option))
			case isRecommended:
				last.Recommended = strings.TrimSpace(recommended)
			case last != nil:
				last.Context = strings.TrimSpace(last.Context + " " + line)
			// Nothing but the word: "None of them fits" is a question that lost its mark.
			case !strings.EqualFold(strings.Trim(line, "*_`-. "), "none"):
				return bad("has %q under ## Gate questions, which is no question and not None", line)
			}
		case checkHeading:
			if !numberedItem(line) {
				continue
			}
			c, ok := checkLine(line)
			if !ok {
				return bad("has a finding of the check that is not in the form: %q", line)
			}
			out.Settled = append(out.Settled, c)
		}
	}
	switch {
	case section == "":
		return bad("has no section ## Gate questions")
	case !described:
		return bad("says nothing before its questions")
	}
	for _, q := range out.Questions {
		if q.Recommended == "" {
			return bad("recommends nothing for %q", q.Text)
		}
	}
	return out, nil
}

// opensCode reports whether a line outside every block of code would start one: a block that was
// never closed, see markdown.
func opensCode(line string) bool {
	code := strings.TrimLeft(line, " ")
	marker := code[:len(code)-len(strings.TrimLeft(code, "`~"))]
	return len(marker) >= 3 && strings.Count(marker, marker[:1]) == len(marker) &&
		(marker[0] == '~' || !strings.Contains(code[len(marker):], "`"))
}

func numberedItem(line string) bool {
	rest, ok := item(line)
	return ok && rest != "" && rest[0] >= '0' && rest[0] <= '9'
}

// checkLine reads "- <n> | changed or rejected | <what, or why>".
func checkLine(line string) (CheckLine, bool) {
	rest, _ := item(line)
	parts := strings.SplitN(rest, "|", 3)
	if len(parts) != 3 {
		return CheckLine{}, false
	}
	n, err := strconv.Atoi(unmarked(parts[0]))
	word := strings.ToLower(unmarked(parts[1]))
	c := CheckLine{N: n, Rejected: word == "rejected", Reason: oneLine(parts[2])}
	return c, err == nil && (c.Rejected || word == "changed") && c.Reason != ""
}

// CheckSettled holds a design to the check it was given: one line for each finding, in the order of
// the report.
func CheckSettled(design []byte, findings int) error {
	content, err := ParseDesign(design)
	if err != nil {
		return err
	}
	numbered := len(content.Settled) == findings
	for i, c := range content.Settled {
		numbered = numbered && c.N == i+1
	}
	if !numbered {
		return fmt.Errorf("artifacts: the design has to settle the %d findings of its check, numbered 1 and on, under ## Design check", findings)
	}
	return nil
}

// GateText is what is shown at the gate of a design, and what a yes is given to: the design as it
// is, then under ## Design check the report of its check, or why there is none.
func GateText(design, report []byte, unread string) []byte {
	if len(report) == 0 {
		if unread == "" {
			return slices.Clone(design)
		}
		report = []byte("The design was not read by a second agent: " + unread + "\n")
	}
	out := strings.TrimRight(string(design), "\n") + "\n"
	has := slices.ContainsFunc(markdown(out), func(l textLine) bool {
		level, title := l.heading()
		return level == 2 && title == checkHeading
	})
	if !has {
		out += "\n## Design check\n"
	}
	return []byte(out + "\n" + string(report))
}

// Section is a part of a text under a heading of level two; what stands before the first has no
// title.
type Section struct{ Title, Text string }

func sections(content []byte) []Section {
	var out []Section
	title, lines := "", []textLine(nil)
	end := func() {
		if text := strings.TrimRight(join(lines), " \t\n"); text != "" {
			out = append(out, Section{title, text})
		}
		lines = nil
	}
	for _, l := range markdown(string(content)) {
		if level, _ := l.heading(); level == 2 {
			end()
			title = strings.TrimSpace(strings.TrimPrefix(l.text, "##"))
		}
		lines = append(lines, l)
	}
	end()
	return out
}

// CompareSections is what a second showing of a gate shows: the sections that are new or changed,
// whole, the titles of those that are the same and of those that are gone.
func CompareSections(before, now []byte) (changed []Section, same, gone []string) {
	left := sections(before)
	for _, s := range sections(now) {
		at := slices.IndexFunc(left, func(x Section) bool { return x.Title == s.Title })
		if at >= 0 && left[at].Text == s.Text {
			same = append(same, s.Title)
		} else {
			changed = append(changed, s)
		}
		if at >= 0 {
			left = slices.Delete(left, at, at+1)
		}
	}
	for _, s := range left {
		gone = append(gone, s.Title)
	}
	return changed, same, gone
}
