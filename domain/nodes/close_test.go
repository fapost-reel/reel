package nodes_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

// completedRun leads an autopilot run of a T1 task, whose verification Reel runs, to its end.
func (h *harness) completedRun() nodes.Run {
	h.Helper()
	r := h.classed(nodes.Free, process.T1, "")
	h.follow(r.ID)
	if got := h.run(r.ID).Status; got != nodes.RunCompleted {
		h.Fatal(got)
	}
	return r
}

func (h *harness) merged(run string) {
	h.Helper()
	h.must(h.engine.Pull(h.ctx, run, true, ""))
}

// closing does one turn of the leader and returns the runs it had to close.
func (h *harness) closing() []string {
	h.Helper()
	list, err := h.engine.Unclosed(h.ctx)
	h.must(err)
	for _, run := range list {
		h.must(h.engine.CloseTask(h.ctx, run))
	}
	return list
}

func (h *harness) said(kind string) (out []journal.Event) {
	h.Helper()
	for _, e := range h.events() {
		if e.Type == kind {
			out = append(out, e)
		}
	}
	return out
}

// open says that the task is not closed and why the journal says so, once.
func (h *harness) open(status, why string) {
	h.Helper()
	left := h.said(nodes.TaskLeftOpen)
	if h.files["a"].Status != status || len(left) != 1 || !strings.Contains(left[0].Reason, why) || len(h.said(nodes.TaskClosed)) != 0 {
		h.Fatalf("status %s, %+v", h.files["a"].Status, left)
	}
}

// pruning is a harness's tasks with a prune of its own.
type pruning struct {
	tasks
	asked *int
	err   error
	// working is what the last prune was given, when set.
	working *[]string
}

func (p pruning) Prune(_ string, _ bool, _ *int64, working []string) (nodes.Pruned, error) {
	*p.asked++
	if p.working != nil {
		*p.working = working
	}
	return nodes.Pruned{Removed: []nodes.PrunedItem{{Ref: "task:a", Status: "consolidated"}}}, p.err
}

// A merged run closes its task once, says what knowledge it recorded and prunes the queue as Reel.
func TestAMergedRunClosesItsTask(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Free)
	asked := 0
	h.engine.Tasks = pruning{tasks: h.files, asked: &asked}
	r := h.completedRun()
	if got := h.closing(); len(got) != 0 || h.files["a"].Status != "active" {
		t.Fatalf("before the merge: %v %s", got, h.files["a"].Status)
	}
	h.merged(r.ID)
	h.closing()
	report := h.node(r.ID).Output
	closed := h.said(nodes.TaskClosed)
	if h.files["a"].Status != "consolidated" || len(closed) != 1 || !strings.Contains(closed[0].Reason, report) || !strings.Contains(closed[0].Reason, "changed") {
		t.Fatalf("status %s, %+v", h.files["a"].Status, closed)
	}
	if pruned := h.said("queue.pruned"); asked != 1 || len(pruned) != 1 || pruned[0].Actor != journal.Reel {
		t.Errorf("%d prunes, %+v", asked, pruned)
	}
	h.must(h.engine.CloseTask(h.ctx, r.ID))
	if got := h.closing(); len(got) != 0 || asked != 1 || len(h.said(nodes.TaskClosed)) != 1 {
		t.Errorf("again: %v, %d prunes", got, asked)
	}
}

func TestAFailedPruneLeavesTheTaskClosed(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Free)
	asked := 0
	h.engine.Tasks = pruning{tasks: h.files, asked: &asked, err: nodes.ErrFileChanged}
	r := h.completedRun()
	h.merged(r.ID)
	h.closing()
	if h.files["a"].Status != "consolidated" || len(h.said("queue.prune_failed")) != 1 || len(h.said(nodes.TaskClosed)) != 1 {
		t.Errorf("status %s, %v", h.files["a"].Status, h.said("queue.prune_failed"))
	}
}

// The prune after a close is told which tasks Reel still works on.
func TestThePruneAfterACloseLeavesUnfinishedRuns(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Free)
	asked, working := 0, []string(nil)
	h.engine.Tasks = pruning{tasks: h.files, asked: &asked, working: &working}
	r := h.completedRun()
	h.manual("b")
	h.merged(r.ID)
	h.closing()
	if asked != 1 || !slices.Equal(working, []string{"b"}) {
		t.Errorf("%d prunes, working %v", asked, working)
	}
}

