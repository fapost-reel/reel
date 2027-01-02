package lead_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
	"github.com/fapost-reel/reel/domain/settings"
	"github.com/fapost-reel/reel/domain/workspace"
)

func (w *world) runs() (all []nodes.Run) {
	w.t.Helper()
	w.read(func(tx nodes.Tx) (err error) { all, err = tx.Runs(nodes.RunFilter{}); return err })
	return all
}

// A pull request from a commit the main branch does not have would carry somebody else's work, so
// the run does not begin.
func TestABaseOutsideTheMainBranchIsRefused(t *testing.T) {
	w := newWorld(t)
	w.task("a")
	w.outbox.refuse = errors.New("the commit is not in the main branch of the repository: push it, then run again")
	_, err := w.leader(w.store).StartManual(w.ctx, w.project, "a")
	if !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "push it") || len(w.runs()) != 0 {
		t.Fatalf("%v, runs %v", err, w.runs())
	}
	if !slices.Equal(w.outbox.asked, []string{root + " octocat " + head}) {
		t.Errorf("asked %q", w.outbox.asked)
	}
	w.outbox.refuse = nil
	r, err := w.leader(w.store).StartManual(w.ctx, w.project, "a")
	w.must(err)
	if r.BaseCommit != head || r.Mode != nodes.Manual || r.Tree != root || r.Status != nodes.RunRunning {
		t.Errorf("%+v", r)
	}
}

func TestStartManualRefusals(t *testing.T) {
	w := newWorld(t)
	w.task("a")
	w.task("b")
	l := w.leader(w.store)
	w.trees.main = workspace.ErrBusy
	if _, err := l.StartManual(w.ctx, w.project, "a"); !errors.Is(err, workspace.ErrBusy) || !strings.Contains(err.Error(), "then run again") {
		t.Errorf("a checkout with changes: %v", err)
	}
	w.trees.main = nil
	_, err := l.StartManual(w.ctx, w.project, "a")
	w.must(err)
	for _, task := range []string{"a", "b"} {
		if _, err := l.StartManual(w.ctx, w.project, task); !errors.Is(err, nodes.ErrRefused) {
			t.Errorf("%s while a manual run is unfinished: %v", task, err)
		}
	}

	// A route that sends nothing asks nothing of the forge.
	w = newWorld(t)
	w.source.Proc = processtest.Process(process.T1)
	w.outbox.refuse = errors.New("no account")
	w.task("a")
	if _, err := w.leader(w.store).StartManual(w.ctx, w.project, "a"); err != nil || len(w.outbox.asked) != 0 {
		t.Errorf("%v, asked %v", err, w.outbox.asked)
	}
}

// A new file that was in no verified change, such as one a person made meanwhile, is not taken away.
func TestAFileThatWasNotSentStays(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.unasked()
		w.trees.changes = []string{"a.go", "notes.txt"}
		w.agent.do = func(req executors.Request) turn {
			if req.Output != artifacts.PullRequest {
				return turn{}
			}
			b, err := artifacts.EncodePullRequest(artifacts.PullRequestContent{
				URL: "https://example.invalid/pull/1", Number: 1, Branch: "b", Commit: strings.Repeat("0", 40), LeftOut: []string{"notes.txt"},
				Version: artifacts.VersionChange{Known: true},
			})
			w.must(err)
			return turn{result: &executors.Result{Status: executors.Completed, Kind: req.Output, Artifact: b, Usage: usage}}
		}
		r := w.manual("a")
		stop := w.daemon(w.store)
		defer stop()
		settle()
		got := w.events(r.ID, "checkout.")
		if len(got) != 1 || got[0].Type != "checkout.left" || !strings.Contains(got[0].Reason, "notes.txt") || strings.Contains(got[0].Reason, "a.go") {
			t.Fatal(w.state(r.ID), got)
		}
		if !slices.Equal(w.trees.kept, []string{"notes.txt"}) {
			t.Errorf("kept %q", w.trees.kept)
		}
	})
}

// A completed run that sent its work leaves the checkout as it found it, unless a person has
// touched it since.
func TestTheCheckoutAfterAShippedRun(t *testing.T) {
	for name, c := range map[string]struct {
		damage func(*world)
		event  string
		says   string
	}{
		"restored":        {func(*world) {}, "checkout.restored", ""},
		"a person's edit": {func(w *world) { w.trees.restoreErr = workspace.ErrBusy }, "checkout.left", "a.go"},
		"no ship":         {func(w *world) { w.source.Proc = processtest.Process(process.T1) }, "checkout.left", "a.go"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.unasked()
				c.damage(w)
				w.trees.changes = []string{"a.go"}
				r := w.manual("a")
				stop := w.daemon(w.store)
				defer stop()
				settle()
				got := w.events(r.ID, "checkout.")
				if w.run(r.ID).Status != nodes.RunCompleted || len(got) != 1 || got[0].Type != c.event || !strings.Contains(got[0].Reason, c.says) {
					t.Fatal(w.state(r.ID), got)
				}
				// Consolidation's patch holds the change and the knowledge.
				if c.event == "checkout.restored" && !slices.Equal(w.trees.restored, []string{"patch of knowledge"}) {
					t.Errorf("restored %q", w.trees.restored)
				}
			})
		})
	}
}

func fresh(id string) nodes.NewTask {
	return nodes.NewTask{ID: id, Title: "A change", Goal: "It changes.", Class: process.T1}
}

func (w *world) exists(id string) bool {
	w.t.Helper()
	_, err := w.tasks.Read(root, id)
	if err != nil && !errors.Is(err, nodes.ErrNotFound) {
		w.t.Fatal(err)
	}
	return err == nil
}

