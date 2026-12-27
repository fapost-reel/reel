package lead_test

import (
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
	"github.com/fapost-reel/reel/domain/reach"
	releasing "github.com/fapost-reel/reel/domain/release"
)

// heldBeside is a release of a project beside another task whose pull request is green: the agent of
// the release does what during says, the other's work is sent as usual.
func heldBeside(t *testing.T, during turn) (p *preparing, release_, other_ nodes.Run, daemon func() (stop func())) {
	t.Helper()
	p = newPreparing(t)
	release_, err := p.prepare(lead.ReleaseAsk{})
	p.must(err)
	p.outbox.state.Head, p.outbox.state.Passed = release, 1
	p.raises("a", artifacts.VersionChange{Known: true})
	sends := p.agent.do
	p.agent.do = func(req executors.Request) turn {
		if req.Run.ID == release_.ID {
			return during
		}
		return sends(req)
	}
	other_ = p.auto("a", nodes.Free)
	return p, release_, other_, func() func() { return run(p.world, p.leading()) }
}

func (p *preparing) wait(d time.Duration) {
	time.Sleep(d)
	synctest.Wait()
}

func (p *preparing) notMerged(run string) {
	p.t.Helper()
	if len(p.outbox.merged)+len(p.events(run, lead.PullMerged))+len(p.events(run, lead.PullLeft)) != 0 {
		p.t.Fatalf("merged %v, %v: %s", p.outbox.merged, p.events(run, "pull."), p.state(run))
	}
}

func (p *preparing) merged(run string) {
	p.t.Helper()
	if len(p.events(run, lead.PullMerged)) != 1 {
		p.t.Fatalf("not merged: %v, %s", p.events(run, "pull."), p.state(run))
	}
}

// While a release is under way nothing else of its project is merged, however long, a restart between
// them or not; when it ends the wait of what was held begins anew.
func TestAReleaseUnderWayHoldsTheOtherMerges(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, rel, other, daemon := heldBeside(t, turn{hold: true})
		stop := daemon()
		// A failed check must stop the daemon too, or the bubble does not end.
		defer func() { stop() }()
		p.wait(2 * time.Hour)
		p.notMerged(other.ID)
		if until, held, err := p.leading().HeldMerges(p.ctx, p.project); err != nil || !held || !until.IsZero() {
			t.Errorf("held %v until %v, %v", held, until, err)
		}
		stop()
		p.wait(time.Hour)
		stop = daemon()
		p.wait(time.Hour)
		p.notMerged(other.ID)
		p.must(p.engine(p.store).Cancel(p.ctx, rel.ID, "not now"))
		settle()
		p.merged(other.ID)
		if _, held, _ := p.leading().HeldMerges(p.ctx, p.project); held {
			t.Error("still held")
		}
	})
}

// A release that waits for the person lets the merges go after the project's wait for checks, and
// holds them again when the person presses.
func TestAReleaseThatWaitsLetsGo(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		asks := turn{result: &executors.Result{Status: executors.Completed, Kind: artifacts.Questions, Artifact: []byte(
			`{"questions":[{"id":"release_number","text":"Which?","options":["1.1.0","2.0.0"],"recommended":"1.1.0","reason":"new"}]}`), Usage: usage}}
		p, rel, other, daemon := heldBeside(t, asks)
		stop := daemon()
		defer stop()
		p.wait(20 * time.Minute)
		p.notMerged(other.ID)
		if until, held, _ := p.leading().HeldMerges(p.ctx, p.project); !held || until.IsZero() {
			t.Errorf("held %v until %v", held, until)
		}
		p.wait(20 * time.Minute)
		p.merged(other.ID)
		if got := p.run(rel.ID); got.Status != nodes.RunWaiting {
			t.Errorf("the release does not wait: %s", p.state(rel.ID))
		}
		sends := p.agent.do
		p.agent.do = func(req executors.Request) turn {
			if req.Run.ID == rel.ID {
				return turn{hold: true}
			}
			return sends(req)
		}
		p.must(p.engine(p.store).Answer(p.ctx, rel.ID, []artifacts.Answer{{ID: "release_number", Choice: "1.1.0"}}))
		if _, held, _ := p.leading().HeldMerges(p.ctx, p.project); !held {
			t.Error("a press does not hold them again")
		}
	})
}