// Nothing is closed without a merge, for a run a person started or for one begun before Reel ran the
// checks.
func TestWhatIsNotClosed(t *testing.T) {
	t.Parallel()
	for name, run := range map[string]func(h *harness) nodes.Run{
		"left open": func(h *harness) nodes.Run {
			r := h.completedRun()
			h.must(h.engine.Pull(h.ctx, r.ID, false, "a check failed"))
			return r
		},
		"manual": func(h *harness) nodes.Run {
			r := h.classed(nodes.Off, process.T1, "")
			h.follow(r.ID)
			h.merged(r.ID)
			return r
		},
		"no checks in the route": func(h *harness) nodes.Run {
			r := h.auto("a")
			h.follow(r.ID)
			h.merged(r.ID)
			return r
		},
	} {
		mode := nodes.Free
		if name == "manual" {
			mode = nodes.Off
		}
		h := newHarness(t, mode)
		r := run(h)
		h.must(h.engine.CloseTask(h.ctx, r.ID))
		if got := h.closing(); len(got) != 0 || h.files["a"].Status != "active" || len(h.said(nodes.TaskLeftOpen)) != 0 {
			t.Errorf("%s: %v, status %s", name, got, h.files["a"].Status)
		}
	}
}

// A task given back and started again is not closed by the run before.
func TestALaterRunKeepsTheTaskOpen(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Free)
	r := h.completedRun()
	h.merged(r.ID)
	h.must(h.engine.ReturnToAutopilot(h.ctx, h.project, "a", "again"))
	_, err := h.engine.StartAutopilot(h.ctx, h.project, "a", "abc", "/work/trees/a2")
	h.must(err)
	h.closing()
	h.open("active", "later run")
}

func TestARunWithoutAKnowledgeReportKeepsTheTaskOpen(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Free)
	h.source.Proc = processtest.Classes()
	route := h.source.Proc.Routes[process.T1]
	route.Stages = route.Stages[:3]
	h.source.Proc.Routes[process.T1] = route
	h.task("a")
	r, err := h.engine.StartAutopilot(h.ctx, h.project, "a", "abc", "/work/trees/a")
	h.must(err)
	h.follow(r.ID)
	if h.node(r.ID).Stage != "verify" || h.given(artifacts.Knowledge) != nil {
		t.Fatal(h.walked())
	}
	h.merged(r.ID)
	h.closing()
	h.open("active", "knowledge")
}

// What the task's files refuse is said once; anything else is tried again and says nothing.
func TestWhatJigsFilesHoldAgainstAClose(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Free)
	r := h.completedRun()
	h.merged(r.ID)
	busy := errors.New("a session of Jig works on it")
	h.engine.Tasks = failingClose{h.files, busy}
	if err := h.engine.CloseTask(h.ctx, r.ID); !errors.Is(err, busy) {
		t.Fatal(err)
	}
	if list, _ := h.engine.Unclosed(h.ctx); len(list) != 1 || len(h.said(nodes.TaskLeftOpen)) != 0 {
		t.Fatalf("%v", list)
	}
	f := h.files["a"]
	f.Status = "abandoned"
	h.files["a"] = f
	h.engine.Tasks = h.files
	h.closing()
	h.closing()
	h.open("abandoned", "refused")
}

type failingClose struct {
	tasks
	err error
}

func (f failingClose) Close(string, string) error { return f.err }

// A merge Reel finds after it left the pull request open closes the task, though it was taken back from
// ready meanwhile.
func TestATaskTakenBackIsClosedByALaterMerge(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Free)
	r := h.verified(nodes.Free)
	h.follow(r.ID)
	h.state("ready", nil)
	h.must(h.engine.Pull(h.ctx, r.ID, false, "a check failed"))
	list := h.reopening()
	if len(list) != 1 || h.files["a"].Status != "active" || len(h.closing()) != 0 {
		t.Fatalf("taken back: %v %s", list, h.files["a"].Status)
	}
	h.must(h.engine.Landed(h.ctx, r.ID, time.Time{}))
	h.closing()
	if h.files["a"].Status != "consolidated" || len(h.said(nodes.TaskClosed)) != 1 {
		t.Errorf("status %s, %+v", h.files["a"].Status, h.said(nodes.TaskClosed))
	}
}

// A merge found after the person gave the task back does not take their word from it.
func TestATaskGivenBackIsNotClosedByALaterMerge(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Free)
	r := h.verified(nodes.Free)
	h.follow(r.ID)
	h.state("ready", nil)
	h.must(h.engine.Pull(h.ctx, r.ID, false, "a check failed"))
	h.reopening()
	h.must(h.engine.ReturnToAutopilot(h.ctx, h.project, "a", "once more"))
	h.must(h.engine.Landed(h.ctx, r.ID, time.Time{}))
	h.closing()
	if left := h.said(nodes.TaskLeftOpen); h.files["a"].Status != "active" || len(left) != 1 || len(h.said(nodes.TaskClosed)) != 0 {
		t.Errorf("status %s, %+v", h.files["a"].Status, left)
	}
}
