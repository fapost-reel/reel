package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	jig "github.com/fapost-reel/reel/adapters/tasks/jig"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// merging is a forge whose merge moves the default branch, as GitHub's does.
type merging struct {
	*fakeForge
	t *testing.T
}

func (f merging) Merge(ctx context.Context, r forge.Repository, account string, number int, commit string, required []string) error {
	if err := f.fakeForge.Merge(ctx, r, account, number, commit, required); err != nil {
		return err
	}
	gitOut(f.t, f.address, nil, "update-ref", "refs/heads/main", commit)
	return nil
}

func (f merging) MergeUnchecked(ctx context.Context, r forge.Repository, account string, number int, commit string) error {
	gitOut(f.t, f.address, nil, "update-ref", "refs/heads/main", commit)
	return f.fakeForge.MergeUnchecked(ctx, r, account, number, commit)
}

// started is the fake agent that knows what the forge holds, and keeps what the tree of a task held
// when its first stage began.
type started struct {
	*fakeAgent
	forge string
	mu    sync.Mutex
	base  map[string]string
	word  map[string]string
}

func (s *started) Start(ctx context.Context, req executors.Request) (executors.Execution, error) {
	gitOut(s.t, s.shadow, nil, "fetch", "-q", s.forge, "+refs/heads/main:refs/heads/forge")
	s.mu.Lock()
	if _, seen := s.base[req.Run.Task]; !seen {
		word, err := os.ReadFile(filepath.Join(req.Tree, "code.txt"))
		if err != nil {
			s.t.Error(err)
		}
		s.base[req.Run.Task], s.word[req.Run.Task] = req.BaseCommit, string(word)
	}
	s.mu.Unlock()
	// The word is changed already when the next task comes, so each task has a change of its own.
	if req.Stage == "implement" {
		put(s.t, filepath.Join(req.Tree, req.Run.Task+".txt"), req.Run.Task+"\n")
	}
	return s.fakeAgent.Start(ctx, req)
}

func (s *started) of(task string) (base, word string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.base[task], s.word[task]
}

// AC-01: the next task waits for the merge and starts with that work, and nobody fetches or starts it.
func TestTheNextTaskStartsWithWhatWasMerged(t *testing.T) {
	t.Parallel()
	data := sandbox(t)
	repo := newRepository(t)
	repo.checked(t)
	// The checks take a while, in which the second task has a free slot to be taken into.
	forge := &fakeForge{address: repo.bare, pending: 20}
	agent := &started{fakeAgent: newAgent(t, repo), forge: repo.bare, base: map[string]string{}, word: map[string]string{}}
	machines(t, data, func(string) *machine {
		return &machine{
			runtimes: map[string]executors.Runtime{"claude-code": agent}, sandbox: openSandbox{}, trees: plainTrees{t},
			forge: merging{forge, t},
			poll:  20 * time.Millisecond, mergePoll: 20 * time.Millisecond, queuePoll: 20 * time.Millisecond,
		}
	})
	start(t, data, "--no-open")
	v := visit(t, data)
	at := addProject(t, v, repo, "first")
	tasks := jig.Tasks{Now: time.Now}
	if err := tasks.Enqueue(repo.path, "first", 1); err != nil {
		t.Fatal(err)
	}
	if err := tasks.Create(repo.path, nodes.NewTask{ID: "second", Title: "And more", Goal: "More of it.", Class: process.T1}); err != nil {
		t.Fatal(err)
	}
	if err := tasks.Enqueue(repo.path, "second", 2); err != nil {
		t.Fatal(err)
	}
	before := repo.gitFiles(t)
	v.post(at, at+"/autopilot", map[string]string{"to": "free"})

	wait := func(what string, ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(patience); !ok(); time.Sleep(50 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("not %s: %s", what, v.get(at).Props["autopilot"])
			}
		}
	}
	wait("started", func() bool { base, _ := agent.of("second"); return base != "" })
	commits, _ := forge.merges()
	if len(commits) == 0 {
		t.Fatal("the second task started before the first was merged")
	}
	merged := commits[0]
	// To its end, so that nothing of it is still under way when the test is over.
	wait("merged", func() bool { commits, _ := forge.merges(); return len(commits) == 2 })

	if base, word := agent.of("second"); base != merged || word != "after\n" {
		t.Errorf("the second task started from %s with %q, merged was %s", base, word, merged)
	}
	if base, _ := agent.of("first"); base != repo.base {
		t.Errorf("the first task started from %s", base)
	}
	if exec.Command("git", "-C", repo.path, "cat-file", "-e", strings.TrimSpace(merged)+"^{commit}").Run() == nil {
		t.Error("the merged commit is in the person's repository")
	}
	after := repo.gitFiles(t)
	for name, content := range after {
		if before[name] != content {
			t.Errorf(".git/%s changed", name)
		}
	}
	if len(after) != len(before) {
		t.Errorf(".git holds %d files, %d before", len(after), len(before))
	}
}
