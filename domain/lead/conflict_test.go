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
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/settings"
	"github.com/fapost-reel/reel/domain/workspace"
)

// parted is a world whose autopilot's runs are read again after a conflict. What its agent does in the
// run that resolves one is set by a test through holds and stays.
type parted struct {
	*world
	// holds says that the writer of a resolving run does not end, stays that what it sends conflicts again.
	holds, stays bool
}

func newResolving(t *testing.T) *parted {
	t.Helper()
	p := &parted{world: newWorld(t)}
	p.agent.do = func(executors.Request) turn { return turn{} }
	p.classes()
	plain := p.agent.do
	p.agent.do = func(req executors.Request) turn {
		switch {
		case len(given(req, artifacts.Conflict)) == 0:
		case req.Output == artifacts.Change && p.holds:
			return turn{hold: true}
		case req.Output == artifacts.Change:
			made, err := artifacts.EncodeChange(artifacts.ChangeContent{Summary: "## Conflicts\n- code.go | their line | my line\n",
				Base: strings.Repeat("0", 40), Tree: strings.Repeat("0", 40), Patch: "patch of the resolution"})
			if err != nil {
				panic(err)
			}
			return turn{result: &executors.Result{Status: executors.Completed, Kind: artifacts.Change, Usage: usage, Artifact: made}}
		case req.Output == artifacts.PullRequest && !p.stays:
			p.outbox.set(func(o *outbox) { o.conflict, o.state.Conflict, o.state.Behind = false, false, false })
		}
		return plain(req)
	}
	p.outbox.set(func(o *outbox) { o.state.Pending = 1 })
	return p
}

// sent is an autopilot run whose pull request is open and waits for its checks, and a daemon over it.
func (p *parted) sent() (nodes.Run, func()) {
	p.t.Helper()
	r := p.auto("a", nodes.Free)
	stop := p.daemon(p.store)
	p.until("looked at", func(o *outbox) bool { return o.looks > 0 })
	return r, stop
}

// conflicts has the pull request conflict with its base, and its checks pass once it no longer does.
func (p *parted) conflicts() {
	p.outbox.set(func(o *outbox) { o.conflict, o.state.Conflict, o.state.Pending, o.state.Passed = true, true, 0, 1 })
}

// one is the only run of the task, and resolving the run that took up its conflict.
func (p *parted) one() {
	p.t.Helper()
	var runs []nodes.Run
	p.read(func(tx nodes.Tx) (err error) { runs, err = tx.Runs(nodes.RunFilter{}); return err })
	if len(runs) != 1 {
		p.t.Errorf("%d runs", len(runs))
	}
}

func (p *parted) resolving(old nodes.Run) nodes.Run {
	p.t.Helper()
	next := p.newest(old.Task)
	if next.Previous != old.ID {
		p.t.Fatalf("no run resolves it: %+v, %v", next, p.events(old.ID, "pull."))
	}
	return next
}

// ends is why the wait of the run ended.
func (p *parted) ends(run, says string) {
	p.t.Helper()
	got := p.events(run, lead.PullLeft)
	if len(got) == 0 || !strings.Contains(got[len(got)-1].Reason, says) {
		p.t.Errorf("want left with %q: %v", says, p.events(run, "pull."))
	}
}

func (p *parted) collected() (n int) {
	p.outbox.set(func(o *outbox) { n = o.collected })
	return n
}

func TestAConflictIsResolvedByAnotherRunAndMerged(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newResolving(t)
		r, stop := p.sent()
		defer stop()
		p.conflicts()
		settle()
		next := p.resolving(r)
		p.ends(r.ID, nodes.LeftConflict([]string{"code.go"}))
		if next.Status != nodes.RunCompleted || next.BaseCommit != tip || len(p.events(next.ID, lead.PullMerged)) != 1 {
			t.Errorf("%s, %v", p.state(next.ID), p.events(next.ID, "pull."))
		}
		if !slices.Equal(p.trees.patches, []string{"patch of the merge"}) || p.trees.was != tip {
			t.Errorf("put %q from %s", p.trees.patches, p.trees.was)
		}
		// The writer is given the conflict as it is, its reader what was kept of both sides.
		read := map[string]string{}
		for _, req := range p.agent.requests() {
			for _, in := range req.Inputs {
				if in.Kind == artifacts.Conflict {
					read[req.Stage] = string(in.Content)
				}
			}
		}
		if !strings.Contains(read["re-review"], "## The count") || read["implement"] == "" || strings.Contains(read["implement"], "## The count") {
			t.Errorf("reader %q, writer %q", read["re-review"], read["implement"])
		}
	})
}

