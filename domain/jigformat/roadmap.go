package jigformat

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// The grammar is Jig's schemas/spec.md: only checkbox lines are items, everything else is prose.
var (
	checkbox = regexp.MustCompile(`^[ \t]*[-*][ \t]+\[([ xX])\][ \t]*`)
	heading  = regexp.MustCompile(`^##[ \t]+(?:Phase[ \t]+([0-9]+))?`)
	filed    = regexp.MustCompile("^`([A-Za-z0-9][A-Za-z0-9._-]*)`[ \t]+(?:—|--|-)[ \t\r]")
)

// Roadmap is a specification's roadmap.md.
type Roadmap struct{ lines lines }

// RoadmapItem is one checkbox of a roadmap. Phase is -1 outside a phase. Task is the id of the
// task filed for the item, or empty. Text is the item with its continuation lines, joined by one
// space.
type RoadmapItem struct {
	Phase        int
	Checked, Fog bool
	Task, Text   string
}

// ParseRoadmap reads a roadmap. Every file is one, so it cannot fail.
func ParseRoadmap(b []byte) *Roadmap { return &Roadmap{split(b)} }

// items returns the items and, for each, the line its checkbox is on and where the mark is in it.
func (r *Roadmap) items() (at [][2]int, items []RoadmapItem) {
	phase := -1
	for i := 0; i < len(r.lines); i++ {
		text := r.lines[i].text
		if m := heading.FindStringSubmatch(text); m != nil {
			phase = -1
			if n, err := strconv.Atoi(m[1]); err == nil {
				phase = n
			}
			continue
		}
		m := checkbox.FindStringSubmatchIndex(text)
		if m == nil {
			continue
		}
		item := RoadmapItem{Phase: phase, Checked: text[m[2]] != ' '}
		body := []string{strings.TrimRight(text[m[1]:], blanks)}
		item.Fog = strings.HasPrefix(body[0], "fog:")
		// The ending is matched too: to Jig the CR of a CRLF is a blank like any other.
		if id := filed.FindStringSubmatch(text[m[1]:] + r.lines[i].end); id != nil {
			item.Task = id[1]
		}
		at = append(at, [2]int{i, m[2]})
		// An item goes on over indented lines, up to a blank line or the next checkbox.
		for ; i+1 < len(r.lines); i++ {
			next := r.lines[i+1].text
			more := strings.Trim(next, blanks)
			if more == "" || strings.IndexByte(blanks, next[0]) < 0 || checkbox.MatchString(next) {
				break
			}
			body = append(body, more)
		}
		item.Text = strings.Join(body, " ")
		items = append(items, item)
	}
	return at, items
}

// Items returns the items in file order.
func (r *Roadmap) Items() []RoadmapItem {
	_, items := r.items()
	return items
}

// Check marks every unchecked item that names task and returns how many there were. Only the mark
// changes: the bullet, the indentation and the text stay.
func (r *Roadmap) Check(task string) int {
	n := 0
	at, items := r.items()
	for i, item := range items {
		if item.Checked || item.Task == "" || item.Task != task {
			continue
		}
		line, mark := at[i][0], at[i][1]
		text := r.lines[line].text
		r.lines[line].text = text[:mark] + "x" + text[mark+1:]
		n++
	}
	return n
}

// Bytes returns the file.
func (r *Roadmap) Bytes() []byte { return r.lines.bytes() }

// File names task on the item whose checkbox is on line, as Count numbers lines: the id goes after the
// checkbox and a leading "fog:" goes, as `jig spec item file` writes it. It refuses a line that is no
// item, a checked item, one that names a task already and an id that Jig does not read as a task's.
func (r *Roadmap) File(line int, task string) error {
	text, head, err := r.item(line)
	switch {
	case err != nil:
		return err
	case mark.MatchString(text):
		return fmt.Errorf("line %d: a checked item files no task", line+1)
	case countFiled.MatchString(text[head:]):
		return fmt.Errorf("line %d: the item names a task already", line+1)
	}
	written := "`" + task + "` — "
	if id := filed.FindStringSubmatch(written); id == nil || id[1] != task {
		return fmt.Errorf("%q is not a task id", task)
	}
	// head and fog are within the text of the line, so its ending stays as it is.
	rest := fogLead.ReplaceAllString(r.lines[line].text[head:], "")
	r.lines[line].text = r.lines[line].text[:head] + written + rest
	return nil
}

