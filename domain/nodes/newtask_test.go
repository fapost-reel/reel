package nodes_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/nodes/nodestest"
	"github.com/fapost-reel/reel/domain/process"
)

func newTask(id string) nodes.NewTask {
	return nodes.NewTask{ID: id, Title: "A change", Goal: "It changes.", Criteria: []string{"It is done"}, Class: process.T1}
}

// Reel keeps the runs of a task whose folder was deleted, so its id stays taken, in any letter case.
func TestAnIdWithRunsIsTakenWhenItsFolderIsGone(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.manual("a")
	delete(h.files, "a")
	for _, id := range []string{"a", "A"} {
		if err := h.engine.CheckTask(h.ctx, h.project, newTask(id)); !errors.Is(err, nodes.ErrTaskExists) {
			t.Errorf("CheckTask(%q) = %v", id, err)
		}
		if err := h.engine.CreateTask(h.ctx, h.project, newTask(id)); !errors.Is(err, nodes.ErrTaskExists) {
			t.Errorf("CreateTask(%q) = %v", id, err)
		}
	}
	if len(h.files) != 0 {
		t.Errorf("created: %v", h.files)
	}
	if err := h.engine.CheckTask(h.ctx, h.project, newTask("b")); err != nil {
		t.Errorf("CheckTask(b) = %v", err)
	}
}

// A key in any text of a brief would be written into task.md: it is refused before that, and the
// refusal does not repeat it.
func TestAKeyInABriefIsRefusedBeforeAnythingIsWritten(t *testing.T) {
	// Put together here, so that no file holds one.
	key := "gh" + "p_" + strings.Repeat("aB3d", 10)
	for name, damage := range map[string]func(*nodes.NewTask){
		"title":     func(n *nodes.NewTask) { n.Title = "Use " + key },
		"goal":      func(n *nodes.NewTask) { n.Goal = "Use " + key },
		"criterion": func(n *nodes.NewTask) { n.Criteria = []string{"It works with " + key} },
	} {
		h := newHarness(t, nodes.Off)
		task := newTask("a")
		damage(&task)
		err := h.engine.CreateTask(h.ctx, h.project, task)
		if !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "GitHub token") || strings.Contains(err.Error(), key) {
			t.Errorf("%s: %v", name, err)
		}
		if len(h.files) != 0 {
			t.Errorf("%s: created", name)
		}
	}
}

// stuck is a queue that can be read and not written.
type stuck struct{ *nodestest.Tasks }

func (stuck) Enqueue(string, string, int) error { return errors.New("the disk is full") }

func filing(t *testing.T) (*nodes.Engine, *nodestest.Tasks, string) {
	h := newHarness(t, nodes.Off)
	files := &nodestest.Tasks{}
	h.engine.Tasks = files
	return h.engine, files, h.project
}

func TestAFiledTaskStandsInTheQueue(t *testing.T) {
	e, files, project := filing(t)
	ctx := context.Background()
	if err := e.FileTask(ctx, project, newTask("a"), 0); err != nil {
		t.Fatal(err)
	}
	if queue, err := files.Queue(""); err != nil || len(queue.Items) != 1 || queue.Items[0].ID != "a" {
		t.Errorf("%v %v", queue, err)
	}
}

// A queue that cannot be read refuses before the folder is made: made and not filed, the task would
// be forgotten.
func TestAQueueThatCannotBeReadRefusesBeforeTheTaskIsMade(t *testing.T) {
	for name, c := range map[string]struct {
		fail     error
		priority int
		is       error
	}{
		"another version": {nodes.ErrUnreadable, 3, nodes.ErrUnreadable},
		"no such level":   {nil, 6, nodes.ErrRefused},
	} {
		e, files, project := filing(t)
		files.FailQueue(c.fail)
		err := e.FileTask(context.Background(), project, newTask("a"), c.priority)
		if !errors.Is(err, c.is) || errors.Is(err, nodes.ErrTaskSaved) {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := files.Read("", "a"); !errors.Is(err, nodes.ErrNotFound) {
			t.Errorf("%s: the task was made: %v", name, err)
		}
	}
}

// What fails once the folder is there says that the task is saved; what is refused before does not.
func TestAFailureAfterTheTaskWasMadeSaysItIsSaved(t *testing.T) {
	ctx := context.Background()
	e, files, project := filing(t)
	e.Tasks = stuck{files}
	if err := e.FileTask(ctx, project, newTask("a"), 1); !errors.Is(err, nodes.ErrTaskSaved) || !strings.Contains(err.Error(), "the disk is full") {
		t.Errorf("not queued: %v", err)
	}
	// The same again is a taken id and nothing else.
	if err := e.FileTask(ctx, project, newTask("a"), 1); !errors.Is(err, nodes.ErrTaskExists) || errors.Is(err, nodes.ErrTaskSaved) {
		t.Errorf("again: %v", err)
	}
	// The record of the task cannot be made: the folder is there all the same.
	files.FailRead("b", os.ErrPermission)
	if err := e.CreateTask(ctx, project, newTask("b")); !errors.Is(err, nodes.ErrTaskSaved) || !errors.Is(err, os.ErrPermission) {
		t.Errorf("not recorded: %v", err)
	}
}
