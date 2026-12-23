package jigformat

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// ErrUnsupportedQueueFormat reports a queue file whose header names a version other than 1. Its
// lines may mean something else, so it is not read at all.
var ErrUnsupportedQueueFormat = errors.New("jigformat: unsupported queue format version")

// Queue is the queue file of a clone: tab-separated records of several kinds. Readers skip a
// record of an unknown kind or with too few cells, and every one stays in the file.
type Queue struct{ lines lines }

// QueueItem is a queued task or epic. Level is "-" on the top level or the epic the item is on,
// Position orders the items of one level and Priority is "0" to "5" or "-".
type QueueItem struct{ Ref, Level, Position, Priority string }

// Dep says that Ref waits for On.
type Dep struct{ Ref, On, Reason string }

// Request is something asked of a task, such as a pause.
type Request struct{ Ref, Kind, At, Reason string }

// ParseQueue reads a queue. A file without a version header is read as version 1, as Jig does.
func ParseQueue(b []byte) (*Queue, error) {
	q := &Queue{split(b)}
	for _, l := range q.lines {
		rest, ok := strings.CutPrefix(l.text, "# jig queue")
		if !ok || rest != "" && strings.IndexByte(blanks, rest[0]) < 0 {
			continue
		}
		if f := strings.Fields(rest); len(f) == 0 || f[0] != "1" {
			return nil, fmt.Errorf("%w: %q", ErrUnsupportedQueueFormat, l.text)
		}
	}
	return q, nil
}

// records returns the line index and cells of every record of a kind that has at least min cells.
// The cells are padded to width, so that an optional last cell reads as empty.
func (q *Queue) records(kind string, min, width int) (at []int, cells [][]string) {
	for i, l := range q.lines {
		c := strings.Split(l.text, "\t")
		if c[0] != kind || len(c) < min {
			continue
		}
		for len(c) < width {
			c = append(c, "")
		}
		at, cells = append(at, i), append(cells, c)
	}
	return at, cells
}

// items returns the items readers see, with their line indexes: the first one of each ref.
func (q *Queue) items() (at []int, items []QueueItem) {
	seen := map[string]bool{}
	lineAt, cells := q.records("item", 5, 5)
	for n, c := range cells {
		if seen[c[1]] {
			continue
		}
		seen[c[1]] = true
		at, items = append(at, lineAt[n]), append(items, QueueItem{c[1], c[2], c[3], c[4]})
	}
	return at, items
}

// Items returns the queued items in file order.
func (q *Queue) Items() []QueueItem {
	_, items := q.items()
	return items
}

// Deps returns the dependencies in file order.
func (q *Queue) Deps() []Dep {
	var deps []Dep
	_, cells := q.records("dep", 4, 4)
	for _, c := range cells {
		deps = append(deps, Dep{c[1], c[2], c[3]})
	}
	return deps
}

// Requests returns the pending requests in file order.
func (q *Queue) Requests() []Request {
	var requests []Request
	_, cells := q.records("request", 4, 5)
	for _, c := range cells {
		requests = append(requests, Request{c[1], c[2], c[3], c[4]})
	}
	return requests
}

// queueHeader is the first line `jig queue` writes, for a file Reel is the first to write.
const queueHeader = "# jig queue 1 — written by `jig queue` only; do not edit by hand"

// queueStep is the distance Jig leaves between two positions.
const queueStep = 100

// Put files ref on a level at a priority, 0 to 5 or "-". As `jig queue set` does, an item that is
// new, or changes its level or priority, takes the position after the last other item of the level
// that is not less urgent, and otherwise the top. Jig then renders the file in order; Reel does not
// sort it: only the cells of items change, and a new line goes beside its neighbour.
func (q *Queue) Put(ref, level, priority string) error {
	if priority != "-" && (len(priority) != 1 || priority[0] < '0' || priority[0] > '5') {
		return fmt.Errorf("jigformat: %q is not a priority", priority)
	}
	for _, cell := range []string{ref, level} {
		if cell == "" || strings.ContainsAny(cell, blanks+"\n") {
			return fmt.Errorf("jigformat: %q cannot stand in a queue", cell)
		}
	}
	at, others, lineOf := q.level(ref, level)
	_, items := q.items()
	old := slices.IndexFunc(items, func(i QueueItem) bool { return i.Ref == ref })
	if old >= 0 && items[old].Level == level && items[old].Priority == priority {
		return nil
	}
	k := 0
	for n, i := range others {
		if urgency(i.Priority) <= urgency(priority) {
			k = n + 1
		}
	}
	q.settle(at, QueueItem{Ref: ref, Level: level, Priority: priority}, others, k, lineOf)
	return nil
}

