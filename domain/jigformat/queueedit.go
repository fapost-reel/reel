package jigformat

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// The edits of the queue beside Put, each with the outcome of the same `jig queue` command. Jig
// renders the whole file sorted; here only the lines of the change are touched.

// Why an edit of the queue is refused: one error for each refusal of `jig queue`.
var (
	ErrNotQueued  = errors.New("jigformat: it is not in the queue")
	ErrOtherLevel = errors.New("jigformat: the other item is on another level of the queue")
	ErrItself     = errors.New("jigformat: an item cannot be placed against or depend on itself")
	ErrCycle      = errors.New("jigformat: the dependency would close a cycle")
	ErrNotThere   = errors.New("jigformat: there is no such line in the queue")
	ErrAsked      = errors.New("jigformat: it is asked for already")
)

// Move places ref on a level: at the "top" or "bottom" of it, or "before" or "after" the anchor. A
// ref that is not queued gets a place and no priority.
func (q *Queue) Move(ref, level, place, anchor string) error {
	if err := cells(ref, level); err != nil {
		return err
	}
	at, others, lineOf := q.level(ref, level)
	k := 0
	switch place {
	case "top":
	case "bottom":
		k = len(others)
	case "before", "after":
		if anchor == ref {
			return ErrItself
		}
		k = slices.IndexFunc(others, func(i QueueItem) bool { return i.Ref == anchor })
		if k < 0 {
			if _, queued := lineOf[anchor]; queued {
				return ErrOtherLevel
			}
			return ErrNotQueued
		}
		if place == "after" {
			k++
		}
	default:
		return fmt.Errorf("jigformat: %q is not a place", place)
	}
	priority := "-"
	if at >= 0 {
		priority = strings.Split(q.lines[at].text, "\t")[4]
	}
	q.settle(at, QueueItem{Ref: ref, Level: level, Priority: priority}, others, k, lineOf)
	q.once(ref)
	return nil
}

// once takes out the later lines of an item whose place was changed: they keep the old one, and
// `jig queue next` reads every line.
func (q *Queue) once(ref string) {
	seen := false
	_ = q.takeOut(nil, func(c []string) bool {
		if !isItem(c) || c[1] != ref {
			return false
		}
		later := seen
		seen = true
		return later
	})
}

// Depend says that ref waits for on, and why; a wait it has gets the new reason. A ref that is not
// queued, or stands on another level, goes to the bottom of the level.
func (q *Queue) Depend(ref, level, on, reason string) error {
	if err := cells(ref, level, on); err != nil {
		return err
	}
	switch {
	case reason == "" || strings.ContainsAny(reason, "\t\r\n"):
		return fmt.Errorf("jigformat: %q is not a reason", reason)
	case on == ref:
		return ErrItself
	case q.reaches(on, ref):
		return ErrCycle
	}
	at, others, lineOf := q.level(ref, level)
	_, items := q.items()
	old := slices.IndexFunc(items, func(i QueueItem) bool { return i.Ref == ref })
	switch {
	case old < 0:
		q.settle(-1, QueueItem{Ref: ref, Level: level, Priority: "-"}, others, len(others), lineOf)
	case items[old].Level != level:
		// As Jig counts it, the old position of the item takes part in finding the bottom.
		last := number(items[old].Position)
		for _, i := range others {
			last = max(last, number(i.Position))
		}
		q.setCells(at, map[int]string{2: level, 3: whole(last + queueStep)})
		q.once(ref)
	}
	lineAt, deps := q.records("dep", 4, 4)
	for n, c := range deps {
		if c[1] == ref && c[2] == on {
			q.setCells(lineAt[n], map[int]string{3: reason})
			return nil
		}
	}
	q.add(strings.Join([]string{"dep", ref, on, reason}, "\t"), "dep", "item")
	return nil
}

// Undepend takes out the wait of ref for on.
func (q *Queue) Undepend(ref, on string) error {
	return q.takeOut(ErrNotThere, func(c []string) bool { return isDep(c) && c[1] == ref && c[2] == on })
}