// behind has the forge say only that the branch is behind, where git cannot join it.
func (p *parted) behind() {
	p.outbox.set(func(o *outbox) { o.conflict, o.state.Behind, o.state.Pending, o.state.Passed = true, true, 0, 1 })
}

func TestAConflictMetByAnUpdateIsTakenUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newResolving(t)
		r, stop := p.sent()
		defer stop()
		p.behind()
		settle()
		next := p.resolving(r)
		if len(p.events(next.ID, lead.PullMerged)) != 1 {
			t.Errorf("%s, %v", p.state(next.ID), p.events(next.ID, "pull."))
		}
	})
}

// Neither the limit of updates nor that of the wait takes the word of a conflict away.
func TestAConflictKnownOnlyByAnUpdateIsNamedAtTheLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newResolving(t)
		r, stop := p.sent()
		defer stop()
		p.must(p.engine(p.store).SetAutopilot(p.ctx, p.project, nodes.Off))
		p.behind()
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		if got := p.events(r.ID, lead.PullLeft); len(got) != 0 {
			t.Fatalf("%v", got)
		}
		time.Sleep(25 * time.Minute)
		synctest.Wait()
		p.one()
		p.ends(r.ID, "base branch in code.go: the autopilot")
	})
}

// A branch that git joins by itself, whatever the forge says, is updated and no agent is asked.
func TestACleanMergeCallsNoAgent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newResolving(t)
		_, stop := p.sent()
		defer stop()
		p.outbox.set(func(o *outbox) {
			o.state.Conflict = true
			o.beforeRecord = func() { o.set(func(o *outbox) { o.state.Conflict = false }) }
		})
		p.until("updated", pushed(updated))
		p.green()
		settle()
		p.one()
		if p.collected() != 0 || len(p.outbox.updates) != 1 || !slices.Equal(p.outbox.merged, []string{updated}) {
			t.Errorf("read %d, updated %q, merged %v", p.collected(), p.outbox.updates, p.outbox.merged)
		}
	})
}

func TestAConflictThatMergesCleanWithTheUpdatesUsedUpIsLeft(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newResolving(t)
		r, stop := p.sent()
		defer stop()
		p.outbox.set(func(o *outbox) { o.state.Conflict, o.state.Pending = true, 0 })
		commit, base := sent, tip
		for i := range nodes.MaxPullUpdates {
			commit = joined(commit, base, "")
			p.until("updated", pushed(commit))
			base = strings.Repeat(string(rune('1'+i)), 40)
			p.outbox.set(func(o *outbox) { o.tip = base })
		}
		settle()
		p.one()
		p.ends(r.ID, "behind its base branch again after it was brought up to date 3 times")
	})
}

func TestAConflictFirstMetAtTheMergeIsTakenUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newResolving(t)
		r, stop := p.sent()
		defer stop()
		p.outbox.set(func(o *outbox) { o.mergeErrs, o.state.Pending, o.state.Passed = []error{forge.ErrConflict}, 0, 1 })
		p.until("asked to merge", func(o *outbox) bool { return len(o.merged) == 1 })
		if got := p.events(r.ID, lead.PullLeft); len(got) != 0 {
			t.Fatalf("%v", got)
		}
		p.conflicts()
		settle()
		p.resolving(r)
	})
}

func TestAReleaseThatConflictsHasItsNotesWrittenAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, r, _, _, stop := led(t, nil)
		defer func() { stop() }()
		p.outbox.set(func(o *outbox) { o.state.Conflict, o.conflict = true, true })
		p.yes(r)
		settle()
		if got := p.events(r.ID, lead.PullLeft); len(got) != 1 || got[0].Reason != nodes.LeftMoved {
			t.Errorf("%v", p.events(r.ID, "pull."))
		}
		if len(p.runs()) != 1 || p.outbox.collected != 0 {
			t.Errorf("%d runs, read %d", len(p.runs()), p.outbox.collected)
		}
	})
}

