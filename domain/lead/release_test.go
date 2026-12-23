package lead_test

import (
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
)

// release is a commit of its own, so that a merge of it can be told from one of any other.
var release = strings.Repeat("3", 40)

// raises has the ship stage of a task send the release commit with the version change.
func (w *world) raises(task string, version artifacts.VersionChange) {
	content, err := artifacts.EncodePullRequest(artifacts.PullRequestContent{
		URL: "https://example.invalid/pull/1", Number: 1, Branch: "b", Commit: release, Version: version,
	})
	w.must(err)
	w.agent.do = func(req executors.Request) turn {
		if req.Output != artifacts.PullRequest || req.Run.Task != task {
			return turn{}
		}
		return turn{result: &executors.Result{Status: executors.Completed, Kind: req.Output, Artifact: content, Usage: usage}}
	}
}

// waitsForTheRelease checks that a person is asked about the release commit, once, and that nothing
// was merged or left.
func (w *world) waitsForTheRelease(run string) {
	w.t.Helper()
	ready := w.events(run, nodes.PullReady)
	if len(ready) != 1 || ready[0].Reason != release || len(w.events(run, lead.PullMerged))+len(w.events(run, lead.PullLeft))+len(w.outbox.merged) != 0 {
		w.t.Fatalf("not asked: %v, merged %v, %s", w.events(run, "pull."), w.outbox.merged, w.state(run))
	}
}

// The autopilot merges its own work but for a change that raises the version, or that cannot be told
// not to: that one waits for a person, whatever the mode and the size of the raise.
func TestTheAutopilotAsksBeforeItMergesARelease(t *testing.T) {
	for name, version := range map[string]artifacts.VersionChange{
		"minor":     {Known: true, File: "VERSION", Old: "1.4.0", New: "1.5.0"},
		"major":     {Known: true, File: "VERSION", Old: "1.4.0", New: "2.0.0"},
		"not known": {},
	} {
		for _, mode := range []nodes.Switch{nodes.Stops, nodes.Free} {
			t.Run(name+" "+string(mode), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					w := newWorld(t)
					w.outbox.state.Head, w.outbox.state.Passed = release, 1
					w.raises("a", version)
					r := w.auto("a", mode)
					stop := w.daemon(w.store)
					// A failed check must stop the daemon too, or the bubble does not end.
					defer func() { stop() }()
					settle()
					w.waitsForTheRelease(r.ID)
					stop()
					stop = w.daemon(w.store)
					settle()
					w.waitsForTheRelease(r.ID)
					w.must(w.engine(w.store).AllowMerge(w.ctx, r.ID, release))
					settle()
					if len(w.outbox.merged) != 1 || w.outbox.merged[0] != release || len(w.events(r.ID, lead.PullMerged)) != 1 {
						t.Errorf("merged %v, %v", w.outbox.merged, w.events(r.ID, "pull."))
					}
				})
			})
		}
	}
	t.Run("left open", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			w.outbox.state.Head, w.outbox.state.Passed = release, 1
			w.raises("a", artifacts.VersionChange{})
			r := w.auto("a", nodes.Free)
			stop := w.daemon(w.store)
			defer stop()
			settle()
			w.waitsForTheRelease(r.ID)
			w.must(w.engine(w.store).LeaveOpen(w.ctx, r.ID, release))
			settle()
			if len(w.events(r.ID, lead.PullLeft)) != 1 || len(w.outbox.merged) != 0 {
				t.Errorf("merged %v, %v", w.outbox.merged, w.events(r.ID, "pull."))
			}
		})
	})
	for _, mode := range []nodes.Switch{nodes.Stops, nodes.Free} {
		t.Run("no raise "+string(mode), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.outbox.state.Head, w.outbox.state.Passed = release, 1
				w.raises("a", artifacts.VersionChange{Known: true})
				r := w.auto("a", mode)
				stop := w.daemon(w.store)
				defer stop()
				settle()
				if len(w.outbox.merged) != 1 || len(w.events(r.ID, lead.PullMerged)) != 1 || len(w.events(r.ID, nodes.PullReady)) != 0 {
					t.Errorf("merged %v, %v", w.outbox.merged, w.events(r.ID, "pull."))
				}
			})
		})
	}
}

// A release that waits for a person keeps its place of the project, as any pull request that waits to
// be merged does, so that the next task starts with its work. Either answer frees it.
func TestAReleaseKeepsItsPlaceUntilItIsAnswered(t *testing.T) {
	for name, answer := range map[string]func(*nodes.Engine, *world, string) error{
		"merged":    func(e *nodes.Engine, w *world, run string) error { return e.AllowMerge(w.ctx, run, release) },
		"left open": func(e *nodes.Engine, w *world, run string) error { return e.LeaveOpen(w.ctx, run, release) },
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.outbox.state.Head, w.outbox.state.Passed = release, 1
				w.raises("a", artifacts.VersionChange{Known: true, File: "VERSION", Old: "1.0.0", New: "1.1.0"})
				w.queue("a", 0)
				w.queue("b", 1)
				w.autopilot(nodes.Free)
				stop := w.daemon(w.store)
				defer stop()
				time.Sleep(time.Hour)
				synctest.Wait()
				w.expectTaken("a")
				run := w.runs()[0].ID
				w.waitsForTheRelease(run)
				w.must(answer(w.engine(w.store), w, run))
				settle()
				w.expectTaken("a", "b")
			})
		})
	}
}