func TestStartNewStartsAManualRunAndFilesNothing(t *testing.T) {
	w := newWorld(t)
	r, err := w.leader(w.store).StartNew(w.ctx, w.project, fresh("a"))
	w.must(err)
	if r.Task != "a" || r.Mode != nodes.Manual || r.Tree != root || r.BaseCommit != head || r.Status != nodes.RunRunning {
		t.Errorf("%+v", r)
	}
	// Queued, Jig would advise it to its own sessions, which do not see the run.
	queue, err := w.tasks.Queue(root)
	w.must(err)
	if len(queue.Items) != 0 {
		t.Errorf("queued: %v", queue)
	}
}

// A task whose folder was made cannot be taken back, so whatever refuses a start is asked first.
// Only a manual run in the checkout sends the task to the queue: changes in the checkout are no
// "taken", or the task a person wanted to lead would go to the autopilot, which merges by itself.
func TestStartNewRefusesBeforeTheTaskIsMade(t *testing.T) {
	for name, c := range map[string]struct {
		damage func(*world)
		class  process.Class
		taken  bool
		is     error
		says   string
	}{
		"a checkout with changes": {damage: func(w *world) {
			w.trees.main = &workspace.Changed{Files: []string{"a.go"}, Err: workspace.ErrBusy}
		}, is: workspace.ErrBusy, says: "then run again"},
		"an account": {damage: func(w *world) { w.outbox.refuse = errors.New("no account") }, is: nodes.ErrRefused, says: "no account"},
		"no route":   {damage: func(*world) {}, class: process.T2, is: nodes.ErrRefused, says: "queue"},
		"a route that would write without a yes": {
			damage: func(w *world) { w.source.Proc = processtest.Classes() }, class: process.T3, is: nodes.ErrRefused, says: "design",
		},
		"a team rule": {damage: func(w *world) { w.source.Settings = settings.Team{Flow: "staging"} }, is: nodes.ErrRefused, says: "git.flow"},
		"a branch name git does not take": {
			damage: func(w *world) {
				w.source.BranchErr = fmt.Errorf("%w: git.branch_template makes no branch name", settings.ErrInvalid)
			},
			is: nodes.ErrRefused, says: "git.branch_template",
		},
		"a manual run": {
			damage: func(w *world) {
				w.manual("other")
				w.trees.main = workspace.ErrBusy
			},
			taken: true, is: nodes.ErrRefused, says: "the run of other works in your checkout",
		},
	} {
		w := newWorld(t)
		c.damage(w)
		before := len(w.runs())
		task := fresh("a")
		if c.class != "" {
			task.Class = c.class
		}
		_, err := w.leader(w.store).StartNew(w.ctx, w.project, task)
		if !errors.Is(err, c.is) || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v", name, err)
		}
		var busy *nodes.CheckoutBusy
		if taken := errors.As(err, &busy) && busy.ByRun(); taken != c.taken {
			t.Errorf("%s: taken %v: %v", name, taken, err)
		}
		if w.exists("a") || len(w.runs()) != before || errors.Is(err, nodes.ErrTaskSaved) {
			t.Errorf("%s: the task or a run was made: %v", name, err)
		}
	}
}

// After the folder is made the answer is another: the task is there, and to ask again would only be
// told that its id is taken.
func TestAStartThatFailsAfterTheTaskWasMadeSaysItIsSaved(t *testing.T) {
	for name, damage := range map[string]func(*world){
		"the run":    func(w *world) { clear(w.source.Proc.Instructions) },
		"its record": func(w *world) { w.tasks.FailRead("a", errors.New("the disk is gone")) },
	} {
		w := newWorld(t)
		damage(w)
		_, err := w.leader(w.store).StartNew(w.ctx, w.project, fresh("a"))
		if !errors.Is(err, nodes.ErrTaskSaved) || len(w.runs()) != 0 {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A start the gate refuses leaves no folder of the task, so that the same text can be sent again.
func TestAStartRefusedByTheGateLeavesNothing(t *testing.T) {
	w := newWorld(t)
	l := w.leader(w.store)
	l.Engine.Drain(switching)
	_, err := l.StartNew(w.ctx, w.project, fresh("a"))
	if !errors.Is(err, nodes.ErrShut) || !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), switching) {
		t.Fatal(err)
	}
	if w.exists("a") || len(w.runs()) != 0 || errors.Is(err, nodes.ErrTaskSaved) {
		t.Fatalf("the task or a run was made: %v", err)
	}
	// The gate is asked before the checkout and the forge are.
	w.outbox.refuse = errors.New("the forge was asked")
	if _, err := l.StartNew(w.ctx, w.project, fresh("a")); !errors.Is(err, nodes.ErrShut) {
		t.Fatal(err)
	}
	w.outbox.refuse = nil
	w.task("b")
	if _, err := l.StartManual(w.ctx, w.project, "b"); !errors.Is(err, nodes.ErrShut) {
		t.Fatal(err)
	}
	l.Engine.Reopen()
	if _, err := l.StartNew(w.ctx, w.project, fresh("a")); err != nil {
		t.Fatal(err)
	}
}

// A run that continues another on a newer commit works in a tree of its own, so it holds no checkout.
func TestAContinuedRunDoesNotHoldTheCheckout(t *testing.T) {
	w := newWorld(t)
	was := w.manual("a")
	w.must(w.engine(w.store).Cancel(w.ctx, was.ID, "no"))
	continued := was
	continued.ID, continued.Previous, continued.Tree, continued.OwnTree, continued.Status = "continued", was.ID, "/work/trees/continued", true, nodes.RunRunning
	w.must(w.store.Write(w.ctx, func(tx nodes.Tx) error { return tx.InsertRun(continued) }))
	w.task("b")
	if _, err := w.leader(w.store).StartManual(w.ctx, w.project, "b"); err != nil {
		t.Fatal(err)
	}
}