// sendWhenAsked gives the person's yes to what a manual run shows, and lets the daemon go on.
func (p *parted) sendWhenAsked(r nodes.Run) {
	p.t.Helper()
	settle()
	if p.run(r.ID).Need != nodes.NeedSend {
		p.t.Fatalf("not waiting to be seen: %s", p.state(r.ID))
	}
	p.must(p.engine(p.store).Send(p.ctx, r.ID, p.outbox.digest, false))
	settle()
}

// byHand is a run started by hand whose pull request the person sent and which waits for its checks, and
// a daemon over it.
func (p *parted) byHand() (nodes.Run, func()) {
	p.t.Helper()
	p.task("a")
	r, err := p.engine(p.store).StartManual(p.ctx, p.project, "a", head)
	p.must(err)
	stop := p.daemon(p.store)
	p.sendWhenAsked(r)
	return p.run(r.ID), stop
}

// green lets the checks of what is sent pass.
func (p *parted) green() {
	p.outbox.set(func(o *outbox) { o.state.Pending, o.state.Passed = 0, 1 })
}

// askedOf is the commit the person is asked to merge in the run, which nobody merged.
func (p *parted) askedOf(run string) string {
	p.t.Helper()
	got := p.events(run, nodes.PullReady)
	if len(got) != 1 || len(p.events(run, lead.PullMerged)) != 0 || len(p.outbox.merged) != 0 {
		p.t.Fatalf("asked %v, merged %q: %s", got, p.outbox.merged, p.state(run))
	}
	return got[0].Reason
}

// unpressed is the run that resolved the conflict of old: it waited for nothing on the way to the pull
// request that is there.
func (p *parted) unpressed(old nodes.Run) nodes.Run {
	p.t.Helper()
	next := p.resolving(old)
	if next.Status != nodes.RunCompleted || next.Mode != nodes.Manual || !next.OwnTree || len(p.runs()) != 2 ||
		len(p.events(next.ID, "run.waiting")) != 0 || p.collected() != 1 {
		p.t.Fatalf("%s, %d runs, read %d, waited %v", p.state(next.ID), len(p.runs()), p.collected(), p.events(next.ID, "run.waiting"))
	}
	return next
}

func TestAConflictOfAManualRunIsResolvedAndAskedAbout(t *testing.T) {
	for name, set := range map[string]func(*parted){
		"the autopilot is off": func(*parted) {},
		"the autopilot is suspended": func(p *parted) {
			p.must(p.engine(p.store).SetAutopilot(p.ctx, p.project, nodes.Stops))
			p.must(p.engine(p.store).SuspendAutopilot(p.ctx, p.project, "a fault"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p := newResolving(t)
				r, stop := p.byHand()
				defer stop()
				set(p)
				p.conflicts()
				settle()
				next := p.unpressed(r)
				p.ends(r.ID, nodes.LeftConflict([]string{"code.go"}))
				commit := p.askedOf(next.ID)
				p.must(p.engine(p.store).AllowMerge(p.ctx, next.ID, commit))
				settle()
				if len(p.events(next.ID, lead.PullMerged)) != 1 {
					t.Errorf("%s, %v", p.state(next.ID), p.events(next.ID, "pull."))
				}
			})
		})
	}
}

func TestAManualRunBehindWithAConflictIsResolved(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newResolving(t)
		p.behind()
		r, stop := p.byHand()
		defer stop()
		p.askedOf(p.unpressed(r).ID)
		p.ends(r.ID, nodes.LeftConflict([]string{"code.go"}))
	})
}

// The yes was to the commit that was shown: a conflict found after it leads to another one, which is
// asked about.
func TestAYesBeforeAConflictMergesNothingNew(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newResolving(t)
		r, stop := p.byHand()
		defer stop()
		p.green()
		settle()
		commit := p.askedOf(r.ID)
		p.conflicts()
		p.must(p.engine(p.store).AllowMerge(p.ctx, r.ID, commit))
		settle()
		p.askedOf(p.unpressed(r).ID)
	})
}

