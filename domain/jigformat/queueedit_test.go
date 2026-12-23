package jigformat

import (
	"errors"
	"strings"
	"testing"
)

// q is a queue of the lines given, each with its tabs written as spaces.
func q(t *testing.T, lines ...string) *Queue {
	t.Helper()
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(tabbed(l) + "\n")
	}
	queue, err := ParseQueue([]byte(b.String()))
	if err != nil {
		t.Fatal(err)
	}
	return queue
}

// tabbed is a line written with spaces between its cells; "_" stands for a space in a cell.
func tabbed(line string) string {
	if strings.HasPrefix(line, "#") {
		return line
	}
	return strings.ReplaceAll(strings.ReplaceAll(line, " ", "\t"), "_", " ")
}

func is(t *testing.T, name string, queue *Queue, lines ...string) {
	t.Helper()
	var want strings.Builder
	for _, l := range lines {
		want.WriteString(tabbed(l) + "\n")
	}
	if got := string(queue.Bytes()); got != want.String() {
		t.Errorf("%s:\n%q, want\n%q", name, got, want.String())
	}
}

func TestMovePlacesAsJigDoes(t *testing.T) {
	start := []string{"# jig queue 1", "item task:a - 100 3", "item task:b - 200 3", "item task:c - 300 1", "item task:e epic:s 100 -"}
	for name, c := range map[string]struct {
		ref, level, place, anchor string
		want                      []string
	}{
		"top": {ref: "task:c", level: "-", place: "top",
			want: []string{start[0], start[1], start[2], "item task:c - 50 1", start[4]}},
		"bottom": {ref: "task:a", level: "-", place: "bottom",
			want: []string{start[0], "item task:a - 400 3", start[2], start[3], start[4]}},
		"before": {ref: "task:c", level: "-", place: "before", anchor: "task:b",
			want: []string{start[0], start[1], start[2], "item task:c - 150 1", start[4]}},
		"after": {ref: "task:a", level: "-", place: "after", anchor: "task:b",
			want: []string{start[0], "item task:a - 250 3", start[2], start[3], start[4]}},
		"a new item": {ref: "task:n", level: "-", place: "after", anchor: "task:a",
			want: []string{start[0], start[1], "item task:n - 150 -", start[2], start[3], start[4]}},
		"a new item at the bottom": {ref: "task:n", level: "-", place: "bottom",
			want: []string{start[0], start[1], start[2], start[3], "item task:n - 400 -", start[4]}},
		"onto another level": {ref: "task:a", level: "epic:s", place: "top",
			want: []string{start[0], "item task:a epic:s 50 3", start[2], start[3], start[4]}},
	} {
		queue := q(t, start...)
		if err := queue.Move(c.ref, c.level, c.place, c.anchor); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		is(t, name, queue, c.want...)
	}
	// No room between two neighbours: the whole level is respaced in one write.
	queue := q(t, "# jig queue 1", "item task:a - 1 3", "item task:b - 2 3", "item task:c - 300 3")
	if err := queue.Move("task:c", "-", "before", "task:b"); err != nil {
		t.Error(err)
	}
	is(t, "respaced", queue, "# jig queue 1", "item task:a - 100 3", "item task:b - 300 3", "item task:c - 200 3")
	// A line left by a hand would be read at its old place.
	queue = q(t, "# jig queue 1", "item task:a - 100 3", "item task:b - 200 3", "item task:a - 900 0")
	if err := queue.Move("task:a", "-", "bottom", ""); err != nil {
		t.Error(err)
	}
	is(t, "twice", queue, "# jig queue 1", "item task:a - 300 3", "item task:b - 200 3")
	// The first item of a queue there was none of.
	queue = q(t)
	if err := queue.Move("task:a", "-", "top", ""); err != nil {
		t.Error(err)
	}
	is(t, "no queue", queue, queueHeader, "item task:a - 100 -")
}

