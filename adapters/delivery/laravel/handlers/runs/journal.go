package runs

import (
	"slices"
	"time"

	"github.com/fapost-reel/reel/domain/nodes"
)

// journalShown is how many events one answer carries at most.
const journalShown = 200

// Journal is a part of the journal of the run on the page.
type Journal struct {
	Run    string  `json:"run"`
	Events []Event `json:"events"`
	// Cursor is where the journal ended when the page was read.
	Cursor int64 `json:"cursor"`
	// Before is set on a part that was asked for as older than it.
	Before int64 `json:"before"`
	// Older says that the run has events before these.
	Older bool `json:"older"`
	// Replaced says that more came since the cursor than one answer carries: the page drops
	// what it had, or it would show a gap as if there were none.
	Replaced bool `json:"replaced"`
}

type Event struct {
	Seq     int64     `json:"seq"`
	Type    string    `json:"type"`
	Actor   string    `json:"actor"`
	Reason  string    `json:"reason"`
	At      time.Time `json:"at"`
	Node    string    `json:"node"`
	Attempt string    `json:"attempt"`
}

func loadJournal(tx nodes.Tx, a ask) (j Journal, err error) {
	j = Journal{Run: a.run, Events: []Event{}, Before: a.before}
	if j.Cursor, err = tx.LastEvent(); err != nil || a.run == "" {
		return j, err
	}
	// One more than is shown tells whether there are more.
	f := nodes.EventFilter{Run: a.run, Before: a.before, Limit: journalShown + 1}
	if a.before == 0 {
		f.After = a.after
	}
	events, err := tx.RunEvents(f)
	if err != nil {
		return j, err
	}
	if len(events) > journalShown {
		events = slices.Delete(events, 0, 1)
		j.Older, j.Replaced = true, f.After > 0
	}
	for _, e := range events {
		why := nodes.ScriptSaid(e)
		// A record of up to two thousand files, for Reel to read.
		if e.Type == nodes.RunFiles {
			why = ""
		}
		j.Events = append(j.Events, Event{
			Seq: e.Seq, Type: e.Type, Actor: string(e.Actor), Reason: why, At: e.OccurredAt, Node: e.Node, Attempt: e.Attempt,
		})
	}
	return j, nil
}
