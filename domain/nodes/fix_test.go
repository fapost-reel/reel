package nodes_test

import (
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/settings"
)

// fix starts the run of a small fix of a new task, in a tree of its own.
func (h *harness) fix(id string) nodes.Run {
	h.Helper()
	h.must(h.engine.CreateTask(h.ctx, h.project, nodes.NewTask{ID: id, Title: id, Class: process.T0}))
	chosen, err := h.engine.PrepareFix(h.ctx, h.project, id, "abc")
	h.must(err)
	r, err := h.engine.StartFix(h.ctx, h.project, id, chosen, "/work/trees/"+id, nodes.Begun{Level: reach.Merge})
	h.must(err)
	return r
}

// fixes gives the harness the route of a small fix, whose checks Reel runs when checked.
func (h *harness) fixes(checked bool) {
	route := processtest.Shipping(process.T0)
	for i, stage := range route.Stages {
		route.Stages[i].Checks = checked && stage.Output == artifacts.Verification
	}
	h.source.Proc.Routes[process.T0] = route
	h.source.Settings = settings.Team{Profiles: []string{"generic", "go"}}
}

// A fix is the person's: it takes no slot, and after an answer it goes on rather than wait for one.
func TestAFixTakesNoSlot(t *testing.T) {
	h := newHarness(t, nodes.Free)
	h.fixes(true)
	h.must(h.engine.SetParallel(h.ctx, h.project, 1))
	r := h.fix("a")
	if !r.Fix || r.Mode != nodes.Manual || r.InCheckout() {
		t.Fatalf("%+v", r)
	}
	// The one place is free for the autopilot.
	h.auto("b")
	h.must(h.engine.Pause(h.ctx, r.ID, "wait"))
	if got := h.run(r.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedPaused {
		t.Fatalf("%s %s", got.Status, got.Need)
	}
	h.must(h.engine.Resume(h.ctx, r.ID, ""))
	if got := h.run(r.ID); got.Status != nodes.RunRunning {
		t.Errorf("%s after the answer", got.Status)
	}
}

// A yes names the merge only where Reel checked the work itself at the level Merge.
func TestWhenAYesToSendIsToTheMergeToo(t *testing.T) {
	for name, c := range map[string]struct {
		checked bool
		level   reach.Level
		merges  bool
	}{
		"checked by Reel": {true, reach.Merge, true},
		"not checked":     {false, reach.Merge, false},
		"a nearer level":  {true, reach.PullRequest, false},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, nodes.Off)
			h.fixes(c.checked)
			r := h.fix("a")
			verification := output(artifacts.Verification)
			if !c.checked {
				// The word of the agent alone: Reel ran nothing.
				verification.Artifact = []byte("---\nresult: passed\njudged: 1\n---\n\n## Judged\n\n" + proofRow + "\n")
				verification.Checked = false
			}
			for _, res := range []executors.Result{output(artifacts.Specification), output(artifacts.Change), verification, output(artifacts.Knowledge)} {
				h.end(r.ID, res)
			}
			h.must(h.engine.SetReach(h.ctx, h.project, c.level))
			if _, _, held, err := h.engine.ClaimShip(h.ctx, h.node(r.ID).ID, nodes.Previewed{}); err != nil || !held {
				t.Fatalf("%v %v", held, err)
			}
			got, err := h.engine.MergesOnYes(h.ctx, r.ID)
			h.must(err)
			if got != c.merges {
				t.Fatalf("merges %v", got)
			}
			shown := strings.Repeat("a", 64)
			if err := h.engine.Send(h.ctx, r.ID, shown, !c.merges); !refused(err) {
				t.Fatalf("a yes to what was not shown: %v", err)
			}
			h.must(h.engine.Send(h.ctx, r.ID, shown, c.merges))
		})
	}
}

// A fix whose class is raised goes on as a fix in its tree, and above T0 its yes names no merge.
func TestAFixOfARaisedClassStaysAFix(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.source.Proc = processtest.Gated()
	r := h.fix("a")
	h.done("class: T1")
	if got := h.run(r.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedClass {
		t.Fatalf("%s %s", got.Status, got.Need)
	}
	h.must(h.engine.ConfirmClass(h.ctx, r.ID, true))
	next := h.last()
	if next.ID == r.ID || next.Class != process.T1 || !next.Fix || next.InCheckout() || next.Tree != r.Tree {
		t.Fatalf("%+v", next)
	}
	if merges, err := h.engine.MergesOnYes(h.ctx, next.ID); err != nil || merges {
		t.Errorf("%v %v", merges, err)
	}
}
