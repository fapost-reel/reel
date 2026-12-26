package lead_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
	"github.com/fapost-reel/reel/domain/reach"
	releasing "github.com/fapost-reel/reel/domain/release"
	"github.com/fapost-reel/reel/domain/workspace"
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
	known  releasing.Described
	// chosen is what is answered once a prefix is named, where that differs.
	chosen *releasing.Since
	// brought is how the branch shows what was sent, by the request's number, and by any.
	brought map[int]releasing.Evidence
}

func (r *releases) Brought(_ context.Context, _, _, _ string, sent releasing.Described) (releasing.Evidence, error) {
	if e, ok := r.brought[sent.Request]; ok {
		return e, r.err
	}
	return r.brought[0], r.err
}

func (r *releases) SinceRelease(_ context.Context, _, _ string, prefix *string, known releasing.Described) (releasing.Since, error) {
	r.asked++
	r.known = known
	r.prefix = prefix
	if prefix != nil && r.chosen != nil {
		return *r.chosen, r.err
	}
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

// planning is a world with a queue and a leader that plans releases over it.
func planning(t *testing.T, ids ...string) (*world, *lead.Leader, string) {
	t.Helper()
	w := newWorld(t)
	w.source.Proc.Routes[process.T2] = processtest.Route(process.T2)
	for _, id := range ids {
		w.task(id)
		w.must(w.tasks.Enqueue(root, id, 2))
	}
	l := w.leader(w.store)
	l.Releases = &releases{}
	return w, l, "release-notes-" + time.Now().Format(time.DateOnly)
}

// releaseRead is what the page reads, without the main branch.
func releaseRead(w *world, l *lead.Leader) lead.Release {
	w.t.Helper()
	got, err := l.ReadRelease(w.ctx, w.project, &lead.Release{}, nil)
	w.must(err)
	w.must(got.QueueErr)
	return got
}

func waitsOf(r lead.Release) (out []string) {
	if r.Plan != nil {
		for _, on := range r.Plan.Waits {
			out = append(out, on.ID+" "+on.State)
		}
	}
	return out
}

func TestAReleaseIsPlannedAsOneTaskWithItsWaits(t *testing.T) {
	w, l, name := planning(t, "a", "b", "c")
	if got := releaseRead(w, l); got.Plan != nil || got.Next != name {
		t.Fatalf("before: %+v", got)
	}
	// Nothing that is not queued can be chosen, and then nothing at all is made.
	w.task("loose")
	if err := l.PlanRelease(w.ctx, w.project, []string{"a", "loose"}); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("an unqueued task was chosen: %v", err)
	}
	if _, err := w.tasks.Read(root, name); !errors.Is(err, nodes.ErrNotFound) {
		t.Errorf("made all the same: %v", err)
	}

	w.must(l.PlanRelease(w.ctx, w.project, []string{"a", "b", "a"}))
	got := releaseRead(w, l)
	if got.Plan == nil || got.Plan.Task != name || got.Plan.Chosen != 2 || !slices.Equal(waitsOf(got), []string{"a not_started", "b not_started"}) {
		t.Fatalf("%+v", got.Plan)
	}
	if files, err := w.tasks.Read(root, name); err != nil || files.Class != process.T2 {
		t.Errorf("%+v, %v", files, err)
	}
	// A second press, or a second tab, makes none.
	if err := l.PlanRelease(w.ctx, w.project, nil); !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), name) {
		t.Errorf("a second plan: %v", err)
	}
	if _, err := w.tasks.Read(root, name+"-2"); !errors.Is(err, nodes.ErrNotFound) {
		t.Errorf("a second task: %v", err)
	}
}

func TestTwoPressesAtOncePlanOneRelease(t *testing.T) {
	w, l, name := planning(t)
	var wg sync.WaitGroup
	said := make([]error, 8)
	for i := range said {
		wg.Go(func() { said[i] = l.PlanRelease(w.ctx, w.project, nil) })
	}
	wg.Wait()
	if planned := len(slices.DeleteFunc(said, func(err error) bool { return err != nil })); planned != 1 {
		t.Errorf("%d plans", planned)
	}
	if _, err := w.tasks.Read(root, name+"-2"); !errors.Is(err, nodes.ErrNotFound) {
		t.Errorf("a second task: %v", err)
	}
}