// Remove takes ref out with what it waits for. What waits for it stays, and so does what was asked
// of it.
func (q *Queue) Remove(ref string) error {
	if _, items := q.items(); !slices.ContainsFunc(items, func(i QueueItem) bool { return i.Ref == ref }) {
		return ErrNotQueued
	}
	return q.takeOut(ErrNotQueued, func(c []string) bool { return (isItem(c) || isDep(c)) && c[1] == ref })
}

// Ask files a request of ref, one of a kind.
func (q *Queue) Ask(ref, kind, at, reason string) error {
	if err := cells(ref, kind, at); err != nil {
		return err
	}
	if strings.ContainsAny(reason, "\t\r\n") {
		return fmt.Errorf("jigformat: %q is not a reason", reason)
	}
	if slices.ContainsFunc(q.Requests(), func(r Request) bool { return r.Ref == ref && r.Kind == kind }) {
		return ErrAsked
	}
	q.add(strings.Join([]string{"request", ref, kind, at, reason}, "\t"), "request", "dep", "item")
	return nil
}

// Cancel takes a request of ref out.
func (q *Queue) Cancel(ref, kind string) error {
	return q.takeOut(ErrNotThere, func(c []string) bool { return isRequest(c) && c[1] == ref && c[2] == kind })
}

// Prune takes out the items of drop with their waits and requests, and every wait on a ref of met.
func (q *Queue) Prune(drop, met []string) {
	// Nothing to take out is no error here.
	_ = q.takeOut(nil, func(c []string) bool {
		return (isItem(c) || isDep(c) || isRequest(c)) && slices.Contains(drop, c[1]) || isDep(c) && slices.Contains(met, c[2])
	})
}

// A line of a kind with too few cells is none to any reader, and no edit takes it out.
func isItem(c []string) bool    { return c[0] == "item" && len(c) >= 5 }
func isDep(c []string) bool     { return c[0] == "dep" && len(c) >= 4 }
func isRequest(c []string) bool { return c[0] == "request" && len(c) >= 4 }

// cells refuses a value that would not read back as one cell.
func cells(values ...string) error {
	for _, v := range values {
		if v == "" || strings.ContainsAny(v, blanks+"\n") {
			return fmt.Errorf("jigformat: %q cannot stand in a queue", v)
		}
	}
	return nil
}

// takeOut removes every line that is told to go, and reports none when there was no such line.
func (q *Queue) takeOut(none error, gone func(cells []string) bool) error {
	if len(q.lines) == 0 {
		return none
	}
	last := q.lines[len(q.lines)-1].end
	before := len(q.lines)
	q.lines = slices.DeleteFunc(q.lines, func(l line) bool { return gone(strings.Split(l.text, "\t")) })
	if len(q.lines) == before {
		return none
	}
	// A file without a last line ending keeps that.
	if last == "" && len(q.lines) > 0 {
		q.lines[len(q.lines)-1].end = ""
	}
	return nil
}

// reaches reports whether to is from itself or something from waits for, over every dependency.
func (q *Queue) reaches(from, to string) bool {
	deps := q.Deps()
	seen := map[string]bool{}
	for next := []string{from}; len(next) > 0; {
		ref := next[len(next)-1]
		next = next[:len(next)-1]
		if ref == to {
			return true
		}
		if seen[ref] {
			continue
		}
		seen[ref] = true
		for _, d := range deps {
			if d.Ref == ref {
				next = append(next, d.On)
			}
		}
	}
	return false
}

// add puts a line after the last line of the first of the kinds the file has, else after the header.
func (q *Queue) add(text string, kinds ...string) {
	if len(q.lines) == 0 {
		q.lines.insert(0, queueHeader)
	}
	for _, kind := range kinds {
		if at, _ := q.records(kind, 4, 4); len(at) > 0 {
			q.lines.insert(at[len(at)-1]+1, text)
			return
		}
	}
	q.lines.insert(q.afterHeader(), text)
}

// afterHeader is the line after the header, or the end of a file without one.
func (q *Queue) afterHeader() int {
	header := slices.IndexFunc(q.lines, func(l line) bool { return strings.HasPrefix(l.text, "# jig queue") })
	if header >= 0 {
		return header + 1
	}
	return len(q.lines)
}
