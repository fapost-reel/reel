package lead_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
)

// pausing asks for a pause of the run while the named stage works.
func (w *world) pausing(stage string) {
	w.agent.started = func(req executors.Request) {
		if req.Stage == stage {
			w.must(w.engine(w.store).Pause(w.ctx, req.Run.ID, ""))
		}
	}
}

// The stage under way is finished and no further one is started until a resume.
func TestAPauseStartsNoFurtherStage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.unasked()
		w.pausing("implement")
		r := w.manual("a")
		stop := w.daemon(w.store)
		defer stop()
		settle()
		if got := w.run(r.ID); got.Need != nodes.NeedPaused || !slices.Equal(w.agent.stages(), whole[:2]) {
			t.Fatal(w.state(r.ID))
		}
		w.must(w.engine(w.store).Resume(w.ctx, r.ID, ""))
		settle()
		if w.run(r.ID).Status != nodes.RunCompleted || !slices.Equal(w.agent.stages(), whole) {
			t.Fatal(w.state(r.ID))
		}
	})
}

// A pause right before the sending is a pause, and not a question whether to send.
func TestAPauseRightBeforeShip(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.pausing("consolidate")
		r := w.manual("a")
		stop := w.daemon(w.store)
		defer stop()
		settle()
		if got := w.run(r.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedPaused || len(w.shipped()) != 0 {
			t.Fatal(w.state(r.ID))
		}
		w.must(w.engine(w.store).Resume(w.ctx, r.ID, ""))
		settle()
		if got := w.run(r.ID); got.Need != nodes.NeedSend || len(w.shipped()) != 0 {
			t.Fatal(w.state(r.ID))
		}
	})
}

// The checkout of a manual run has to stand where the run began, or what the person committed there
// since would be sent as the run's change.
func TestAManualRunGoesOnFromItsOwnCommitOnly(t *testing.T) {
	w := newWorld(t)
	r := w.manual("a")
	l := w.leader(w.store)
	w.must(l.Stands(w.ctx, r.ID))
	l.Head = func(context.Context, string) (string, error) { return strings.Repeat("9", 40), nil }
	err := l.Stands(w.ctx, r.ID)
	if !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "9999999") || !strings.Contains(err.Error(), head[:7]) {
		t.Errorf("%v", err)
	}
	// A run in a tree of its own has nothing to do with the checkout.
	auto := w.auto("b", nodes.Stops)
	w.must(l.Stands(w.ctx, auto.ID))
}
