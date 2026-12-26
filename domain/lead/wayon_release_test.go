package lead_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

// sentAt is a release sent at the level, where the merge is the person's, with its leader at work.
func sentAt(t *testing.T, level reach.Level, number int) (p *preparing, r nodes.Run, l *lead.Leader, stop func()) {
	t.Helper()
	p, r, _, l, stop = led(t, func(p *preparing, r nodes.Run) {
		p.outbox.state.Head = release
		// A branch that was sent with no request has neither.
		at := "https://example.invalid/pull/1"
		if number == 0 {
			at = ""
		}
		content, err := artifacts.EncodePullRequest(artifacts.PullRequestContent{
			URL: at, Number: number, Branch: "b", Commit: release,
		})
		p.must(err)
		p.releasesBy(func(req executors.Request) turn {
			if req.Output != artifacts.PullRequest {
				return turn{}
			}
			return turn{result: &executors.Result{Status: executors.Completed, Kind: req.Output, Artifact: content, Usage: usage}}
		})
	})
	p.reach(level)
	p.must(p.sender(&bases{commit: base}).Send(p.ctx, r.ID, digest, false))
	settle()
	if got := p.run(r.ID); got.Status != nodes.RunCompleted {
		t.Fatalf("%s", p.state(r.ID))
	}
	return p, r, l, stop
}

func (p *preparing) read(l *lead.Leader) lead.Release {
	p.t.Helper()
	got, err := l.ReadRelease(p.ctx, p.project, nil, nil)
	p.must(err)
	return got
}

// next plans another release and prepares it.
func (p *preparing) next(l *lead.Leader, old nodes.Run) nodes.Run {
	p.t.Helper()
	p.must(l.PlanRelease(p.ctx, p.project, nil))
	r, err := l.PrepareRelease(p.ctx, p.project, lead.ReleaseAsk{}, nil)
	p.must(err)
	if r.Task == old.Task {
		p.t.Fatalf("the same task %s", r.Task)
	}
	return r
}

// A release somebody merged by hand is found by the watch: its task is the plan no more, is not
// given up, and the next release counts from its number, not from the tag before it.
func TestTheNextReleaseAfterOneMergedByHand(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, r, l, stop := sentAt(t, reach.PullRequest, 1)
		defer func() { stop() }()
		p.outbox.set(byHand)
		time.Sleep(24 * time.Hour)
		synctest.Wait()
		if len(p.events(r.ID, lead.PullMerged)) != 1 {
			t.Fatalf("%+v", p.events(r.ID, "pull."))
		}
		got := p.read(l)
		if got.Plan != nil || got.Next == "" || got.Next == r.Task {
			t.Fatalf("%+v, next %q", got.Plan, got.Next)
		}
		if err := l.DropRelease(p.ctx, p.project, r.Task, got.Revision); !errors.Is(err, nodes.ErrRefused) {
			t.Errorf("a shipped release is dropped: %v", err)
		}
		p.files[artifacts.ReleaseRulesFile] = strings.Replace(releaseRules, "vX.Y.Z by a person", "none", 1)
		p.files["VERSION"] = "1.1.0\n"
		p.origin.since.Untagged, p.origin.since.Recorded = true, true
		next := p.next(l, r)
		if got := p.told(next.ID).Last.Number; got != "1.1.0" {
			t.Errorf("the last number is %q", got)
		}
	})
}

// At the level Branch nobody says that the release was merged but the branch: until it does the
// release is prepared anew, and once it does the next one is planned.
func TestASecondReleaseAtTheLevelBranch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, r, l, stop := sentAt(t, reach.Branch, 0)
		defer func() { stop() }()
		if got := p.read(l); got.Run == nil || got.Run.Merged || got.Run.Open || got.Plan == nil {
			t.Fatalf("%+v", got.Run)
		}
		p.origin.since.Tip, p.origin.since.Through = base, base
		if got := p.read(l); got.Run == nil || !got.Run.Merged || got.Plan != nil {
			t.Fatalf("%+v %+v", got.Run, got.Plan)
		}
		p.origin.since.Through = ""
		if got := p.read(l); got.Plan != nil {
			t.Errorf("forgotten: %+v", got.Plan)
		}
		p.next(l, r)
	})
}

// A request that is open and left to the person is no end of the page: the release is prepared
// anew by the whole route, and the old request is named to be closed.
func TestAReleaseIsPreparedAnew(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, r, l, stop := sentAt(t, reach.PullRequest, 1)
		defer func() { stop() }()
		if got := p.read(l); got.Run.Open || got.Run.Merged || got.Plan == nil {
			t.Fatalf("%+v %+v", got.Run, got.Plan)
		}
		next, err := l.PrepareRelease(p.ctx, p.project, lead.ReleaseAsk{}, nil)
		p.must(err)
		var stages []string
		for _, s := range next.Route.Stages {
			stages = append(stages, s.Name)
		}
		if next.Task != r.Task || next.Previous != "" || !slices.Contains(stages, "analyze") {
			t.Errorf("%s %q %v", next.Task, next.Previous, stages)
		}
		if got := p.read(l); got.Run.Run.ID != next.ID || got.Run.Close != "https://example.invalid/pull/1" {
			t.Errorf("close %q", got.Run.Close)
		}
	})
}

