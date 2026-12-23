package lead_test

import (
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
)

// The request is in the database before the process hears of it, and what was spent is kept.
func TestCancelIsRecordedFirst(t *testing.T) {
	for _, stage := range []string{"implement", "ship"} {
		t.Run(stage, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.unasked()
				w.trees.changes = []string{"a.go"}
				w.agent.do = func(req executors.Request) turn { return turn{hold: req.Stage == stage} }
				recorded := false
				var asked time.Time
				w.agent.cancelled = func(req executors.Request) {
					asked = time.Now()
					var err error
					recorded, err = w.engine(w.store).CancelRequested(w.ctx, req.Run.ID)
					w.must(err)
				}
				r := w.manual("a")
				stop := w.daemon(w.store)
				defer stop()
				settle()
				began := time.Now()
				w.must(w.engine(w.store).Cancel(w.ctx, r.ID, "enough"))
				settle()
				if !recorded || asked.Sub(began) > 250*time.Millisecond {
					t.Fatalf("recorded %v, asked after %s", recorded, asked.Sub(began))
				}
				got := w.statuses(r.ID)
				if w.run(r.ID).Status != nodes.RunCancelled || got[len(got)-1] != nodes.AttemptCancelled {
					t.Fatal(w.state(r.ID))
				}
				var spent int
				w.read(func(tx nodes.Tx) error {
					seen, err := tx.Observations(r.ID)
					spent = len(seen)
					return err
				})
				if spent != len(got) {
					t.Errorf("%d measurements of %d attempts", spent, len(got))
				}
				// What the run left in the checkout stays and is named.
				left := w.events(r.ID, "checkout.left")
				if len(left) != 1 || !strings.Contains(left[0].Reason, "a.go") || len(w.trees.restored) != 0 {
					t.Errorf("%+v, restored %v", left, w.trees.restored)
				}
				if !slices.Equal(w.agent.stages()[len(got)-1:], []string{stage}) {
					t.Errorf("started %v", w.agent.stages())
				}
			})
		})
	}
}
