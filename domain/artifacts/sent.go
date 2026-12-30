package artifacts

import (
	"regexp"
	"slices"
	"strings"
)

// What is read of the reports for the text of a pull request.

var bullet = regexp.MustCompile(`^ {0,3}([-*+]|[0-9]+[.)])[ \t]+`)

// Listed are the items of the sections of level two with the name, each on one line, none where a
// section only says that there is nothing. A line that begins no item belongs to the one before.
func Listed(summary, heading string) (out []string) {
	section, _ := under(markdown(summary), strings.ToLower(heading))
	open := false
	for _, l := range section {
		text := strings.TrimSpace(l.text)
		switch mark := bullet.FindString(l.text); {
		case text == "":
			open = false
		case mark != "" && !l.fenced:
			out, open = append(out, oneLine(l.text[len(mark):])), true
		case open:
			out[len(out)-1] = oneLine(out[len(out)-1] + " " + text)
		default:
			out, open = append(out, oneLine(text)), true
		}
	}
	kept := out[:0]
	for _, item := range out {
		if item != "" && !noItem.MatchString(item) {
			kept = append(kept, item)
		}
	}
	return kept
}

// said is the text of a section, "" where it only says that there is nothing.
func said(lines []textLine) string {
	text := strings.TrimSpace(join(lines))
	if noItem.MatchString(text) {
		return ""
	}
	return text
}

// Outside is what a change report says it found and fixed outside the scope, "" for nothing.
func Outside(summary string) string {
	var all []textLine
	for _, p := range parts(summary) {
		if p.name == "found and fixed outside the scope" {
			all = append(all, p.lines[1:]...)
		}
	}
	return said(all)
}

// formSections are the headings of level two that the form of the knowledge report names besides the
// last one, what is left for a person.
var formSections = []string{"checked", "not checked", "supersedes", "repairs"}

// LeftForPerson is what a report of the knowledge leaves for a person to decide or do, "" for
// nothing. It is the report's last section and may hold a whole document with headings of its own, so
// only a heading the form names ends it.
func LeftForPerson(summary string) string {
	var out []textLine
	in := false
	for _, l := range markdown(summary) {
		if level, title := l.heading(); level == 2 {
			if title == "left for a person" {
				in = true
				continue
			}
			in = in && !slices.Contains(formSections, title)
		}
		if in {
			out = append(out, l)
		}
	}
	return said(out)
}

// ProvenRows are the criteria a verification says are proven.
func ProvenRows(content []byte) (out []Row) {
	rows, _ := rowsOf(content)
	for _, r := range rows {
		if r.Word == "proven" {
			out = append(out, r)
		}
	}
	return out
}
