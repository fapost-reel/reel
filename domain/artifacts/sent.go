package artifacts

import (
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/jigformat"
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

// WithoutKnowledge is a report of the knowledge that no longer speaks, where the text of a pull request is
// taken from, of documents that were left out since: by their path under the knowledge, their file name
// or the id they declare. A heading goes with what stands under it, an item with what is set in under it.
// The field that says what was written down goes whole.
func WithoutKnowledge(summary string, documents, ids []string) string {
	names := naming(documents, ids)
	report := jigformat.ParseDocument([]byte(summary))
	for _, field := range []string{"title", "goal", "why", "knowledge"} {
		if value, ok := report.Get(field); ok && (field == "knowledge" || names.MatchString(value)) {
			// What is not one line is not read for the pull request either.
			_ = report.Set(field, "")
		}
	}
	lines := markdown(string(report.Bytes()))
	var out []textLine
	// A heading stands above every line of text, and one of a lower level above it. What is deeper than
	// gone goes with it.
	const all = -10
	in, gone, going := false, 0, false
	for from := 0; from < len(lines); {
		to := from + 1
		for to < len(lines) && !begins(lines[to-1], lines[to]) {
			to++
		}
		block := lines[from:to]
		from = to
		level, title := block[0].heading()
		if level == 2 && (title == "left for a person" || slices.Contains(formSections, title)) {
			in, going = title != "supersedes" && title != "repairs", false
			out = append(out, block...)
			continue
		}
		depth := len(block[0].text) - len(strings.TrimLeft(block[0].text, " \t"))
		if level > 0 {
			depth = all + level
		}
		if !going || depth <= gone {
			gone, going = depth, in && names.MatchString(join(block))
		}
		if !going {
			out = append(out, block...)
		}
	}
	return join(out)
}

// begins says that a line starts another paragraph, item, row or heading than the line before it
// stands in. An empty line belongs to what it ends.
func begins(before, line textLine) bool {
	empty := func(l textLine) bool { return !l.fenced && strings.TrimSpace(l.text) == "" }
	level, _ := line.heading()
	above, _ := before.heading()
	return !empty(line) && (level > 0 || above > 0 || empty(before) ||
		!line.fenced && (bullet.MatchString(strings.TrimLeft(line.text, " \t")) || strings.HasPrefix(strings.TrimSpace(line.text), "|")))
}

// naming matches a text that names one of the documents.
func naming(documents, ids []string) *regexp.Regexp {
	const root = ".ai/knowledge/"
	var names []string
	for _, p := range documents {
		p = strings.TrimPrefix(p, root)
		shown := []string{p}
		// A domain has a file of the same name as the whole project's.
		if base := path.Base(p); !slices.Contains([]string{"RULES.md", "GLOSSARY.md", "ARCHITECTURE.md"}, base) {
			shown = append(shown, base)
		}
		for _, name := range shown {
			names = append(names, `(?:^|[^\w/-]|\./|\.ai/knowledge/)`+regexp.QuoteMeta(name)+`\b`)
		}
	}
	for _, id := range ids {
		names = append(names, `(?:^|[^\w-])`+regexp.QuoteMeta(id)+`(?:$|[^\w-])`)
	}
	return regexp.MustCompile("(?m)" + strings.Join(names, "|"))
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
