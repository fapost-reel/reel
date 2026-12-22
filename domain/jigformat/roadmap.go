package jigformat

import (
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
