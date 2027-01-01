package lead_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/journal"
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
		// again is how often Reel looked again by itself meanwhile, and so how many ends more there are.
		again int
	}{
		"it ends within the limit": {lasts: 5 * time.Minute},
		"it ends past the limit":   {lasts: 35 * time.Minute},
		"the level is lowered":     {lower: true, lasts: 5 * time.Minute},
		// Without stops Reel looks again at what the forge was still merging, and gives it up again.
		"it does not end":           {lasts: 3 * time.Hour, want: "GitLab was still merging it when Reel stopped waiting: look there", again: 1},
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
				if left := w.events(r.ID, lead.PullLeft); c.want != "" && (len(left) != 1+c.again || left[len(left)-1].Reason != c.want || len(w.events(r.ID, lead.PullMerged)) != 0) {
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

// named has each verification leave one criterion to the check "checks" of the pull request.
func (w *world) named() {
	w.accessed()
	doc := "---\nresult: unproven\nchecks: none\nleft_to_ci: 1\njudged: 1\n---\n\n## Checks run by Reel\n\n" +
		"go: tests (go test): left to CI (packages example.com/x/cmd/bar: not judged here)\n\ncheck seen in CI: checks\n\n" +
		"## The agent's report\n\n## Judged\n\n- ci | AC-02 | " + leftOut[0] + " | checks\n"
	w.agent.do = func(req executors.Request) turn {
		if req.Stage == "verify" {
			return turn{result: wrote(artifacts.Verification, doc)}
		}
		return turn{}
	}
}

// Where only a named check proves a criterion, a green CI without it merges nothing and asks nobody, a yes
// given before is no help, and at the limit the pull request is left open.
func TestNothingIsMergedWithoutTheNamedCheck(t *testing.T) {
	const left = "`checks` did not pass on this commit, so AC-02 is not proven"
	for name, c := range map[string]struct {
		// before says that the check is missing from the first look on, after that it goes once the person
		// was asked and said yes.
		before, after bool
		// mode is Free where nobody is asked.
		mode nodes.Switch
	}{"never there": {before: true, mode: nodes.Free}, "never there, with stops": {before: true, mode: nodes.Stops},
		"gone after the yes": {after: true, mode: nodes.Stops}, "there": {mode: nodes.Stops},
		"there, without stops": {mode: nodes.Free}} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.named()
				w.reach(reach.Merge)
				w.outbox.state.Passed = 1
				if c.before {
					w.outbox.state.Missing = []string{"checks"}
				}
				r := w.auto("a", c.mode)
				stop := w.daemon(w.store)
				defer stop()
				settle()
				if !c.before && c.mode == nodes.Stops {
					w.asks(r.ID)
					if c.after {
						w.outbox.set(func(o *outbox) { o.state.Missing = []string{"checks"} })
					}
					w.allow(r.ID)
				}
				for range 6 {
					settle()
				}
				if !slices.Equal(w.outbox.required, []string{"checks"}) {
					t.Errorf("asked about %v", w.outbox.required)
				}
				if !c.before && !c.after {
					if len(w.outbox.merged) != 1 {
						t.Errorf("merged %v, %v", w.outbox.merged, w.events(r.ID, "pull."))
					}
					return
				}
				got := w.events(r.ID, lead.PullLeft)
				if len(w.outbox.merged) != 0 || len(got) != 1 || got[0].Reason != left {
					t.Errorf("merged %v, %+v", w.outbox.merged, w.events(r.ID, "pull."))
				}
				if c.before && len(w.events(r.ID, nodes.PullReady)) != 0 {
					t.Errorf("asked: %v", w.events(r.ID, "pull."))
				}
			})
		})
	}
}

// What a forge refuses is refused without stops too, and nothing is recorded of a merge that is not made.
func TestWithoutStopsTheForgeStillRefuses(t *testing.T) {
	for want, state := range map[string]forge.State{
		"a check failed": {Head: sent, Failed: 1, Passed: 1},
		"no check ran":   {Head: sent},
		"the branch holds another commit than the one that was verified": {Head: head, Passed: 1},
	} {
		t.Run(want, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.accessed()
				w.reports(leftLines)
				w.outbox.state = state
				r := w.auto("a", nodes.Free)
				stop := w.daemon(w.store)
				defer stop()
				settle()
				w.left(r.ID, want)
				if said := w.events(r.ID, "merge.unchecked"); len(said) != 0 {
					t.Errorf("%+v", said)
				}
			})
		})
	}
}

