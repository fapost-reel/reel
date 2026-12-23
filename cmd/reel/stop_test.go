package main

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/store/sqlite"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
)

// slowAgent works until it is told to stop, and then takes a while to end.
type slowAgent struct {
	*fakeAgent
	takes   time.Duration
	started atomic.Bool
}

func (a *slowAgent) Start(context.Context, executors.Request) (executors.Execution, error) {
	a.started.Store(true)
	return &held{takes: a.takes, events: make(chan executors.Event), stopped: make(chan struct{})}, nil
}

type held struct {
	takes   time.Duration
	events  chan executors.Event
	stopped chan struct{}
}

func (h *held) Observe() <-chan executors.Event { return h.events }

func (h *held) Cancel(context.Context) error {
	time.Sleep(h.takes)
	close(h.stopped)
	return nil
}

func (h *held) Result(ctx context.Context) (executors.Result, error) {
	select {
	case <-h.stopped:
		return executors.Result{Status: executors.Stopped}, nil
	case <-ctx.Done():
		return executors.Result{}, ctx.Err()
	}
}

// A stopping daemon stops the agent and keeps what came of it before it closes the database, also
// when that takes longer than a request of the page is given.
func TestAStoppingDaemonWaitsForTheAgent(t *testing.T) {
	t.Parallel()
	data := sandbox(t)
	repo := newRepository(t)
	agent := &slowAgent{fakeAgent: newAgent(t, repo), takes: 6 * time.Second}
	machines(t, data, func(string) *machine {
		return &machine{
			runtimes: map[string]executors.Runtime{"claude-code": agent}, sandbox: openSandbox{}, trees: plainTrees{t},
			forge: &fakeForge{address: repo.bare}, poll: 20 * time.Millisecond,
		}
	})
	s := start(t, data, "--no-open")
	v := visit(t, data)
	at := addProject(t, v, repo, "change-word")
	runAt := v.post(at, at+"/runs", map[string]string{"task": "change-word"}).url
	_, run := v.until(runAt, "at work", func(r shownRun) bool {
		return len(r.attempts()) == 1 && agent.started.Load()
	})

	s.stop()

	store, err := sqlite.Open(context.Background(), data)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	if err := store.Read(context.Background(), func(tx nodes.Tx) error {
		a, err := tx.Attempt(run.attempts()[0])
		if err == nil && a.Status != nodes.AttemptCancelled {
			t.Errorf("the attempt is %s: %+v", a.Status, a.Failure)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}
