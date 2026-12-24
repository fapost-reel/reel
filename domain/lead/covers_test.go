package lead_test

import (
	"testing"
	"testing/synctest"

	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/settings"
)

// The mark of the stage reaches what runs the checks: a run begun before it is not judged the new way.
func TestTheChecksAreToldOfTheCoversMark(t *testing.T) {
	for name, marked := range map[string]bool{"marked": true, "begun before": false} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := checking(t)
				route := w.source.Proc.Routes[process.T1]
				for i := range route.Stages {
					route.Stages[i].Stacks = route.Stages[i].Checks
					route.Stages[i].Covers = marked && route.Stages[i].Checks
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
						if req.Checks == nil || req.Checks.Covers != marked {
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
