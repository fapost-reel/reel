package acts_test

import (
	"context"
	"errors"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/domain/nodes"
)

// Another press may have named a task since the form was sent: then none is made in the checkout either.
func TestARefusalThatCameSinceMakesNoTask(t *testing.T) {
	f := newFixture(t)
	refuse := func(context.Context) error { return nodes.ErrRefused }
	_, err := f.acts.StartNew(f.ctx, f.project, nodes.NewTask{ID: "b"}, acts.Way{How: acts.Checkout}, refuse, func(context.Context) { t.Error("made") })
	if !errors.Is(err, nodes.ErrRefused) {
		t.Error(err)
	}
}

// On the real records and Jig's real files: a task that had a run is the autopilot's to take once it is queued
// again, and not while Reel leads the pull request of that run.
func TestQueuedAgainATaskIsTheAutopilots(t *testing.T) {
	f := newFixture(t)
	f.file(f.ctx, "a")
	run, err := f.acts.Start(f.ctx, f.project, "a", acts.Way{})
	f.must(err)
	f.must(f.engine.Cancel(f.ctx, run.ID, ""))
	f.must(f.acts.ChangeQueue(f.ctx, f.project, nodes.QueueChange{Op: "remove", Ref: "task:a"}))
	f.must(f.acts.QueueAgain(f.ctx, f.project, "a"))
	f.must(f.acts.QueueAgain(f.ctx, f.project, "a"))
	given := 0
	for _, e := range f.events() {
		if e.Type == "decision.return" {
			given++
		}
	}
	q, err := f.engine.Queue(f.ctx, f.project)
	if err != nil || len(q.Items) != 1 || q.Items[0].Hold != "" || given != 1 {
		t.Errorf("%+v %v, given back %d times", q.Items, err, given)
	}
	if err := f.acts.QueueAgain(f.agent, f.project, "a"); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("an agent: %v", err)
	}
	f.sent("b", "https://forge.test/1")
	if err := f.acts.QueueAgain(f.ctx, f.project, "b"); !errors.Is(err, nodes.ErrRefused) || len(f.runs("b")) != 1 {
		t.Errorf("beside a pull request that waits: %v", err)
	}
}
