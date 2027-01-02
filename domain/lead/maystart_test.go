package lead_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/workspace"
)

// What Jig's files say against a start is asked before git and the forge, and before a task's
// folder is made: the folder could not be taken back.
func TestJigsRefusalComesFirst(t *testing.T) {
	for name, start := range map[string]func(*world) error{
		"a task": func(w *world) error {
			w.task("a")
			l := w.leader(w.store)
			l.Head = untouched(w)
			_, err := l.StartManual(w.ctx, w.project, "a")
			return err
		},
		"a new task": func(w *world) error {
			l := w.leader(w.store)
			l.Head = untouched(w)
			_, err := l.StartNew(w.ctx, w.project, fresh("a"))
			if w.exists("a") {
				w.t.Error("the task was made")
			}
			return err
		},
	} {
		w := newWorld(t)
		w.tasks.RefuseStart("a", fmt.Errorf("%w: a session of Jig works on it", nodes.ErrRefused))
		// A checkout that would refuse too, had it been asked.
		w.trees.main = workspace.ErrBusy
		err := start(w)
		if !errors.Is(err, nodes.ErrRefused) || errors.Is(err, workspace.ErrBusy) || errors.As(err, new(*nodes.CheckoutBusy)) || errors.Is(err, nodes.ErrTaskSaved) {
			t.Errorf("%s: %v", name, err)
		}
		if len(w.runs()) != 0 || len(w.outbox.asked) != 0 {
			t.Errorf("%s: runs %v, the forge was asked %v", name, w.runs(), w.outbox.asked)
		}
	}
}

func untouched(w *world) func(context.Context, string) (string, error) {
	return func(context.Context, string) (string, error) {
		w.t.Error("git was asked")
		return head, nil
	}
}
