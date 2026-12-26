package lead_test

import (
	"testing"
	"testing/synctest"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/settings"
)

// reports has each verification hold the lines in the section that Reel writes.
func (w *world) reports(lines string) {
	w.agent.do = func(req executors.Request) turn {
		if req.Stage != "verify" {
			return turn{}
		}
		return turn{result: wrote(artifacts.Verification, "---\nresult: passed\nchecks: passed\njudged: 1\n---\n\n## Checks run by Reel\n\n"+lines+judgedOne)}
	}
}

const dartLine = "dart: checks: skip (Reel does not run this profile yet; its checks are left to you)\n"

// The autopilot takes work that Reel did not check itself to its pull request, and there it waits for a
// person, in both of its modes and over a restart. A green CI is none of Reel's checks.
func TestTheAutopilotAsksBeforeItMergesUncheckedWork(t *testing.T) {
	const passed = "go: tests (go test): pass (go version go9)\n"
	for name, c := range map[string]struct {
		team  settings.Team
		lines string
	}{
		// The agent wrote all of this one, and may say what it likes.
		"generic alone":                {settings.Team{Profiles: []string{"generic"}}, passed},
		"no team's file":               {settings.Team{}, passed},
		"generic with scripts":         {settings.Team{Profiles: []string{"generic"}, HooksReady: []string{"ready.sh"}}, "hooks.ready: ready.sh: pass\n"},
		"a profile Reel does not run":  {settings.Team{Profiles: []string{"generic", "dart"}}, dartLine},
		"one beside a profile it runs": {settings.Team{Profiles: []string{"generic", "go", "dart"}}, passed + dartLine},
		"the whole set left to CI": {settings.Team{Profiles: []string{"generic", "go"}, FullRun: "ci"},
			"go: tests (go test): skip (scope: module-wide file changed, whole project, full set left to CI)\n"},
		"code the map leaves to CI": {settings.Team{Profiles: []string{"generic", "go"}, FullRun: "ci"},
			"go: tests (go test): skip (scope: no changed file maps to a package)\n"},
	} {
		for _, mode := range []nodes.Switch{nodes.Stops, nodes.Free} {
			t.Run(name+" "+string(mode), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					w := newWorld(t)
					if c.team.HasHooks() {
						w.guarded()
					}
					w.source.Settings = c.team
					w.reports(c.lines)
					w.outbox.state.Passed = 1
					r := w.auto("a", mode)
					stop := w.daemon(w.store)
					defer func() { stop() }()
					settle()
					w.asks(r.ID)
					stop()
					stop = w.daemon(w.store)
					settle()
					w.asks(r.ID)
					w.allow(r.ID)
					settle()
					if len(w.outbox.merged) != 1 || len(w.events(r.ID, lead.PullMerged)) != 1 {
						t.Errorf("merged %v, %v", w.outbox.merged, w.events(r.ID, "pull."))
					}
				})
			})
		}
	}
}

// In a project whose checks Reel runs the autopilot merges as it did, also where a change gave them
// nothing to do.
func TestTheAutopilotMergesWhatReelChecked(t *testing.T) {
	for name, lines := range map[string]string{
		"all passed":                   "go: tests (go test): pass (go version go9)\n",
		"some here and the rest in CI": "go: tests (go test): pass (go version go9, scope: 1 packages, full set left to CI)\n",
		"documents with nothing to do": "go: tests (go test): skip (scope: no changed file maps to a package)\n\n" + artifacts.OnlyDocuments + "\n",
		"documents alone":              "verify: no check reads what changed: `README.md`\n",
		"carried":                      "verify: carried the green run of 2026-12-26T00:00:00Z: nothing changed since\n",
		"a tool that is not there":     "go: static (go vet): pass (go version go9)\nshell: lint: skip (shellcheck not found in $PATH)\n",
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.reports(lines)
				w.outbox.state.Passed = 1
				r := w.auto("a", nodes.Free)
				stop := w.daemon(w.store)
				defer stop()
				settle()
				if len(w.outbox.merged) != 1 || len(w.events(r.ID, nodes.PullReady)) != 0 {
					t.Errorf("merged %v, %v", w.outbox.merged, w.events(r.ID, "pull."))
				}
			})
		})
	}
}

// Nobody is asked about a pull request that Reel would not merge: one with a red check, and one on which
// no check runs at all, which no yes merges either.
func TestUncheckedWorkIsNotMergedPastTheForge(t *testing.T) {
	for want, state := range map[string]forge.State{
		"a check failed": {Head: sent, Failed: 1, Passed: 1},
		"no check ran":   {Head: sent},
	} {
		t.Run(want, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.source.Settings = settings.Team{}
				w.outbox.state = state
				r := w.auto("a", nodes.Free)
				stop := w.daemon(w.store)
				defer stop()
				settle()
				left := w.events(r.ID, lead.PullLeft)
				if len(left) != 1 || left[0].Reason != want || len(w.events(r.ID, nodes.PullReady)) != 0 || len(w.outbox.merged) != 0 {
					t.Fatalf("%v, merged %v", w.events(r.ID, "pull."), w.outbox.merged)
				}
				if err := w.engine(w.store).AllowMerge(w.ctx, r.ID, sent); err == nil {
					t.Error("a yes nobody asked for was taken")
				}
			})
		})
	}
}

// A yes was to the commit that was shown: a branch that is brought up to date is asked about anew.
func TestUncheckedWorkIsAskedAboutAgainAfterAnUpdate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.reach(reach.Merge)
		w.source.Settings = settings.Team{}
		w.outbox.state.Passed = 1
		r := w.auto("a", nodes.Free)
		stop := w.daemon(w.store)
		defer stop()
		settle()
		w.asks(r.ID)
		w.outbox.set(func(o *outbox) { o.state.Behind = true })
		w.allow(r.ID)
		now := joined(sent, tip, "")
		w.until("updated", pushed(now))
		w.green()
		settle()
		ready := w.events(r.ID, nodes.PullReady)
		if len(ready) != 2 || ready[1].Reason != now || len(w.outbox.merged) != 0 {
			t.Fatalf("not asked anew: %v, merged %v", w.events(r.ID, "pull."), w.outbox.merged)
		}
	})
}