// A task that is made and did not reach the queue is queued, never made twice.
func TestAHalfMadePlanIsFinished(t *testing.T) {
	w, l, name := planning(t, "a")
	full := errors.New("the disk is full")
	w.tasks.RefuseEnqueue(full)
	if err := l.PlanRelease(w.ctx, w.project, []string{"a"}); !errors.Is(err, full) {
		t.Fatal(err)
	}
	w.tasks.RefuseEnqueue(nil)
	if got := releaseRead(w, l); got.Plan != nil || got.Next != name {
		t.Fatalf("half-made: %+v, next %q", got.Plan, got.Next)
	}
	w.must(l.PlanRelease(w.ctx, w.project, []string{"a"}))
	if got := releaseRead(w, l); got.Plan == nil || got.Plan.Task != name || !slices.Equal(waitsOf(got), []string{"a not_started"}) {
		t.Fatalf("%+v", got.Plan)
	}
	if _, err := w.tasks.Read(root, name+"-2"); !errors.Is(err, nodes.ErrNotFound) {
		t.Errorf("made twice: %v", err)
	}
}

func TestTheWaitsOfAPlanAreAddedAndTakenOut(t *testing.T) {
	w, l, name := planning(t, "a", "b")
	w.must(l.PlanRelease(w.ctx, w.project, []string{"a"}))
	seen := releaseRead(w, l).Revision
	w.must(l.ChangeRelease(w.ctx, w.project, "b", true, seen))
	// The queue moved since it was read.
	if err := l.ChangeRelease(w.ctx, w.project, "a", false, seen); !errors.Is(err, nodes.ErrFileChanged) {
		t.Errorf("over a queue that moved: %v", err)
	}
	w.must(l.ChangeRelease(w.ctx, w.project, "a", false, releaseRead(w, l).Revision))
	got := releaseRead(w, l)
	if !slices.Equal(waitsOf(got), []string{"b not_started"}) || !slices.ContainsFunc(got.Queue, func(q lead.ReleaseTask) bool { return q.ID == "a" }) {
		t.Fatalf("taken out stays in the queue: %+v, %+v", got.Plan, got.Queue)
	}
	for _, task := range []string{"nobody", name} {
		if err := l.ChangeRelease(w.ctx, w.project, task, true, got.Revision); !errors.Is(err, nodes.ErrRefused) {
			t.Errorf("%s was added: %v", task, err)
		}
	}
}

func TestADroppedPlanDoesNotComeBack(t *testing.T) {
	w, l, name := planning(t, "a")
	w.must(l.PlanRelease(w.ctx, w.project, []string{"a"}))
	if err := l.DropRelease(w.ctx, w.project, "a", releaseRead(w, l).Revision); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("a task that is not the release was dropped: %v", err)
	}
	w.must(l.DropRelease(w.ctx, w.project, name, releaseRead(w, l).Revision))
	if got := releaseRead(w, l); got.Plan != nil || got.Next != name+"-2" {
		t.Fatalf("after the drop: %+v, next %q", got.Plan, got.Next)
	}
	if files, err := w.tasks.Read(root, name); err != nil || files.Status != "abandoned" {
		t.Errorf("%+v, %v", files, err)
	}
	// The same day again.
	w.must(l.PlanRelease(w.ctx, w.project, nil))
	if got := releaseRead(w, l); got.Plan == nil || got.Plan.Task != name+"-2" {
		t.Fatalf("%+v", got.Plan)
	}
}

// What Jig's files hold against it is asked before the queue is written.
func TestADropThatCannotFinishChangesNothing(t *testing.T) {
	w, l, name := planning(t)
	w.must(l.PlanRelease(w.ctx, w.project, nil))
	w.tasks.RefuseBeforeAbandon(fmt.Errorf("%w: it is linked to a specification", nodes.ErrRefused))
	seen := releaseRead(w, l).Revision
	if err := l.DropRelease(w.ctx, w.project, name, seen); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("%v", err)
	}
	if got := releaseRead(w, l); got.Revision != seen || got.Plan == nil || got.Plan.Left {
		t.Errorf("the queue was written: %+v", got.Plan)
	}
}

