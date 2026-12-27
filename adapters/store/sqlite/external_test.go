package sqlite

import (
	"reflect"
	"testing"

	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

// outsideSource gives the route of T1 a stage after ship.
func outsideSource() *processtest.Source {
	source, route := processtest.New(), processtest.Shipping(process.T1)
	route.External = []external.Stage{{Name: "team-review", Signal: external.Person}}
	source.Proc.Routes[process.T1] = route
	return source
}

// What was read of the reviews, that it could not be read and the end of the stage are as they were after
// the daemon starts again.
func TestReadingsOfReviewsOutliveTheDaemon(t *testing.T) {
	f := newFixture(t)
	source := func() *processtest.Source {
		s := outsideSource()
		route := s.Proc.Routes[process.T1]
		route.External = []external.Stage{{Name: "team-review", Signal: external.Approved}}
		s.Proc.Routes[process.T1] = route
		return s
	}
	f.engine.Source = source()
	run := f.manual("a")
	for _, stage := range run.Route.Stages {
		f.must(f.engine.Finish(f.ctx, f.claim(run.ID).ID, output(stage.Output)))
	}
	approved := f.waits(run.ID)[0].Began
	f.must(f.engine.RecordReviews(f.ctx, run.ID, forge.Reviews{Author: "author", Approved: approved, Asked: []forge.Reviewer{{Name: "b", Kind: forge.ReviewerBot}}}))
	f.must(f.engine.ReviewsUnread(f.ctx, run.ID, "no account", true))
	standing := func() (s nodes.ReviewsStanding) {
		f.read(func(tx nodes.Tx) (err error) { s, err = nodes.ReviewsOf(tx, run.ID); return err })
		return s
	}
	before, waits := standing(), f.waits(run.ID)
	if before.Digest == "" || before.Unread != "no account" || waits[0].Open() || !waits[0].Ended.Equal(approved) {
		t.Fatalf("%+v %+v", before, waits)
	}
	f.must(f.store.Close())
	f.store, f.engine = engineOn(t, f.dir)
	f.engine.Source = source()
	f.must(f.engine.Recover(f.ctx, nil))
	if after := standing(); !reflect.DeepEqual(after, before) || !reflect.DeepEqual(f.waits(run.ID), waits) {
		t.Errorf("after a restart: %+v, before: %+v", after, before)
	}
	if got, err := f.engine.Reviews(f.ctx, before.Digest); err != nil || got.Author != "author" || len(got.Asked) != 1 || !got.Approved.Equal(approved) {
		t.Errorf("%+v %v", got, err)
	}
}

func (f *fixture) waits(run string) (list []external.Wait) {
	f.Helper()
	f.read(func(tx nodes.Tx) error {
		r, err := tx.Run(run)
		if err != nil {
			return err
		}
		list, err = nodes.WaitsOf(tx, r)
		return err
	})
	return list
}

// A wait outside is as it was after the daemon starts again, and holds neither its task nor its tree:
// the next run of the same task, in the same checkout, begins beside it.
func TestAWaitOutsideOutlivesTheDaemonAndHoldsNothing(t *testing.T) {
	f := newFixture(t)
	f.engine.Source = outsideSource()
	run := f.manual("a")
	for _, stage := range run.Route.Stages {
		f.must(f.engine.Finish(f.ctx, f.claim(run.ID).ID, output(stage.Output)))
	}
	before := f.waits(run.ID)
	if len(before) != 1 || !before[0].Open() {
		t.Fatalf("%+v", before)
	}

	f.must(f.store.Close())
	f.store, f.engine = engineOn(t, f.dir)
	f.engine.Source = outsideSource()
	f.must(f.engine.Recover(f.ctx, nil))
	if after := f.waits(run.ID); !reflect.DeepEqual(after, before) {
		t.Errorf("after a restart: %+v, before: %+v", after, before)
	}

	next := f.manual("a")
	if next.Tree != run.Tree {
		t.Fatalf("the second run is in %s, the first was in %s", next.Tree, run.Tree)
	}
	if w := f.waits(next.ID); w[0].Seq != 0 {
		t.Errorf("the new run waits already: %+v", w)
	}
	f.must(f.engine.EndExternal(f.ctx, run.ID, before[0].Seq))
	if w := f.waits(run.ID); w[0].Open() {
		t.Errorf("not ended: %+v", w)
	}
}
