package lead_test

import (
	"errors"
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

// The reasons a person reads name the forge of the project's origin, and what it calls a pull request.
func TestAReasonNamesTheForgeOfTheProject(t *testing.T) {
	refused := fmt.Errorf("%w: a rule of the branch", forge.ErrRefused)
	notYet := fmt.Errorf("%w: Reel does not merge on GitLab yet", forge.ErrRefused)
	for name, c := range map[string]struct {
		change func(*outbox)
		after  time.Duration
		want   string
	}{
		// A forge that will not say how one stands, and never will, ends the wait at once.
		"does not merge": {change: func(o *outbox) { o.stateErr = notYet }, want: "Reel does not merge on GitLab yet"},
		"closed":         {change: func(o *outbox) { o.state.Closed = true }, want: "the merge request was closed"},
		"draft":          {change: func(o *outbox) { o.state.Draft = true }, want: "the merge request is a draft"},
		"never answers": {change: func(o *outbox) { o.stateErr = errors.New("no network") }, after: 30 * time.Minute,
			want: "GitLab could not be asked"},
		"refused": {change: func(o *outbox) {
			o.state.Passed = 1
			o.mergeErrs = []error{refused}
		}, want: "GitLab refused to merge it: "},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.reach(reach.Merge)
				w.outbox.set(func(o *outbox) {
					o.words = forge.Words{Service: "GitLab", Request: "merge request"}
					c.change(o)
				})
				r := w.auto("a", nodes.Free)
				stop := w.daemon(w.store)
				defer stop()
				time.Sleep(c.after + time.Minute)
				synctest.Wait()
				events := w.events(r.ID, lead.PullLeft)
				if len(events) != 1 || len(events[0].Reason) < len(c.want) || events[0].Reason[:len(c.want)] != c.want {
					t.Fatalf("%+v %s", events, w.state(r.ID))
				}
			})
		})
	}
}