// level is what placing ref on a level needs: the line of ref, -1 when it is not queued, the other
// items of the level by their place in it, and the line of every item.
func (q *Queue) level(ref, level string) (at int, others []QueueItem, lineOf map[string]int) {
	lines, items := q.items()
	at, lineOf = -1, map[string]int{}
	for n, i := range items {
		lineOf[i.Ref] = lines[n]
		switch {
		case i.Ref == ref:
			at = lines[n]
		case i.Level == level:
			others = append(others, i)
		}
	}
	slices.SortFunc(others, func(a, b QueueItem) int {
		return cmp.Or(cmp.Compare(number(a.Position), number(b.Position)), strings.Compare(a.Ref, b.Ref))
	})
	return at, others, lineOf
}

// settle writes an item to the place before others[k] of its level: on its line at, or on a new one
// when at is -1.
func (q *Queue) settle(at int, item QueueItem, others []QueueItem, k int, lineOf map[string]int) {
	position, respaced := between(others, k)
	for n, p := range respaced {
		q.setCells(lineOf[others[n].Ref], map[int]string{3: p})
	}
	if at >= 0 {
		q.setCells(at, map[int]string{2: item.Level, 3: position, 4: item.Priority})
		return
	}
	if len(q.lines) == 0 {
		q.lines.insert(0, queueHeader)
	}
	q.lines.insert(q.lineFor(others, k, lineOf), strings.Join([]string{"item", item.Ref, item.Level, position, item.Priority}, "\t"))
}

// between is the position of an item that goes before others[k], and, when there is no room for
// it, the new positions of all the others: 100, 200 and on, with its own among them.
func between(others []QueueItem, k int) (position string, respaced []string) {
	var lo float64
	if k > 0 {
		lo = number(others[k-1].Position)
	}
	if k == len(others) {
		return whole(lo + queueStep), nil
	}
	if hi := number(others[k].Position); hi-lo >= 2 {
		return whole(lo + math.Trunc((hi-lo)/2)), nil
	}
	for n := range others {
		if n >= k {
			n++
		}
		respaced = append(respaced, whole(float64((n+1)*queueStep)))
	}
	return whole(float64((k + 1) * queueStep)), respaced
}

// lineFor is where the line of a new item goes, before others[k] of its level: after its anchor,
// or before the first line of the level at the top. A level with no item yet starts after the
// items there are, after the header when there is none.
func (q *Queue) lineFor(others []QueueItem, k int, lineOf map[string]int) int {
	if k > 0 {
		return lineOf[others[k-1].Ref] + 1
	}
	if len(others) > 0 {
		first := len(q.lines)
		for _, i := range others {
			first = min(first, lineOf[i.Ref])
		}
		return first
	}
	if at, _ := q.items(); len(at) > 0 {
		return at[len(at)-1] + 1
	}
	return q.afterHeader()
}

// setCells rewrites cells of one line and keeps the rest of them.
func (q *Queue) setCells(at int, values map[int]string) {
	cells := strings.Split(q.lines[at].text, "\t")
	for n, v := range values {
		cells[n] = v
	}
	q.lines[at].text = strings.Join(cells, "\t")
}

// leadingNumber is what awk, and so Jig, takes a cell for as a number.
var leadingNumber = regexp.MustCompile(`^[ \t]*[-+]?(\d+\.?\d*|\.\d+)([eE][-+]?\d+)?`)

func number(cell string) float64 {
	n, _ := strconv.ParseFloat(strings.TrimLeft(leadingNumber.FindString(cell), " \t"), 64)
	return n
}

// Position is the number a position cell stands for, 0 for one that is none.
func Position(cell string) float64 { return number(cell) }

// whole writes a position as awk's "%.0f" does: a half goes to the even number.
func whole(n float64) string { return strconv.FormatFloat(n, 'f', 0, 64) }

// urgency is the number a priority sorts by: none comes after 5.
func urgency(priority string) float64 {
	if priority == "-" {
		return 6
	}
	return number(priority)
}

// Ordered returns the items in the order `jig queue next` advises them: by priority, then by the
// place on the top level, where an item of an epic stands at its epic's, then by their own.
func (q *Queue) Ordered() []QueueItem {
	items := q.Items()
	place := map[string]float64{}
	for _, i := range items {
		place[i.Ref] = number(i.Position)
	}
	top := func(i QueueItem) float64 {
		if i.Level == "-" {
			return number(i.Position)
		}
		if p, queued := place[i.Level]; queued {
			return p
		}
		return math.Inf(1)
	}
	slices.SortStableFunc(items, func(a, b QueueItem) int {
		return cmp.Or(cmp.Compare(urgency(a.Priority), urgency(b.Priority)), cmp.Compare(top(a), top(b)),
			cmp.Compare(number(a.Position), number(b.Position)), strings.Compare(a.Ref, b.Ref))
	})
	return items
}

// Bytes returns the file.
func (q *Queue) Bytes() []byte { return q.lines.bytes() }