// "Send and merge" was said of the commit that was shown too.
func TestAResolvedSmallFixIsAskedAbout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newResolving(t)
		p.fixes()
		// A route as Reel builds it reads the repairs of what it writes.
		route := p.source.Proc.Routes[process.T0]
		route.ReReview = p.source.Proc.Routes[process.T1].ReReview
		p.source.Proc.Routes[process.T0] = route
		r := p.fix("a")
		stop := p.daemon(p.store)
		defer stop()
		p.waitingToSend(r)
		p.must(p.engine(p.store).Send(p.ctx, r.ID, p.outbox.digest, true))
		settle()
		p.conflicts()
		settle()
		p.askedOf(p.unpressed(r).ID)
	})
}

func TestAThirdConflictOfAManualRunIsThePersons(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newResolving(t)
		p.stays = true
		r, stop := p.byHand()
		defer stop()
		p.conflicts()
		settle()
		runs := p.runs()
		if len(runs) != 3 || runs[1].Previous != r.ID || runs[2].Previous != runs[1].ID {
			t.Fatalf("%d runs: %v", len(runs), p.events(r.ID, "pull."))
		}
		p.ends(runs[2].ID, nodes.LeftResolvedOften([]string{"code.go"}))
	})
}

// A no, a hold and a commit of somebody else in the branch begin no run.
func TestNoRunResolvesAManualConflictThatIsNotReels(t *testing.T) {
	for name, c := range map[string]struct {
		set  func(*parted, nodes.Run)
		says string
	}{
		"left open": {func(p *parted, r nodes.Run) {
			p.green()
			settle()
			commit := p.askedOf(r.ID)
			p.conflicts()
			p.must(p.engine(p.store).LeaveOpen(p.ctx, r.ID, commit))
		}, ""},
		"held": {func(p *parted, r nodes.Run) {
			p.must(p.engine(p.store).HoldMerge(p.ctx, r.ID, ""))
			p.conflicts()
		}, nodes.LeftHeld},
		"another commit": {func(p *parted, _ nodes.Run) {
			p.conflicts()
			p.outbox.set(func(o *outbox) { o.state.Head = strings.Repeat("5", 40) })
		}, "commit"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p := newResolving(t)
				r, stop := p.byHand()
				defer stop()
				c.set(p, r)
				settle()
				p.one()
				p.ends(r.ID, c.says)
				if p.collected() != 0 {
					t.Errorf("read %d", p.collected())
				}
			})
		})
	}
}

// After a daemon that died in the middle of it the run waits for the person, as any run by hand, and no
// second one resolves.
func TestAManualResolutionCutByAStopWaitsForThePerson(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newResolving(t)
		p.holds = true
		p.task("a")
		r, err := p.engine(p.store).StartManual(p.ctx, p.project, "a", head)
		p.must(err)
		first := &mortal{Store: p.store}
		stop := p.daemon(first)
		p.sendWhenAsked(r)
		p.conflicts()
		time.Sleep(5 * time.Minute)
		synctest.Wait()
		next := p.resolving(r)
		first.kill()
		stop()
		p.holds = false
		p.half()
		stop = p.daemon(p.store)
		defer stop()
		settle()
		if got := p.run(next.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedUnknown || len(p.runs()) != 2 {
			t.Errorf("%s, %d runs", p.state(next.ID), len(p.runs()))
		}
	})
}

// What the start of a run would refuse ends the wait with it, and a forge that did not answer does not.
func TestAResolutionThatTheProjectRefusesIsLeft(t *testing.T) {
	for name, c := range map[string]struct {
		err  error
		left bool
	}{
		"nothing to send with": {errors.New("nobody is signed in"), true},
		"no network":           {fault{executors.Network}, false},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p := newResolving(t)
				r, stop := p.sent()
				defer stop()
				p.outbox.set(func(o *outbox) { o.refuse = c.err })
				made := len(p.trees.made())
				p.conflicts()
				time.Sleep(5 * time.Minute)
				synctest.Wait()
				p.one()
				got := p.events(r.ID, lead.PullLeft)
				if c.left != (len(got) == 1) || len(p.trees.made()) != made {
					t.Fatalf("%v, trees %q", got, p.trees.made())
				}
				if c.left {
					p.ends(r.ID, "base branch in code.go: the work could not be sent: nobody is signed in")
				} else if p.collected() < 2 {
					t.Errorf("read %d", p.collected())
				}
			})
		})
	}
}

