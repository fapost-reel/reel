package acts

import (
	"context"
	"errors"
	"fmt"

	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
)

// How is the way a person, or an agent for them, chose for a task.
type How string

const (
	// Queue leaves the task to the autopilot, in its turn. Now has it taken at once, past the places.
	Queue How = "queue"
	Now   How = "now"
	// Checkout is a run by hand in the person's checkout, Copy one in a tree of Reel's own.
	Checkout How = "checkout"
	Copy     How = "copy"
)

// Way is how a task is started. Seen goes with Now: how the autopilot went when that was shown
// (nodes.Project.Goes).
type Way struct {
	How  How
	Seen string
}

// Start starts a run of a task that is there. No way chosen is the checkout, as before there was a choice.
func (a *Acts) Start(ctx context.Context, project, task string, way Way) (nodes.Run, error) {
	return a.start(way, func() (nodes.Run, error) {
		defer a.Starting()()
		return a.Machine.StartManual(ctx, project, task)
	}, func(aside lead.Aside) (nodes.Run, error) {
		aside.Task, aside.Existing = nodes.NewTask{ID: task}, true
		return a.Machine.StartAside(ctx, project, aside)
	})
}

// StartNew makes a task and starts a run of it, never queued. may is asked before the task is made, and made
// told once it is, also where its run does not start: that is nodes.ErrTaskSaved.
func (a *Acts) StartNew(ctx context.Context, project string, task nodes.NewTask, way Way, may func(context.Context) error, made func(context.Context)) (nodes.Run, error) {
	return a.start(way, func() (nodes.Run, error) {
		defer a.Starting()()
		if err := may(ctx); err != nil {
			return nodes.Run{}, err
		}
		run, err := a.Machine.StartNew(ctx, project, task)
		if err == nil || errors.Is(err, nodes.ErrTaskSaved) {
			made(ctx)
		}
		return run, err
	}, func(aside lead.Aside) (nodes.Run, error) {
		aside.Task, aside.May, aside.Made = task, may, made
		return a.Machine.StartAside(ctx, project, aside)
	})
}

// start takes the way. A copy takes as long as the network does, so the lock of the starts is held around
// the making of the task and the run alone.
func (a *Acts) start(way Way, checkout func() (nodes.Run, error), aside func(lead.Aside) (nodes.Run, error)) (nodes.Run, error) {
	if a.Machine == nil {
		return nodes.Run{}, fmt.Errorf("%w: %s", nodes.ErrRefused, a.noMachine())
	}
	switch way.How {
	case "", Checkout:
		return checkout()
	case Now, Copy:
		return aside(lead.Aside{Now: way.How == Now, Seen: way.Seen, Hold: a.Starting})
	}
	return nodes.Run{}, fmt.Errorf("%w: %q is no way to start a task: say now, checkout or copy", nodes.ErrRefused, way.How)
}

// QueueAgain puts a task that is there into the queue (nodes.Engine.QueueAgain).
func (a *Acts) QueueAgain(ctx context.Context, project, task string) error {
	defer a.Starting()()
	return a.Engine.QueueAgain(ctx, project, task)
}
