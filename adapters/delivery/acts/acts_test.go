package acts_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// every takes a task through each action there is, as whoever ctx says.
func (f *fixture) every(ctx context.Context) {
	f.Helper()
	f.file(ctx, "a", "b")
	f.must(f.acts.Edit(ctx, f.project, "a", nodes.BriefEdit{Goal: text("Another goal.")}, f.digest("a")))
	priority := 1
	f.must(f.acts.ChangeQueue(ctx, f.project, nodes.QueueChange{Op: "move", Ref: "task:b", Place: "top", Priority: &priority}))
	run, err := f.acts.Start(ctx, f.project, "a", acts.Way{})
	f.must(err)
	f.must(f.acts.Pause(ctx, f.project, run.ID, "wait"))
	at := f.named(run.ID)
	f.must(f.acts.Resume(ctx, f.project, run.ID, "", &at))
}

func text(s string) *string { return &s }

func (f *fixture) digest(task string) string {
	f.Helper()
	b, err := os.ReadFile(filepath.Join(f.root, ".ai", "workspace", "tasks", task, "task.md"))
	f.must(err)
	return artifacts.Digest(b)
}

// What a tool does is the agent's in the journal, and what Reel writes on the same call stays Reel's.
func TestAnAgentsActionsAreTheAgents(t *testing.T) {
	f := newFixture(t)
	f.every(f.agent)
	by := map[string]journal.Actor{}
	for _, e := range f.events() {
		by[e.Type] = e.Actor
		switch {
		case e.Actor == journal.Person && e.Type != "project.added" && e.Type != "project.trusted":
			t.Errorf("%s of %s is a person's", e.Type, e.Task)
		case e.Actor == journal.Agent && (e.Conversation != "c-1" || e.Client != "claude-code"):
			t.Errorf("%s says of no conversation: %+v", e.Type, e)
		case e.Actor != journal.Agent && e.Conversation != "":
			t.Errorf("%s of %s carries a conversation", e.Type, e.Actor)
		}
	}
	for kind, want := range map[string]journal.Actor{
		"task.added": journal.Reel, "tasks.filed": journal.Agent, "task.queued": journal.Agent, "task.edited": journal.Agent,
		"queue.changed": journal.Agent, "run.started": journal.Agent, "decision.pause": journal.Agent,
	} {
		if by[kind] != want {
			t.Errorf("%s is %q, want %q", kind, by[kind], want)
		}
	}
}

// A fix an agent asks for is the agent's: the task, and the run.
func TestAnAgentsFixIsTheAgents(t *testing.T) {
	f := newFixture(t)
	if _, err := f.acts.Fix(f.agent, f.project, nodes.NewTask{ID: "a", Title: "A", Goal: "Do a.", Class: process.T0}, false); err != nil {
		t.Fatal(err)
	}
	by := map[string]journal.Actor{}
	for _, e := range f.events() {
		by[e.Type] = e.Actor
		if e.Actor == journal.Person && e.Type != "project.added" && e.Type != "project.trusted" {
			t.Errorf("%s is a person's", e.Type)
		}
	}
	for _, kind := range []string{"tasks.filed", "run.started"} {
		if by[kind] != journal.Agent {
			t.Errorf("%s is %q", kind, by[kind])
		}
	}
}

// The page's own way stays a person's.
func TestThePagesActionsStayThePersons(t *testing.T) {
	f := newFixture(t)
	f.every(f.ctx)
	for _, e := range f.events() {
		if e.Actor == journal.Agent || e.Conversation != "" {
			t.Errorf("%s of %s is the agent's", e.Type, e.Task)
		}
	}
}

