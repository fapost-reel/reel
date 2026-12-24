package lead_test

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
)

// A turn of the merging loop closes the task of a run it merged, and one merged before the daemon
// started, which no longer waits to be merged.
func TestAMergedTaskIsClosed(t *testing.T) {
	t.Parallel()
	for name, mergedBefore := range map[string]bool{"merged by this turn": false, "merged before a restart": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				route := w.source.Proc.Routes[process.T1]
				route.Stages[2].Checks = true
				w.source.Proc.Routes[process.T1] = route
				w.reach(reach.Merge)
				// Pending checks: nothing is merged by the daemon.
				w.outbox.set(func(o *outbox) { o.state.Pending = 1 })
				r := w.auto("a", nodes.Free)
				stop := w.daemon(w.store)
				time.Sleep(time.Minute)
				synctest.Wait()
				if mergedBefore {
					stop()
					w.must(w.engine(w.store).Pull(w.ctx, r.ID, true, ""))
					stop = w.daemon(w.store)
				} else {
					w.outbox.set(func(o *outbox) { o.state.Pending, o.state.Passed = 0, 2 })
				}
				settle()
				stop()
				files, err := w.tasks.Read(root, "a")
				w.must(err)
				if files.Status != "consolidated" || len(w.events(r.ID, nodes.TaskClosed)) != 1 {
					t.Fatalf("%s, %s", files.Status, w.state(r.ID))
				}
			})
		})
	}
}
