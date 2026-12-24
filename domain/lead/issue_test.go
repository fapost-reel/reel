package lead_test

import (
	"testing"
	"testing/synctest"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
)

// A repeated send has to make the commit and the title of the first, so the issue is the run's and
// not what the task's state says by then.
func TestARepeatedShipSendsTheSameIssue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.tasks.Pattern = "[A-Z]+-[0-9]+"
		w.reach(reach.Ask)
		w.agent.do = func(req executors.Request) turn {
			if req.Stage == process.Ship && len(w.shipped()) == 1 {
				return turn{result: &executors.Result{Status: executors.Failed, Failure: executors.Failure{Kind: executors.Network, Message: "no"}}}
			}
			return turn{}
		}
		r := w.manual("SRD-1-fix")
		stop := w.daemon(w.store)
		defer stop()
		settle()
		w.send(r.ID, digest)
		settle()
		w.tasks.SetIssue("SRD-1-fix", "SRD-2")
		w.must(w.engine(w.store).Repeat(w.ctx, r.ID))
		settle()
		sent := w.shipped()
		if len(sent) != 2 || w.run(r.ID).Status != nodes.RunCompleted {
			t.Fatal(w.state(r.ID))
		}
		for _, req := range append(sent, w.outbox.previews...) {
			if req.Run.Issue != "SRD-1" {
				t.Errorf("%s was told %q", req.Stage, req.Run.Issue)
			}
		}
	})
}

// The run that replaces one with no class is the same work.
func TestTheSuccessorOfARunKeepsItsIssue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.tasks.Pattern = "[A-Z]+-[0-9]+"
		w.classless("SRD-1-fix")
		w.enqueue("SRD-1-fix", 3)
		w.autopilot(nodes.Free)
		stop := w.daemon(w.store)
		defer stop()
		settle()
		runs := w.runs()
		if len(runs) != 2 || runs[0].Issue != "SRD-1" || runs[1].Issue != "SRD-1" {
			t.Fatalf("%+v", runs)
		}
		if sent := w.shipped(); len(sent) != 1 || sent[0].Run.Issue != "SRD-1" {
			t.Errorf("%+v", sent)
		}
	})
}
