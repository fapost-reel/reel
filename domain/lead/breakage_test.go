package lead_test

import (
	"errors"
	"testing"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

func mending(id string) nodes.NewTask {
	return nodes.NewTask{ID: id, Title: "Mend the red check", Goal: "A check is red.", Depth: process.Hotfix}
}

// The run that mends a breakage does not wait for the checkout, which the run it helps may hold: it works in a tree of
// its own from the default branch, and asks and is merged as a run by hand.
func TestABreakageIsMendedBesideARunThatHoldsTheCheckout(t *testing.T) {
	w := newFixWorld(t)
	w.manual("other")
	w.trees.main = errors.New("the checkout is not asked")
	l := w.fixer()
	l.Bases = &bases{commit: freshTip}
	r, err := l.StartBreakage(w.ctx, w.project, mending("mend"), nil)
	w.must(err)
	if r.Mode != nodes.Manual || r.Fix || !r.OwnTree || r.InCheckout() || r.Tree == root || r.Tree == "" {
		t.Errorf("%+v", r)
	}
	if r.BaseCommit != freshTip || r.Class != "" || r.Route.Depth != process.Hotfix {
		t.Errorf("from %s, class %q, depth %q", r.BaseCommit, r.Class, r.Route.Depth)
	}
	if w.queueLen() != 0 {
		t.Error("queued")
	}
	if merges, err := w.engine(w.store).MergesOnYes(w.ctx, r.ID); err != nil || merges {
		t.Errorf("one yes merges: %v %v", merges, err)
	}
}
