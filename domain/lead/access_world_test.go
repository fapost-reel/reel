package lead_test

import (
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// accessed gives the route of the world the mark of a stage whose checks have the project's access.
func (w *world) accessed() {
	route := w.source.Proc.Routes[process.T1]
	for i := range route.Stages {
		verifies := route.Stages[i].Output == artifacts.Verification
		route.Stages[i].Checks, route.Stages[i].Access, route.Stages[i].Grounds = verifies, verifies, verifies
	}
	w.source.Proc.Routes[process.T1] = route
}

// leftOut is a verification that left one check to CI, under the names of what it left.
var leftOut = []string{"go: tests (go test), packages example.com/x/cmd/bar"}

func leaving() turn {
	return turn{result: wrote(artifacts.Verification, "---\nresult: passed\nchecks: none\nleft_to_ci: 1\njudged: 1\n---\n\n## Checks run by Reel\n\n"+
		"go: tests (go test): left to CI (packages example.com/x/cmd/bar: not judged here, and may hold real faults)\n"+judgedOne)}
}

// leaves has each verification leave a check to CI.
func (w *world) leaves() {
	w.agent.do = func(req executors.Request) turn {
		if req.Stage == "verify" {
			return leaving()
		}
		return turn{}
	}
}

func (w *world) leftBy(run string) (names []string) {
	w.t.Helper()
	w.read(func(tx nodes.Tx) (err error) { names, err = nodes.LeftOf(tx, run); return err })
	return names
}
