package artifacts

import (
	"regexp"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/jigformat"
)

// The headings under which a specification, or an older brief, states its criteria.
var criteriaHeadings = []string{"acceptance", "acceptance criteria", "criteria"}

var (
	listItem = regexp.MustCompile(`^\s*(?:[-*+]|\d+[.)])\s+(.*)$`)
	// A first cell that only numbers its row, such as "AC-01" or "1.".
	rowNumber = regexp.MustCompile(`^(?:[A-Za-z]{1,4}-?)?\d+[.)]?$`)
)

// emphasis are the marks Markdown sets words apart with.
const emphasis = "*_`"

// Criteria are the acceptance criteria a specification or a brief states, one line each, or none:
// the rows of a table and the items of a list under a heading of criteria, or under a plain line that
// is such a title with a colon or in bold. Fenced code is passed over.
func Criteria(content []byte) []string {
	text := string(jigformat.ParseDocument(content).Body())
	var out []string
	// section is the level of the heading the criteria stand under, 0 outside of them. A plain line
	// that names them stands below every heading, so that any ends what it opened.
	var section int
	const plain = 7
	// blank says that the line above was empty.
	var blank bool
	var header bool
	// open says that the last item may go on in an indented line below.
	var open bool
	fence := ""
	for line := range strings.SplitSeq(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		code := strings.TrimLeft(line, " ")
		marker := code[:len(code)-len(strings.TrimLeft(code, "`~"))]
		if fence != "" {
			if strings.HasPrefix(marker, fence) && strings.TrimSpace(code[len(marker):]) == "" {
				fence = ""
			}
			continue
		}
		if len(marker) >= 3 && strings.Count(marker, marker[:1]) == len(marker) {
			fence, open = marker, false
			continue
		}
		if level := len(line) - len(strings.TrimLeft(line, "#")); level > 0 && strings.HasPrefix(line[level:], " ") {
			if section > 0 && level <= section {
				section = 0
			}
			title := strings.TrimSuffix(strings.TrimSpace(line[level:]), ":")
			if section == 0 && level >= 2 && level <= 6 && isCriteria(title) {
				section = level
			}
			header, open = false, false
			continue
		}
		if section == 0 {
			if titleLine(line) {
				section, header, open = plain, false, false
			}
			continue
		}
		if row := strings.TrimSpace(line); strings.HasPrefix(row, "|") {
			open = false
			cells := cellsOf(row)
			switch {
			// Everything up to the line under it is the head of the table.
			case !header:
				header = strings.Trim(strings.Join(cells, ""), "-: ") == ""
			case rowNumber.MatchString(strings.Trim(cells[0], emphasis)) && len(cells) > 1 && cells[1] != "":
				out = append(out, strings.Trim(cells[0], emphasis)+": "+cells[1])
			case cells[0] != "":
				out = append(out, cells[0])
			}
			continue
		}
		header = false
		if m := listItem.FindStringSubmatch(line); m != nil {
			blank = false
			if item := strings.Join(strings.Fields(m[1]), " "); item != "" {
				out, open = append(out, item), true
			}
			continue
		}
		above := blank
		blank = strings.TrimSpace(line) == ""
		// What a plain line opened, the next one ends: a title, or a paragraph of its own.
		if section == plain && len(out) > 0 && !blank && line == strings.TrimLeft(line, " \t") && (above || strings.HasSuffix(strings.TrimRight(line, " \t"), ":")) {
			section, open = 0, false
			continue
		}
		if open = open && !blank && line != strings.TrimLeft(line, " \t"); open {
			out[len(out)-1] += " " + strings.Join(strings.Fields(line), " ")
		}
	}
	return out
}

func isCriteria(title string) bool {
	return slices.Contains(criteriaHeadings, strings.ToLower(strings.TrimSpace(title)))
}

// titleLine says that a line, not indented, is only a title of criteria with a colon, in bold, or
// both: the bare words may be prose.
func titleLine(line string) bool {
	text := strings.TrimRight(line, " \t")
	if text != strings.TrimLeft(text, " \t") {
		return false
	}
	title, colon := strings.CutSuffix(text, ":")
	for _, mark := range []string{"**", "__"} {
		if inner, ok := strings.CutPrefix(title, mark); ok {
			inner, ok = strings.CutSuffix(inner, mark)
			return ok && isCriteria(strings.TrimSuffix(inner, ":"))
		}
	}
	return colon && isCriteria(title)
}

// cellsOf are the cells of a row of a table; "\|" is a bar inside one.
func cellsOf(row string) []string {
	const bar = "\x00"
	row = strings.ReplaceAll(row, `\|`, bar)
	row = strings.TrimSuffix(strings.TrimPrefix(row, "|"), "|")
	cells := strings.Split(row, "|")
	for i, c := range cells {
		cells[i] = strings.Join(strings.Fields(strings.ReplaceAll(c, bar, "|")), " ")
	}
	return cells
}
