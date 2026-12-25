package lead_test

import (
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

// The answer to a merge is lost, and the forge is still merging when it is asked again: that is
// neither merged nor left open, whatever the limit and the level say meanwhile.
func TestAForgeThatIsStillMerging(t *testing.T) {
	still := fmt.Errorf("gitlab: it is locked: %w", forge.ErrMerging)
	for name, c := range map[string]struct {
		lower, held bool
		// lasts is how long the forge merges; the wait's limit is 30 minutes.
		lasts time.Duration
		want  string
	}{
		"it ends within the limit":  {lasts: 5 * time.Minute},
		"it ends past the limit":    {lasts: 35 * time.Minute},
		"the level is lowered":      {lower: true, lasts: 5 * time.Minute},
		"it does not end":           {lasts: 3 * time.Hour, want: "GitLab was still merging it when Reel stopped waiting: look there"},
		"it is held":                {held: true, lasts: 35 * time.Minute},
		"it is held and lowered":    {held: true, lower: true, lasts: 5 * time.Minute},
		"held, it does not end":     {held: true, lower: true, lasts: 3 * time.Hour, want: "GitLab was still merging it when Reel stopped waiting: look there"},
		"it does not end and lower": {lower: true, lasts: 3 * time.Hour, want: "GitLab was still merging it when Reel stopped waiting: look there"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.reach(reach.Merge)
				w.outbox.set(func(o *outbox) {
					o.words = forge.Words{Service: "GitLab", Request: "merge request"}
					green(o)
					o.mergeErrs = []error{forge.ErrUnknown}
				})
				r := w.auto("a", nodes.Free)
				stop := w.daemon(w.store)
				defer stop()
				asked := func() (n int) {
					w.outbox.set(func(o *outbox) { n = len(o.merged) })
					return n
				}
				for range 600 {
					if asked() > 0 {
						break
					}
					time.Sleep(time.Second)
					synctest.Wait()
				}
				w.outbox.set(func(o *outbox) { o.stateErr = still })
				if c.held {
					w.must(w.engine(w.store).HoldMerge(w.ctx, r.ID, ""))
				}
				if c.lower {
					w.reach(reach.PullRequest)
				}
				time.Sleep(c.lasts)
				synctest.Wait()
				if left := w.events(r.ID, lead.PullLeft); c.want != "" && (len(left) != 1 || left[0].Reason != c.want || len(w.events(r.ID, lead.PullMerged)) != 0) {
					t.Errorf("before it ends: %+v", w.events(r.ID, "pull."))
				}
				w.outbox.set(func(o *outbox) { o.stateErr, o.state.Merged = nil, true })
				// One that was given up is watched, and found merged a little later.
				time.Sleep(6 * time.Minute)
				synctest.Wait()
				if left := w.events(r.ID, lead.PullLeft); len(w.events(r.ID, lead.PullMerged)) != 1 || c.want == "" && len(left) != 0 {
					t.Errorf("%+v", w.events(r.ID, "pull."))
				}
				if n := asked(); n != 1 {
					t.Errorf("asked to merge %d times", n)
				}
			})
		})
	}
}

// What a person reads of a merge they held names the forge of the project.
func TestAHeldMergeNamesTheForge(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		r := w.sentAndPending()
		w.must(w.engine(w.store).HoldMerge(w.ctx, r.ID, ""))
		w.outbox.set(func(o *outbox) {
			o.words = forge.Words{Service: "GitLab", Request: "merge request"}
			o.stateErr = fault{executors.Network}
		})
		w.reach(reach.PullRequest)
		stop := w.daemon(w.store)
		defer stop()
		settle()
		left := w.events(r.ID, lead.PullLeft)
		if len(left) != 1 || !strings.HasSuffix(left[0].Reason, "and GitLab could not be asked") {
			t.Fatalf("%+v", w.events(r.ID, "pull."))
		}
	})
}