// What a person has to see ends the wait at once: nothing is made.
func TestAConflictThatCannotBeReadIsLeft(t *testing.T) {
	for name, c := range map[string]struct {
		set  func(*outbox)
		says string
	}{
		"somebody's commit": {func(o *outbox) {
			o.collectErr = fmt.Errorf("%w: the branch holds another commit, abc", forge.ErrRefused)
		}, "base branch: the branch holds another commit"},
		"the branch is gone": {func(o *outbox) {
			o.collectErr = fmt.Errorf("%w: the branch is not there any more", forge.ErrRefused)
		}, "base branch: the branch is not there any more"},
		"a fault of the setup": {func(o *outbox) { o.collectErr = fault{executors.Configuration} }, "base branch: configuration"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p := newResolving(t)
				r, stop := p.sent()
				defer stop()
				p.outbox.set(c.set)
				p.conflicts()
				made := len(p.trees.made())
				p.until("read", func(o *outbox) bool { return o.collected > 0 })
				settle()
				p.one()
				p.ends(r.ID, c.says)
				if len(p.trees.made()) != made || p.collected() != 1 {
					t.Errorf("trees %q, read %d", p.trees.made(), p.collected())
				}
			})
		})
	}
}

// What passes by itself is looked at again until the limit of the wait, and the person is then told the
// files.
func TestAConflictThatIsNotTakenUpNowIsLookedAtUntilTheLimit(t *testing.T) {
	for name, c := range map[string]struct {
		set   func(*parted, *lead.Leader)
		says  string
		reads bool
	}{
		"the autopilot is off": {set: func(p *parted, _ *lead.Leader) {
			p.must(p.engine(p.store).SetAutopilot(p.ctx, p.project, nodes.Off))
		}, says: "in code.go: the autopilot"},
		"the autopilot is suspended": {set: func(p *parted, _ *lead.Leader) {
			p.must(p.engine(p.store).SuspendAutopilot(p.ctx, p.project, "a fault"))
		}, says: "in code.go: the autopilot"},
		"Reel is stopping": {set: func(_ *parted, l *lead.Leader) { l.Engine.Drain("Reel is stopping") }, says: "in code.go"},
		"no network": {set: func(p *parted, _ *lead.Leader) {
			p.outbox.set(func(o *outbox) { o.collectErr = fault{executors.Network} })
		}, says: "network", reads: true},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p := newResolving(t)
				r := p.auto("a", nodes.Free)
				l := p.leader(p.store)
				stop := run(p.world, l)
				defer stop()
				p.until("looked at", func(o *outbox) bool { return o.looks > 0 })
				c.set(p, l)
				p.conflicts()
				time.Sleep(10 * time.Minute)
				synctest.Wait()
				if got := p.events(r.ID, lead.PullLeft); len(got) != 0 || c.reads && p.collected() < 2 {
					t.Fatalf("read %d: %v", p.collected(), got)
				}
				time.Sleep(25 * time.Minute)
				synctest.Wait()
				p.one()
				p.ends(r.ID, c.says)
			})
		})
	}
}

func TestATreeThatDoesNotTakeTheMergeIsRemoved(t *testing.T) {
	for name, c := range map[string]struct {
		err   error
		tries bool
	}{
		"the disk is full":        {errors.New("the disk is full"), true},
		"the files are not those": {workspace.ErrMoved, false},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p := newResolving(t)
				r, stop := p.sent()
				defer stop()
				p.trees.putErr = c.err
				made := len(p.trees.made())
				p.conflicts()
				time.Sleep(5 * time.Minute)
				synctest.Wait()
				trees := p.trees.made()[made:]
				if len(trees) == 0 || c.tries != (len(trees) > 1) || slices.ContainsFunc(trees, func(at string) bool { return !slices.Contains(p.trees.gone(), at) }) {
					t.Errorf("made %q, removed %q", trees, p.trees.gone())
				}
				p.one()
				if c.tries != (len(p.events(r.ID, lead.PullLeft)) == 0) || p.run(r.ID).Status != nodes.RunCompleted {
					t.Errorf("%v", p.events(r.ID, "pull."))
				}
			})
		})
	}
}

