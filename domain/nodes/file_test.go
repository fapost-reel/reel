package nodes_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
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

// A release that a planning made and did not queue is queued by its own mark, and nothing else
// passes by it: not what a tool left, not a release that was queued and taken out.
func TestAReleaseLeftOutIsQueuedByItsOwnMark(t *testing.T) {
	h := newHarness(t, nodes.Off)
	q := filing(h)
	person := context.Background()
	release := func(id string, existing bool) error {
		e := filed(id)
		e.Release, e.Existing = true, existing
		return h.engine.FileTasks(person, h.project, []nodes.Filed{e})
	}
	q.full = errors.New("full")
	if err := release("release-notes-1", false); !errors.Is(err, nodes.ErrTaskSaved) {
		t.Fatal(err)
	}
	if err := h.engine.FileTasks(h.agentCtx(), h.project, []nodes.Filed{filed("tools")}); !errors.Is(err, nodes.ErrTaskSaved) {
		t.Fatal(err)
	}
	q.full = nil
	e := filed("release-notes-1")
	e.Existing = true
	if err := h.engine.FileTasks(h.agentCtx(), h.project, []nodes.Filed{e}); !refused(err) {
		t.Errorf("a tool queued a person's release: %v", err)
	}
	if err := release("tools", true); !refused(err) {
		t.Errorf("a tool's task passed for a release: %v", err)
	}
	for _, want := range []struct{ planned, queued bool }{{true, false}, {true, true}} {
		planned, queued, err := h.engine.PlannedRelease(person, h.project, "release-notes-1")
		if err != nil || planned != want.planned || queued != want.queued {
			t.Fatalf("planned %v, queued %v, %v: want %+v", planned, queued, err, want)
		}
		if !want.queued {
			h.must(release("release-notes-1", true))
		}
	}
	delete(q.items, "release-notes-1")
	if err := release("release-notes-1", true); !refused(err) {
		t.Errorf("a release taken out of the queue came back: %v", err)
	}
}

// edits counts the briefs that reach Jig to be changed.
type edits struct {
	*queued
	made int
}

func (e *edits) EditBrief(_, id string, _ nodes.BriefEdit, _ string) ([]byte, []byte, error) {
	e.made++
	before := e.tasks[id].Brief
	return before, before, nil
}

// A brief that holds a secret is not the agent's to change, whatever the change says: its digest
// can be computed from the file, so withholding it keeps nobody out.
func TestAnAgentDoesNotEditABriefThatHoldsASecret(t *testing.T) {
	h := newHarness(t, nodes.Off)
	e := &edits{queued: filing(h)}
	h.engine.Tasks = e
	h.files["keyed"] = nodes.TaskFiles{Brief: []byte("# Keyed\n\n## Goal\n\nUse AKIAIOSFODNN7EXAMPLE.\n"), Status: "active"}
	goal := "Do something else."
	edit := nodes.BriefEdit{Goal: &goal}
	if err := h.engine.EditBrief(h.agentCtx(), h.project, "keyed", edit, "read"); !refused(err) || e.made != 0 {
		t.Errorf("agent: %v, %d edits", err, e.made)
	}
	h.must(h.engine.EditBrief(h.ctx, h.project, "keyed", edit, "read"))
	if e.made != 1 {
		t.Errorf("person: %d edits", e.made)
	}
}

