package sqlite

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

// startAtOnce starts autopilot runs of the given tasks through connections of their own.
func (f *fixture) startAtOnce(limit int, tasks []string) int {
	f.Helper()
	f.limit(f.project.ID, limit)
	var started atomic.Int32
	var wg sync.WaitGroup
	for i, task := range tasks {
		_, engine := engineOn(f.T, f.dir)
		wg.Go(func() {
			_, err := engine.StartAutopilot(f.ctx, f.project.ID, task, "abc", fmt.Sprintf("/work/trees/%d", i))
			switch {
			case err == nil:
				started.Add(1)
			case !errors.Is(err, nodes.ErrRefused) && !errors.Is(err, nodes.ErrNoSlot):
				f.Error(err)
			}
		})
	}
	wg.Wait()
	return int(started.Load())
}

func TestAutopilotKeepsItsLimit(t *testing.T) {
	f := newFixture(t)
	if got := f.startAtOnce(2, []string{"a", "b", "c", "d", "e", "f", "g", "h"}); got != 2 {
		t.Fatalf("%d runs for 2 slots", got)
	}
	// A manual run comes on top.
	f.manual("hand")
}

func TestOneTaskIsNotLedTwice(t *testing.T) {
	f := newFixture(t)
	if got := f.startAtOnce(8, []string{"a", "a", "a", "a", "a", "a"}); got != 1 {
		t.Fatalf("the task runs %d times", got)
	}
	if _, err := f.engine.StartManual(f.ctx, f.project.ID, "a", "abc"); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("a manual run beside it: %v", err)
	}
}

func TestOneManualRunInACheckout(t *testing.T) {
	f := newFixture(t)
	f.manual("a")
	if _, err := f.engine.StartManual(f.ctx, f.project.ID, "b", "abc"); !errors.Is(err, nodes.ErrRefused) {
		t.Fatalf("a second manual run: %v", err)
	}
	// Another project has its own checkout.
	p, err := f.engine.AddProject(f.ctx, "/work/other")
	f.must(err)
	f.must(f.engine.SetTrust(f.ctx, p.ID, "", true))
	_, err = f.engine.StartManual(f.ctx, p.ID, "a", "abc")
	f.must(err)
}

// A run that waits gives its slot up, or an autopilot with stops would stand still.
func TestAWaitingRunHoldsNoSlot(t *testing.T) {
	f := newFixture(t)
	f.must(f.engine.SetAutopilot(f.ctx, f.project.ID, nodes.Stops))
	first, err := f.auto("a", 1)
	f.must(err)
	if _, err := f.auto("b", 1); !errors.Is(err, nodes.ErrNoSlot) {
		t.Fatalf("beside a running one: %v", err)
	}
	ask := output("questions")
	ask.Artifact = []byte(`{"questions":[{"id":"q","text":"t","options":["a"],"recommended":"a","reason":"r"}]}`)
	f.must(f.engine.Finish(f.ctx, f.claim(first.ID).ID, ask))
	_, err = f.auto("b", 1)
	f.must(err)
}

