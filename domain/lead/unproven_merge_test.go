package lead_test

import (
	"testing"
	"testing/synctest"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/settings"
)

// unprovenBy has each verification leave the goal unproven for want of name, as the lines of Reel say it.
func (w *world) unprovenBy(lines, name string) {
	w.agent.do = func(req executors.Request) turn {
		if req.Stage != "verify" {
			return turn{}
		}
		return turn{result: wrote(artifacts.Verification, "---\nresult: unproven\nchecks: passed\njudged: 1\n---\n\n## Checks run by Reel\n\n"+lines+
			"\ncould not run here: "+name+"\n\n## The agent's report\n\n## Judged\n\n- unproven | The goal of the task | nothing runs it here | "+name+"\n")}
	}
}

// Without stops a criterion that Reel's records say could not be proven here is merged on a green CI, with a
// record. A red check merges nothing, and with stops nothing is sent.
func TestWhatCouldNotRunHereIsMergedWithARecord(t *testing.T) {
	const bar = "go: tests (go test), packages example.com/x/cmd/bar"
	refused := "go: static (go vet): pass (go version go9)\ngo: tests (go test): left to CI (packages example.com/x/cmd/bar: " +
		"not judged here; the sandbox or the closed network refused them)\n"
	missing := "go: tests (go test): pass (go version go9)\nphp: manifest (composer validate): skip (composer not found in $PATH)\n"
	for name, c := range map[string]struct {
		lines, name string
		mode        nodes.Switch
		red         bool
	}{
		"the sandbox":    {refused, bar, nodes.Free, false},
		"a missing tool": {missing, "php: manifest (composer validate)", nodes.Free, false},
		"red CI":         {refused, bar, nodes.Free, true},
		"with stops":     {refused, bar, nodes.Stops, false},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.accessed()
				w.source.Settings = settings.Team{Profiles: []string{"generic", "go"}}
				w.unprovenBy(c.lines, c.name)
				if c.red {
					w.outbox.state.Failed = 1
				} else {
					w.outbox.state.Passed = 1
				}
				r := w.auto("a", c.mode)
				stop := w.daemon(w.store)
				defer func() { stop() }()
				settle()
				switch {
				case c.mode == nodes.Stops:
					if got := w.state(r.ID); len(w.outbox.merged) != 0 || len(w.events(r.ID, "pull.")) != 0 {
						t.Errorf("sent: %s %v", got, w.events(r.ID, "pull."))
					}
				case c.red:
					if len(w.outbox.merged) != 0 || len(w.events(r.ID, "merge.unchecked")) != 0 || len(w.events(r.ID, lead.PullMerged)) != 0 {
						t.Errorf("merged %v on a red CI", w.outbox.merged)
					}
				default:
					w.mergedWithRecord(r.ID, sent, "The goal of the task ("+c.name+")", `"criterion_unproven"`)
				}
			})
		})
	}
}