// CheckLine checks the item whose checkbox is on line, and reports whether that changed it: a checked
// item stays as it is.
func (r *Roadmap) CheckLine(line int) (changed bool, err error) {
	_, head, err := r.item(line)
	if err != nil {
		return false, err
	}
	text := r.lines[line].text
	at := strings.IndexByte(text[:head], '[') + 1
	if text[at] != ' ' {
		return false, nil
	}
	r.lines[line].text = text[:at] + "x" + text[at+1:]
	return true, nil
}

// item is the line of an item as Count reads it, and where its text begins.
func (r *Roadmap) item(line int) (text string, head int, err error) {
	if line >= 0 && line < len(r.lines) {
		text = r.lines.awk()[line]
		if at := itemLead.FindStringIndex(text); at != nil {
			// A blank at the end of the head may be the CR of the line's ending.
			return text, min(at[1], len(r.lines[line].text)), nil
		}
	}
	return "", 0, fmt.Errorf("line %d is no item of the roadmap", line+1)
}

// Find is the item Count names handle, with the phase of its section.
func (r *Roadmap) Find(handle string) (item Counted, phase int, ok bool) {
	for _, s := range r.Count(nil) {
		for _, c := range s.Items {
			if c.Handle == handle {
				return c, s.Phase, true
			}
		}
	}
	return Counted{}, -1, false
}

// What follows reads a roadmap as Jig's counting and its plan do (spec_phase_counts and
// _spec_plan_parse): on bytes, a blank being one of the six ASCII ones. Items and Check above stay
// what they were: they name the line to mark.

var (
	section     = regexp.MustCompile(`^##` + space)
	sectionLead = regexp.MustCompile(`^##` + space + `+`)
	phaseWord   = regexp.MustCompile(`^Phase` + space + `+[0-9]+`)
	phaseLead   = regexp.MustCompile(`^Phase` + space + `+`)
	phaseNumber = regexp.MustCompile(`^[0-9]+` + space + `*`)
	phaseDash   = regexp.MustCompile(`^(—|--|-|:)` + space + `*`)
	itemLead    = regexp.MustCompile(`^` + space + `*[-*]` + space + `+\[[ xX]\]` + space + `*`)
	mark        = regexp.MustCompile(`\[[xX]\]`)
	countFiled  = regexp.MustCompile("^`([A-Za-z0-9._-]+)`" + space + `+(—|-|--)` + space)
	filedLead   = regexp.MustCompile("^`[A-Za-z0-9._-]+`" + space + `+(—|--|-)` + space + `+`)
	fogLead     = regexp.MustCompile(`^fog:` + space + `*`)
	spaces      = regexp.MustCompile(space + `+`)
)

// asciiBlanks is [[:space:]] in the C locale.
const asciiBlanks = " \t\n\v\f\r"

// awk is the lines as awk reads them: split at "\n", a CR staying with its line.
func (ls lines) awk() []string {
	out := make([]string, len(ls))
	for i, l := range ls {
		out[i] = l.text + strings.TrimSuffix(l.end, "\n")
	}
	return out
}

// continues reports a line that goes on an item: indented and not blank.
func continues(line string) bool {
	return line != "" && strings.IndexByte(asciiBlanks, line[0]) >= 0 && strings.Trim(line, asciiBlanks) != ""
}

// sectionHead is a section's phase, -1 for one that is no phase, and its title.
func sectionHead(line string) (phase int, title string) {
	title = strings.ReplaceAll(sectionLead.ReplaceAllString(line, ""), "\t", " ")
	if !phaseWord.MatchString(title) {
		return -1, title
	}
	rest := phaseLead.ReplaceAllString(title, "")
	number := rest[:len(rest)-len(strings.TrimLeft(rest, "0123456789"))]
	phase, err := strconv.Atoi(number)
	if err != nil {
		phase = -1
	}
	return phase, phaseDash.ReplaceAllString(phaseNumber.ReplaceAllString(rest, ""), "")
}

