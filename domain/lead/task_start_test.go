package lead_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
	"github.com/fapost-reel/reel/domain/settings"
	"github.com/fapost-reel/reel/domain/workspace"
)

// mains counts the looks at the main checkout.
type mains struct {
	*trees
	n int
}

func (m *mains) Main(ctx context.Context, run, repo, commit string) (workspace.Tree, error) {
	m.n++
	return m.trees.Main(ctx, run, repo, commit)
}

// teams counts the readings of the team's settings.
type teams struct {
	*processtest.Source
	n int
}

func (s *teams) Team(ctx context.Context, root, commit string) (settings.Team, error) {
	s.n++
	return s.Source.Team(ctx, root, commit)
}

// unread are task files of which those of one task cannot be read.
type unread struct {
	nodes.Tasks
	task string
}

func (u unread) Read(root, id string) (nodes.TaskFiles, error) {
	if id == u.task {
		return nodes.TaskFiles{}, errors.New("the state of the task cannot be read")
	}
	return u.Tasks.Read(root, id)
}

// starts asks what a press would meet, and holds the look to making nothing.
func (w *world) starts(l *lead.Leader, tasks ...string) []lead.TaskStart {
	w.t.Helper()
	queue := func() int64 {
		q, err := w.tasks.Queue(root)
		w.must(err)
		return q.Revision
	}
	before, runs, trees := queue(), len(w.runs()), len(w.trees.created)
	got, err := l.TaskStarts(w.ctx, w.project, tasks)
	w.must(err)
	if len(w.runs()) != runs || len(w.trees.created) != trees || queue() != before {
		w.t.Errorf("the look made something: runs %d, trees %v", len(w.runs()), w.trees.created)
	}
	if len(got) != len(tasks) {
		w.t.Fatalf("asked for %q, got %+v", tasks, got)
	}
	return got
}

// The queue and the run's page say before the press what the press would refuse, in the same words.
func TestWhatHoldsATaskIsSaidBeforeThePress(t *testing.T) {
	for name, c := range map[string]struct {
		// change gives the run that holds the task, "" for none.
		change func(*world, *lead.Leader) string
	}{
		"a manual run of another task": {func(w *world, _ *lead.Leader) string { return w.manual("b").ID }},
		"a run of its own": {func(w *world, _ *lead.Leader) string {
			r, err := w.engine(w.store).StartManual(w.ctx, w.project, "a", head)
			w.must(err)
			return r.ID
		}},
		"changes in no commit": {func(w *world, _ *lead.Leader) string {
			w.trees.main = workspace.ErrBusy
			return ""
		}},
		"a commit that is not in main": {func(w *world, _ *lead.Leader) string {
			w.outbox.refuse = errors.New("the commit is not in the main branch of the repository")
			return ""
		}},
		"held in Jig": {func(w *world, _ *lead.Leader) string {
			w.tasks.RefuseStart("a", fmt.Errorf("%w: it is started in Jig", nodes.ErrRefused))
			return ""
		}},
		"no route": {func(w *world, _ *lead.Leader) string {
			w.source.Proc = processtest.Process(process.T2)
			return ""
		}},
		"files that cannot be read": {func(w *world, l *lead.Leader) string {
			l.Engine.Tasks = unread{w.tasks, "a"}
			return ""
		}},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.task("a")
			l := w.leader(w.store)
			holds := c.change(w, l)
			got := w.starts(l, "a")[0]
			_, err := l.StartManual(w.ctx, w.project, "a")
			if err == nil || got.Err == nil || got.Err.Error() != err.Error() || got.Run != holds || got.Task != "a" {
				t.Errorf("%v, run %q; the press: %v, want run %q", got.Err, got.Run, err, holds)
			}
		})
	}

	// What is of the checkout is asked once however many tasks, and each task has its own route's answer.
	w := newWorld(t)
	w.source.Proc.Routes[process.T2] = processtest.Process(process.T2).Routes[process.T2]
	w.task("a")
	w.task("b")
	w.must(w.engine(w.store).CreateTask(w.ctx, w.project, nodes.NewTask{ID: "quiet", Title: "quiet", Class: process.T2}))
	l := w.leader(w.store)
	looked := &mains{trees: w.trees}
	l.Trees = looked
	read := &teams{Source: w.source}
	l.Engine.Source = read
	for _, s := range w.starts(l, "a", "b", "quiet") {
		if s.Err != nil || s.Run != "" {
			t.Errorf("a task nothing holds: %+v", s)
		}
	}
	if looked.n != 1 || len(w.outbox.asked) != 1 || read.n != 1 {
		t.Errorf("the checkout was looked at %d times, the forge asked %d, the team read %d", looked.n, len(w.outbox.asked), read.n)
	}
	// A route that sends nothing is not given the forge's reason.
	w.outbox.refuse = errors.New("no account")
	got := w.starts(l, "a", "quiet")
	if got[0].Err == nil || got[1].Err != nil {
		t.Errorf("%+v", got)
	}

	// A run that holds the checkout is said without asking git or the forge.
	w.outbox.refuse = nil
	w.manual("held")
	looked.n, w.outbox.asked = 0, nil
	w.starts(l, "a", "b")
	if looked.n != 0 || len(w.outbox.asked) != 0 {
		t.Errorf("the checkout was looked at %d times, the forge asked %d", looked.n, len(w.outbox.asked))
	}

	// A look that could not be finished is no reason on a task.
	ctx, cancel := context.WithCancel(w.ctx)
	cancel()
	if got, err := l.TaskStarts(ctx, w.project, []string{"a"}); err == nil {
		t.Errorf("%+v", got)
	}
	if _, err := l.TaskStarts(w.ctx, "nobody", []string{"a"}); !errors.Is(err, nodes.ErrNotFound) {
		t.Errorf("an unknown project: %v", err)
	}
}
