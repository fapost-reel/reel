package lead_test

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
	"github.com/fapost-reel/reel/domain/settings"
)

// The mark of the stage whose red checks are compared reaches what runs the checks.
func TestTheChecksAreToldToCompare(t *testing.T) {
	for name, marked := range map[string]bool{"marked": true, "begun before": false} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := checking(t)
				route := w.source.Proc.Routes[process.T1]
				for i := range route.Stages {
					route.Stages[i].Compares = marked && route.Stages[i].Checks
				}
				w.source.Settings = settings.Team{Profiles: []string{"generic", "node"}}
				w.manual("a")
				stop := w.daemon(w.store)
				defer stop()
				settle()
				seen := false
				for _, req := range w.agent.requests() {
					if req.Stage == "verify" {
						seen = true
						if req.Checks == nil || req.Checks.Compares != marked {
							t.Errorf("%+v", req.Checks)
						}
					}
				}
				if !seen {
					t.Fatal("verify was not started")
				}
			})
		})
	}
}

// A run that replaced another in its tree is told when the first was given it: what the first built there is
// not a part of what the tree was given.
func TestTheTreeOfARaisedRunIsAsOldAsTheFirst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.source.Proc = processtest.Classes()
		w.agent.do = func(req executors.Request) turn {
			if req.Stage != "analyze" {
				return turn{}
			}
			time.Sleep(time.Minute)
			return turn{result: &executors.Result{Status: executors.Completed, Kind: artifacts.Specification, Artifact: []byte("---\nclass: T2\n---\n# Spec\n")}}
		}
		l := w.leader(w.store)
		t.Cleanup(run(w, l))
		settle()
		first := w.auto("a", nodes.Free)
		time.Sleep(2 * time.Minute)
		settle()
		next, seen := w.following(first.ID), false
		for _, req := range w.agent.requests() {
			if req.Run.ID == next {
				seen = true
				if !req.Run.Given.Equal(first.CreatedAt) || !req.Run.StartedAt.After(first.CreatedAt) {
					t.Errorf("%s: given %s, started %s, the first at %s", req.Stage, req.Run.Given, req.Run.StartedAt, first.CreatedAt)
				}
			}
		}
		if !seen {
			t.Fatal("the raised run started nothing")
		}
	})
}
