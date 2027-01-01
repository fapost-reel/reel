package lead_test

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
)

// deafJournal does not take the events an executor tells.
type deafJournal struct{ nodes.Store }

type deafTx struct{ nodes.Tx }

func (d deafTx) AppendEvent(e journal.Event) error {
	if e.Type == "executor.note" {
		return errors.New("the disk is full")
	}
	return d.Tx.AppendEvent(e)
}

func (d deafJournal) Write(ctx context.Context, fn func(nodes.Tx) error) error {
	return d.Store.Write(ctx, func(tx nodes.Tx) error { return fn(deafTx{tx}) })
}

// measured are the observations of a metric in the run.
func (w *world) measured(run, metric string) (out []journal.Observation) {
	w.t.Helper()
	w.must(w.store.Read(w.ctx, func(tx nodes.Tx) error {
		all, err := tx.Observations(run)
		out = slices.DeleteFunc(all, func(o journal.Observation) bool { return o.Metric != metric })
		return err
	}))
	return out
}

// An attempt keeps how many of its events were lost: what its runtime dropped and what could not be
// written, also where the result cannot be. Without a count of the runtime there is no row.
func TestTheLostEventsOfAnAttemptAreKept(t *testing.T) {
	three := 3
	for name, c := range map[string]struct {
		lost  *int
		store func(*world) nodes.Store
		want  []float64
	}{
		"nobody counted":               {nil, func(w *world) nodes.Store { return deafJournal{w.store} }, nil},
		"dropped by the runtime":       {&three, func(w *world) nodes.Store { return w.store }, []float64{3}},
		"and not written":              {&three, func(w *world) nodes.Store { return deafJournal{w.store} }, []float64{4}},
		"the result cannot be written": {&three, func(w *world) nodes.Store { return &unwritten{Store: w.store} }, []float64{3}},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				res := &executors.Result{Status: executors.Failed, Failure: executors.Failure{Kind: executors.Timeout}, Lost: c.lost,
					// A check's row is what the store of this test cannot write, once.
					CheckResults: []journal.CheckEnd{{Profile: "go", Check: "tests", State: "incomplete", Availability: journal.NotApplicable, Source: "checks", MethodVersion: "1"}}}
				w.agent.do = func(executors.Request) turn { return turn{result: res} }
				r := w.manual("a")
				stop := w.daemon(c.store(w))
				defer stop()
				settle()
				var got []float64
				// The first attempt's: a run that is tried again has one of each.
				list := w.measured(r.ID, "events.lost")
				for _, o := range list[:min(1, len(list))] {
					got = append(got, *o.Value)
				}
				if !slices.Equal(got, c.want) {
					t.Error(got, w.state(r.ID))
				}
			})
		})
	}
}

// stopsAtClaim asks for a stop as soon as an attempt is claimed, before anything of it is started.
type stopsAtClaim struct {
	nodes.Store
	w     *world
	run   string
	asked atomic.Bool
}

func (s *stopsAtClaim) Write(ctx context.Context, fn func(nodes.Tx) error) error {
	if err := s.Store.Write(ctx, fn); err != nil {
		return err
	}
	if list := s.w.attempts(s.run); len(list) == 1 && s.asked.CompareAndSwap(false, true) {
		s.w.must(s.w.engine(s.Store).Stop(ctx, s.run, list[0].ID, ""))
	}
	return nil
}

// Where no agent was started there is nothing to measure; where one may have been, nothing is said.
func TestAnAttemptWithoutAnAgentSpentNothing(t *testing.T) {
	for name, c := range map[string]struct {
		start   error
		stopped bool
		damage  func(*world)
		want    journal.Availability
	}{
		"the start fails":          {start: fault{executors.Configuration}, want: journal.NotApplicable},
		"nobody knows of a start":  {start: errors.New("broken")},
		"stopped before the start": {stopped: true, want: journal.NotApplicable},
		"the request cannot be built": {want: journal.NotApplicable, damage: func(w *world) {
			w.content.noGet = func([]byte) bool { return true }
		}},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.agent.do = func(executors.Request) turn { return turn{startErr: c.start} }
				r := w.manual("a")
				if c.damage != nil {
					c.damage(w)
				}
				var store nodes.Store = w.store
				if c.stopped {
					store = &stopsAtClaim{Store: w.store, w: w, run: r.ID}
				}
				stop := w.daemon(store)
				defer stop()
				settle()
				if c.stopped && len(w.agent.requests()) != 0 {
					t.Fatal("the stage was started", w.state(r.ID))
				}
				list := w.measured(r.ID, "cost")
				switch {
				case c.want == "" && len(list) != 0:
					t.Error("something was said of the usage", list)
				case c.want != "" && (len(list) == 0 || list[0].Availability != c.want):
					t.Error(list, w.state(r.ID))
				}
			})
		})
	}
}