// What changed while the tree was made is refused where the run would be written: the tree goes.
func TestATreeWhoseRunIsRefusedIsRemoved(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newResolving(t)
		r, stop := p.sent()
		defer stop()
		p.trees.putting = func() { p.reach(reach.PullRequest) }
		made := len(p.trees.made())
		p.conflicts()
		settle()
		trees := p.trees.made()[made:]
		if len(trees) != 1 || !slices.Contains(p.trees.gone(), trees[0]) {
			t.Errorf("made %q, removed %q", trees, p.trees.gone())
		}
		p.one()
		p.ends(r.ID, nodes.LeftLowered)
	})
}

// A hold that comes while the last look makes the tree is the person's word, and ends the wait as that.
func TestAHoldAtTheLastLookIsToldAsAHold(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		began := time.Now()
		p := newResolving(t)
		r, stop := p.sent()
		defer stop()
		p.trees.putErr = errors.New("the disk is full")
		p.trees.putting = func() {
			if time.Since(began) >= 30*time.Minute {
				p.trees.putErr = nil
				p.must(p.engine(p.store).HoldMerge(p.ctx, r.ID, ""))
			}
		}
		p.conflicts()
		time.Sleep(35 * time.Minute)
		synctest.Wait()
		p.one()
		p.ends(r.ID, nodes.LeftHeld)
	})
}

// So is one that comes while the last look brings up to date a branch that conflicts no more.
func TestAHoldAtTheLastUpdateIsToldAsAHold(t *testing.T) {
	for name, want := range map[string]string{"held": nodes.LeftHeld, "lowered": nodes.LeftLowered} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				began := time.Now()
				p := newResolving(t)
				r, stop := p.sent()
				defer stop()
				p.trees.putErr = errors.New("the disk is full")
				p.conflicts()
				time.Sleep(30*time.Minute - 15*time.Second - time.Since(began))
				p.outbox.mu.Lock()
				p.outbox.conflict = false
				p.outbox.beforeRecord = func() {
					if name == "held" {
						p.must(p.engine(p.store).HoldMerge(p.ctx, r.ID, ""))
					} else {
						p.reach(reach.PullRequest)
					}
				}
				p.outbox.mu.Unlock()
				time.Sleep(5 * time.Minute)
				synctest.Wait()
				p.one()
				p.ends(r.ID, want)
			})
		})
	}
}

// The reader of a repair is told what the repaired change keeps of both sides, not the one before it.
func TestTheReaderOfARepairedResolutionIsToldOfTheRepair(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newResolving(t)
		r, stop := p.sent()
		defer stop()
		plain, wrote := p.agent.do, 0
		p.agent.do = func(req executors.Request) turn {
			switch {
			case len(given(req, artifacts.Conflict)) == 0:
			case req.Output == artifacts.Change:
				wrote++
				made, err := artifacts.EncodeChange(artifacts.ChangeContent{Summary: "## Conflicts\n- code.go | their line | my line\n",
					Base: strings.Repeat("0", 40), Tree: strings.Repeat(fmt.Sprint(wrote), 40), Patch: added("outside-"+fmt.Sprint(wrote)+".go", "x")})
				if err != nil {
					panic(err)
				}
				return turn{result: &executors.Result{Status: executors.Completed, Kind: artifacts.Change, Usage: usage, Artifact: made}}
			case req.Output == artifacts.Review:
				said := "---\nresult: failed\nfindings: 1\n---\n# Review\n## Findings\n- P1 | code.go:1 | the line of the other task is gone\n"
				if wrote > 1 {
					said = "---\nresult: passed\nfindings: 0\n---\n# Review\n## Findings\nNone\n\n## Each repaired finding\n- F1 | repaired | the line is back\n"
				}
				return turn{result: &executors.Result{Status: executors.Completed, Kind: artifacts.Review, Usage: usage, Artifact: []byte(said)}}
			}
			return plain(req)
		}
		p.conflicts()
		settle()
		next := p.resolving(r)
		var told []string
		for _, req := range p.agent.requests() {
			if req.Output == artifacts.Review {
				for _, in := range req.Inputs {
					if in.Kind == artifacts.Conflict {
						told = append(told, string(in.Content))
					}
				}
			}
		}
		if next.Status != nodes.RunCompleted || len(told) != 2 || !strings.Contains(told[0], "outside-1.go") || !strings.Contains(told[1], "outside-2.go") || strings.Contains(told[1], "outside-1.go") {
			t.Errorf("%s: %q", p.state(next.ID), told)
		}
	})
}

