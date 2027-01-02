package lead_test

import (
	"context"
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
)

// released is the tree of a release's run as its change leaves it.
type released struct {
	releaseBase
	document *string
}

func (r released) InTree(_ context.Context, _, name string) ([]byte, bool, error) {
	if name == artifacts.ReleaseRulesFile {
		return []byte(*r.document), *r.document != "", nil
	}
	text, ok := map[string]string{"VERSION": "1.1.0\n1.2.0\n", "CHANGES.txt": "Release 1.1.0\n"}[name]
	return []byte(text), ok, nil
}

// releasesBy has the agent ask which number, and report the change as a release's is reported. next
// answers everything else, where it is not nil.
func (w *world) releasesBy(next func(executors.Request) turn) {
	report := "## Release\n\n```json\n" + `{"number":"1.1.0","section":"Release 1.1.0","changes":[{"change":"` +
		strings.Repeat("c", 40) + `","left_out":"unseen"},{"change":"` + strings.Repeat("d", 40) + `","left_out":"unseen"}]}` + "\n```\n"
	change, err := artifacts.EncodeChange(artifacts.ChangeContent{Summary: report, Base: base, Tree: base, Patch: "p"})
	w.must(err)
	w.agent.do = func(req executors.Request) turn {
		answered := slices.ContainsFunc(req.Inputs, func(in executors.Input) bool { return in.Kind == artifacts.Answers })
		result := func(kind artifacts.Kind, content []byte) turn {
			return turn{result: &executors.Result{Status: executors.Completed, Kind: kind, Artifact: content, Usage: usage}}
		}
		switch {
		case req.Output == artifacts.Specification && !answered:
			return result(artifacts.Questions, []byte(`{"questions":[{"id":"release_number","text":"Which?","options":["1.1.0","2.0.0"],"recommended":"1.1.0","reason":"new"}]}`))
		case req.Output == artifacts.Change:
			return result(req.Output, change)
		case next != nil:
			return next(req)
		}
		return turn{}
	}
}

// sendingRelease runs a release up to the question before its send, the number answered. tip is
// Reel's copy of the default branch, which is what the forge says it holds.
func sendingRelease(t *testing.T, then func(*preparing, nodes.Run), before ...func(*preparing)) (p *preparing, r nodes.Run, tip *bases, stop func()) {
	t.Helper()
	p, r, tip, _, stop = askingRelease(t, then, before...)
	p.must(p.engine(p.store).Answer(p.ctx, r.ID, []artifacts.Answer{{ID: "release_number", Choice: "1.1.0"}}))
	p.waitingToSend(r)
	return p, r, tip, stop
}

// askingRelease runs a release up to the question which number it gets; l is the leader that works on it.
func askingRelease(t *testing.T, then func(*preparing, nodes.Run), before ...func(*preparing)) (p *preparing, r nodes.Run, tip *bases, l *lead.Leader, stop func()) {
	t.Helper()
	p = newPreparing(t)
	route := processtest.Shipping(process.T2)
	route.Stages[2].Checks = true
	p.source.Proc.Release = route
	for _, s := range route.Stages {
		p.source.Proc.Instructions[s.InstructionVersion] = processtest.Instruction(s.Name)
	}
	for _, change := range before {
		change(p)
	}
	r, err := p.prepare(p.ask)
	p.must(err)
	p.document = p.told(r.ID).Document
	p.outbox.state.Passed = 1
	p.releasesBy(nil)
	if then != nil {
		then(p, r)
	}
	tip = &bases{commit: base}
	l = p.leading()
	l.Bases, l.Engine.Files = tip, released{p.files, &p.document}
	stop = run(p.world, l)
	settle()
	return p, r, tip, l, stop
}

// sender is the engine a yes goes to: tip is what the forge gives as the default branch.
func (p *preparing) sender(tip *bases) *nodes.Engine {
	e := p.engine(p.store)
	e.Branch = tip.Fresh
	return e
}

// yes is the person's to the notes: it sends and merges.
func (p *preparing) yes(r nodes.Run) {
	p.t.Helper()
	if !p.mergesOnYes(r.ID) {
		p.t.Error("the yes to a release does not name its merge")
	}
	p.must(p.sender(&bases{commit: base}).Send(p.ctx, r.ID, digest, p.mergesOnYes(r.ID)))
}

// One yes to the notes is the yes to the merge: nothing more is asked, of the raised version neither.
func TestOneYesReleases(t *testing.T) {
	for name, version := range map[string]artifacts.VersionChange{"no raise seen": {Known: true}, "a raise": {Known: true, File: "VERSION", Old: "1.0.0", New: "1.1.0"}} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p, r, _, stop := sendingRelease(t, func(p *preparing, r nodes.Run) {
					p.outbox.state.Head = release
					p.raises(r.Task, version)
					p.releasesBy(p.agent.do)
				})
				defer stop()
				p.yes(r)
				settle()
				p.mergedUnasked(r.ID)
			})
		})
	}
}

// With anything on the branch after the run's base the release is not merged, and looking again
// changes nothing of that. A branch behind is never brought up to date.
func TestAReleaseIsNotMergedPastTheBranch(t *testing.T) {
	for name, change := range map[string]func(*preparing, *bases){
		"the branch moved on":   func(_ *preparing, tip *bases) { tip.commit = other[:40] },
		"the request is behind": func(p *preparing, _ *bases) { p.outbox.state.Behind = true },
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p, r, tip, stop := sendingRelease(t, nil)
				defer stop()
				tip.mu.Lock()
				change(p, tip)
				tip.mu.Unlock()
				p.yes(r)
				settle()
				p.left(r.ID, "after the notes")
				if len(p.outbox.updates) != 0 {
					t.Errorf("updated %v", p.outbox.updates)
				}
				left := p.events(r.ID, lead.PullLeft)
				if len(left) == 0 {
					return
				}
				p.must(p.engine(p.store).CheckAgain(p.ctx, r.ID, left[0].Seq))
				settle()
				if len(p.outbox.merged) != 0 || len(p.events(r.ID, lead.PullLeft)) != 2 {
					t.Errorf("merged %v after looking again: %s", p.outbox.merged, p.state(r.ID))
				}
			})
		})
	}
}

// No word of the forge on the branch is not "nothing new": nothing is merged until there is one.
func TestAReleaseWaitsForTheForgesWordOnTheBranch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, r, tip, stop := sendingRelease(t, nil)
		defer stop()
		tip.mu.Lock()
		tip.err = errors.New("no network")
		tip.mu.Unlock()
		p.yes(r)
		settle()
		if len(p.outbox.merged) != 0 || len(p.events(r.ID, lead.PullLeft)) != 0 {
			t.Fatalf("merged %v: %s", p.outbox.merged, p.state(r.ID))
		}
		tip.mu.Lock()
		tip.err = nil
		tip.mu.Unlock()
		settle()
		p.mergedUnasked(r.ID)
	})
}

// A request somebody merged by hand is merged, whatever joined the branch since.
func TestAReleaseMergedByHandIsMerged(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, r, tip, stop := sendingRelease(t, nil)
		defer stop()
		tip.mu.Lock()
		tip.commit = other[:40]
		tip.mu.Unlock()
		p.outbox.set(func(o *outbox) { o.state.Merged = true })
		p.yes(r)
		settle()
		if len(p.events(r.ID, lead.PullMerged)) != 1 || len(p.outbox.merged) != 0 {
			t.Errorf("%s", p.state(r.ID))
		}
	})
}
