package nodes_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
)

// queued is the harness's tasks with a queue that keeps what is written into it.
type queued struct {
	tasks
	items map[string]nodes.Queueing
	// started are the tasks Jig works on.
	started map[string]bool
	writes  int
	// full fails the write of the queue, cycle what the queue says of a batch before it is made.
	full, cycle error
}

func (q *queued) Queue(string) (out nodes.Queue, err error) {
	for id := range q.items {
		out.Items = append(out.Items, nodes.Queued{ID: id})
	}
	return out, nil
}

func (q *queued) CheckAll(string, []nodes.Queueing) error { return q.cycle }

func (q *queued) EnqueueAll(_ string, batch []nodes.Queueing) error {
	if q.full != nil {
		return q.full
	}
	q.writes++
	for _, e := range batch {
		q.items[e.ID] = e
	}
	return nil
}

func (q *queued) Unstarted(_, id string) error {
	if q.started[id] {
		return fmt.Errorf("%w: %s was started in Jig", nodes.ErrRefused, id)
	}
	return nil
}

func filing(h *harness) *queued {
	q := &queued{tasks: h.files, items: map[string]nodes.Queueing{}, started: map[string]bool{}}
	h.engine.Tasks = q
	return q
}

func filed(id string, after ...string) nodes.Filed {
	out := nodes.Filed{Task: nodes.NewTask{ID: id, Title: "Task " + id, Goal: "Do " + id + "."}, Priority: 2}
	for _, on := range after {
		out.After = append(out.After, nodes.After{Task: on, Reason: "needs " + on})
	}
	return out
}

func (h *harness) typed(kind, task string) (out []journal.Event) {
	h.Helper()
	for _, e := range h.events() {
		if e.Type == kind && (task == "" || e.Task == task) {
			out = append(out, e)
		}
	}
	return out
}

// A batch is one write of the queue, and the journal says the agent filed it.
func TestABatchIsFiledWholeByAnAgent(t *testing.T) {
	h := newHarness(t, nodes.Off)
	q := filing(h)
	h.must(h.engine.FileTasks(h.agentCtx(), h.project, []nodes.Filed{filed("a"), filed("b", "a"), filed("c", "a", "b")}))
	if q.writes != 1 || len(q.items) != 3 {
		t.Fatalf("%d writes, %+v", q.writes, q.items)
	}
	if got := q.items["c"]; got.Priority != 2 || len(got.After) != 2 || got.After[0].Reason != "needs a" {
		t.Errorf("c = %+v", got)
	}
	for _, id := range []string{"a", "b", "c"} {
		made, added := h.typed("tasks.filed", id), h.typed("task.queued", id)
		if len(made) != 1 || made[0].Actor != journal.Agent || made[0].Conversation != "c-1" || len(added) != 1 || added[0].Actor != journal.Agent {
			t.Errorf("%s: %+v %+v", id, made, added)
		}
		// What Reel writes on the same call stays Reel's.
		if said := h.typed("task.added", id); len(said) != 1 || said[0].Actor != journal.Reel || said[0].Conversation != "" {
			t.Errorf("%s: %+v", id, said)
		}
	}
	if got := h.typed("queue.changed", ""); len(got) != 1 || got[0].Actor != journal.Agent {
		t.Errorf("queue.changed = %+v", got)
	}
}

