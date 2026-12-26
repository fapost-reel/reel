package lead_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
	"github.com/fapost-reel/reel/domain/reach"
	releasing "github.com/fapost-reel/reel/domain/release"
)

// writtenAgain gives the project the route that writes notes again: the fixture's without the
// analysis and without the knowledge.
func writtenAgain(p *preparing) {
	route := processtest.Shipping(process.T2)
	route.Version, route.NoKnowledge = "again/fixture", true
	route.Stages = slices.DeleteFunc(route.Stages, func(s process.Stage) bool { return s.Name == "analyze" || s.Name == "consolidate" })
	for i := range route.Stages {
		route.Stages[i].Inputs = slices.DeleteFunc(slices.Clone(route.Stages[i].Inputs), func(k artifacts.Kind) bool {
			return k == artifacts.Specification || k == artifacts.Knowledge
		})
	}
	// Its verification is Reel's own, as the first route's is in these tests.
	route.Stages[1].Checks = true
	p.source.Proc.ReleaseAgain = route
}

// report is a change of a release's run that names every commit, each left out for why.
func (w *world) report(number, why string, commits ...string) turn {
	var changes []string
	for _, c := range commits {
		changes = append(changes, `{"change":"`+strings.Repeat(c, 40)+`","left_out":"`+why+`"}`)
	}
	summary := "## Release\n\n```json\n" + `{"number":"` + number + `","section":"Release 1.1.0","changes":[` + strings.Join(changes, ",") + "]}\n```\n"
	content, err := artifacts.EncodeChange(artifacts.ChangeContent{Summary: summary, Base: base, Tree: base, Patch: "p"})
	w.must(err)
	return turn{result: &executors.Result{Status: executors.Completed, Kind: artifacts.Change, Artifact: content, Usage: usage}}
}

// merged puts one more change on the default branch and makes the agent report all three.
func (p *preparing) mergedSince(tip *bases) {
	tip.mu.Lock()
	tip.commit = other[:40]
	tip.mu.Unlock()
	since := &p.origin.since
	since.Tip = other[:40]
	since.Commits = append([]releasing.Commit{{SHA: strings.Repeat("e", 40), Parents: []string{"a", "b"}, Subject: "Merge pull request #3 from o/third", Body: "Third"}}, since.Commits...)
	before := p.agent.do
	p.agent.do = func(req executors.Request) turn {
		if req.Output == artifacts.Change {
			return p.report("1.1.0", "unseen", "c", "d", "e")
		}
		return before(req)
	}
}

// again is the run that replaced r, as the press on the page makes it.
func (p *preparing) again(l *lead.Leader, r nodes.Run) nodes.Run {
	p.t.Helper()
	next, err := l.AddToNotes(p.ctx, p.project, r.ID, nil)
	p.must(err)
	return next
}

// led is a release that waits to be sent with the leader that works on it.
func led(t *testing.T, then func(*preparing, nodes.Run)) (p *preparing, r nodes.Run, tip *bases, l *lead.Leader, stop func()) {
	t.Helper()
	p, r, tip, first := sendingRelease(t, then, writtenAgain)
	first()
	l = p.leading()
	l.Bases, l.Engine.Files = tip, released{p.files, &p.document}
	return p, r, tip, l, p.started(l)
}

// started runs the leader and returns once the sweep of its start is over: leading says that it is, so
// a press would else go ahead of it and lose its new tree.
func (p *preparing) started(l *lead.Leader) (stop func()) {
	stop = run(p.world, l)
	synctest.Wait()
	return stop
}

func (p *preparing) untouched(r nodes.Run, status nodes.RunStatus) {
	p.t.Helper()
	if got := p.run(r.ID); got.Status != status || len(p.runs()) != 1 {
		p.t.Errorf("%d runs, the old one %s", len(p.runs()), p.state(r.ID))
	}
}