// The button and the tool pressed at once: one start at a time, and one run.
func TestOneStartAtATime(t *testing.T) {
	f := newFixture(t)
	f.file(f.ctx, "a")
	var mu sync.Mutex
	inside, most := 0, 0
	f.machine.start = func(ctx context.Context, project, task string) (nodes.Run, error) {
		mu.Lock()
		inside++
		most = max(most, inside)
		mu.Unlock()
		time.Sleep(50 * time.Millisecond)
		defer func() { mu.Lock(); inside--; mu.Unlock() }()
		return f.engine.StartManual(ctx, project, task, "abc")
	}
	var done sync.WaitGroup
	var failed []error
	for _, ctx := range []context.Context{f.ctx, f.agent, f.agent} {
		done.Go(func() {
			if _, err := f.acts.Start(ctx, f.project, "a", acts.Way{}); err != nil {
				mu.Lock()
				failed = append(failed, err)
				mu.Unlock()
			}
		})
	}
	done.Wait()
	if most != 1 || len(f.runs("a")) != 1 || len(failed) != 2 {
		t.Errorf("%d at once, %d runs, %v", most, len(f.runs("a")), failed)
	}
}

// An action names what it saw: a stop that is not the present one does nothing, nor does a stop of an
// attempt that ended, nor an action on a run of another project.
func TestAStaleActionIsRefused(t *testing.T) {
	f := newFixture(t)
	f.file(f.ctx, "a")
	run, err := f.acts.Start(f.ctx, f.project, "a", acts.Way{})
	f.must(err)
	var node string
	f.must(f.store.Read(f.ctx, func(tx nodes.Tx) error {
		list, err := tx.Nodes(run.ID)
		node = list[0].ID
		return err
	}))
	attempt, err := f.engine.Claim(f.ctx, node)
	f.must(err)
	f.must(f.engine.Started(f.ctx, attempt.ID))
	f.must(f.acts.Pause(f.agent, f.project, run.ID, ""))
	stale := acts.Named{Node: node, Stop: 1}
	if err := f.acts.Resume(f.agent, f.project, run.ID, "", &stale); !errors.Is(err, acts.ErrMoved) {
		t.Errorf("a stale stop: %v", err)
	}
	other := "another"
	for name, err := range map[string]error{
		"pause":  f.acts.Pause(f.agent, other, run.ID, ""),
		"resume": f.acts.Resume(f.agent, other, run.ID, "", nil),
		"stop":   f.acts.Stop(f.agent, other, run.ID, attempt.ID, ""),
	} {
		if !errors.Is(err, nodes.ErrNotFound) {
			t.Errorf("%s on a run of another project: %v", name, err)
		}
	}
	if err := f.acts.Pause(f.agent, f.project, run.ID, strings.Repeat("x", acts.ReasonLimit+1)); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("a reason too long: %v", err)
	}
	f.must(f.engine.Finish(f.ctx, attempt.ID, finished()))
	if err := f.acts.Stop(f.agent, f.project, run.ID, attempt.ID, ""); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("a stop of a finished attempt: %v", err)
	}
}

// beforeEdit has something happen between the check of an edit and its write.
type beforeEdit struct {
	nodes.Tasks
	happens func()
}

func (b beforeEdit) EditBrief(root, id string, edit nodes.BriefEdit, expected string) ([]byte, []byte, error) {
	b.happens()
	return b.Tasks.EditBrief(root, id, edit, expected)
}

// A run that started while the brief was being edited read the old text: the text is put back.
func TestARunKeepsTheBriefItRead(t *testing.T) {
	f := newFixture(t)
	f.file(f.ctx, "a")
	old := f.digest("a")
	f.engine.Tasks = beforeEdit{f.engine.Tasks, func() {
		_, err := f.engine.StartManual(f.ctx, f.project, "a", "abc")
		f.must(err)
	}}
	if err := f.acts.Edit(f.agent, f.project, "a", nodes.BriefEdit{Goal: text("Another goal.")}, old); !errors.Is(err, nodes.ErrRefused) {
		t.Fatalf("%v", err)
	}
	if f.digest("a") != old {
		t.Error("the text was not put back")
	}
	for _, e := range f.events() {
		if e.Type == "task.edited" || e.Type == "brief.changed_outside" {
			t.Errorf("%+v", e)
		}
	}
	// Nor is a brief edited once a run is there.
	if err := f.acts.Edit(f.agent, f.project, "a", nodes.BriefEdit{Goal: text("Again.")}, old); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("after the run: %v", err)
	}
}
