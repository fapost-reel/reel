package lead

import (
	"context"
	"slices"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
)

// settled is the knowledge stage of a run that resolves a conflict: its result is known, no agent
// runs, and the project's scripts of its gate judge the tree as it was read and as it is sent.
type settled struct {
	executors.Runtime
	knowledge []byte
}

func (s settled) Start(_ context.Context, req executors.Request) (executors.Execution, error) {
	// A cancel ends it, not the end of whoever started it.
	ctx, cancel := context.WithCancel(context.Background())
	e := &settling{cancel: cancel, events: make(chan executors.Event, 64), done: make(chan struct{})}
	go func() {
		defer close(e.done)
		defer close(e.events)
		defer cancel()
		e.result = s.judge(ctx, req, func(kind, message string) {
			select {
			case e.events <- executors.Event{Type: kind, Message: message, At: time.Now()}:
			default: // what nobody takes holds no script up
			}
		})
		e.result.Usage = executors.Unused()
	}()
	return e, nil
}

func (s settled) judge(ctx context.Context, req executors.Request, emit func(kind, message string)) executors.Result {
	if req.Hooks != nil {
		gates, ok := s.Runtime.(executors.Gates)
		if !ok {
			return executors.Result{Status: executors.Failed, Failure: executors.Failure{Kind: executors.Configuration, Message: "the runtime of the stage cannot run the project's scripts"}}
		}
		req.Inputs = append(slices.Clone(req.Inputs), executors.Input{Kind: artifacts.Knowledge, Content: s.knowledge})
		if res := gates.Gate(ctx, req, emit); res.Status != executors.Completed || res.Kind != "" {
			return res
		}
	}
	if ctx.Err() != nil {
		return executors.Result{Status: executors.Stopped}
	}
	return executors.Result{Status: executors.Completed, Kind: artifacts.Knowledge, Artifact: s.knowledge}
}

type settling struct {
	cancel context.CancelFunc
	events chan executors.Event
	done   chan struct{}
	result executors.Result
}

func (s *settling) Observe() <-chan executors.Event { return s.events }

func (s *settling) Cancel(context.Context) error {
	s.cancel()
	return nil
}

func (s *settling) Result(ctx context.Context) (executors.Result, error) {
	select {
	case <-s.done:
		return s.result, nil
	case <-ctx.Done():
		return executors.Result{}, ctx.Err()
	}
}
