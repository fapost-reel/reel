package nodes_test

import (
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
)

// outside gives the route of T1 two stages after ship.
func (h *harness) outside() {
	h.shipping()
	route := h.source.Proc.Routes[process.T1]
	route.External = []external.Stage{{Name: "team-review", Signal: external.Person}, {Name: "qa", Signal: external.Person}}
	h.source.Proc.Routes[process.T1] = route
}

func (h *harness) waits(run string) (list []external.Wait) {
	h.Helper()
	r := h.run(run)
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { list, err = nodes.WaitsOf(tx, r); return err }))
	return list
}

// beyond is the external stages of a run in words.
func (h *harness) beyond(run string) string {
	h.Helper()
	var out []string
	for _, w := range h.waits(run) {
		word := "not begun"
		if w.Open() {
			word = "waits"
		} else if w.Seq != 0 {
			word = "ended"
		}
		out = append(out, w.Name+" "+word)
	}
	return strings.Join(out, ", ")
}

const (
	noneBegan   = "team-review not begun, qa not begun"
	firstWaits  = "team-review waits, qa not begun"
	secondWaits = "team-review ended, qa waits"
	bothEnded   = "team-review ended, qa ended"
)

// atShip takes a run to its stage ship, which nothing has begun yet.
func (h *harness) atShip(run string) {
	h.Helper()
	for _, kind := range []artifacts.Kind{artifacts.Specification, artifacts.Change, artifacts.Verification, artifacts.Knowledge} {
		h.end(run, output(kind))
	}
	if h.node(run).Stage != process.Ship {
		h.Fatalf("at %s", h.node(run).Stage)
	}
}

// The first stage begins with the end of a run that opened a pull request, and with no other end.
func TestAnExternalStageBeginsWithThePullRequest(t *testing.T) {
	onlyBranch, err := artifacts.EncodePullRequest(artifacts.PullRequestContent{Branch: "b", Commit: strings.Repeat("0", 40)})
	if err != nil {
		t.Fatal(err)
	}
	branch := executors.Result{Status: executors.Completed, Kind: artifacts.PullRequest, Artifact: onlyBranch}
	opened, unknown := output(artifacts.PullRequest), executors.Result{Status: executors.Undetermined}
	for name, c := range map[string]struct {
		ship func(h *harness, run string)
		want nodes.RunStatus
		// standing is what the stages are at the end.
		standing string
	}{
		"opened":        {func(h *harness, run string) { h.end(run, opened) }, nodes.RunCompleted, firstWaits},
		"only a branch": {func(h *harness, run string) { h.end(run, branch) }, nodes.RunCompleted, noneBegan},
		"cancelled while it was opened": {func(h *harness, run string) {
			a := h.claim(run)
			h.must(h.engine.Cancel(h.ctx, run, "no"))
			h.must(h.engine.Finish(h.ctx, a.ID, opened))
		}, nodes.RunCancelled, noneBegan},
		"paused while it was opened": {func(h *harness, run string) {
			a := h.claim(run)
			h.must(h.engine.Pause(h.ctx, run, ""))
			h.must(h.engine.Finish(h.ctx, a.ID, opened))
		}, nodes.RunCompleted, firstWaits},
		"unknown": {func(h *harness, run string) { h.end(run, unknown) }, nodes.RunWaiting, noneBegan},
		"unknown and repeated": {func(h *harness, run string) {
			h.end(run, unknown)
			h.must(h.engine.Repeat(h.ctx, run))
			h.end(run, opened)
		}, nodes.RunCompleted, firstWaits},
		"unknown and closed": {func(h *harness, run string) {
			h.end(run, unknown)
			h.must(h.engine.Cancel(h.ctx, run, ""))
		}, nodes.RunCancelled, noneBegan},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, nodes.Off)
			h.outside()
			h.source.Proc.Routes[process.T1].Stages[4].MaxAttempts = 3
			h.must(h.engine.SetReach(h.ctx, h.project, reach.Merge))
			r := h.manual("a")
			h.atShip(r.ID)
			c.ship(h, r.ID)
			if got := h.run(r.ID); got.Status != c.want || h.beyond(r.ID) != c.standing {
				t.Errorf("the run is %s (%s); %s, want %s; %s", got.Status, got.Need, h.beyond(r.ID), c.want, c.standing)
			}
		})
	}
}