// A release that was sent holds while its merge is awaited, and no longer than the wait for checks
// though the forge never tells what its branch holds: the release itself goes on waiting or is left.
func TestAReleaseThatCannotBeMergedLetsGo(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, r, tip, stop := sendingRelease(t, nil)
		defer stop()
		tip.mu.Lock()
		tip.err = errors.New("no network")
		tip.mu.Unlock()
		p.yes(r)
		p.wait(time.Minute)
		if _, held, _ := p.leading().HeldMerges(p.ctx, p.project); !held {
			t.Fatal("a release sent does not hold")
		}
		p.wait(2 * time.Hour)
		if _, held, _ := p.leading().HeldMerges(p.ctx, p.project); held || len(p.outbox.merged) != 0 {
			t.Errorf("held %v, merged %v", held, p.outbox.merged)
		}
	})
}

// A reading of the reviews says when Reel looked, not that the release moved: it neither lengthens the
// hold nor starts it again.
func TestAReadingOfReviewsDoesNotLengthenAHold(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, r, tip, stop := sendingRelease(t, nil)
		defer stop()
		tip.mu.Lock()
		tip.err = errors.New("no network")
		tip.mu.Unlock()
		p.yes(r)
		p.wait(time.Minute)
		until, held, _ := p.leading().HeldMerges(p.ctx, p.project)
		if !held {
			t.Fatal("a release sent does not hold")
		}
		for i := range 4 {
			p.wait(5 * time.Minute)
			p.must(p.engine(p.store).RecordReviews(p.ctx, r.ID, forge.Reviews{Author: strings.Repeat("a", i+1)}))
			p.must(p.engine(p.store).ReviewsUnread(p.ctx, r.ID, "no account", true))
			if now, held, _ := p.leading().HeldMerges(p.ctx, p.project); !held || !now.Equal(until) {
				t.Fatalf("held %v until %v, before the readings until %v", held, now, until)
			}
		}
	})
}

// A change of a file is held as a run is, and its wait begins anew.
func TestAReleaseHoldsAChangeOfAFile(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newPublishing(t)
		w.source.Proc.Release = releaseRoute(w.world)
		l := w.leader(w.store)
		l.Releases = &releases{}
		w.must(l.PlanRelease(w.ctx, w.project, nil))
		p := &preparing{world: w.world, origin: &releases{since: sinceOne()}, files: releaseBase{artifacts.ReleaseRulesFile: releaseRules, "VERSION": "1.0.0\n"}}
		rel, err := p.prepare(lead.ReleaseAsk{})
		w.must(err)
		w.agent.do = func(executors.Request) turn { return turn{hold: true} }
		w.outbox.state = forge.State{Passed: 1}
		stop := w.daemon()
		defer stop()
		sent, err := w.send()
		w.must(err)
		time.Sleep(2 * time.Hour)
		synctest.Wait()
		if got := w.change(sent.ID); got.State != nodes.ChangeWaiting || len(w.merges()) != 0 {
			t.Fatalf("%s %q", got.State, got.Reason)
		}
		w.must(w.engine(w.store).Cancel(w.ctx, rel.ID, "not now"))
		settle()
		if got := w.change(sent.ID); got.State != nodes.ChangeMerged {
			t.Errorf("%s %q", got.State, got.Reason)
		}
	})
}

// The yes to a release is refused when the branch holds more than its notes tell, and when the forge
// does not say: at the page's press and at a proposal pressed, which are one call.
func TestTheYesToAReleaseLooksAtTheBranch(t *testing.T) {
	for name, c := range map[string]struct {
		tip  *bases
		says string
	}{
		"more was merged": {tip: &bases{commit: other[:40]}, says: "Add them to the notes"},
		"no word":         {tip: &bases{err: errors.New("no network")}, says: "not known"},
		"nothing asks":    {says: "not known"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p, r, _, stop := sendingRelease(t, nil)
				defer stop()
				e := p.engine(p.store)
				if c.tip != nil {
					e = p.sender(c.tip)
				}
				err := e.Send(p.ctx, r.ID, digest, true)
				if !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), c.says) {
					t.Errorf("%v, want it to say %q", err, c.says)
				}
				settle()
				p.waitingToSend(r)
			})
		})
	}
}

