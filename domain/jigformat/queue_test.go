package jigformat

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

const queue = "# jig queue 1 — written by `jig queue` only; do not edit by hand\r\n" +
	"item\ttask:b\t-\t200\t3\r\n" +
	"# a hand note\n" +
	"item\ttask:a\tepic:s\t100\t-\textra\tmore\n" +
	"item\ttask:short\t-\t300\n" +
	"item\ttask:b\t-\t400\t5\n" +
	"dep\ttask:b\ttask:a\tneeds it\n" +
	"dep\ttask:c\ttask:b\t\n" +
	"dep\ttask:a\tepic:s\n" + // Jig wants the reason cell, empty or not
	"dep\ttoo-short\n" +
	"request\ttask:b\tpause\t2026-12-22T12:00:00Z\thold: later\n" +
	"request\ttask:a\tpause\t2026-12-22T12:00:00Z\n" +
	"later-kind\ttask:b\tx\ty\tz\n" +
	"\n" +
	"\xff"

func parsedQueue(t *testing.T, in string) *Queue {
	t.Helper()
	q, err := ParseQueue([]byte(in))
	if err != nil || q == nil {
		t.Fatalf("ParseQueue(%q): %v", in, err)
	}
	return q
}

func TestQueueRoundTrip(t *testing.T) {
	for _, in := range append(slices.Clone(hand), queue) {
		if got := string(parsedQueue(t, in).Bytes()); got != in {
			t.Errorf("ParseQueue(%q).Bytes() = %q", in, got)
		}
	}
}

func TestQueueVersion(t *testing.T) {
	for _, in := range []string{
		"# jig queue 2 — later\nitem\ttask:a\t-\t1\t1\n",
		"# jig queue 10\n",
		"# jig queue 1x\n",
		"# jig queue\n",
		"# a note\n# jig queue 2\r\n",
	} {
		if q, err := ParseQueue([]byte(in)); !errors.Is(err, ErrUnsupportedQueueFormat) || q != nil {
			t.Errorf("ParseQueue(%q) = %v, %v", in, q, err)
		}
	}
	// A file without a header is read, as Jig reads it.
	for _, in := range []string{"", "item\ttask:a\t-\t1\t1\n", "# jig queue 1\n", "# jig queues are files\n"} {
		if _, err := ParseQueue([]byte(in)); err != nil {
			t.Errorf("ParseQueue(%q): %v", in, err)
		}
	}
}

func TestQueueReads(t *testing.T) {
	q := parsedQueue(t, queue)
	items := []QueueItem{{"task:b", "-", "200", "3"}, {"task:a", "epic:s", "100", "-"}}
	if !slices.Equal(q.Items(), items) {
		t.Errorf("Items() = %q", q.Items())
	}
	deps := []Dep{{"task:b", "task:a", "needs it"}, {"task:c", "task:b", ""}}
	if !slices.Equal(q.Deps(), deps) {
		t.Errorf("Deps() = %q", q.Deps())
	}
	requests := []Request{
		{"task:b", "pause", "2026-12-22T12:00:00Z", "hold: later"},
		{"task:a", "pause", "2026-12-22T12:00:00Z", ""},
	}
	if !slices.Equal(q.Requests(), requests) {
		t.Errorf("Requests() = %q", q.Requests())
	}
}

func TestQueueSetPriority(t *testing.T) {
	cases := []struct{ name, in, ref, priority, want string }{
		{"CRLF, no reorder", "item\ta\t-\t200\t3\r\nitem\tb\t-\t100\t1\r\n", "a", "0", "item\ta\t-\t200\t0\r\nitem\tb\t-\t100\t1\r\n"},
		{"keeps extra cells", "item\ta\t-\t1\t-\textra\t\n", "a", "5", "item\ta\t-\t1\t5\textra\t\n"},
		{"unsets", "item\ta\t-\t1\t4", "a", "-", "item\ta\t-\t1\t-"},
		{"the item readers see", "item\ta\t-\t1\nitem\ta\t-\t2\t1\nitem\ta\t-\t3\t1\n", "a", "2", "item\ta\t-\t1\nitem\ta\t-\t2\t2\nitem\ta\t-\t3\t1\n"},
	}
	for _, c := range cases {
		q := parsedQueue(t, c.in)
		if err := q.SetPriority(c.ref, c.priority); err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if got := string(q.Bytes()); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
		if items := q.Items(); len(items) == 0 || items[0].Priority != c.priority {
			t.Errorf("%s: does not read back: %q", c.name, items)
		}
	}
}

// Every other line stays: dependencies, requests, hand notes, unknown kinds and short rows.
func TestQueueSetPriorityKeepsTheRest(t *testing.T) {
	q := parsedQueue(t, queue)
	if err := q.SetPriority("task:b", "0"); err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(queue, "item\ttask:b\t-\t200\t3\r\n", "item\ttask:b\t-\t200\t0\r\n", 1)
	if got := string(q.Bytes()); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestQueueSetPriorityRefuses(t *testing.T) {
	for _, c := range []struct{ ref, priority string }{
		{"task:none", "1"}, {"task:short", "1"}, {"too-short", "1"},
		{"task:b", "6"}, {"task:b", "-1"}, {"task:b", ""}, {"task:b", "01"}, {"task:b", "1\n"}, {"task:b", "x"},
	} {
		q := parsedQueue(t, queue)
		if err := q.SetPriority(c.ref, c.priority); err == nil {
			t.Errorf("SetPriority(%q, %q) was accepted", c.ref, c.priority)
		}
		if got := string(q.Bytes()); got != queue {
			t.Errorf("SetPriority(%q, %q) changed the file: %q", c.ref, c.priority, got)
		}
	}
}