// Out of the queue and not given up: the page still shows it, and a second Drop finishes it.
func TestASecondDropFinishesOne(t *testing.T) {
	w, l, name := planning(t)
	w.must(l.PlanRelease(w.ctx, w.project, nil))
	w.tasks.RefuseAbandon(errors.New("the disk is full"))
	if err := l.DropRelease(w.ctx, w.project, name, releaseRead(w, l).Revision); err == nil || !strings.Contains(err.Error(), "Drop the plan") {
		t.Fatalf("%v", err)
	}
	got := releaseRead(w, l)
	if got.Plan == nil || got.Plan.Task != name || !got.Plan.Left {
		t.Fatalf("%+v", got.Plan)
	}
	if err := l.PlanRelease(w.ctx, w.project, nil); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("a plan beside it: %v", err)
	}
	w.tasks.RefuseAbandon(nil)
	w.must(l.DropRelease(w.ctx, w.project, name, got.Revision))
	if got := releaseRead(w, l); got.Plan != nil {
		t.Errorf("%+v", got.Plan)
	}
}

func TestAReleaseUnderWayIsNotDropped(t *testing.T) {
	w, l, name := planning(t, "a")
	w.must(l.PlanRelease(w.ctx, w.project, []string{"a"}))
	w.tasks.Alter(func(_ string, q *nodes.Queue) {
		for i := range q.Items {
			q.Items[i].Started = q.Items[i].ID == name
		}
	})
	got := releaseRead(w, l)
	if got.Plan == nil || !got.Plan.Started {
		t.Fatalf("%+v", got.Plan)
	}
	for what, err := range map[string]error{
		"drop": l.DropRelease(w.ctx, w.project, name, got.Revision),
		"add":  l.ChangeRelease(w.ctx, w.project, "a", false, got.Revision),
	} {
		if !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "started in Jig") {
			t.Errorf("%s: %v", what, err)
		}
	}
	w.tasks.Alter(nil)
	_, err := w.engine(w.store).StartManual(w.ctx, w.project, name, head)
	w.must(err)
	if err := l.DropRelease(w.ctx, w.project, name, got.Revision); !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "run") {
		t.Errorf("with a run: %v", err)
	}
	if files, _ := w.tasks.Read(root, name); files.Status != "active" {
		t.Errorf("%+v", files)
	}
}

// The queue says of a release that nothing may take it, and the autopilot does not.
func TestTheAutopilotTakesNoRelease(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w, l, name := planning(t)
		w.must(l.PlanRelease(w.ctx, w.project, nil))
		w.tasks.Alter(func(_ string, q *nodes.Queue) {
			for i := range q.Items {
				q.Items[i].Hold = nodes.HoldVersion
			}
		})
		w.must(w.engine(w.store).SetAutopilot(w.ctx, w.project, nodes.Free))
		defer w.daemon(w.store)()
		settle()
		w.read(func(tx nodes.Tx) error {
			runs, err := tx.Runs(nodes.RunFilter{Project: w.project})
			if len(runs) != 0 {
				t.Errorf("%s was taken: %+v", name, runs)
			}
			return err
		})
	})
}

// releaseBase are the files of the default branch; "unreadable" is one that cannot be read.
type releaseBase map[string]string

