// Package external holds the stages of a route that happen outside Reel, after it opened a pull
// request: what each waits for, and how long it has waited; and the rounds of its review. Nothing here runs or asks
// anybody.
package external

import (
	"slices"
	"time"

	"github.com/fapost-reel/reel/domain/journal"
)

// Signal is what ends an external stage.
type Signal string

const (
	// Person is a person's press on the page. It ends a stage of any signal.
	Person Signal = "person"
	// Approved is the approval of the pull request on the forge. One stage of a route may wait for it.
	Approved Signal = "approved"
)

// Signals are those Reel can receive.
var Signals = []Signal{Person, Approved}

// Known reports whether Reel can receive the signal.
func (s Signal) Known() bool { return slices.Contains(Signals, s) }

// Stage is one external stage of a route.
type Stage struct {
	Name   string
	Signal Signal
}

// The events of a stage. The reason of each is the name of the stage.
const (
	Waiting = "external.waiting"
	Ended   = "external.ended"
)

// Wait is a stage and what the journal says of it.
type Wait struct {
	Stage
	// Seq is the number of the event the stage began with, 0 when it has not begun.
	Seq          int64
	Began, Ended time.Time
}

// Open reports whether the stage waits now.
func (w Wait) Open() bool { return w.Seq != 0 && w.Ended.IsZero() }

// Lasted is how long the stage has waited by now.
func (w Wait) Lasted(now time.Time) time.Duration {
	if w.Seq == 0 {
		return 0
	}
	if !w.Ended.IsZero() {
		now = w.Ended
	}
	return max(now.Sub(w.Began), 0)
}

// Waits gives the stages in their order, each with its wait as the events of the run tell it.
func Waits(stages []Stage, events []journal.Event) []Wait {
	var out []Wait
	for _, s := range stages {
		out = append(out, Wait{Stage: s})
	}
	for _, e := range events {
		if e.Type != Waiting && e.Type != Ended {
			continue
		}
		i := slices.IndexFunc(stages, func(s Stage) bool { return s.Name == e.Reason })
		if i < 0 {
			continue
		}
		switch w := &out[i]; {
		case e.Type == Waiting && w.Seq == 0:
			w.Seq, w.Began = e.Seq, e.OccurredAt
		case e.Type == Ended && w.Open():
			w.Ended = e.OccurredAt
		}
	}
	return out
}
