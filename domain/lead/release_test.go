package lead_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
	releasing "github.com/fapost-reel/reel/domain/release"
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

// releases stands for the adapter that asks origin.
type releases struct {
	since  releasing.Since
	err    error
	asked  int
	prefix *string
}

func (r *releases) SinceRelease(_ context.Context, _, _ string, prefix *string) (releasing.Since, error) {
	r.asked++
	r.prefix = prefix
	return r.since, r.err
}

func (w *world) readRelease(origin *releases, known *lead.Release) lead.Release {
	w.t.Helper()
	l := w.leader(w.store)
	l.Releases = origin
	got, err := l.ReadRelease(w.ctx, w.project, known, nil)
	w.must(err)
	return got
}

// A row has the task whose merged pull request it names, by Reel's own record before the name of the
// branch, then the task of the branch as the team names branches, and else none.
func TestTheTaskOfEachChangeOfARelease(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.source.Settings.BranchTemplate = "work/{id}-x"
		w.outbox.state.Head, w.outbox.state.Passed = release, 1
		w.raises("a", artifacts.VersionChange{Known: true})
		r := w.auto("a", nodes.Free)
		stop := w.daemon(w.store)
		settle()
		stop()
		if len(w.events(r.ID, lead.PullMerged)) != 1 {
			t.Fatalf("not merged: %s", w.state(r.ID))
		}
		merge := func(subject string) releasing.Commit {
			return releasing.Commit{SHA: strings.Repeat("c", 40), Parents: []string{"a", "b"}, Subject: subject, Body: "A title"}
		}
		origin := &releases{since: releasing.Since{Tip: base, Commits: []releasing.Commit{
			merge("Merge pull request #1 from o/work/other-x"),
			merge("Merge pull request #2 from o/work/b-x"),
			merge("Merge pull request #3 from o/elsewhere/c"),
			merge("Merge pull request #4 from o/work/d/e-x"),
			{Subject: "Pushed as it is"},
		}}}
		got := w.readRelease(origin, nil)
		var tasks []string
		for _, c := range got.Changes {
			tasks = append(tasks, c.Task)
		}
		if want := []string{"a", "b", "", "", ""}; !slices.Equal(tasks, want) || got.Changes[0].Title != "A title" || got.Since.Tip != base || got.Why != "" {
			t.Errorf("%q, want %q: %+v", tasks, want, got)
		}
		// What was read of the branch stands for asking again, with the tasks that were found: the
		// runs are not gone through once more.
		kept := got
		kept.Changes = []lead.ReleaseChange{{Task: "as-it-was"}}
		if again := w.readRelease(origin, &kept); origin.asked != 1 || len(again.Changes) != 1 || again.Changes[0].Task != "as-it-was" || again.Since.Tip != base {
			t.Errorf("asked %d: %+v", origin.asked, again)
		}
		prefix := "api-"
		l := w.leader(w.store)
		l.Releases = origin
		if _, err := l.ReadRelease(w.ctx, w.project, nil, &prefix); err != nil || origin.prefix == nil || *origin.prefix != "api-" {
			t.Errorf("prefix %v, %v", origin.prefix, err)
		}
	})
}

// An origin that does not answer is said, and is no empty branch; at the level commit it is asked
// nothing. The queue is read all the same.
func TestASilentOriginIsSaidOfARelease(t *testing.T) {
	w := newWorld(t)
	w.task("queued")
	w.must(w.tasks.Enqueue(root, "queued", 2))
	got := w.readRelease(&releases{err: fault{executors.Network}}, nil)
	if got.Why == "" || got.Since.Tip != "" || len(got.Changes) != 0 || len(got.Queue) != 1 {
		t.Errorf("%+v", got)
	}
	w.must(w.engine(w.store).SetReach(w.ctx, w.project, reach.Commit))
	origin := &releases{since: releasing.Since{Tip: base}}
	if got := w.readRelease(origin, nil); origin.asked != 0 || !strings.Contains(got.Why, "level Commit") || len(got.Queue) != 1 {
		t.Errorf("asked %d: %+v", origin.asked, got)
	}
}

// The plan is the release's task that is queued and not finished, with what it still waits for: a
// task that was given up is not merged. The queue beside it holds what may still be chosen.
func TestWhatTheReleaseWaitsForAndWhatTheQueueHolds(t *testing.T) {
	w := newWorld(t)
	for i, id := range []string{"running", "waited", "given-up", "merged", "other", "release-notes-2026-12-20", "release-notes-2026-12-26", "release-notes-2026-12-30", "closed"} {
		w.task(id)
		w.must(w.tasks.Enqueue(root, id, min(i, 5)))
	}
	dep := func(id, state string) nodes.Dependency {
		return nodes.Dependency{Ref: "task:release-notes-2026-12-26", On: "task:" + id, State: state}
	}
	w.tasks.Alter(func(_ string, q *nodes.Queue) {
		for i := range q.Items {
			switch item := &q.Items[i]; item.ID {
			case "running":
				item.Started = true
			case "closed":
				item.Hold = nodes.HoldClosed
			case "release-notes-2026-12-20":
				item.Finished = true
			case "release-notes-2026-12-26":
				item.Waits = []nodes.Dependency{dep("waited", nodes.DepNotStarted), dep("given-up", nodes.DepBroken), dep("merged", nodes.DepFinished), dep("unqueued", nodes.DepUnknown)}
			}
		}
	})
	got := w.readRelease(&releases{}, nil)
	p := got.Plan
	if p == nil || p.Task != "release-notes-2026-12-26" || p.Chosen != 4 || !slices.Equal(p.Others, []string{"release-notes-2026-12-30"}) {
		t.Fatalf("%+v", p)
	}
	var waits []string
	for _, on := range p.Waits {
		waits = append(waits, on.ID+" "+on.State)
	}
	if want := []string{"waited not_started", "given-up broken", "unqueued unknown"}; !slices.Equal(waits, want) {
		t.Errorf("%q, want %q", waits, want)
	}
	// The first of those the queue has not started.
	if waited := p.Waits[0]; !waited.Queued || waited.Place != 1 || waited.Title != "waited" || p.Waits[2].Queued {
		t.Errorf("%+v", p.Waits)
	}
	var rest []string
	for _, q := range got.Queue {
		rest = append(rest, q.ID)
	}
	// A task that is merged may still stand in the queue; it is no longer to be chosen.
	if want := []string{"running", "other"}; !slices.Equal(rest, want) {
		t.Errorf("queue %q, want %q", rest, want)
	}
}
