package jigformat

import (
	"errors"
	"fmt"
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

// SetPriority changes the priority of a queued item. Priority is a label: the order of the queue
// is the positions', so nothing moves.
func (q *Queue) SetPriority(ref, priority string) error {
	if priority != "-" && (len(priority) != 1 || priority[0] < '0' || priority[0] > '5') {
		return fmt.Errorf("jigformat: %q is not a priority", priority)
	}
	at, items := q.items()
	for n, item := range items {
		if item.Ref != ref {
			continue
		}
		cells := strings.Split(q.lines[at[n]].text, "\t")
		cells[4] = priority
		q.lines[at[n]].text = strings.Join(cells, "\t")
		return nil
	}
	return fmt.Errorf("jigformat: %q is not in the queue", ref)
}

// Bytes returns the file.
func (q *Queue) Bytes() []byte { return q.lines.bytes() }