func (f releaseBase) TopFiles(context.Context, string, string) (out []string, err error) {
	for name := range f {
		if !strings.Contains(name, "/") {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out, nil
}

func (f releaseBase) AtCommit(_ context.Context, _, commit, name string) ([]byte, bool, error) {
	text, ok := f[name]
	switch {
	case commit != base && commit != other[:40]:
		return nil, false, errors.New("another commit")
	case text == "unreadable":
		return nil, false, errors.New("it is a link")
	}
	return []byte(text), ok, nil
}

func (releaseBase) InTree(context.Context, string, string) ([]byte, bool, error) {
	return nil, false, errors.New("no tree is read at a start")
}

const releaseRules = "Number: VERSION\nNotes: CHANGES.txt\nTag: vX.Y.Z by a person\n"

// preparing is a planned release with all that a press needs: what is merged and the project's rules.
type preparing struct {
	*world
	origin *releases
	files  releaseBase
	// ask is what a release that runs to its send is prepared with, document the text of the rules
	// it was told to add.
	ask      lead.ReleaseAsk
	document string
}

func newPreparing(t *testing.T, chosen ...string) *preparing {
	t.Helper()
	w, l, _ := planning(t, chosen...)
	w.must(l.PlanRelease(w.ctx, w.project, chosen))
	w.source.Proc.Release = processtest.Shipping(process.T2)
	for _, s := range w.source.Proc.Release.Stages {
		w.source.Proc.Instructions[s.InstructionVersion] = processtest.Instruction(s.Name)
	}
	merge := func(sha, subject string) releasing.Commit {
		return releasing.Commit{SHA: strings.Repeat(sha, 40), Parents: []string{"a", "b"}, Subject: subject, Body: "A title"}
	}
	return &preparing{world: w,
		origin: &releases{since: releasing.Since{Tip: base, Release: strings.Repeat("f", 40), Tag: releasing.Tag{Name: "v1.0.0", Prefix: "v", Number: "1.0.0"},
			Commits: []releasing.Commit{merge("c", "Merge pull request #2 from o/task/second"), merge("d", "Merge pull request #1 from o/task/first")}}},
		files: releaseBase{artifacts.ReleaseRulesFile: releaseRules, "VERSION": "1.0.0\n"},
	}
}

func (p *preparing) leading() *lead.Leader {
	l := p.leader(p.store)
	l.Releases, l.Engine.Files = p.origin, p.files
	l.Swept()
	return l
}

func (p *preparing) prepare(ask lead.ReleaseAsk) (nodes.Run, error) {
	return p.leading().PrepareRelease(p.ctx, p.project, ask, nil)
}

// told is what the run is told of the release.
func (p *preparing) told(run string) artifacts.ReleaseContent {
	p.t.Helper()
	var digest string
	p.must(p.store.Read(p.ctx, func(tx nodes.Tx) error {
		r, err := tx.Run(run)
		if err != nil {
			return err
		}
		all, err := tx.Artifacts(r.Project, r.Task)
		for _, a := range all {
			if a.Kind == artifacts.Release {
				digest = a.Digest
			}
		}
		return err
	}))
	b, err := p.content.Get(p.ctx, digest)
	p.must(err)
	got, err := artifacts.ParseRelease(b)
	p.must(err)
	return got
}

func TestAReleaseIsPreparedFromTheBranchAsItIsAtThePress(t *testing.T) {
	p := newPreparing(t)
	// What the person has checked out is nothing to it.
	p.trees.main = workspace.ErrBusy
	run, err := p.prepare(lead.ReleaseAsk{})
	p.must(err)
	if !run.Release || run.Mode != nodes.Manual || run.BaseCommit != base || run.Tree == root || run.Tree == "" || p.origin.asked != 1 {
		t.Fatalf("%+v, asked %d", run, p.origin.asked)
	}
	got := p.told(run.ID)
	want := artifacts.ReleaseContent{
		Last:  artifacts.ReleaseLast{Number: "1.0.0", Tag: "v1.0.0", Commit: strings.Repeat("f", 40)},
		Rules: artifacts.ReleaseRules{Number: "VERSION", Notes: "CHANGES.txt", Tag: "vX.Y.Z by a person"},
		Changes: []artifacts.ReleaseInputChange{
			{Commit: strings.Repeat("c", 40), Title: "A title", Request: 2, Task: "second"},
			{Commit: strings.Repeat("d", 40), Title: "A title", Request: 1, Task: "first"},
		},
	}
	if fmt.Sprintf("%+v", got) != fmt.Sprintf("%+v", want) {
		t.Errorf("told %+v\nwant %+v", got, want)
	}
}

// While Reel prepares it the plan is not changed, a second press starts nothing and the page does not
// say Jig has it. A cancelled run leaves the plan to be prepared again.
func TestAReleaseUnderPreparationIsHeld(t *testing.T) {
	p := newPreparing(t, "a")
	p.tasks.Alter(func(_ string, q *nodes.Queue) {
		for i := range q.Items {
			for n := range q.Items[i].Waits {
				q.Items[i].Waits[n].State = nodes.DepFinished
			}
		}
	})
	run, err := p.prepare(lead.ReleaseAsk{})
	p.must(err)
	l := p.leading()
	got := releaseRead(p.world, l)
	if got.Plan == nil || got.Plan.Started || got.Plan.Run != run.ID {
		t.Fatalf("%+v", got.Plan)
	}
	if _, err := p.prepare(lead.ReleaseAsk{}); !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "being prepared") {
		t.Errorf("a second press: %v", err)
	}
	q, err := p.tasks.Queue(root)
	p.must(err)
	if err := l.ChangeRelease(p.ctx, p.project, "a", false, q.Revision); !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "cancel") {
		t.Errorf("changed under the run: %v", err)
	}
	if err := l.DropRelease(p.ctx, p.project, got.Plan.Task, q.Revision); !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "cancel") {
		t.Errorf("dropped under the run: %v", err)
	}
	p.must(l.Engine.Cancel(p.ctx, run.ID, "not now"))
	again, err := p.prepare(lead.ReleaseAsk{})
	p.must(err)
	if again.ID == run.ID {
		t.Errorf("no new run")
	}
}