// One press ends one stage and begins the next. A second press, or one of an old page, ends nothing.
func TestOnePressEndsOneStage(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.outside()
	r := h.manual("a")
	if err := h.engine.EndExternal(h.ctx, r.ID, 0); !refused(err) {
		t.Errorf("before anything began: %v", err)
	}
	h.follow(r.ID)
	before := h.run(r.ID)
	first := h.waits(r.ID)[0].Seq
	if err := h.engine.EndExternal(h.ctx, r.ID, first-1); !refused(err) || h.beyond(r.ID) != firstWaits {
		t.Errorf("an event that is no wait: %v, %s", err, h.beyond(r.ID))
	}
	h.must(h.engine.EndExternal(h.ctx, r.ID, first))
	if got := h.beyond(r.ID); got != secondWaits {
		t.Fatalf("after the first press: %s", got)
	}
	if err := h.engine.EndExternal(h.ctx, r.ID, first); !refused(err) || h.beyond(r.ID) != secondWaits {
		t.Errorf("the second press: %v, %s", err, h.beyond(r.ID))
	}
	h.must(h.engine.EndExternal(h.ctx, r.ID, h.waits(r.ID)[1].Seq))
	if got := h.beyond(r.ID); got != bothEnded {
		t.Errorf("after both: %s", got)
	}
	if after := h.run(r.ID); after.Status != nodes.RunCompleted || after.Status != before.Status || after.Reason != before.Reason {
		t.Errorf("the run is %s %q, it was %s %q", after.Status, after.Reason, before.Status, before.Reason)
	}
}

// What happens to the pull request, or to the task, does not say that the work outside is over.
func TestAMergeEndsNoExternalStage(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.outside()
	h.must(h.engine.SetReach(h.ctx, h.project, reach.Merge))
	r := h.manual("a")
	h.follow(r.ID)
	h.must(h.engine.Landed(h.ctx, r.ID, h.engine.Now()))
	if got := h.beyond(r.ID); got != firstWaits {
		t.Errorf("after the merge: %s", got)
	}
}

// A run that waits outside is over for the autopilot: as many tasks as before go on beside it.
func TestAWaitOutsideTakesNoPlace(t *testing.T) {
	h := newHarness(t, nodes.Free)
	h.outside()
	// A merge that is waited for keeps a place, and is not what is asked here.
	h.must(h.engine.SetReach(h.ctx, h.project, reach.PullRequest))
	for _, id := range []string{"a", "b", "c"} {
		r := h.auto(id)
		h.follow(r.ID)
		if got := h.beyond(r.ID); got != firstWaits {
			t.Fatalf("%s: %s", id, got)
		}
	}
	for i := range limit {
		h.auto("beside-" + string(rune('a'+i)))
	}
}

// The time outside is neither work nor a wait for a person.
func TestTheTimeOutsideIsApart(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.outside()
	now := h.engine.Now()
	h.engine.Now = func() time.Time { return now }
	r := h.manual("a")
	h.atShip(r.ID)
	a := h.claim(r.ID)
	now = now.Add(5 * time.Minute)
	h.must(h.engine.Finish(h.ctx, a.ID, output(artifacts.PullRequest)))
	now = now.Add(48 * time.Hour)
	h.must(h.engine.EndExternal(h.ctx, r.ID, h.waits(r.ID)[0].Seq))
	now = now.Add(3 * time.Hour)

	var events []journal.Event
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) {
		events, err = tx.RunEvents(nodes.EventFilter{Run: r.ID})
		return err
	}))
	if got := nodes.TimesOf(events, now); got.Work != 5*time.Minute || got.Waiting != 0 || len(got.Spans) != 5 {
		t.Errorf("work %s, waiting %s, %d spans", got.Work, got.Waiting, len(got.Spans))
	}
	if w := h.waits(r.ID); w[0].Lasted(now) != 48*time.Hour || w[1].Lasted(now) != 3*time.Hour {
		t.Errorf("outside %s and %s", w[0].Lasted(now), w[1].Lasted(now))
	}
}
