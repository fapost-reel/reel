package nodes

import (
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/journal"
)

// Times is how long a run worked and how long it waited for a person.
type Times struct {
	// Work is the time of its attempts, Waiting the time the run spent waiting.
	Work, Waiting time.Duration
	// Running says that an attempt runs now and is counted up to now.
	Running bool
	// Unknown are the attempts whose duration nobody knows. They are not in Work.
	Unknown int
	// Spans are the attempts that ran and the waits of the run, in the order they began.
	Spans []Span
}

// Span is one bar of a run's time.
type Span struct {
	// Node is the node of the attempt, or the one the run waited on.
	Node string
	// Attempt is "" for a wait.
	Attempt string
	// To is now while the span is Open, and for an unknown outcome the moment Reel learned of it,
	// which is not when the attempt ended.
	From, To time.Time
	Open     bool
	// Paused says that a wait is a pause, which nobody is asked to answer.
	Paused bool
	// Outcome is how the attempt ended, "" for a wait and while it is Open.
	Outcome AttemptStatus
}

// TimesOf reads the times of one run off its events, which come in the order of the journal. It
// needs those of the types "run." and "attempt.", all of them. The sums are added up from the
// spans, so the two cannot disagree.
func TimesOf(events []journal.Event, now time.Time) Times {
	var t Times
	// A clock that was set back must give an empty span, not a negative one.
	until := func(s *Span, to time.Time) {
		s.To = to
		if to.Before(s.From) {
			s.To = s.From
		}
	}
	// Places in t.Spans of what has not ended yet.
	running := map[string]int{}
	waiting := -1
	node := ""
	for _, e := range events {
		if e.Node != "" {
			node = e.Node
		}
		switch e.Type {
		case "attempt." + string(AttemptRunning):
			running[e.Attempt] = len(t.Spans)
			t.Spans = append(t.Spans, Span{Node: e.Node, Attempt: e.Attempt, From: e.OccurredAt, Open: true})
		case "attempt." + string(AttemptCompleted), "attempt." + string(AttemptFailed),
			"attempt." + string(AttemptCancelled), "attempt." + string(AttemptUnknown):
			outcome := AttemptStatus(strings.TrimPrefix(e.Type, "attempt."))
			i, ran := running[e.Attempt]
			if ran {
				until(&t.Spans[i], e.OccurredAt)
				t.Spans[i].Open, t.Spans[i].Outcome = false, outcome
				delete(running, e.Attempt)
			}
			// Without a start nothing is known to have run. That is no time and no gap, unless it
			// ended well or nobody knows how.
			if outcome == AttemptUnknown || outcome == AttemptCompleted && !ran {
				t.Unknown++
			}
		case "run." + string(RunWaiting):
			// A wait for an answer that turns into a pause is two spans: nobody is asked in the second.
			paused := e.Reason == string(NeedPaused)
			if waiting >= 0 && t.Spans[waiting].Paused != paused {
				until(&t.Spans[waiting], e.OccurredAt)
				t.Spans[waiting].Open, waiting = false, -1
			}
			if waiting < 0 {
				waiting = len(t.Spans)
				t.Spans = append(t.Spans, Span{Node: node, From: e.OccurredAt, Open: true, Paused: paused})
			}
		// Only a move of the status ends a wait: other notes of the run come while it waits.
		case "run." + string(RunRunning), "run." + string(RunReady), "run." + string(RunCompleted),
			"run." + string(RunFailed), "run." + string(RunCancelled), "run." + string(RunSuperseded):
			if waiting >= 0 {
				until(&t.Spans[waiting], e.OccurredAt)
				t.Spans[waiting].Open = false
				waiting = -1
			}
		}
	}
	for i := range t.Spans {
		s := &t.Spans[i]
		if s.Open {
			until(s, now)
		}
		switch {
		case s.Paused:
		case s.Attempt == "":
			t.Waiting += s.To.Sub(s.From)
		// When it ended is not known, only when Reel learned of it.
		case s.Outcome != AttemptUnknown:
			t.Work += s.To.Sub(s.From)
			t.Running = t.Running || s.Open
		}
	}
	return t
}