// A batch with anything wrong in it writes nothing, and the answer says all that is wrong.
func TestARefusedBatchWritesNothing(t *testing.T) {
	h := newHarness(t, nodes.Off)
	q := filing(h)
	h.task("there")
	before := len(h.events())
	for name, batch := range map[string][]nodes.Filed{
		"an unknown wait":     {filed("a"), filed("b", "nobody")},
		"a task not queued":   {filed("a", "there")},
		"one id twice":        {filed("a"), filed("a")},
		"an id that is taken": {filed("a"), filed("there")},
		"a priority":          {filed("a"), {Task: nodes.NewTask{ID: "b", Title: "b", Goal: "Do."}, Priority: 9}},
		"a wait with no why":  {filed("a"), {Task: nodes.NewTask{ID: "b", Title: "b", Goal: "Do."}, After: []nodes.After{{Task: "a"}}}},
		"nothing at all":      {},
	} {
		if err := h.engine.FileTasks(h.agentCtx(), h.project, batch); !refused(err) && !errors.Is(err, nodes.ErrTaskExists) && !errors.Is(err, nodes.ErrInvalidTask) {
			t.Errorf("%s: %v", name, err)
		}
	}
	q.cycle = fmt.Errorf("%w: the dependency would close a cycle", nodes.ErrRefused)
	if err := h.engine.FileTasks(h.agentCtx(), h.project, []nodes.Filed{filed("a", "b"), filed("b", "a")}); !refused(err) {
		t.Errorf("a cycle: %v", err)
	}
	q.cycle = nil
	err := h.engine.FileTasks(h.agentCtx(), h.project, []nodes.Filed{filed("a", "x"), filed("b", "y")})
	if err == nil || !strings.Contains(err.Error(), "x") || !strings.Contains(err.Error(), "y") {
		t.Errorf("not all is said: %v", err)
	}
	if _, made := h.files["a"]; made || q.writes != 0 || len(h.events()) != before {
		t.Errorf("something was written: %v, %d writes", made, q.writes)
	}
}

// Folders that did not reach the queue are named, and filed again with existing.
func TestTasksLeftOutOfTheQueueAreFiledAgain(t *testing.T) {
	h := newHarness(t, nodes.Off)
	q := filing(h)
	q.full = errors.New("the disk is full")
	err := h.engine.FileTasks(h.agentCtx(), h.project, []nodes.Filed{filed("a"), filed("b", "a")})
	if !errors.Is(err, nodes.ErrTaskSaved) || !strings.Contains(err.Error(), "a, b") || !errors.Is(err, q.full) {
		t.Fatalf("%v", err)
	}
	brief := h.files["a"].Brief
	q.full = nil
	again := []nodes.Filed{filed("a"), filed("b", "a")}
	again[0].Existing, again[1].Existing = true, true
	again[0].Task = nodes.NewTask{ID: "a", Title: "another", Goal: "Another."}
	h.must(h.engine.FileTasks(h.agentCtx(), h.project, again))
	if q.writes != 1 || len(q.items) != 2 || q.items["a"].New != nil || !slices.Equal(h.files["a"].Brief, brief) {
		t.Errorf("%d writes, %+v", q.writes, q.items)
	}
}

// existing is for what a tool made and did not queue: not a person's task, one that was queued and
// taken out, one with a run, or one Jig works on.
func TestExistingTakesOnlyWhatAToolLeftBehind(t *testing.T) {
	h := newHarness(t, nodes.Off)
	q := filing(h)
	agent := h.agentCtx()
	again := func(id string) error {
		e := filed(id)
		e.Existing = true
		return h.engine.FileTasks(agent, h.project, []nodes.Filed{e})
	}
	// left has the queue fail, so that the folder stays outside it.
	left := func(id string) {
		t.Helper()
		q.full = errors.New("full")
		if err := h.engine.FileTasks(agent, h.project, []nodes.Filed{filed(id)}); !errors.Is(err, nodes.ErrTaskSaved) {
			t.Fatalf("%s: %v", id, err)
		}
		q.full = nil
	}

	h.task("persons")
	h.must(h.engine.FileTasks(agent, h.project, []nodes.Filed{filed("dropped")}))
	delete(q.items, "dropped")
	h.must(h.engine.FileTasks(agent, h.project, []nodes.Filed{filed("queued")}))
	left("running")
	_, err := h.engine.StartManual(context.Background(), h.project, "running", "abc")
	h.must(err)
	left("jigs")
	q.started["jigs"] = true
	writes := q.writes
	for _, id := range []string{"persons", "dropped", "queued", "running", "jigs", "nobody"} {
		if err := again(id); !refused(err) && !errors.Is(err, nodes.ErrNotFound) {
			t.Errorf("%s: %v", id, err)
		}
	}
	if q.writes != writes {
		t.Errorf("%d writes", q.writes-writes)
	}
}