// The sweep of a start takes a tree that has no run for one that was left, and the new tree has none for
// a moment. So a press that comes in the middle of it makes nothing, and one after it keeps its tree.
func TestAReleaseIsNotWrittenAgainWhileAStartSweeps(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, r, tip, first := sendingRelease(t, nil, writtenAgain)
		first()
		p.mergedSince(tip)
		// Not as leading gives it: only its own Run says that the sweep is over.
		l := p.leader(p.store)
		l.Releases, l.Bases, l.Engine.Files = p.origin, tip, released{p.files, &p.document}
		pressed, made := false, len(p.trees.made())
		p.trees.listing = func() {
			if pressed {
				return
			}
			pressed = true
			if next, err := l.AddToNotes(p.ctx, p.project, r.ID, nil); err == nil || len(p.trees.made()) != made {
				t.Errorf("pressed during the sweep: %v, %s, trees %q", err, next.ID, p.trees.made())
			}
		}
		stop := run(p.world, l)
		defer func() { stop() }()
		synctest.Wait()
		if !pressed {
			t.Fatal("nothing was swept")
		}
		next := p.again(l, r)
		p.waitingToSend(next)
		stop()
		stop = p.started(p.leading())
		if gone := p.trees.gone(); slices.Contains(gone, next.Tree) || p.run(next.ID).Status != nodes.RunWaiting {
			t.Errorf("%s, removed %q", p.state(next.ID), gone)
		}
	})
}

// The notes written again take the place of the ones that wait: a short run from the branch as it
// is, told what was written before, which asks no number again and waits for its own yes.
func TestAddingToTheNotesReplacesTheWaitingRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, r, tip, l, stop := led(t, nil)
		defer func() { stop() }()
		p.mergedSince(tip)
		next := p.again(l, r)
		if old := p.run(r.ID); old.Status != nodes.RunSuperseded || next.Previous != r.ID || next.BaseCommit != other[:40] || next.Tree == r.Tree {
			t.Fatalf("%s; %+v", p.state(r.ID), next)
		}
		if list := p.nodesOf(r.ID); !list[len(list)-1].Status.Finished() {
			t.Errorf("the old run's last stage is left %s", list[len(list)-1].Status)
		}
		told := p.told(next.ID)
		if len(told.Changes) != 3 || told.Earlier == nil || told.Earlier.Report.Number != "1.1.0" || len(told.Earlier.Report.Changes) != 2 || told.Earlier.Request != "" {
			t.Fatalf("told %+v %+v", told, told.Earlier)
		}
		p.waitingToSend(next)
		var stages []string
		for _, n := range p.nodesOf(next.ID) {
			stages = append(stages, n.Stage)
		}
		if !slices.Equal(stages, []string{"implement", "verify", "ship"}) || !p.mergesOnYes(next.ID) {
			t.Errorf("%v, one yes %v", stages, p.mergesOnYes(next.ID))
		}
		// A restart finds no class to write for it.
		stop()
		restarted := p.leading()
		restarted.Bases, restarted.Engine.Files = tip, released{p.files, &p.document}
		stop = run(p.world, restarted)
		settle()
		if !slices.Contains(p.trees.removed, r.Tree) || slices.Contains(p.trees.removed, next.Tree) {
			t.Errorf("removed %v", p.trees.removed)
		}
		if said := append(p.events(next.ID, "task.class_written"), p.events(next.ID, "task.class_not_written")...); len(said) != 0 {
			t.Errorf("%+v", said)
		}
	})
}

// The text of rules the branch never got goes on into the notes written again, which are held to
// it like the first.
func TestAddingKeepsTheRulesTheBranchDoesNotHave(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, r, tip, first := sendingRelease(t, nil, writtenAgain, func(p *preparing) {
			delete(p.files, artifacts.ReleaseRulesFile)
			p.ask.Rules = &releasing.Rules{Number: "VERSION", Notes: "CHANGES.txt", Tag: "vX.Y.Z by a person"}
			p.ask.Raises = "a feature raises the middle part"
		})
		first()
		l := p.leading()
		l.Bases, l.Engine.Files = tip, released{p.files, &p.document}
		stop := p.started(l)
		defer stop()
		p.mergedSince(tip)
		next := p.again(l, r)
		if got := p.told(next.ID).Document; got == "" || got != p.document {
			t.Errorf("%q, the first was told %q", got, p.document)
		}
		p.waitingToSend(next)
	})
}

