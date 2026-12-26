package main

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	jig "github.com/fapost-reel/reel/adapters/tasks/jig"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// recording is the fake agent, and what it was asked to do in which tree.
type recording struct {
	*fakeAgent
	mu    sync.Mutex
	tasks []string
	trees []string
}

func (r *recording) Start(ctx context.Context, req executors.Request) (executors.Execution, error) {
	r.mu.Lock()
	if !slices.Contains(r.tasks, req.Run.Task) {
		r.tasks, r.trees = append(r.tasks, req.Run.Task), append(r.trees, req.Tree)
	}
	r.mu.Unlock()
	return r.fakeAgent.Start(ctx, req)
}

func (r *recording) worked() (tasks, trees []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.tasks), slices.Clone(r.trees)
}

// AC-01 and AC-06: with the switch on and nobody starting anything, the queue's tasks are taken,
// the more urgent first, each in a tree of its own, and merged without a confirmation. Then Reel closes
// them in Jig's files and takes them out of the queue. The person's checkout stays as it was.
func TestTheAutopilotTakesATaskToAMerge(t *testing.T) {
	t.Parallel()
	data := sandbox(t)
	repo := newRepository(t)
	repo.checked(t)
	forge := &fakeForge{address: repo.bare}
	agent := &recording{fakeAgent: newAgent(t, repo)}
	machines(t, data, func(string) *machine {
		return &machine{
			runtimes: map[string]executors.Runtime{"claude-code": agent}, sandbox: openSandbox{}, trees: plainTrees{t}, forge: forge,
			poll: 20 * time.Millisecond, mergePoll: 20 * time.Millisecond, queuePoll: 20 * time.Millisecond,
		}
	})
	start(t, data, "--no-open")
	v := visit(t, data)
	at := addProject(t, v, repo, "later")
	tasks := jig.Tasks{Now: time.Now}
	if err := tasks.Create(repo.path, nodes.NewTask{ID: "urgent", Title: "Change the word now", Goal: "The word is another.", Class: process.T1}); err != nil {
		t.Fatal(err)
	}
	for id, priority := range map[string]int{"later": 3, "urgent": 1} {
		if err := tasks.Enqueue(repo.path, id, priority); err != nil {
			t.Fatal(err)
		}
	}
	before := repo.gitFiles(t)
	status := gitOut(t, repo.path, nil, "status", "--porcelain", "--untracked-files=all")

	v.post(at, at+"/autopilot", map[string]string{"to": "free"})
	var runs []struct{ ID, Task, Mode, Status, Reason string }
	for deadline := time.Now().Add(patience); ; time.Sleep(50 * time.Millisecond) {
		page := v.look(at, "runs", "autopilot")
		if err := json.Unmarshal(page.Props["runs"], &runs); err != nil {
			t.Fatal(err)
		}
		if len(runs) == 2 && runs[0].Status == "completed" && runs[1].Status == "completed" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("not both completed: %+v, %s", runs, page.Props["autopilot"])
		}
	}
	// Newest first.
	if runs[1].Task != "urgent" || runs[0].Task != "later" || runs[1].Mode != "free" {
		t.Errorf("%+v", runs)
	}
	runAt := at + "/runs/" + runs[1].ID
	_, first := v.until(runAt, "merged", func(r shownRun) bool { return r.Merge != nil })
	var node struct{ Output struct{ Pull sentPull } }
	if err := json.Unmarshal(v.get(runAt).Props["node"], &node); err != nil {
		t.Fatal(err)
	}
	if merged, _ := forge.merges(); !first.Merge.Merged || len(merged) == 0 || merged[0] != node.Output.Pull.Commit {
		t.Errorf("%+v, merged %v of %s", first.Merge, merged, node.Output.Pull.Commit)
	}
	worked, trees := agent.worked()
	if !slices.Equal(worked, []string{"urgent", "later"}) || len(trees) != 2 || trees[0] == trees[1] {
		t.Fatalf("worked on %q in %q", worked, trees)
	}
	for _, tree := range trees {
		if tree == repo.path || strings.HasPrefix(tree, repo.path+string(os.PathSeparator)) {
			t.Errorf("worked in the checkout: %s", tree)
		}
	}
	open := func() string {
		queue, err := os.ReadFile(filepath.Join(repo.path, ".ai", "runtime", "queue"))
		if err != nil {
			t.Fatal(err)
		}
		all := string(queue)
		for _, id := range worked {
			state, err := os.ReadFile(filepath.Join(repo.path, ".ai", "workspace", "tasks", id, "state"))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(state), "\nstatus: consolidated\n") || !strings.Contains(string(state), "\nknowledge_consolidated: true\n") {
				all += "task:" + id + " is open"
			}
		}
		return all
	}
	for deadline := time.Now().Add(patience); strings.Contains(open(), "task:"); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("not closed: %s", open())
		}
	}
	if got := gitOut(t, repo.path, nil, "status", "--porcelain", "--untracked-files=all"); got != status {
		t.Errorf("the checkout changed: %s", got)
	}
	if !maps.Equal(before, repo.gitFiles(t)) {
		t.Error(".git of the checkout changed")
	}
}
