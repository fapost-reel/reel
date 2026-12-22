package nodes_test

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
)

func TestTimesOfARun(t *testing.T) {
	start := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	at := func(seconds int, kind, attempt string) journal.Event {
		return journal.Event{Scope: journal.Scope{Attempt: attempt}, Type: kind, OccurredAt: start.Add(time.Duration(seconds) * time.Second)}
	}
	for name, c := range map[string]struct {
		events []journal.Event
		want   nodes.Times
	}{
		"nothing happened": {nil, nodes.Times{}},
		"work is the attempts, not the gaps": {[]journal.Event{
			at(0, "run.started", ""), at(1, "attempt.scheduled", "a"), at(5, "attempt.running", "a"), at(15, "attempt.failed", "a"),
			at(20, "attempt.running", "b"), at(23, "attempt.completed", "b"), at(30, "attempt.running", "c"), at(31, "attempt.cancelled", "c"),
		}, nodes.Times{Work: 14 * time.Second}},
		"an attempt that runs counts until now": {[]journal.Event{at(40, "attempt.running", "a")},
			nodes.Times{Work: 60 * time.Second, Running: true}},
		"an unknown outcome is not summed": {[]journal.Event{
			at(0, "attempt.running", "a"), at(10, "attempt.unknown", "a"),
			at(20, "attempt.scheduled", "b"), at(21, "attempt.unknown", "b"),
		}, nodes.Times{Unknown: 2}},
		"completed without a start has no duration": {[]journal.Event{at(0, "attempt.scheduled", "a"), at(9, "attempt.completed", "a")},
			nodes.Times{Unknown: 1}},
		"never started is no work": {[]journal.Event{
			at(0, "attempt.scheduled", "a"), at(9, "attempt.failed", "a"), at(10, "attempt.scheduled", "b"), at(11, "attempt.cancelled", "b"),
		}, nodes.Times{}},
		"waiting ends when the run moves": {[]journal.Event{
			at(10, "run.waiting", ""), at(25, "run.ready", ""), at(40, "run.running", ""), at(50, "run.waiting", ""), at(52, "run.cancelled", ""),
		}, nodes.Times{Waiting: 17 * time.Second}},
		"a note about a waiting run does not end the wait": {[]journal.Event{
			at(70, "run.waiting", ""), at(80, "run.route_missing", ""), at(90, "run.route_unreadable", ""),
		}, nodes.Times{Waiting: 30 * time.Second}},
		"a clock that went back adds nothing": {[]journal.Event{at(10, "attempt.running", "a"), at(5, "attempt.completed", "a")},
			nodes.Times{}},
	} {
		got := nodes.TimesOf(c.events, start.Add(100*time.Second))
		got.Spans = nil
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %+v, want %+v", name, got, c.want)
		}
	}
}

// An attempt that is open or broke off must not be drawn as one that finished.
func TestSpansOfARun(t *testing.T) {
	start := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	after := func(seconds int) time.Time { return start.Add(time.Duration(seconds) * time.Second) }
	at := func(seconds int, kind, node, attempt string) journal.Event {
		return journal.Event{Scope: journal.Scope{Node: node, Attempt: attempt}, Type: kind, OccurredAt: after(seconds)}
	}
	ran := func(node, attempt string, from, to int, outcome nodes.AttemptStatus) nodes.Span {
		return nodes.Span{Node: node, Attempt: attempt, From: after(from), To: after(to), Outcome: outcome}
	}
	open := func(node, attempt string, from, to int) nodes.Span {
		return nodes.Span{Node: node, Attempt: attempt, From: after(from), To: after(to), Open: true}
	}
	for name, c := range map[string]struct {
		events []journal.Event
		want   []nodes.Span
	}{
		"each outcome and one still open": {
			events: []journal.Event{
				at(0, "run.started", "", ""),
				at(1, "attempt.scheduled", "n1", "a"), at(2, "attempt.running", "n1", "a"), at(10, "attempt.completed", "n1", "a"),
				at(11, "attempt.running", "n2", "b"), at(20, "attempt.failed", "n2", "b"),
				at(21, "attempt.running", "n2", "c"), at(50, "attempt.unknown", "n2", "c"),
				at(51, "attempt.running", "n2", "d"),
			},
			want: []nodes.Span{
				ran("n1", "a", 2, 10, nodes.AttemptCompleted), ran("n2", "b", 11, 20, nodes.AttemptFailed),
				ran("n2", "c", 21, 50, nodes.AttemptUnknown), open("n2", "d", 51, 100),
			},
		},
		"a wait that ended and one still open": {
			events: []journal.Event{
				at(0, "attempt.running", "n1", "a"), at(5, "attempt.completed", "n1", "a"),
				// The run's own events name no node.
				at(6, "run.waiting", "", ""), at(16, "run.running", "", ""),
				at(17, "node.created", "n2", ""), at(18, "run.waiting", "", ""),
			},
			want: []nodes.Span{
				ran("n1", "a", 0, 5, nodes.AttemptCompleted), ran("n1", "", 6, 16, ""), open("n2", "", 18, 100),
			},
		},
		"a wait that names its node": {
			events: []journal.Event{at(0, "node.created", "n9", ""), at(1, "run.waiting", "n3", ""), at(4, "run.ready", "", "")},
			want:   []nodes.Span{ran("n3", "", 1, 4, "")},
		},
		"a cancelled run": {
			events: []journal.Event{
				at(0, "attempt.running", "n1", "a"), at(30, "attempt.cancelled", "n1", "a"), at(30, "run.cancelled", "", ""),
			},
			want: []nodes.Span{ran("n1", "a", 0, 30, nodes.AttemptCancelled)},
		},
		"spans come in the order they began": {
			events: []journal.Event{
				at(0, "attempt.running", "n1", "a"), at(1, "attempt.running", "n2", "b"),
				at(2, "attempt.completed", "n2", "b"), at(3, "attempt.completed", "n1", "a"),
			},
			want: []nodes.Span{ran("n1", "a", 0, 3, nodes.AttemptCompleted), ran("n2", "b", 1, 2, nodes.AttemptCompleted)},
		},
		"what never ran has no span": {
			events: []journal.Event{
				at(0, "attempt.scheduled", "n1", "a"), at(1, "attempt.failed", "n1", "a"),
				at(2, "attempt.scheduled", "n1", "b"), at(3, "attempt.unknown", "n1", "b"),
				at(4, "attempt.scheduled", "n1", "c"),
			},
		},
		"a clock set back gives an empty span": {
			events: []journal.Event{
				at(10, "attempt.running", "n1", "a"), at(5, "attempt.completed", "n1", "a"),
				at(200, "attempt.running", "n1", "b"),
			},
			want: []nodes.Span{ran("n1", "a", 10, 10, nodes.AttemptCompleted), open("n1", "b", 200, 200)},
		},
	} {
		got := nodes.TimesOf(c.events, after(100))
		if !slices.Equal(got.Spans, c.want) {
			t.Errorf("%s: spans\n got %+v\nwant %+v", name, got.Spans, c.want)
		}
		// The sums say what the bars say: a broken-off attempt is in neither.
		var work, waiting time.Duration
		for _, s := range got.Spans {
			switch {
			case s.Attempt == "":
				waiting += s.To.Sub(s.From)
			case s.Outcome != nodes.AttemptUnknown:
				work += s.To.Sub(s.From)
			}
		}
		if got.Work != work || got.Waiting != waiting {
			t.Errorf("%s: work %v and waiting %v, the spans say %v and %v", name, got.Work, got.Waiting, work, waiting)
		}
	}
}
