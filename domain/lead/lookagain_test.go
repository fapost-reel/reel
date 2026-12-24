package lead_test

import (
	"fmt"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

// again is the person's "Check again" at the newest end of the wait.
func (w *world) again(run string) {
	w.t.Helper()
	left := w.events(run, lead.PullLeft)
	if len(left) == 0 {
		w.t.Fatalf("not left: %v", w.events(run, "pull."))
	}
	w.must(w.engine(w.store).CheckAgain(w.ctx, run, left[len(left)-1].Seq))
}

// A pull request that was left open long ago is looked at again, by the same rules and with the
// whole limit before it.
func TestALeftPullRequestIsLookedAtAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.outbox.state.Failed = 1
		r := w.auto("a", nodes.Free)
		stop := w.daemon(w.store)
		defer stop()
		settle()
		w.left(r.ID, "a check failed")
		time.Sleep(3 * time.Hour)

		// It is waited for again, for as long as after ship, and may end so again.
		w.outbox.set(func(o *outbox) { o.state.Failed, o.state.Pending = 0, 1 })
		w.again(r.ID)
		time.Sleep(29 * time.Minute)
		synctest.Wait()
		if got := w.events(r.ID, lead.PullLeft); len(got) != 1 {
			t.Fatalf("given up before the limit: %v", got)
		}
		time.Sleep(3 * time.Minute)
		synctest.Wait()
		if got := w.events(r.ID, lead.PullLeft); len(got) != 2 || got[1].Reason != "it could not be merged within 30 minutes" {
			t.Fatalf("the second end: %v", got)
		}

		w.again(r.ID)
		w.green()
		settle()
		if !slices.Equal(w.outbox.merged, []string{sent}) || len(w.events(r.ID, lead.PullMerged)) != 1 {
			t.Errorf("merged %v, %v", w.outbox.merged, w.events(r.ID, "pull."))
		}
	})
}

// Neither a yes nor a no from before the press answers the question after it.
func TestAPersonIsAskedAnewAfterCheckAgain(t *testing.T) {
	for name, allow := range map[string]bool{"after a yes": true, "after a no": false} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.outbox.state.Passed = 1
				r := w.manual("a")
				w.must(w.engine(w.store).SetReach(w.ctx, w.project, reach.Merge))
				stop := w.daemon(w.store)
				defer stop()
				settle()
				w.send(r.ID, digest)
				settle()
				w.asks(r.ID)
				if allow {
					w.outbox.set(func(o *outbox) { o.state.Failed = 1 })
					w.allow(r.ID)
					settle()
				} else {
					w.must(w.engine(w.store).LeaveOpen(w.ctx, r.ID, sent))
				}
				w.outbox.set(func(o *outbox) { o.state.Failed = 0 })
				w.again(r.ID)
				settle()
				if ready := w.events(r.ID, nodes.PullReady); len(ready) != 2 || len(w.outbox.merged) != 0 {
					t.Fatalf("not asked anew: %v, merged %v", w.events(r.ID, "pull."), w.outbox.merged)
				}
				w.allow(r.ID)
				settle()
				if !slices.Equal(w.outbox.merged, []string{sent}) || len(w.events(r.ID, lead.PullMerged)) != 1 {
					t.Errorf("merged %v, %v", w.outbox.merged, w.events(r.ID, "pull."))
				}
			})
		})
	}
}

// The commit Reel made for the branch is known after the press, and the branch may be brought up to
// date as often again.
func TestAnUpdatedBranchIsLookedAtAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w, r, stop := behindRun(t, nil)
		defer stop()
		w.until("updated", pushed(updated))
		w.outbox.set(func(o *outbox) { o.state.Failed = 1 })
		settle()
		w.left(r.ID, "a check failed")
		commit := updated
		w.again(r.ID)
		for _, base := range []string{"1", "2", "3"} {
			tip := ""
			for range 40 {
				tip += base
			}
			w.outbox.set(func(o *outbox) { o.tip, o.state.Failed, o.state.Pending, o.state.Behind = tip, 0, 1, true })
			commit = joined(commit, tip, "")
			w.until("updated", pushed(commit))
		}
		w.green()
		settle()
		if !slices.Equal(w.outbox.merged, []string{commit}) || len(w.events(r.ID, nodes.PullUpdated)) != 4 {
			t.Errorf("merged %v, %v", w.outbox.merged, w.events(r.ID, "pull."))
		}
	})
}

// A push of somebody else is still not Reel's to merge.
func TestAnotherCommitIsLeftAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.outbox.state.Failed = 1
		r := w.auto("a", nodes.Free)
		stop := w.daemon(w.store)
		defer stop()
		settle()
		w.outbox.set(func(o *outbox) { o.state.Head, o.state.Failed, o.state.Passed = head, 0, 1 })
		w.again(r.ID)
		settle()
		if got := w.events(r.ID, lead.PullLeft); len(got) != 2 || got[1].Reason != "the branch holds another commit than the one that was verified" || len(w.outbox.merged) != 0 {
			t.Errorf("%v, merged %v", w.events(r.ID, "pull."), w.outbox.merged)
		}
	})
}

// The looks before the press count for nothing, also when it came before the leader's next turn.
func TestThePressForgetsTheLooksBefore(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.outbox.state.Passed = 1
		w.outbox.mergeErrs = []error{fmt.Errorf("%w: a check failed", forge.ErrRefused)}
		r := w.auto("a", nodes.Free)
		stop := w.daemon(w.store)
		defer stop()
		w.until("asked to merge", func(o *outbox) bool { return len(o.merged) == 1 })
		w.again(r.ID)
		looks := w.outbox.looked()
		w.until("merged", func(o *outbox) bool { return len(o.merged) == 2 })
		if got := w.outbox.looked() - looks; got < 2 {
			t.Errorf("merged after %d look", got)
		}
	})
}

// A forge that says now behind and now blocked does not hold the wait past its limit.
func TestAFlippingAnswerEndsAtTheLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		for i := range 1000 {
			w.outbox.states = append(w.outbox.states, forge.State{Head: sent, Passed: 1, Behind: i%2 == 0, Blocked: i%2 == 1})
		}
		r := w.auto("a", nodes.Free)
		stop := w.daemon(w.store)
		defer stop()
		time.Sleep(40 * time.Minute)
		synctest.Wait()
		if got := w.events(r.ID, lead.PullLeft); len(got) != 1 || len(w.outbox.merged) != 0 {
			t.Errorf("%v, merged %v", w.events(r.ID, "pull."), w.outbox.merged)
		}
	})
}