// Nothing of the other ways leads a release past the branch or past the yes: a hold and its end, as a
// conversation makes them, a restart, and a level that was lowered.
func TestNoOtherWayReleases(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, r, tip, stop := sendingRelease(t, nil)
		defer func() { stop() }()
		// No word of the forge keeps the merge from being made while the talk begins.
		tip.mu.Lock()
		tip.err = errors.New("no network")
		tip.mu.Unlock()
		p.yes(r)
		p.wait(time.Minute)
		p.must(p.engine(p.store).HoldMerge(p.ctx, r.ID, nodes.TalkHold))
		stop()
		settle()
		tip.mu.Lock()
		tip.commit, tip.err = other[:40], nil
		tip.mu.Unlock()
		l := p.leading()
		l.Bases, l.Engine.Files = tip, released{p.files, &p.document}
		stop = run(p.world, l)
		settle()
		left := p.events(r.ID, lead.PullLeft)
		if len(left) != 1 || len(p.outbox.merged) != 0 {
			t.Fatalf("%v, merged %v", left, p.outbox.merged)
		}
		p.must(p.engine(p.store).CheckAgain(p.ctx, r.ID, left[0].Seq))
		settle()
		if len(p.outbox.merged) != 0 {
			t.Errorf("merged %v", p.outbox.merged)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		p, r, _, stop := sendingRelease(t, nil)
		defer stop()
		p.yes(r)
		p.must(p.engine(p.store).SetReach(p.ctx, p.project, reach.PullRequest))
		settle()
		if len(p.outbox.merged) != 0 {
			t.Errorf("merged %v", p.outbox.merged)
		}
	})
}

// A check left to CI is no work Reel checked: the yes names no merge, and the merge is asked.
func TestAReleaseReelDidNotCheckIsAskedTwice(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, r, _, stop := sendingRelease(t, nil, unchecked)
		defer stop()
		if p.mergesOnYes(r.ID) {
			t.Error("the yes to unchecked work names its merge")
		}
		p.must(p.sender(&bases{commit: base}).Send(p.ctx, r.ID, digest, p.mergesOnYes(r.ID)))
		settle()
		if len(p.events(r.ID, nodes.PullReady)) != 1 || len(p.outbox.merged) != 0 {
			t.Errorf("asked %v, merged %v", p.events(r.ID, nodes.PullReady), p.outbox.merged)
		}
	})
}

// What can change while the forge is asked about the branch is asked after it: a hold laid then stops
// the merge.
func TestAHoldLaidWhileTheForgeIsAskedStopsTheMerge(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, r, tip, stop := sendingRelease(t, nil)
		defer stop()
		tip.mu.Lock()
		tip.during = func() { p.must(p.engine(p.store).HoldMerge(p.ctx, r.ID, "")) }
		tip.mu.Unlock()
		p.yes(r)
		settle()
		if len(p.outbox.merged) != 0 {
			t.Errorf("merged %v: %s", p.outbox.merged, p.state(r.ID))
		}
	})
}

// releaseRoute gives the world the route of a release.
func releaseRoute(w *world) process.Route {
	route := processtest.Shipping(process.T2)
	for _, s := range route.Stages {
		w.source.Proc.Instructions[s.InstructionVersion] = processtest.Instruction(s.Name)
	}
	return route
}

// sinceOne is a branch with one commit since the last release.
func sinceOne() releasing.Since {
	return releasing.Since{Tip: base, Commits: []releasing.Commit{{SHA: strings.Repeat("c", 40), Subject: "One"}}}
}

// unchecked has the release's checks run by the agent alone.
func unchecked(p *preparing) {
	p.source.Proc.Release.Stages[2].Checks = false
}