// The autopilot counts the finished runs that still wait for a merge: those the journal has no end
// of the wait for.
func TestUnsettledRunsAreThoseWithNoEndOfTheirPull(t *testing.T) {
	f := newFixture(t)
	f.must(f.engine.SetAutopilot(f.ctx, f.project.ID, nodes.Free))
	var runs []nodes.Run
	for _, task := range []string{"a", "b", "c"} {
		r, err := f.auto(task, 5)
		f.must(err)
		runs = append(runs, r)
	}
	f.must(f.engine.Pull(f.ctx, runs[0].ID, true, ""))
	f.must(f.engine.Pull(f.ctx, runs[1].ID, false, "a check failed"))
	// One that is looked at again waits again, until its next end.
	unsettled := func(want ...string) {
		t.Helper()
		f.read(func(tx nodes.Tx) error {
			got, err := tx.Runs(nodes.RunFilter{Project: f.project.ID, Unsettled: true})
			var ids []string
			for _, r := range got {
				ids = append(ids, r.ID)
			}
			if !slices.Equal(ids, want) {
				t.Errorf("unsettled %v, want %v", ids, want)
			}
			return err
		})
	}
	again := journal.Event{Scope: journal.Scope{Project: f.project.ID, Task: "b", Run: runs[1].ID}, Type: nodes.PullAgain, Actor: journal.Person, Version: "test", OccurredAt: time.Now(), RecordedAt: time.Now()}
	f.must(f.store.Write(f.ctx, func(tx nodes.Tx) error { return tx.AppendEvent(again) }))
	unsettled(runs[1].ID, runs[2].ID)
	f.must(f.engine.Pull(f.ctx, runs[1].ID, false, "a check failed"))
	unsettled(runs[2].ID)
	f.read(func(tx nodes.Tx) error {
		got, err := tx.Runs(nodes.RunFilter{Project: f.project.ID, Unsettled: true})
		if err != nil {
			return err
		}
		all, err := tx.Runs(nodes.RunFilter{Project: f.project.ID})
		if other, err := tx.Runs(nodes.RunFilter{Project: f.project.ID, Reach: reach.PullRequest}); err != nil || len(other) != 0 {
			t.Errorf("of another level: %+v, %v", other, err)
		}
		if len(got) != 1 || got[0].ID != runs[2].ID || len(all) != 3 {
			t.Errorf("unsettled %+v of %d", got, len(all))
		}
		return err
	})
}

// Two projects may name a task alike.
func TestProjectsDoNotShareTasks(t *testing.T) {
	f := newFixture(t)
	other, err := f.engine.AddProject(f.ctx, "/work/other")
	f.must(err)
	f.must(f.engine.SetTrust(f.ctx, other.ID, "", true))
	mine := f.manual("same")
	theirs, err := f.engine.StartManual(f.ctx, other.ID, "same", "def")
	f.must(err)
	f.must(f.engine.Cancel(f.ctx, mine.ID, "no"))
	f.read(func(tx nodes.Tx) error {
		for project, want := range map[string]nodes.Run{f.project.ID: mine, other.ID: theirs} {
			runs, err := tx.Runs(nodes.RunFilter{Project: project, Task: "same"})
			if err != nil {
				return err
			}
			list, err := tx.Artifacts(project, "same")
			if err != nil {
				return err
			}
			if len(runs) != 1 || runs[0].ID != want.ID || len(list) != 1 {
				t.Errorf("%s: runs %d, artifacts %d", project, len(runs), len(list))
			}
		}
		r, err := tx.Run(theirs.ID)
		if r.Status != nodes.RunRunning {
			t.Errorf("the other project's run is %s", r.Status)
		}
		return err
	})
}

// Whatever their mode and project, two unfinished runs never work in one tree.
func TestTwoRunsNeverShareATree(t *testing.T) {
	f := newFixture(t)
	other, err := f.engine.AddProject(f.ctx, "/work/other")
	f.must(err)
	f.must(f.engine.SetTrust(f.ctx, other.ID, "", true))
	f.must(f.engine.SetAutopilot(f.ctx, other.ID, nodes.Free))
	f.limit(other.ID, 5)
	first, err := f.auto("a", 5)
	f.must(err)
	start := func(project, task, tree string) error {
		_, err := f.engine.StartAutopilot(f.ctx, project, task, "abc", tree)
		return err
	}
	if err := start(f.project.ID, "b", first.Tree); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("a second run in the tree: %v", err)
	}
	if err := start(other.ID, "a", first.Tree); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("another project's run in the tree: %v", err)
	}
	f.manual("hand")
	if err := start(other.ID, "b", f.project.Path); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("an autopilot run in a checkout a manual run holds: %v", err)
	}
	// A finished run leaves its tree.
	f.must(f.engine.Cancel(f.ctx, first.ID, "done"))
	f.must(start(f.project.ID, "b", first.Tree))
}
