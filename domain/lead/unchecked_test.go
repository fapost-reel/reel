package lead_test

import (
	"cmp"
	"strings"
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

// The autopilot takes work that Reel did not check itself to its pull request. With stops it waits there
// for a person, over a restart too: a green CI is none of Reel's checks. Without stops it merges on a green
// CI and records what did not run.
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
					if mode == nodes.Free {
						w.mergedWithRecord(r.ID, sent, "the checks of the pro", `"not_`)
						return
					}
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
		r := w.auto("a", nodes.Stops)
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

// The record of a commit that was brought up to date is of that commit.
func TestAnUpdatedBranchIsRecordedByItsNewCommit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.reach(reach.Merge)
		w.source.Settings = settings.Team{}
		w.outbox.state.Passed, w.outbox.state.Behind = 1, true
		r := w.auto("a", nodes.Free)
		stop := w.daemon(w.store)
		defer stop()
		now := joined(sent, tip, "")
		w.until("updated", pushed(now))
		w.green()
		settle()
		w.mergedWithRecord(r.ID, now, `"not_run"`)
	})
}

// leftLines is what a change of a package that the sandbox refuses gives: go vet passed, and the tests
// are left to CI.
const leftLines = "go: static (go vet): pass (go version go9)\n" +
	"go: tests (go test): left to CI (packages example.com/x/cmd/bar: not judged here, and may hold real faults)\n"

const macLine = "example.com/x/cmd/bar: TestA, TestB"

// mergedWithRecord checks that the run was merged unasked and that one record of the commit says what did
// not run, before the merge.
func (w *world) mergedWithRecord(run, commit string, want ...string) {
	w.t.Helper()
	if len(w.outbox.merged) != 1 || len(w.events(run, lead.PullMerged)) != 1 || len(w.events(run, nodes.PullReady)) != 0 {
		w.t.Fatalf("not merged unasked: %v, merged %v, %s", w.events(run, "pull."), w.outbox.merged, w.state(run))
	}
	said := w.events(run, "merge.unchecked")
	if len(said) != 1 || !strings.HasPrefix(said[0].Reason, `{"schema":1,"by":"autopilot","mode":"free","commit":"`+commit+`","unrun":[{`) {
		w.t.Fatalf("no record of %s: %+v", commit, said)
	}
	for _, part := range want {
		if !strings.Contains(said[0].Reason, part) {
			w.t.Errorf("the record does not say %q: %q", part, said[0].Reason)
		}
	}
	if merged := w.events(run, lead.PullMerged); said[0].Seq > merged[0].Seq {
		w.t.Error("recorded after the merge")
	}
}

// Without stops a check left to CI is merged on a green CI, with a record of what did not run here. With
// stops, and for a manual run, the person is asked and nothing is recorded.
func TestWorkLeftToCIIsMergedWithARecordWithoutStopsOnly(t *testing.T) {
	for _, mode := range []nodes.Switch{nodes.Free, nodes.Stops, ""} {
		t.Run(cmp.Or(string(mode), "manual"), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.accessed()
				w.reports(leftLines + "\nBuilt for macOS only, not run here: " + macLine + "\n")
				w.outbox.state.Passed = 1
				var r nodes.Run
				if mode == "" {
					r = w.manual("a")
				} else {
					r = w.auto("a", mode)
				}
				stop := w.daemon(w.store)
				defer stop()
				settle()
				if mode == "" {
					w.must(w.engine(w.store).Send(w.ctx, r.ID, digest, false))
					settle()
				}
				// The pull request names them in every mode, and says nothing of what CI did.
				notes := ""
				if sent := w.shipped(); len(sent) == 1 {
					notes = strings.Join(sent[0].Run.Notes, "\n")
				}
				if !strings.Contains(notes, "Built for macOS only, not run here: "+macLine+". Reel does not know whether CI ran them.") {
					t.Errorf("notes %q", notes)
				}
				if mac := w.events(r.ID, "checks.mac_only"); len(mac) != 1 || mac[0].Reason != macLine {
					t.Errorf("%+v", mac)
				}
				if mode == nodes.Free {
					w.mergedWithRecord(r.ID, sent, `{"what":"go: tests (go test), packages example.com/x/cmd/bar","why":"cannot_run_here"}`, `{"what":"`+macLine+`","why":"mac_only"}`)
					return
				}
				w.asks(r.ID)
				if said := w.events(r.ID, "merge.unchecked"); len(said) != 0 {
					t.Errorf("%+v", said)
				}
			})
		})
	}
}

// A person's yes to a new version is no record of what did not run: it is written then too.
func TestAnAllowedReleaseIsMergedWithItsRecord(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.accessed()
		w.reports(leftLines)
		before := w.agent.do
		w.raises("a", artifacts.VersionChange{Known: true, File: "VERSION", Old: "1.0.0", New: "1.1.0"})
		releasing := w.agent.do
		w.agent.do = func(req executors.Request) turn {
			if req.Output == artifacts.PullRequest || before == nil {
				return releasing(req)
			}
			return before(req)
		}
		w.outbox.state.Passed, w.outbox.state.Head = 1, release
		r := w.auto("a", nodes.Free)
		stop := w.daemon(w.store)
		defer stop()
		settle()
		w.waitsForTheRelease(r.ID)
		if said := w.events(r.ID, "merge.unchecked"); len(said) != 0 {
			t.Fatalf("recorded before the yes: %+v", said)
		}
		w.must(w.engine(w.store).AllowMerge(w.ctx, r.ID, release))
		settle()
		said, merged := w.events(r.ID, "merge.unchecked"), w.events(r.ID, lead.PullMerged)
		if len(said) != 1 || len(merged) != 1 || said[0].Seq > merged[0].Seq || !strings.Contains(said[0].Reason, "cmd/bar") || !strings.Contains(said[0].Reason, `"by":"person"`) {
			t.Errorf("records %+v, merged %+v", said, merged)
		}
	})
}