// While the request is open and Reel merges it, nothing else is prepared.
func TestAReleaseThatWaitsForItsMergeIsNotPreparedAnew(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, r, _, l, stop := led(t, nil)
		defer func() { stop() }()
		p.outbox.set(func(o *outbox) { o.state.Passed, o.state.Pending = 0, 1 })
		p.yes(r)
		settle()
		if got := p.read(l); got.Run == nil || !got.Run.Open {
			t.Fatalf("%+v", got.Run)
		}
		_, err := l.PrepareRelease(p.ctx, p.project, lead.ReleaseAsk{}, nil)
		if err == nil || !strings.Contains(err.Error(), "waits to be merged") || len(p.runs()) != 1 {
			t.Errorf("%v", err)
		}
	})
}

// That there is no document of the rules is told apart from one that cannot be read.
func TestNoDocumentOfRulesIsNoFault(t *testing.T) {
	for name, c := range map[string]struct {
		document string
		absent   bool
	}{"none": {"", true}, "unreadable": {"somebody's words\n", false}} {
		t.Run(name, func(t *testing.T) {
			p := newPreparing(t)
			delete(p.files, artifacts.ReleaseRulesFile)
			if c.document != "" {
				p.files[artifacts.ReleaseRulesFile] = c.document
			}
			_, err := p.prepare(lead.ReleaseAsk{})
			if !errors.Is(err, lead.ErrReleaseRules) || errors.Is(err, lead.ErrNoReleaseRules) != c.absent {
				t.Errorf("%v", err)
			}
		})
	}
}

// Once an unmerged release is dropped it is gone from the page, and another may be planned.
func TestADroppedReleaseLeavesThePage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, r, l, stop := sentAt(t, reach.PullRequest, 1)
		defer func() { stop() }()
		p.must(l.DropRelease(p.ctx, p.project, r.Task, p.read(l).Revision))
		if got := p.read(l); got.Run != nil || got.Plan != nil {
			t.Errorf("%+v %+v", got.Run, got.Plan)
		}
		p.must(l.PlanRelease(p.ctx, p.project, nil))
	})
}

// A release prepared anew has the base of the one before. The branch says that a release was cut
// with those notes and not which of the two: neither is taken for merged on that word.
func TestTheBranchDoesNotSayWhichOfTwoRunsWasMerged(t *testing.T) {
	for name, merged := range map[string]int{"neither known": -1, "the old one merged": 0, "the new one merged": 1} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p, old, l, stop := sentAt(t, reach.PullRequest, 1)
				defer func() { stop() }()
				p.releasesBy(p.agent.do)
				next, err := l.PrepareRelease(p.ctx, p.project, lead.ReleaseAsk{}, nil)
				p.must(err)
				settle()
				p.must(p.engine(p.store).Answer(p.ctx, next.ID, []artifacts.Answer{{ID: "release_number", Choice: "1.1.0"}}))
				p.waitingToSend(next)
				p.must(p.sender(&bases{commit: base}).Send(p.ctx, next.ID, digest, false))
				settle()
				if got := p.run(next.ID); got.Status != nodes.RunCompleted || got.BaseCommit != old.BaseCommit {
					t.Fatalf("%s", p.state(next.ID))
				}
				runs := []nodes.Run{old, next}
				if merged >= 0 {
					p.must(p.engine(p.store).Landed(p.ctx, runs[merged].ID, time.Time{}))
				}
				p.origin.since.Tip, p.origin.since.Through = base, base
				p.read(l)
				for i, r := range runs {
					if got := len(p.events(r.ID, lead.PullMerged)); got != 0 && i != merged {
						t.Errorf("run %d is taken for merged", i)
					}
				}
			})
		})
	}
}

// Where the rules name no tag, the prefix chosen for the replaced run is that of its last tag.
func TestAddingKeepsThePrefixWhereTheRulesNameNone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, r, tip, first := sendingRelease(t, nil, writtenAgain, func(p *preparing) {
			p.files[artifacts.ReleaseRulesFile] = strings.Replace(releaseRules, "vX.Y.Z by a person", "none", 1)
		})
		first()
		l := p.leading()
		l.Bases, l.Engine.Files = tip, released{p.files, &p.document}
		stop := run(p.world, l)
		defer stop()
		p.mergedSince(tip)
		p.origin.prefix = nil
		p.again(l, r)
		if p.origin.prefix == nil || *p.origin.prefix != "v" {
			t.Errorf("%v", p.origin.prefix)
		}
	})
}

// The record of an unmerged run that the branch's last release matches says it was merged.
func TestTheRecordSaysAnUnmergedRunWasMerged(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, r, l, stop := sentAt(t, reach.PullRequest, 1)
		defer func() { stop() }()
		p.origin.since.Tip, p.origin.since.Recorded = base, true
		got := p.read(l)
		if len(p.events(r.ID, lead.PullMerged)) != 1 || got.Plan != nil {
			t.Errorf("%+v %+v", got.Plan, p.events(r.ID, "pull."))
		}
		if known := p.origin.known; known.Request != 1 || known.Sent != release {
			t.Errorf("%+v", known)
		}
	})
}