// Whatever refuses the new run, the old one stays as it is and waits.
func TestAFailedAddingLeavesTheOldRunWaiting(t *testing.T) {
	for name, c := range map[string]struct {
		break_ func(*preparing, *bases, *lead.Leader, nodes.Run)
		why    string
	}{
		"nothing more was merged": {func(p *preparing, tip *bases, _ *lead.Leader, _ nodes.Run) {
			tip.commit, p.origin.since.Tip = base, base
		}, "nothing more was merged"},
		"the branch cannot be read": {func(p *preparing, _ *bases, _ *lead.Leader, _ nodes.Run) {
			p.origin.err = errors.New("no network")
		}, "no network"},
		"no route": {func(p *preparing, _ *bases, _ *lead.Leader, _ nodes.Run) {
			p.source.Proc.ReleaseAgain = process.Route{}
		}, "no route"},
		"no tree": {func(p *preparing, _ *bases, _ *lead.Leader, _ nodes.Run) {
			p.trees.createErr = errors.New("disk is full")
		}, "disk is full"},
		"the level moved while it was made": {func(p *preparing, _ *bases, _ *lead.Leader, _ nodes.Run) {
			p.trees.creating = func() { p.reach(reach.Branch) }
		}, "level"},
		"another release before this one": {func(p *preparing, _ *bases, _ *lead.Leader, _ nodes.Run) {
			p.origin.since.Tag.Number, p.origin.since.Tag.Name = "1.0.5", "v1.0.5"
		}, "last release"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p, r, tip, l, stop := led(t, nil)
				defer func() { stop() }()
				p.mergedSince(tip)
				c.break_(p, tip, l, r)
				_, err := l.AddToNotes(p.ctx, p.project, r.ID, nil)
				if err == nil || !strings.Contains(err.Error(), c.why) {
					t.Errorf("want %q: %v", c.why, err)
				}
				p.untouched(r, nodes.RunWaiting)
				if got := p.run(r.ID); got.Need != nodes.NeedSend {
					t.Errorf("%s", p.state(r.ID))
				}
			})
		})
	}
}

// A yes that lands while the new run is being made wins: nothing is replaced.
func TestAYesWhileTheNotesAreAddedKeepsTheRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, r, tip, l, stop := led(t, nil)
		defer func() { stop() }()
		p.mergedSince(tip)
		p.trees.creating = func() { p.must(p.sender(&bases{commit: base}).Send(p.ctx, r.ID, digest, true)) }
		if _, err := l.AddToNotes(p.ctx, p.project, r.ID, nil); !errors.Is(err, nodes.ErrRefused) {
			t.Errorf("%v", err)
		}
		if got := p.run(r.ID); got.Status == nodes.RunSuperseded || len(p.runs()) != 1 {
			t.Errorf("%d runs, %s", len(p.runs()), p.state(r.ID))
		}
	})
}

// A run whose send was refused waits at ship; its notes are written again like those that wait to
// be sent.
func TestAddingAfterAFailedSend(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, r, tip, l, stop := led(t, func(p *preparing, _ nodes.Run) {
			before := p.agent.do
			p.releasesBy(func(req executors.Request) turn {
				if req.Output == artifacts.PullRequest {
					return turn{result: &executors.Result{Status: executors.Failed, Usage: usage}}
				}
				return before(req)
			})
		})
		defer func() { stop() }()
		p.yes(r)
		settle()
		if got := p.run(r.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedAttempts {
			t.Fatalf("%s", p.state(r.ID))
		}
		p.mergedSince(tip)
		if next := p.again(l, r); next.Previous != r.ID || p.run(r.ID).Status != nodes.RunSuperseded {
			t.Errorf("%s; %+v", p.state(r.ID), next)
		}
	})
}