func TestMoveRefuses(t *testing.T) {
	start := []string{"# jig queue 1", "item task:a - 100 3", "item task:e epic:s 100 -"}
	for name, c := range map[string]struct {
		ref, level, place, anchor string
		is                        error
	}{
		"an anchor not queued":       {"task:a", "-", "before", "task:x", ErrNotQueued},
		"an anchor on another level": {"task:a", "-", "after", "task:e", ErrOtherLevel},
		"a new item against another": {"task:n", "-", "after", "task:e", ErrOtherLevel},
		"itself":                     {"task:a", "-", "before", "task:a", ErrItself},
		"a level with a space":       {"task:a", "epic: s", "top", "", nil},
		"a ref with a tab":           {"task:a\tb", "-", "top", "", nil},
		"a place there is none of":   {"task:a", "-", "middle", "", nil},
	} {
		queue := q(t, start...)
		if err := queue.Move(c.ref, c.level, c.place, c.anchor); err == nil || c.is != nil && !errors.Is(err, c.is) {
			t.Errorf("%s: %v, want %v", name, err, c.is)
		}
		is(t, name, queue, start...)
	}
}

func TestDependAndUndepend(t *testing.T) {
	queue := q(t, "# jig queue 1", "item task:a - 100 3", "item task:b - 200 3", "request task:a pause t x")
	for _, err := range []error{
		queue.Depend("task:b", "-", "task:a", "first reason"),
		// Not queued: added at the bottom of its level.
		queue.Depend("task:n", "-", "task:b", "why"),
		queue.Depend("task:b", "-", "epic:s", "the epic"),
		queue.Depend("task:b", "-", "task:a", "another reason"),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	is(t, "depend", queue, "# jig queue 1", "item task:a - 100 3", "item task:b - 200 3", "item task:n - 300 -",
		"dep task:b task:a another_reason", "dep task:n task:b why", "dep task:b epic:s the_epic", "request task:a pause t x")
	// On another level: to the bottom of the new one, and the priority stays.
	queue = q(t, "# jig queue 1", "item task:a - 500 3", "item task:e epic:s 100 -")
	if err := queue.Depend("task:a", "epic:s", "task:x", "why"); err != nil {
		t.Fatal(err)
	}
	is(t, "the level", queue, "# jig queue 1", "item task:a epic:s 600 3", "item task:e epic:s 100 -", "dep task:a task:x why")

	cycle := []string{"# jig queue 1", "item task:a - 100 3", "dep task:a task:b x", "dep task:b task:c x", "dep task:b task:d x"}
	for name, c := range map[string]struct {
		ref, on, reason string
		is              error
	}{
		"itself":                {"task:a", "task:a", "r", ErrItself},
		"a cycle":               {"task:c", "task:a", "r", ErrCycle},
		"a cycle by the second": {"task:d", "task:a", "r", ErrCycle},
		"no reason":             {"task:a", "task:z", "", nil},
		"a reason of two lines": {"task:a", "task:z", "a\nb", nil},
		"a reason with a tab":   {"task:a", "task:z", "a\tb", nil},
		"a target with a space": {"task:a", "task: z", "r", nil},
	} {
		queue := q(t, cycle...)
		if err := queue.Depend(c.ref, "-", c.on, c.reason); err == nil || c.is != nil && !errors.Is(err, c.is) {
			t.Errorf("%s: %v, want %v", name, err, c.is)
		}
		is(t, name, queue, cycle...)
	}

	queue = q(t, "# jig queue 1", "dep task:a task:b x", "dep task:a task:c x", "dep task:a task:b twice")
	if err := queue.Undepend("task:a", "task:b"); err != nil {
		t.Fatal(err)
	}
	is(t, "undepend", queue, "# jig queue 1", "dep task:a task:c x")
	if err := queue.Undepend("task:a", "task:b"); !errors.Is(err, ErrNotThere) {
		t.Errorf("undepend again: %v", err)
	}
}

func TestRemoveTakesItsWaits(t *testing.T) {
	queue := q(t, "# jig queue 1", "item task:a - 100 3", "item task:b - 200 3", "item task:a - 900 5",
		"dep task:a task:b mine", "dep task:b task:a of_the_other", "dep task:a task:c mine_too", "request task:a pause t x")
	if err := queue.Remove("task:a"); err != nil {
		t.Fatal(err)
	}
	is(t, "remove", queue, "# jig queue 1", "item task:b - 200 3", "dep task:b task:a of_the_other", "request task:a pause t x")
	if err := queue.Remove("task:a"); !errors.Is(err, ErrNotQueued) {
		t.Errorf("again: %v", err)
	}
}

func TestPruneTakesOut(t *testing.T) {
	queue := q(t, "# jig queue 1", "item task:a - 100 3", "item task:b - 200 3", "item epic:s - 300 3",
		"dep task:a task:b mine", "dep task:b task:c met", "dep epic:s task:c met", "dep task:b task:a gone_but_waited_for",
		"request task:a pause t x", "request task:b pause t x", "later task:a")
	queue.Prune([]string{"task:a"}, []string{"task:c"})
	is(t, "prune", queue, "# jig queue 1", "item task:b - 200 3", "item epic:s - 300 3",
		"dep task:b task:a gone_but_waited_for", "request task:b pause t x", "later task:a")
}

func TestAskAndCancel(t *testing.T) {
	queue := q(t, "# jig queue 1", "item task:a - 100 3", "dep task:a task:b x", "later x")
	for _, err := range []error{
		queue.Ask("task:a", "pause", "2026-12-23T00:00:00Z", "for now"),
		queue.Ask("task:gone", "pause", "2026-12-23T00:00:01Z", ""),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	lines := []string{"# jig queue 1", "item task:a - 100 3", "dep task:a task:b x",
		"request task:a pause 2026-12-23T00:00:00Z for_now", "request task:gone pause 2026-12-23T00:00:01Z ", "later x"}
	is(t, "ask", queue, lines...)
	if err := queue.Ask("task:a", "pause", "t", ""); !errors.Is(err, ErrAsked) {
		t.Errorf("twice: %v", err)
	}
	if err := queue.Ask("task:b", "pause", "t", "a\tb"); err == nil {
		t.Error("a reason with a tab was accepted")
	}
	is(t, "refused", queue, lines...)
	// Every other write keeps the requests.
	if err := queue.Move("task:n", "-", "bottom", ""); err != nil {
		t.Fatal(err)
	}
	if err := queue.Cancel("task:a", "pause"); err != nil {
		t.Fatal(err)
	}
	if err := queue.Cancel("task:a", "pause"); !errors.Is(err, ErrNotThere) {
		t.Errorf("cancel again: %v", err)
	}
	is(t, "cancel", queue, lines[0], lines[1], "item task:n - 200 -", lines[2], lines[4], lines[5])
}

func TestEditsKeepTheRest(t *testing.T) {
	// Notes, short and unknown lines, CRLF and no last line ending.
	start := "# jig queue 1\r\n# a note\r\nitem\ttask:a\t-\t100\t3\r\nitem\ttask:short\r\nlater\tx\ty\r\nitem\ttask:b\t-\t200\t3\r\ndep\ttask:b\ttask:a\tx"
	queue, err := ParseQueue([]byte(start))
	if err != nil {
		t.Fatal(err)
	}
	for _, err := range []error{
		queue.Depend("task:a", "-", "task:c", "why"),
		queue.Ask("task:a", "pause", "t", ""),
		queue.Move("task:b", "-", "top", ""),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	want := "# jig queue 1\r\n# a note\r\nitem\ttask:a\t-\t100\t3\r\nitem\ttask:short\r\nlater\tx\ty\r\nitem\ttask:b\t-\t50\t3\r\n" +
		"dep\ttask:b\ttask:a\tx\r\ndep\ttask:a\ttask:c\twhy\r\nrequest\ttask:a\tpause\tt\t"
	if got := string(queue.Bytes()); got != want {
		t.Errorf("%q, want %q", got, want)
	}
	// Taking the last line out leaves no last ending either.
	if err := queue.Cancel("task:a", "pause"); err != nil {
		t.Fatal(err)
	}
	if got, want := string(queue.Bytes()), strings.TrimSuffix(want, "\r\nrequest\ttask:a\tpause\tt\t"); got != want {
		t.Errorf("%q, want %q", got, want)
	}
}

// An item whose priority is taken away goes below every item that has one.
func TestNoPriorityGoesLast(t *testing.T) {
	queue := q(t, "# jig queue 1", "item task:a - 100 1", "item task:b - 200 3", "item task:c - 300 -")
	if err := queue.Put("task:a", "-", "-"); err != nil {
		t.Fatal(err)
	}
	is(t, "none", queue, "# jig queue 1", "item task:a - 400 -", "item task:b - 200 3", "item task:c - 300 -")
}
