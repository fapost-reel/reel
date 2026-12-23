package main

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	jig "github.com/fapost-reel/reel/adapters/tasks/jig"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// gated is the fake agent whose tasks stay at implement until the test lets them go.
type gated struct {
	*fakeAgent
	mu      sync.Mutex
	gates   map[string]chan struct{}
	arrived []string
}

func (g *gated) gate(task string) chan struct{} {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.gates[task] == nil {
		g.gates[task] = make(chan struct{})
	}
	return g.gates[task]
}

func (g *gated) Start(ctx context.Context, req executors.Request) (executors.Execution, error) {
	if req.Stage == "implement" {
		gate := g.gate(req.Run.Task)
		g.mu.Lock()
		g.arrived = append(g.arrived, req.Run.Task)
		g.mu.Unlock()
		select {
		case <-gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return g.fakeAgent.Start(ctx, req)
}

func (g *gated) at() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.arrived)
}

// AC-02: the number of tasks at a time, the wait for checks and the level are moved on the page of a
// serving daemon, and each acts without a restart. A minute is the shortest wait there is, so the
// test moves the daemon's clock instead of spending it.
func TestSettingsChangedOnThePageActAtOnce(t *testing.T) {
	t.Parallel()
	data := sandbox(t)
	repo := newRepository(t)
	// The checks of the first pull request never end.
	forge := &fakeForge{address: repo.bare, pending: 1 << 30}
	agent := &gated{fakeAgent: newAgent(t, repo), gates: map[string]chan struct{}{}}
	var ahead atomic.Int64
	machines(t, data, func(string) *machine {
		return &machine{
			now:      func() time.Time { return time.Now().Add(time.Duration(ahead.Load())) },
			runtimes: map[string]executors.Runtime{"claude-code": agent}, sandbox: openSandbox{}, trees: plainTrees{t}, forge: forge,
			poll: 20 * time.Millisecond, mergePoll: 20 * time.Millisecond, queuePoll: 20 * time.Millisecond,
		}
	})
	start(t, data, "--no-open")
	v := visit(t, data)
	at := addProject(t, v, repo, "a")
	tasks := jig.Tasks{Now: time.Now}
	for i, id := range []string{"a", "b", "c"} {
		if id != "a" {
			if err := tasks.Create(repo.path, nodes.NewTask{ID: id, Title: "Task " + id, Goal: "More.", Class: process.T1}); err != nil {
				t.Fatal(err)
			}
		}
		if err := tasks.Enqueue(repo.path, id, i); err != nil {
			t.Fatal(err)
		}
	}
	v.post(at, at+"/autopilot", map[string]string{"to": "free"})

	wait := func(within time.Duration, what string, ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(within); !ok(); time.Sleep(50 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("not %s: at implement %q, %s", what, agent.at(), v.get(at).Props["runs"])
			}
		}
	}
	arrived := func(want ...string) {
		t.Helper()
		wait(30*time.Second, strings.Join(want, " ")+" at implement", func() bool { return slices.Equal(agent.at(), want) })
	}
	// none says that nothing more is taken while the queue is looked at many times.
	none := func(why string, want ...string) {
		t.Helper()
		time.Sleep(time.Second)
		if got := agent.at(); !slices.Equal(got, want) {
			t.Fatalf("%s: %q", why, got)
		}
	}

	arrived("a")
	none("with one task at a time", "a")
	v.post(at+"/settings", at+"/settings/parallel", map[string]string{"value": "2"})
	arrived("a", "b")

	var runs []struct{ Status string }
	list := func() {
		if err := json.Unmarshal(v.get(at).Props["runs"], &runs); err != nil {
			t.Fatal(err)
		}
	}
	// Its pull request waits for the checks, up to the 30 minutes a project starts with.
	close(agent.gate("a"))
	wait(30*time.Second, "sent", func() bool { return len(forge.pulls()) == 1 })
	// The wait counts from when ship was recorded, so the clock moves only after that.
	wait(30*time.Second, "shipped", func() bool {
		list()
		return slices.ContainsFunc(runs, func(r struct{ Status string }) bool { return r.Status == "completed" })
	})
	ahead.Store(int64(20 * time.Minute))
	none("while the merge is waited for", "a", "b")
	v.post(at+"/settings", at+"/settings/checks_wait", map[string]string{"value": "1"})
	// The place is free once the merge is given up.
	// The bound is under that minute: waiting it out in real time fails.
	wait(20*time.Second, "given up", func() bool { return slices.Equal(agent.at(), []string{"a", "b", "c"}) })

	// Lowered, the level leaves a pull request open and merges nothing.
	forge.mu.Lock()
	forge.pending = 0
	forge.mu.Unlock()
	v.post(at, at+"/reach", map[string]string{"level": "pull_request"})
	close(agent.gate("b"))
	// One after the other: the fake agent has one index for its changes.
	wait(30*time.Second, "sent", func() bool { return len(forge.pulls()) == 2 })
	close(agent.gate("c"))
	wait(60*time.Second, "completed", func() bool {
		list()
		return len(runs) == 3 && !slices.ContainsFunc(runs, func(r struct{ Status string }) bool { return r.Status != "completed" })
	})
	time.Sleep(time.Second)
	if merged, _ := forge.merges(); len(merged) != 0 || len(forge.pulls()) != 3 {
		t.Errorf("merged %q of %d pull requests", merged, len(forge.pulls()))
	}
}