// Whatever stops a press stops it with words and leaves no run and no tree.
func TestAReleaseThatCannotBeMadeStartsNothing(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*preparing)
		chosen []string
		ask    lead.ReleaseAsk
		says   string
	}{
		"the level Commit":          {change: func(p *preparing) { p.must(p.engine(p.store).SetReach(p.ctx, p.project, reach.Commit)) }, says: "level Commit"},
		"a task not merged":         {chosen: []string{"a"}, says: "waits for"},
		"a silent origin":           {change: func(p *preparing) { p.origin.err = fault{executors.Network} }, says: "try again"},
		"nothing merged":            {change: func(p *preparing) { p.origin.since.Commits = nil }, says: "nothing was merged"},
		"not tagged":                {change: func(p *preparing) { p.origin.since.Untagged = true }, says: "tag it first"},
		"a from on a later release": {ask: lead.ReleaseAsk{From: strings.Repeat("d", 40)}, says: "first release"},
		"a from off the line": {change: func(p *preparing) { p.origin.since.Release, p.origin.since.Tag = "", releasing.Tag{} },
			ask: lead.ReleaseAsk{From: strings.Repeat("e", 40)}, says: "first-parent"},
		"no route":               {change: func(p *preparing) { p.source.Proc.Release, p.source.Proc.ReleaseWhy = process.Route{}, "no reader" }, says: "no reader"},
		"the send cannot be":     {change: func(p *preparing) { p.outbox.refuse = errors.New("no token") }, says: "could not be sent"},
		"the number's file gone": {change: func(p *preparing) { delete(p.files, "VERSION") }, says: "VERSION"},
		"the notes are a link":   {change: func(p *preparing) { p.files["CHANGES.txt"] = "unreadable" }, says: "CHANGES.txt"},
	} {
		t.Run(name, func(t *testing.T) {
			p := newPreparing(t, c.chosen...)
			if c.change != nil {
				c.change(p)
			}
			_, err := p.prepare(c.ask)
			if !errors.Is(err, nodes.ErrRefused) && !errors.Is(err, p.outbox.refuse) || err == nil || !strings.Contains(err.Error(), c.says) {
				t.Errorf("%v, want it to say %q", err, c.says)
			}
			if len(p.runs()) != 0 || len(p.trees.created) != 0 {
				t.Errorf("runs %d, trees %v", len(p.runs()), p.trees.created)
			}
		})
	}
}

func TestAnAgentPreparesNoRelease(t *testing.T) {
	p := newPreparing(t)
	if _, err := p.leading().PrepareRelease(p.agentCtx(), p.project, lead.ReleaseAsk{}, nil); !errors.Is(err, nodes.ErrRefused) || len(p.runs()) != 0 {
		t.Errorf("%v", err)
	}
	// It is refused before anything is asked or made.
	if p.origin.asked != 0 || len(p.trees.created) != 0 {
		t.Errorf("asked %d, trees %v", p.origin.asked, p.trees.created)
	}
}

// Rules that are not there or cannot be read are asked, never guessed; the answers become the text
// the run adds, and a first release may count from a commit of the line.
func TestTheRulesOfAReleaseAreAsked(t *testing.T) {
	for name, text := range map[string]string{"none": "", "half": "Number: VERSION\n", "a link": "unreadable"} {
		t.Run(name, func(t *testing.T) {
			p := newPreparing(t)
			p.origin.since.Release, p.origin.since.Tag = "", releasing.Tag{}
			if text == "" {
				delete(p.files, artifacts.ReleaseRulesFile)
			} else {
				p.files[artifacts.ReleaseRulesFile] = text
			}
			if _, err := p.prepare(lead.ReleaseAsk{}); !errors.Is(err, lead.ErrReleaseRules) || !errors.Is(err, nodes.ErrRefused) || len(p.runs()) != 0 {
				t.Fatalf("%v", err)
			}
			rules := releasing.Rules{Number: "VERSION", Tag: "vX.Y.Z by CI"}
			run, err := p.prepare(lead.ReleaseAsk{Rules: &rules, Raises: "A fix raises the last part.", From: strings.Repeat("d", 40)})
			p.must(err)
			got := p.told(run.ID)
			if got.Rules != (artifacts.ReleaseRules{Number: "VERSION", Tag: "vX.Y.Z by CI"}) || !strings.Contains(got.Document, "A fix raises the last part.") ||
				len(got.Changes) != 1 || got.Last != (artifacts.ReleaseLast{}) {
				t.Errorf("%+v", got)
			}
		})
	}
	// Nothing in the project would change, so there is nothing to send.
	p := newPreparing(t)
	p.files[artifacts.ReleaseRulesFile] = "Number: only in the tag\nNotes: none\nTag: vX.Y.Z by a person\n"
	if _, err := p.prepare(lead.ReleaseAsk{}); !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "notes file") || len(p.runs()) != 0 {
		t.Errorf("%v", err)
	}
}