// Whoever checks a resolution is told of the conflict as a judge of it and not as its writer: a
// criterion that quotes a line is read together with what came in meanwhile.
func TestTheVerificationOfAResolutionIsToldOfTheConflict(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newResolving(t)
		r, stop := p.sent()
		defer stop()
		p.conflicts()
		settle()
		p.resolving(r)
		var told []string
		for _, req := range p.agent.requests() {
			if req.Output == artifacts.Verification {
				for _, in := range req.Inputs {
					if in.Kind == artifacts.Conflict {
						told = append(told, string(in.Content))
					}
				}
			}
		}
		if len(told) != 1 || !strings.Contains(told[0], "Judge each criterion together with it") || strings.Contains(told[0], "Make the\ntree right") || !strings.Contains(told[0], "code.go") {
			t.Errorf("%q", told)
		}
	})
}

// gating is an agent whose runtime also runs the project's scripts: they refuse the first time where it
// says so.
type gating struct {
	*agent
	refuses bool
	judged  *[][]byte
}

func (g gating) Gate(_ context.Context, req executors.Request, _ func(kind, message string)) executors.Result {
	for _, in := range req.Inputs {
		if in.Kind == artifacts.Knowledge {
			*g.judged = append(*g.judged, in.Content)
		}
	}
	if g.refuses && len(*g.judged) == 1 {
		return executors.Result{Status: executors.Completed, Kind: artifacts.Refusal, Artifact: []byte("---\nresult: failed\nchecks: failed\n---\n\n## Checks run by Reel\n\nhooks.consolidate: index.sh: fail (exited 1)\n")}
	}
	return executors.Result{Status: executors.Completed}
}

// No agent runs in the knowledge stage of a resolving run: what was read is its result, and the
// project's scripts judge that. Where they refuse it, its writer is asked and not the stage again.
func TestNoAgentSettlesTheKnowledgeOfAResolution(t *testing.T) {
	for _, refuses := range []bool{false, true} {
		t.Run(fmt.Sprint("refused ", refuses), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p := newResolving(t)
				for _, route := range p.source.Proc.Routes {
					for i := range route.Stages {
						route.Stages[i].Hooks = route.Stages[i].Name == process.Ship || route.Stages[i].Output == artifacts.Knowledge
					}
				}
				var judged [][]byte
				r := p.auto("a", nodes.Free)
				l := p.leader(p.store)
				l.Runtimes["claude-code"] = gating{p.agent, refuses, &judged}
				defer run(p.world, l)()
				p.until("looked at", func(o *outbox) bool { return o.looks > 0 })
				p.source.Settings = settings.Team{HooksConsolidate: []string{"index.sh"}}
				p.conflicts()
				settle()
				next, times := p.resolving(r), 1
				if refuses {
					times = 2
				}
				settled, wrote := 0, 0
				for _, req := range p.agent.requests() {
					if req.Run.ID == next.ID && req.Output == artifacts.Knowledge {
						settled++
					}
					if req.Run.ID == next.ID && req.Output == artifacts.Change {
						wrote++
					}
				}
				if next.Status != nodes.RunCompleted || settled != 0 || wrote != times || len(judged) != times {
					t.Fatalf("%s: an agent settled the knowledge %d times and wrote %d, the scripts judged %d", p.state(next.ID), settled, wrote, len(judged))
				}
				for _, sent := range judged {
					if c, err := artifacts.ParseChange(sent); err != nil || c.Patch != "patch of the resolution" {
						t.Errorf("judged %q, %v", sent, err)
					}
				}
			})
		})
	}
}

