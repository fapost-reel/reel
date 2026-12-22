// Package executorstest is a runtime for tests that runs no agent. Product code does not import it.
package executorstest

import (
	"context"

	"github.com/fapost-reel/reel/domain/executors"
)

// Runtime answers every attempt with what Script returns for its request.
type Runtime struct {
	Script func(executors.Request) executors.Result
}

func (Runtime) Capabilities(context.Context) (executors.Capabilities, error) {
	return executors.Capabilities{Usage: true, Cancel: true}, nil
}

func (Runtime) Validate(context.Context, executors.Request) error { return nil }

func (r Runtime) Start(_ context.Context, req executors.Request) (executors.Execution, error) {
	events := make(chan executors.Event, 1)
	events <- executors.Event{Type: "started", Message: req.Stage}
	close(events)
	return execution{events, r.Script(req)}, nil
}

type execution struct {
	events chan executors.Event
	result executors.Result
}

func (e execution) Observe() <-chan executors.Event                  { return e.events }
func (e execution) Cancel(context.Context) error                     { return nil }
func (e execution) Result(context.Context) (executors.Result, error) { return e.result, nil }
