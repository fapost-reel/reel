package acts_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
)

// asked counts the queries that reach the store.
type asked struct {
	nodes.Tx
	events, runs int
}

func (a *asked) RunEvents(f nodes.EventFilter) ([]journal.Event, error) {
	a.events++
	return a.Tx.RunEvents(f)
}

func (a *asked) Runs(f nodes.RunFilter) ([]nodes.Run, error) {
	a.runs++
	return a.Tx.Runs(f)
}

// A reading ahead answers what the store does, and asks it only for what it did not take.
func TestReadingAheadAnswersAsTheStore(t *testing.T) {
	f := newFixture(t)
	var first int64
	f.must(f.store.Write(f.ctx, func(tx nodes.Tx) error {
		for _, e := range [][2]string{{"a", "pull.opened"}, {"a", "run.waiting"}, {"b", "pull.merged"}, {"a", "script.planned"},
			{"a", "pull.ready"}, {"a", "decision.merge"}, {"", "pull.merged"}, {"a", "external.waiting"}, {"b", "channel.asks"}, {"a", "pull.merged"}} {
			now := time.Now()
			if err := tx.AppendEvent(journal.Event{Scope: journal.Scope{Project: f.project, Run: e[0]}, Type: e[1], Reason: e[1],
				Actor: journal.Reel, Version: "v", OccurredAt: now, RecordedAt: now}); err != nil {
				return err
			}
		}
		last, err := tx.LastEvent()
		first = last - 9
		return err
	}))
	f.must(f.store.Read(f.ctx, func(tx nodes.Tx) error {
		store := &asked{Tx: tx}
		ahead, err := acts.Ahead(store)
		f.must(err)
		for name, c := range map[string]struct {
			filter  nodes.EventFilter
			queries int
		}{
			"a family":             {nodes.EventFilter{Run: "a", Types: []string{"pull."}}, 0},
			"names of families":    {nodes.EventFilter{Run: "a", Types: []string{"pull.opened", "decision.merge", "external.waiting"}}, 0},
			"part of a name":       {nodes.EventFilter{Run: "a", Types: []string{"pull.open"}}, 0},
			"the newest":           {nodes.EventFilter{Run: "a", Types: []string{"pull."}, Limit: 2}, 0},
			"between":              {nodes.EventFilter{Run: "a", Types: []string{"pull.", "script."}, After: first, Before: first + 9}, 0},
			"a run with none":      {nodes.EventFilter{Run: "c", Types: []string{"pull."}}, 0},
			"another family":       {nodes.EventFilter{Run: "a", Types: []string{"pull.", "run."}}, 1},
			"every type":           {nodes.EventFilter{Run: "a"}, 1},
			"the events of no run": {nodes.EventFilter{Types: []string{"pull."}}, 1},
			"every run":            {nodes.EventFilter{Every: true, Types: []string{"pull.", "channel."}}, 0},
			"the last of any run":  {nodes.EventFilter{Every: true, Types: []string{"pull."}, Limit: 1}, 0},
			"every run, all else":  {nodes.EventFilter{Every: true, Types: []string{"run."}}, 1},
		} {
			want, err := tx.RunEvents(c.filter)
			f.must(err)
			store.events = 0
			got, err := ahead.RunEvents(c.filter)
			f.must(err)
			if len(got) != len(want) || len(want) > 0 && !reflect.DeepEqual(got, want) || store.events != c.queries {
				t.Errorf("%s: %d queries, %+v, the store %+v", name, store.events, got, want)
			}
		}
		for range 2 {
			if _, err := ahead.Runs(nodes.RunFilter{Project: f.project}); err != nil {
				return err
			}
		}
		if store.runs != 1 {
			t.Errorf("the runs were asked %d times", store.runs)
		}
		return nil
	}))
}