// added is the patch of a new file of one line.
func added(name, line string) string {
	return "diff --git a/" + name + " b/" + name + "\nnew file mode 100644\nindex " + strings.Repeat("0", 40) + ".." + strings.Repeat("1", 40) +
		"\n--- /dev/null\n+++ b/" + name + "\n@@ -0,0 +1 @@\n+" + line + "\n"
}

// A daemon that died with the tree made and nothing written leaves a tree of no run.
func TestATreeWithNoRunIsSweptAndTheConflictTakenUpAnew(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newResolving(t)
		r, stop := p.sent()
		stop()
		p.trees.list = append(p.trees.list, workspace.Tree{Run: "left", Path: "/work/trees/left"})
		p.conflicts()
		stop = p.daemon(p.store)
		defer stop()
		settle()
		if !slices.Contains(p.trees.gone(), "/work/trees/left") {
			t.Errorf("removed %q", p.trees.gone())
		}
		p.resolving(r)
	})
}

// A person's "Check again" after a resolution that came to nothing gives another, from the newer tip.
func TestCheckAgainTakesTheConflictUpFromTheNewerTip(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newResolving(t)
		p.holds = true
		r, stop := p.sent()
		defer stop()
		p.conflicts()
		time.Sleep(5 * time.Minute)
		synctest.Wait()
		failed := p.resolving(r)
		p.must(p.engine(p.store).Cancel(p.ctx, failed.ID, "no"))
		settle()
		newer := strings.Repeat("8", 40)
		p.holds = false
		p.outbox.set(func(o *outbox) { o.tip = newer })
		p.again(r.ID)
		settle()
		next := p.resolving(r)
		if next.ID == failed.ID || next.BaseCommit != newer || len(p.events(next.ID, lead.PullMerged)) != 1 {
			t.Errorf("%s from %s", p.state(next.ID), next.BaseCommit)
		}
	})
}

func TestAThirdConflictIsAPersonsMatter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newResolving(t)
		p.stays = true
		r, stop := p.sent()
		defer stop()
		p.conflicts()
		settle()
		var runs []nodes.Run
		p.read(func(tx nodes.Tx) (err error) { runs, err = tx.Runs(nodes.RunFilter{}); return err })
		if len(runs) != 3 || runs[1].Previous != r.ID || runs[2].Previous != runs[1].ID {
			t.Fatalf("%d runs", len(runs))
		}
		third := runs[2]
		p.ends(third.ID, nodes.LeftResolvedOften([]string{"code.go"}))
	})
}

// A power cut in the resolving run repeats its attempt on the files the stage found: those of the merge.
func TestACutResolutionIsRepeatedOnTheMergedFiles(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newResolving(t)
		p.holds = true
		r := p.auto("a", nodes.Free)
		first := &mortal{Store: p.store}
		stop := p.daemon(first)
		p.until("looked at", func(o *outbox) bool { return o.looks > 0 })
		p.conflicts()
		time.Sleep(5 * time.Minute)
		synctest.Wait()
		next := p.resolving(r)
		first.kill()
		stop()
		p.holds = false
		p.half()
		stop = p.daemon(p.store)
		defer stop()
		settle()
		p.repeatedOnce(next.ID, "after the cut")
	})
}

// Merged by hand while the resolving run works: the merge is the old run's, and the new one is stopped.
func TestAMergeByHandStopsTheResolvingRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newResolving(t)
		p.holds = true
		r, stop := p.sent()
		defer stop()
		p.conflicts()
		time.Sleep(5 * time.Minute)
		synctest.Wait()
		next := p.resolving(r)
		p.outbox.set(func(o *outbox) { o.state.Merged = true })
		time.Sleep(time.Hour)
		synctest.Wait()
		if p.run(next.ID).Status != nodes.RunCancelled || len(p.events(r.ID, lead.PullMerged)) != 1 || len(p.events(r.ID, nodes.TaskClosed)) != 1 {
			t.Errorf("%s, %v, closed %v", p.state(next.ID), p.events(r.ID, "pull."), p.events(r.ID, nodes.TaskClosed))
		}
	})
}