// Section is a part of a roadmap under a "##" heading, or before the first one, with its items as
// `jig spec list` counts them. Phase is -1 for a section that is no phase.
type Section struct {
	Phase                   int
	Title                   string
	Done, Total, Filed, Fog int
	Items                   []Counted
}

// Counted is an item as Jig counts it. Line is its checkbox's, counted from 0. Handle is the name
// `jig spec list --json` gives it: it survives a move, a check, a task id and "fog:", and a repeat
// of the text gets a number. Task is the id it is filed under, and Done says that it is checked or
// that its task is known to have merged.
type Counted struct {
	Line               int
	Handle, Text, Task string
	Checked, Done, Fog bool
}

// Count is the roadmap by sections. merged are the tasks known to have merged. A phase is listed
// with no items too, another section only with them.
func (r *Roadmap) Count(merged map[string]bool) []Section {
	var out []Section
	current := Section{Phase: -1}
	open := false
	flush := func() {
		if open {
			item := &current.Items[len(current.Items)-1]
			item.Text = strings.TrimRight(strings.ReplaceAll(item.Text, "\t", " "), asciiBlanks)
			open = false
		}
	}
	end := func() {
		flush()
		if current.Phase >= 0 || len(current.Items) > 0 {
			out = append(out, current)
		}
	}
	for n, line := range r.lines.awk() {
		switch {
		case section.MatchString(line):
			end()
			current = Section{}
			current.Phase, current.Title = sectionHead(line)
			current.Title = strings.TrimSuffix(current.Title, "\r")
		case itemLead.MatchString(line):
			flush()
			text := itemLead.ReplaceAllString(line, "")
			item := Counted{Line: n, Text: text, Checked: mark.MatchString(line)}
			if m := countFiled.FindStringSubmatch(text); m != nil {
				item.Task = m[1]
			} else {
				item.Fog = strings.HasPrefix(text, "fog:")
			}
			item.Done = item.Checked || item.Task != "" && merged[item.Task]
			current.Total++
			switch {
			case item.Done:
				current.Done++
			case item.Task != "":
				current.Filed++
			case item.Fog:
				current.Fog++
			}
			current.Items, open = append(current.Items, item), true
		case open && continues(line):
			item := &current.Items[len(current.Items)-1]
			item.Text = strings.TrimRight(item.Text, asciiBlanks) + " " + strings.TrimLeft(line, asciiBlanks)
		default:
			flush()
		}
	}
	end()
	seen := map[string]int{}
	for s := range out {
		for i := range out[s].Items {
			item := &out[s].Items[i]
			k := handle(item.Text)
			if seen[k]++; seen[k] > 1 {
				k += "-" + strconv.Itoa(seen[k])
			}
			item.Handle = k
		}
	}
	return out
}

// PhaseText is the section of a phase, from its heading to the next "##" one, byte for byte as the
// file has it. A phase that is not there, or that two headings name, is refused.
func (r *Roadmap) PhaseText(n int) (string, error) {
	var out strings.Builder
	found, inside := 0, false
	for i, line := range r.lines.awk() {
		if section.MatchString(line) {
			phase, _ := sectionHead(line)
			if inside = phase == n && n >= 0; inside {
				found++
			}
		}
		if inside {
			out.WriteString(r.lines[i].text + r.lines[i].end)
		}
	}
	switch {
	case found == 0:
		return "", fmt.Errorf("the roadmap has no phase %d", n)
	case found > 1:
		return "", fmt.Errorf("the roadmap has %d phases with the number %d", found, n)
	}
	return out.String(), nil
}

// handle is Jig's digest of an item's text without its filing, over its bytes.
func handle(text string) string {
	if countFiled.MatchString(text) {
		text = filedLead.ReplaceAllString(text, "")
	} else {
		text = fogLead.ReplaceAllString(text, "")
	}
	text = strings.TrimSuffix(strings.TrimPrefix(spaces.ReplaceAllString(text, " "), " "), " ")
	a, b := 0, 0
	for _, c := range []byte(text) {
		a = (a*257 + int(c) + 1) % 16777213
		b = (b*263 + int(c) + 1) % 16777183
	}
	return fmt.Sprintf("i-%06x%06x", a, b)
}