// Several prefixes take two readings, which have to be of one tip: the first tells the tip and no
// release, the second is of the prefix the rules' tag line names, which may be none at all.
func TestTheRulesPickTheTagsOfARelease(t *testing.T) {
	for name, c := range map[string]struct {
		prefix string
		moved  bool
		says   string
	}{
		"a prefix":            {prefix: "v"},
		"no prefix":           {prefix: ""},
		"moved":               {prefix: "v", moved: true, says: "moved"},
		"a prefix no tag has": {prefix: "web-", says: "web-"},
	} {
		t.Run(name, func(t *testing.T) {
			p := newPreparing(t)
			p.files[artifacts.ReleaseRulesFile] = "Number: VERSION\nNotes: CHANGES.txt\nTag: " + c.prefix + "X.Y.Z by a person\n"
			picked := p.origin.since
			picked.Prefixes = []string{"", "v"}
			picked.Tag.Prefix = c.prefix
			p.origin.since = releasing.Since{Tip: base, Prefixes: picked.Prefixes}
			if c.moved {
				picked.Tip = strings.Repeat("9", 40)
			}
			p.origin.chosen = &picked
			run, err := p.prepare(lead.ReleaseAsk{})
			switch {
			case c.says != "":
				if !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), c.says) || len(p.runs()) != 0 {
					t.Errorf("%v, want it to say %q", err, c.says)
				}
			case err != nil || run.BaseCommit != base || p.origin.prefix == nil || *p.origin.prefix != c.prefix:
				t.Errorf("%v %+v", err, run)
			}
		})
	}
}

// The answers on the rules are not asked a second time: Reel has them in what the run before was
// told. Rules on the branch that cannot be read are asked again all the same.
func TestTheRulesOfAReleaseAreAskedOnce(t *testing.T) {
	p := newPreparing(t)
	delete(p.files, artifacts.ReleaseRulesFile)
	rules := releasing.Rules{Number: "VERSION", Tag: "vX.Y.Z by CI"}
	run, err := p.prepare(lead.ReleaseAsk{Rules: &rules, Raises: "A fix raises the last part."})
	p.must(err)
	first := p.told(run.ID)
	p.must(p.leading().Engine.Cancel(p.ctx, run.ID, "not now"))
	again, err := p.prepare(lead.ReleaseAsk{})
	p.must(err)
	if got := p.told(again.ID); got.Document != first.Document || got.Rules != first.Rules {
		t.Errorf("%+v", got)
	}
	p.must(p.leading().Engine.Cancel(p.ctx, again.ID, "not now"))
	p.files[artifacts.ReleaseRulesFile] = "Number: VERSION\n"
	if _, err := p.prepare(lead.ReleaseAsk{}); !errors.Is(err, lead.ErrReleaseRules) {
		t.Errorf("%v", err)
	}
}

// What Reel's own record says of the last release it merged goes to the reading of the branch.
func TestReelsRecordOfTheLastReleaseIsRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, r, _, stop := sendingRelease(t, nil)
		defer stop()
		origin := &releases{since: sinceOne()}
		l := p.leading()
		l.Releases = origin
		_, err := l.ReadRelease(p.ctx, p.project, nil, nil)
		p.must(err)
		if origin.known != (releasing.Described{}) {
			t.Errorf("a release not merged: %+v", origin.known)
		}
		p.yes(r)
		settle()
		p.mergedUnasked(r.ID)
		_, err = l.ReadRelease(p.ctx, p.project, nil, nil)
		p.must(err)
		if origin.known.Through != base || origin.known.Request == 0 {
			t.Errorf("%+v", origin.known)
		}
	})
}