// recordless is a store that fails a write that records an event the test names.
type recordless struct {
	nodes.Store
	no func(journal.Event) bool
}

func (s recordless) Write(ctx context.Context, fn func(nodes.Tx) error) error {
	return s.Store.Write(ctx, func(tx nodes.Tx) error { return fn(recordlessTx{tx, s.no}) })
}

type recordlessTx struct {
	nodes.Tx
	no func(journal.Event) bool
}

func (t recordlessTx) AppendEvent(e journal.Event) error {
	if t.no(e) {
		return errors.New("disk full")
	}
	return t.Tx.AppendEvent(e)
}

// Nothing is merged whose record could not be written, and a later look writes it and merges.
func TestNothingIsMergedWithoutItsRecord(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.accessed()
		w.reports(leftLines)
		w.outbox.state.Passed = 1
		r := w.auto("a", nodes.Free)
		stop := w.daemon(recordless{w.store, func(e journal.Event) bool { return e.Type == "merge.unchecked" }})
		settle()
		stop()
		if len(w.outbox.merged) != 0 || len(w.events(r.ID, lead.PullMerged))+len(w.events(r.ID, lead.PullLeft)) != 0 {
			t.Fatalf("%v, merged %v", w.events(r.ID, "pull."), w.outbox.merged)
		}
		stop = w.daemon(w.store)
		defer stop()
		settle()
		w.mergedWithRecord(r.ID, sent)
	})
}

// A merge that did not answer is asked for again at a later look, with the record that is there.
func TestOneCommitHasOneRecord(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.accessed()
		w.reports(leftLines)
		w.outbox.state.Passed = 1
		w.outbox.mergeErrs = []error{forge.ErrUnknown}
		r := w.auto("a", nodes.Free)
		stop := w.daemon(w.store)
		defer stop()
		settle()
		if n := len(w.events(r.ID, "merge.unchecked")); len(w.outbox.merged) != 2 || n != 1 {
			t.Errorf("%d records for merges %v", n, w.outbox.merged)
		}
	})
}

// during runs look at each question about how a pull request stands, with its number.
type during struct {
	*outbox
	look  func(n int)
	asked int
}

func (d *during) State(ctx context.Context, root, account string, pull artifacts.PullRequestContent, required []string) (forge.State, error) {
	d.asked++
	d.look(d.asked)
	return d.outbox.State(ctx, root, account, pull, required)
}

// A wait that a person ended while the forge was asked is over: nothing is merged, checked here or not.
func TestAPullRequestLeftOpenDuringALookIsNotMerged(t *testing.T) {
	for name, unchecked := range map[string]bool{"all checked": false, "left to CI": true} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				if unchecked {
					w.accessed()
					w.reports(leftLines)
				}
				w.outbox.state.Passed = 1
				r := w.auto("a", nodes.Free)
				l := w.leader(w.store)
				l.Outbox = &during{outbox: w.outbox, look: func(n int) {
					// The second green look is the one that merges.
					if n == 2 {
						w.must(w.engine(w.store).Pull(w.ctx, r.ID, false, nodes.LeftChosen))
					}
				}}
				stop := run(w, l)
				defer stop()
				settle()
				w.left(r.ID, nodes.LeftChosen)
			})
		})
	}
}

// A question of the old rule that would not be asked now is taken back, and the wait begins anew: a branch
// that fell behind meanwhile is brought up to date and not left for being late.
func TestAQuestionNobodyWouldAskNowIsTakenBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.reach(reach.Merge)
		w.accessed()
		w.reports(leftLines)
		w.outbox.state.Pending = 1
		r := w.auto("a", nodes.Free)
		stop := w.daemon(w.store)
		settle()
		stop()
		w.must(w.engine(w.store).AskMerge(w.ctx, r.ID, sent))
		time.Sleep(2 * time.Hour)
		w.outbox.set(func(o *outbox) { o.state.Pending, o.state.Passed, o.state.Behind = 0, 1, true })
		stop = w.daemon(w.store)
		defer stop()
		now := joined(sent, tip, "")
		w.until("updated", pushed(now))
		w.green()
		settle()
		if n := len(w.events(r.ID, "pull.unasked")); n != 1 || len(w.events(r.ID, lead.PullMerged)) != 1 || len(w.events(r.ID, lead.PullLeft)) != 0 {
			t.Fatalf("%d taken back: %v", n, w.events(r.ID, "pull."))
		}
	})
}
