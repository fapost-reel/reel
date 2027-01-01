package acts

import (
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
)

// readAhead are the events that say what became of a run after its stages, asked of every completed one.
var readAhead = []string{"pull.", "script.", "decision.", "external.", "talk.", external.ChannelEvents}

// ahead is a reading that has these events of every run already, and the runs of a project once asked.
type ahead struct {
	nodes.Tx
	every  []journal.Event
	events map[string][]journal.Event
	runs   map[nodes.RunFilter][]nodes.Run
}

// Ahead is tx for whoever reads all projects at once: what it answers is the same, without a query for
// each run that has ended. What it gives out is not to be changed.
func Ahead(tx nodes.Tx) (nodes.Tx, error) {
	list, err := tx.RunEvents(nodes.EventFilter{Every: true, Types: readAhead})
	if err != nil {
		return nil, err
	}
	a := &ahead{Tx: tx, every: list, events: map[string][]journal.Event{}, runs: map[nodes.RunFilter][]nodes.Run{}}
	for _, e := range list {
		a.events[e.Run] = append(a.events[e.Run], e)
	}
	return a, nil
}

func (a *ahead) Runs(f nodes.RunFilter) ([]nodes.Run, error) {
	if list, ok := a.runs[f]; ok {
		return list, nil
	}
	list, err := a.Tx.Runs(f)
	if err == nil {
		a.runs[f] = list
	}
	return list, err
}

func (a *ahead) RunEvents(f nodes.EventFilter) ([]journal.Event, error) {
	known := (f.Run != "" || f.Every) && len(f.Types) > 0 && !slices.ContainsFunc(f.Types, func(t string) bool {
		return !slices.ContainsFunc(readAhead, func(family string) bool { return strings.HasPrefix(t, family) })
	})
	if !known {
		return a.Tx.RunEvents(f)
	}
	from := a.events[f.Run]
	if f.Every {
		from = a.every
	}
	var out []journal.Event
	for _, e := range from {
		typed := slices.ContainsFunc(f.Types, func(t string) bool {
			return e.Type == t || strings.HasSuffix(t, ".") && strings.HasPrefix(e.Type, t)
		})
		if typed && e.Seq > f.After && (f.Before == 0 || e.Seq < f.Before) {
			out = append(out, e)
		}
	}
	if f.Limit > 0 && len(out) > f.Limit {
		out = out[len(out)-f.Limit:]
	}
	return out, nil
}