// Who wrote a brief is not told by who happened to read it first: only what an agent wrote is the
// agent's.
func TestABriefTheAgentOnlyReadFirstIsNotItsOwn(t *testing.T) {
	h := newHarness(t, nodes.Off)
	q := filing(h)
	wrote := func(task string) journal.Actor {
		t.Helper()
		for _, a := range h.artifacts(task) {
			if a.Kind == artifacts.Brief {
				return a.Producer.Actor
			}
		}
		t.Fatalf("no brief of %s", task)
		return ""
	}
	// Written by the person with Jig: Reel has not seen them.
	for _, id := range []string{"started", "edited"} {
		h.files[id] = nodes.TaskFiles{Brief: []byte("# " + id + "\n"), Class: process.T1, Status: "active"}
	}
	_, err := h.engine.StartManual(h.agentCtx(), h.project, "started", "abc")
	h.must(err)
	h.engine.Tasks = &edits{queued: q}
	goal := "More."
	h.must(h.engine.EditBrief(h.agentCtx(), h.project, "edited", nodes.BriefEdit{Goal: &goal}, "read"))
	h.engine.Tasks = q
	h.must(h.engine.FileTasks(h.agentCtx(), h.project, []nodes.Filed{filed("batched")}))
	for id, want := range map[string]journal.Actor{"started": journal.Person, "batched": journal.Agent} {
		if got := wrote(id); got != want {
			t.Errorf("%s: %s, want %s", id, got, want)
		}
	}
	// The first brief of the edited task is what was there before the edit.
	if got := wrote("edited"); got != journal.Person {
		t.Errorf("edited: %s", got)
	}
}

// A task a person made for an item of a roadmap, and the set that was to name it never recorded, is
// filed with it: whoever made it, as long as it never stood in the queue and never ran.
func TestARoadmapFilesATaskThatWasLeftBehind(t *testing.T) {
	h := newHarness(t, nodes.Off)
	q := filing(h)
	again := func(id string, fromRoadmap bool) error {
		e := filed(id)
		e.Existing, e.FromRoadmap = true, fromRoadmap
		return h.engine.FileTasks(h.ctx, h.project, []nodes.Filed{e})
	}
	queueable := func(id string) bool {
		t.Helper()
		ok, err := h.engine.Queueable(h.ctx, h.project, id)
		h.must(err)
		return ok
	}
	h.task("left")
	if err := again("left", false); !refused(err) {
		t.Errorf("without the roadmap: %v", err)
	}
	if !queueable("left") {
		t.Error("left is not queueable")
	}
	h.must(again("left", true))
	if q.items["left"].Priority != 2 {
		t.Errorf("%+v", q.items)
	}
	if err := again("left", true); !refused(err) || queueable("left") {
		t.Errorf("queued already: %v", err)
	}
	delete(q.items, "left")
	if err := again("left", true); !refused(err) || queueable("left") {
		t.Errorf("taken out of the queue: %v", err)
	}
	h.task("ran")
	_, err := h.engine.StartManual(h.ctx, h.project, "ran", "abc")
	h.must(err)
	h.task("jigs")
	q.started["jigs"] = true
	for _, id := range []string{"ran", "jigs"} {
		if err := again(id, true); !refused(err) || queueable(id) {
			t.Errorf("%s: %v", id, err)
		}
	}
}

// A link writes the Spec: line and keeps a new version of the brief; a task a run has read the brief
// of takes no line, and one that names the specification already is left as it is.
func TestALinkWritesTheSpecLineOnce(t *testing.T) {
	h := newHarness(t, nodes.Off)
	const value = ".ai/specs/reel/ — Phase 3"
	h.task("free")
	h.must(h.engine.LinkSpec(h.ctx, h.project, "free", value))
	linked := string(h.files["free"].Brief)
	if !strings.Contains(linked, "\nSpec: "+value+"\n") || len(h.artifacts("free")) != 2 {
		t.Errorf("%q, %d artifacts", linked, len(h.artifacts("free")))
	}
	h.must(h.engine.LinkSpec(h.ctx, h.project, "free", ".ai/specs/reel/"))
	if string(h.files["free"].Brief) != linked {
		t.Errorf("written again: %q", h.files["free"].Brief)
	}
	if err := h.engine.LinkSpec(h.ctx, h.project, "free", ".ai/specs/other/"); !refused(err) {
		t.Errorf("another specification: %v", err)
	}
	h.manual("ran")
	if err := h.engine.LinkSpec(h.ctx, h.project, "ran", value); !refused(err) {
		t.Errorf("a run has read it: %v", err)
	}
}
