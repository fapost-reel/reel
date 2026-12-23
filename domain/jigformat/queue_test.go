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

// Every other line stays: dependencies, requests, hand notes, unknown kinds and short rows.
func TestPutKeepsTheRest(t *testing.T) {
	q := parsedQueue(t, queue)
	if err := q.Put("task:b", "-", "0"); err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(queue, "item\ttask:b\t-\t200\t3\r\n", "item\ttask:b\t-\t100\t0\r\n", 1)
	if got := string(q.Bytes()); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// queued is an item line, on the top level unless said otherwise.
func queued(ref, position, priority string) string {
	return "item\ttask:" + ref + "\t-\t" + position + "\t" + priority + "\n"
}

// The positions are those Jig 1.4.0's `jig queue set` gave for the same edits; the lines stay where
// they were, for Reel does not sort a file.
func TestPutPlacesAsJigDoes(t *testing.T) {
	three := queued("a", "100", "1") + queued("b", "200", "3") + queued("c", "300", "5")
	disordered := queued("a", "100", "5") + queued("b", "200", "1") + queued("c", "300", "3")
	a, b, c := queued("a", "100", "1"), queued("b", "200", "3"), queued("c", "300", "5")
	onEpic := "item\ttask:e\tepic:s\t100\t0\n"
	cases := []struct{ name, in, ref, level, priority, want string }{
		{"no file yet", "", "a", "-", "3", queueHeader + "\n" + queued("a", "100", "3")},
		{"top", queued("a", "100", "3"), "b", "-", "1", queued("b", "50", "1") + queued("a", "100", "3")},
		{"middle", three, "d", "-", "3", a + b + queued("d", "250", "3") + c},
		{"bottom", three, "d", "-", "5", three + queued("d", "400", "5")},
		{"no priority goes last", three, "d", "-", "-", three + queued("d", "400", "-")},
		{"the most urgent", three, "d", "-", "0", queued("d", "50", "0") + three},
		{"no room: the level is respaced", queued("a", "1", "1") + queued("b", "2", "3"), "c", "-", "1",
			queued("a", "100", "1") + queued("c", "200", "1") + queued("b", "300", "3")},
		{"no room at the top", queued("a", "1", "3") + queued("b", "2", "3"), "c", "-", "1",
			queued("c", "100", "1") + queued("a", "200", "3") + queued("b", "300", "3")},
		{"room for one", queued("a", "100", "1") + queued("b", "102", "3"), "c", "-", "1",
			queued("a", "100", "1") + queued("c", "101", "1") + queued("b", "102", "3")},
		{"an odd gap rounds down", queued("a", "100", "1") + queued("b", "105", "3"), "c", "-", "1",
			queued("a", "100", "1") + queued("c", "102", "1") + queued("b", "105", "3")},
		{"half goes to the even number", queued("a", "100.5", "1") + queued("b", "103.5", "3"), "c", "-", "1",
			queued("a", "100.5", "1") + queued("c", "102", "1") + queued("b", "103.5", "3")},
		{"a more urgent priority moves, its line stays", three, "c", "-", "1", a + b + queued("c", "150", "1")},
		{"a less urgent priority moves", three, "a", "-", "5", queued("a", "400", "5") + b + c},
		{"the same priority moves nothing", queued("b", "1", "3") + queued("a", "1", "3"), "b", "-", "3",
			queued("b", "1", "3") + queued("a", "1", "3")},
		{"unset items count as six", queued("a", "100", "-") + queued("b", "200", "2"), "c", "-", "-",
			queued("a", "100", "-") + queued("b", "200", "2") + queued("c", "300", "-")},
		{"after the last not above, whatever is between", disordered, "d", "-", "3", disordered + queued("d", "400", "3")},
		{"between, in a queue moved by hand", disordered, "d", "-", "1",
			queued("a", "100", "5") + queued("b", "200", "1") + queued("d", "250", "1") + queued("c", "300", "3")},
		{"equal positions go by name", queued("b", "100", "3") + queued("a", "100", "3") + queued("c", "200", "4"), "d", "-", "3",
			queued("b", "100", "3") + queued("d", "150", "3") + queued("a", "100", "3") + queued("c", "200", "4")},
		{"another level is not touched", a + onEpic + b, "c", "-", "2", a + queued("c", "150", "2") + onEpic + b},
		{"the first of a repeated name counts", a + queued("a", "500", "0") + b, "c", "-", "1",
			a + queued("c", "150", "1") + queued("a", "500", "0") + b},
		{"a new level goes to the epic", a + onEpic + b, "a", "epic:s", "1",
			"item\ttask:a\tepic:s\t200\t1\n" + onEpic + b},
		{"the first of an epic goes after the items", a, "d", "epic:s", "2", a + "item\ttask:d\tepic:s\t100\t2\n"},
		{"at the top of a level: before its first line", onEpic + a + b, "c", "-", "0",
			onEpic + queued("c", "50", "0") + a + b},
		{"no item yet: after the header", queueHeader + "\ndep\ttask:a\ttask:b\tx\n", "a", "-", "2",
			queueHeader + "\n" + queued("a", "100", "2") + "dep\ttask:a\ttask:b\tx\n"},
		{"what Reel does not know stays", "# jig queue 1\r\n# a note\r\nlater\tx\r\nitem\ttask:a\t-\t100\t1\textra\r\nitem\tshort\r\n\r\nrequest\ttask:a\tpause\tat\r\n", "b", "-", "1",
			"# jig queue 1\r\n# a note\r\nlater\tx\r\nitem\ttask:a\t-\t100\t1\textra\r\nitem\ttask:b\t-\t200\t1\r\nitem\tshort\r\n\r\nrequest\ttask:a\tpause\tat\r\n"},
		{"extra cells of a moved item stay", "item\ta\t-\t1\t-\textra\t\n", "a", "-", "5", ""},
		{"no final newline", "item\ttask:a\t-\t100\t1", "b", "-", "1", "item\ttask:a\t-\t100\t1\nitem\ttask:b\t-\t200\t1"},
	}
	for _, c := range cases {
		ref := "task:" + c.ref
		if c.name == "extra cells of a moved item stay" {
			ref, c.want = c.ref, "item\ta\t-\t100\t5\textra\t\n"
		}
		q := parsedQueue(t, c.in)
		if err := q.Put(ref, c.level, c.priority); err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if got := string(q.Bytes()); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// A refused edit changes nothing.
func TestPutRefuses(t *testing.T) {
	for _, c := range []struct{ ref, level, priority string }{
		{"task:b", "-", "6"}, {"task:b", "-", "-1"}, {"task:b", "-", ""}, {"task:b", "-", "01"}, {"task:b", "-", "1\n"}, {"task:b", "-", "x"},
		{"", "-", "1"}, {"task:a b", "-", "1"}, {"task:a\tb", "-", "1"}, {"task:a\nb", "-", "1"}, {"task:n", "", "1"}, {"task:n", "epic:a b", "1"},
	} {
		q := parsedQueue(t, queue)
		if err := q.Put(c.ref, c.level, c.priority); err == nil {
			t.Errorf("Put(%q, %q, %q) was accepted", c.ref, c.level, c.priority)
		}
		if got := string(q.Bytes()); got != queue {
			t.Errorf("Put(%q, %q, %q) changed the file: %q", c.ref, c.level, c.priority, got)
		}
	}
}

// Priority first, then the place on the top level, where an item of an epic stands at its epic's.
func TestOrderedIsAsJigAdvises(t *testing.T) {
	q := parsedQueue(t, queued("late", "400", "1")+queued("unset", "10", "-")+queued("urgent", "900", "0")+
		"item\tepic:s\t-\t200\t-\nitem\ttask:in-epic\tepic:s\t100\t1\n"+"item\ttask:no-epic\tepic:gone\t1\t1\n"+
		queued("early", "100", "1")+queued("also", "100", "1"))
	var got []string
	for _, i := range q.Ordered() {
		got = append(got, i.Ref)
	}
	want := []string{"task:urgent", "task:also", "task:early", "task:in-epic", "task:late", "task:no-epic", "task:unset", "epic:s"}
	if !slices.Equal(got, want) {
		t.Errorf("Ordered() = %q, want %q", got, want)
	}
}
