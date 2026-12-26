package sqlite

import (
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
	"github.com/fapost-reel/reel/domain/reach"
)

// The account is the person's choice, kept over a restart; what else was written stays as it was.
func TestTheAccountOfAProject(t *testing.T) {
	f := newFixture(t)
	if f.project.Account != "" {
		t.Fatalf("a new project has the account %q", f.project.Account)
	}
	f.must(f.engine.SetAccount(f.ctx, f.project.ID, "octocat"))
	f.must(f.engine.SetAccount(f.ctx, f.project.ID, "octocat"))
	_ = f.store.Close()
	f.store, f.engine = engineOn(t, f.dir)
	var p nodes.Project
	var chosen []journal.Event
	f.must(f.store.Read(f.ctx, func(tx nodes.Tx) (err error) {
		if p, err = tx.Project(f.project.ID); err != nil {
			return err
		}
		events, err := tx.Events(0, 0)
		for _, e := range events {
			if e.Type == "project.account" {
				chosen = append(chosen, e)
			}
		}
		return err
	}))
	if p.Account != "octocat" || p.Path != f.project.Path || len(chosen) != 1 || chosen[0].Actor != journal.Person || chosen[0].Reason != "octocat" {
		t.Errorf("%+v, events %+v", p, chosen)
	}
}

// The level of a project and the one a run was pinned to outlive a restart, and so does the stop
// before a ship with the yes given to it.
func TestTheLevelAndTheYes(t *testing.T) {
	f := newFixture(t)
	if f.project.Reach != reach.Default {
		t.Fatalf("a new project has the level %q", f.project.Reach)
	}
	source := processtest.New()
	source.Proc.Routes[process.T1] = processtest.Shipping(process.T1)
	f.engine.Source = source
	f.must(f.engine.SetReach(f.ctx, f.project.ID, reach.Ask))
	run := f.manual("a")
	for _, kind := range []artifacts.Kind{artifacts.Specification, artifacts.Change, artifacts.Verification, artifacts.Knowledge} {
		f.must(f.engine.Finish(f.ctx, f.claim(run.ID).ID, output(kind)))
	}
	_, _, held, err := f.engine.ClaimShip(f.ctx, f.node(run.ID).ID, nodes.Previewed{})
	f.must(err)
	if !held {
		t.Fatal("not held")
	}
	f.must(f.engine.SetReach(f.ctx, f.project.ID, reach.Merge))
	_ = f.store.Close()
	f.store, f.engine = engineOn(t, f.dir)
	var r nodes.Run
	var p nodes.Project
	f.read(func(tx nodes.Tx) (err error) {
		if r, err = tx.Run(run.ID); err != nil {
			return err
		}
		p, err = tx.Project(f.project.ID)
		return err
	})
	if r.Reach != reach.Ask || p.Reach != reach.Merge || r.Status != nodes.RunWaiting || r.Need != nodes.NeedSend {
		t.Fatalf("run %q %s %s, project %q", r.Reach, r.Status, r.Need, p.Reach)
	}
	yes := strings.Repeat("a", 64)
	f.must(f.engine.Send(f.ctx, run.ID, yes, false))
	a, sent, held, err := f.engine.ClaimShip(f.ctx, f.node(run.ID).ID, nodes.Previewed{})
	f.must(err)
	if held || a.ID == "" || sent != (nodes.Sent{To: reach.PullRequest, Shown: yes}) {
		t.Errorf("%v %+v %+v", held, a, sent)
	}
}