// A request left open because more was merged: the new run is told its address, and a run that was
// replaced is not replaced twice.
func TestAddingAfterTheRequestWasLeft(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, r, tip, l, stop := led(t, nil)
		defer func() { stop() }()
		p.mergedSince(tip)
		p.yes(r)
		settle()
		p.left(r.ID, nodes.LeftMoved)
		next := p.again(l, r)
		if told := p.told(next.ID); told.Earlier == nil || told.Earlier.Request == "" {
			t.Errorf("%+v", told.Earlier)
		}
		if _, err := l.AddToNotes(p.ctx, p.project, r.ID, nil); err == nil || !strings.Contains(err.Error(), "written again already") {
			t.Errorf("%v", err)
		}
		// The one that runs is not one to add to.
		if _, err := l.AddToNotes(p.ctx, p.project, next.ID, nil); !errors.Is(err, nodes.ErrRefused) {
			t.Errorf("%v", err)
		}
	})
}

// A release that was merged, or may have been, is not written again.
func TestAddingIsRefusedToWhatIsOrMayBeMerged(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*preparing)
		then   func(*preparing, nodes.Run)
	}{
		"merged": {func(*preparing) {}, func(*preparing, nodes.Run) {}},
		"may be merged": {func(p *preparing) { p.outbox.set(func(o *outbox) { o.state.Passed, o.state.Pending = 0, 1 }) },
			func(p *preparing, r nodes.Run) {
				p.must(p.engine(p.store).Pull(p.ctx, r.ID, false, "it may have been merged: you held it, and GitHub could not be asked"))
			}},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p, r, tip, l, stop := led(t, nil)
				defer func() { stop() }()
				c.change(p)
				p.yes(r)
				settle()
				c.then(p, r)
				p.mergedSince(tip)
				if _, err := l.AddToNotes(p.ctx, p.project, r.ID, nil); !errors.Is(err, nodes.ErrRefused) {
					t.Errorf("%v", err)
				}
				if len(p.runs()) != 1 {
					t.Errorf("%d runs", len(p.runs()))
				}
			})
		})
	}
}

// Whatever left the request open, more on the branch is added to the notes.
func TestAddingAfterAnyEndThatLeftTheRequestOpen(t *testing.T) {
	for name, state := range map[string]func(*outbox){
		"closed":         func(o *outbox) { o.state.Closed = true },
		"a check failed": func(o *outbox) { o.state.Passed, o.state.Failed = 0, 1 },
		"a conflict":     func(o *outbox) { o.state.Conflict = true },
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p, r, tip, l, stop := led(t, nil)
				defer func() { stop() }()
				p.outbox.set(state)
				p.mergedSince(tip)
				p.yes(r)
				settle()
				if len(p.events(r.ID, lead.PullLeft)) != 1 {
					t.Fatalf("%+v", p.events(r.ID, "pull."))
				}
				if next := p.again(l, r); next.Previous != r.ID {
					t.Errorf("%+v", next)
				}
			})
		})
	}
}

// What the person answered stands for the notes written again, also where the branch now has a
// document of rules that cannot be read.
func TestAddingOverAnUnreadableDocumentUsesWhatWasAnswered(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, r, tip, first := sendingRelease(t, nil, writtenAgain, func(p *preparing) {
			delete(p.files, artifacts.ReleaseRulesFile)
			p.ask.Rules = &releasing.Rules{Number: "VERSION", Notes: "CHANGES.txt", Tag: "vX.Y.Z by a person"}
			p.ask.Raises = "a feature raises the middle part"
		})
		first()
		p.files[artifacts.ReleaseRulesFile] = "somebody's words\n"
		l := p.leading()
		l.Bases, l.Engine.Files = tip, released{p.files, &p.document}
		stop := p.started(l)
		defer stop()
		p.mergedSince(tip)
		next := p.again(l, r)
		if got := p.told(next.ID); got.Document != p.document || got.Rules.Notes != "CHANGES.txt" {
			t.Errorf("%+v", got)
		}
	})
}

