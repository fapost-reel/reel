package lead_test

import (
	"testing"
	"testing/synctest"

	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/settings"
)

// The mark of the stage that has the tests of other stacks proven reaches what runs the checks.
func TestTheChecksAreToldWhatToProve(t *testing.T) {
	for name, marked := range map[string]bool{"marked": true, "begun before": false} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := checking(t)
				route := w.source.Proc.Routes[process.T1]
				for i := range route.Stages {
					route.Stages[i].Proves = marked && route.Stages[i].Checks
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
						if req.Checks == nil || req.Checks.Proves != marked {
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