// The number stays the one a person chose. When the new changes call for another, the run asks, and
// the newest answer is the one the report is held to.
func TestTheNumberOfNotesWrittenAgain(t *testing.T) {
	question := `{"questions":[{"id":"release_number","text":"Which?","options":["1.2.0","1.1.0"],"recommended":"1.2.0","reason":"a feature came"}]}`
	for name, asks := range map[string]bool{"asked anew": true, "changed without asking": false} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p, r, tip, l, stop := led(t, nil)
				defer func() { stop() }()
				p.mergedSince(tip)
				before := p.agent.do
				p.agent.do = func(req executors.Request) turn {
					if req.Output != artifacts.Change {
						return before(req)
					}
					if asks && !slices.ContainsFunc(req.Inputs, func(in executors.Input) bool { return in.Kind == artifacts.Answers }) {
						return turn{result: &executors.Result{Status: executors.Completed, Kind: artifacts.Questions, Artifact: []byte(question), Usage: usage}}
					}
					return p.report("1.2.0", "unseen", "c", "d", "e")
				}
				next := p.again(l, r)
				settle()
				if !asks {
					if got := p.run(next.ID); got.Need != nodes.NeedAttempts {
						t.Errorf("a number nobody chose: %s", p.state(next.ID))
					}
					return
				}
				p.must(p.engine(p.store).Answer(p.ctx, next.ID, []artifacts.Answer{{ID: "release_number", Choice: "1.2.0"}}))
				p.waitingToSend(next)
			})
		})
	}
}

// A first release written again counts from where it counted, not from the beginning of the branch.
func TestAFirstReleaseWrittenAgainCountsFromTheSameCommit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, r, tip, first := sendingRelease(t, func(p *preparing, _ nodes.Run) {
			before := p.agent.do
			p.agent.do = func(req executors.Request) turn {
				if req.Output == artifacts.Change {
					return p.report("1.1.0", "unseen", "c")
				}
				return before(req)
			}
		}, writtenAgain, func(p *preparing) {
			p.origin.since.Release, p.origin.since.Tag = "", releasing.Tag{}
			p.ask.From = strings.Repeat("d", 40)
		})
		first()
		l := p.leading()
		l.Bases, l.Engine.Files = tip, released{p.files, &p.document}
		stop := p.started(l)
		defer stop()
		p.mergedSince(tip)
		p.agent.do = func(req executors.Request) turn {
			if req.Output == artifacts.Change {
				return p.report("1.1.0", "unseen", "c", "e")
			}
			return turn{}
		}
		next := p.again(l, r)
		var changes []string
		for _, c := range p.told(next.ID).Changes {
			changes = append(changes, c.Commit[:1])
		}
		if !slices.Equal(changes, []string{"e", "c"}) {
			t.Errorf("%v", changes)
		}
	})
}

// A run that stopped before its notes were written has none to write again.
func TestAddingIsRefusedToARunStoppedBeforeItsSend(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newPreparing(t)
		writtenAgain(p)
		r, err := p.prepare(lead.ReleaseAsk{})
		p.must(err)
		p.agent.do = func(executors.Request) turn {
			return turn{result: &executors.Result{Status: executors.Failed, Usage: usage}}
		}
		l := p.leading()
		tip := &bases{commit: base}
		l.Bases = tip
		stop := run(p.world, l)
		defer stop()
		settle()
		if got := p.run(r.ID); got.Need != nodes.NeedAttempts {
			t.Fatalf("%s", p.state(r.ID))
		}
		tip.mu.Lock()
		tip.commit = other[:40]
		tip.mu.Unlock()
		p.origin.since.Tip = other[:40]
		if _, err := l.AddToNotes(p.ctx, p.project, r.ID, nil); err == nil || !strings.Contains(err.Error(), "only while they wait") {
			t.Errorf("%v", err)
		}
	})
}
