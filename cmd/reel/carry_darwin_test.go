package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/sandbox/seatbelt"
	jig "github.com/fapost-reel/reel/adapters/tasks/jig"
	"github.com/fapost-reel/reel/adapters/trees/apfs"
	"github.com/fapost-reel/reel/domain/executors"
)

// looking is an agent that keeps what the tree held of a carried folder when it was implemented.
type looking struct {
	*started
	held chan string
}

func (l looking) Start(ctx context.Context, req executors.Request) (executors.Execution, error) {
	if req.Stage == "implement" {
		content, err := os.ReadFile(filepath.Join(req.Tree, "node_modules", "dep", "index.js"))
		if err != nil {
			l.t.Error(err)
		}
		l.held <- string(content)
	}
	return l.started.Start(ctx, req)
}

// AC-05: what the team names in worktree.carry is in the tree of an autopilot run and in nothing it
// sends. The base is one that only Reel's copy of the default branch has, which holds no such folder.
func TestAnAutopilotRunHasTheCarriedFolder(t *testing.T) {
	t.Parallel()
	carries(t, map[string]string{".ai/config.yaml": "worktree.carry: [node_modules]\nprofiles: [go]\n"})
}

// AC-01: a project that names no worktree.carry gets the folder its profile names.
func TestAnAutopilotRunHasTheFolderOfItsProfile(t *testing.T) {
	t.Parallel()
	carries(t, map[string]string{".ai/config.yaml": "profiles: [node]\n", ".ai/profiles/node/profile.yaml": "name: node\ncarry: [node_modules]\n"})
}

// carries takes a task of a project with the team's files to a merge and looks what its tree held.
func carries(t *testing.T, team map[string]string) {
	t.Helper()
	data := sandbox(t)
	repo := newRepository(t)
	as := []string{"GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@example.invalid", "GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@example.invalid"}
	// The team's file is on the forge alone: the person has not fetched it.
	other := filepath.Join(t.TempDir(), "other")
	gitOut(t, filepath.Dir(other), nil, "clone", "-q", repo.bare, other)
	put(t, filepath.Join(other, ".gitignore"), ".ai/workspace\n.ai/runtime\n*.pid\nnode_modules/\n")
	for name, text := range team {
		put(t, filepath.Join(other, name), text)
	}
	gitOut(t, other, nil, "add", "-A")
	gitOut(t, other, as, "commit", "-qm", "carry node_modules")
	gitOut(t, other, nil, "push", "-q", "origin", "main")
	// The person's own, which their git passes over by a rule of this checkout.
	put(t, filepath.Join(repo.path, ".git", "info", "exclude"), "node_modules/\n")
	put(t, filepath.Join(repo.path, "node_modules", "dep", "index.js"), "dep\n")

	forge := &fakeForge{address: repo.bare}
	agent := looking{&started{fakeAgent: newAgent(t, repo), forge: repo.bare, base: map[string]string{}, word: map[string]string{}},
		make(chan string, 1)}
	machines(t, data, func(data string) *machine {
		box := seatbelt.New()
		return &machine{
			runtimes: map[string]executors.Runtime{"claude-code": agent}, sandbox: box,
			trees: apfs.New(filepath.Join(data, "trees"), box), forge: forge,
			poll: 20 * time.Millisecond, mergePoll: 20 * time.Millisecond, queuePoll: 20 * time.Millisecond,
		}
	})
	start(t, data, "--no-open")
	v := visit(t, data)
	at := addProject(t, v, repo, "change-word")
	if err := (jig.Tasks{Now: time.Now}).Enqueue(repo.path, "change-word", 1); err != nil {
		t.Fatal(err)
	}
	v.post(at, at+"/autopilot", map[string]string{"to": "free"})

	select {
	case got := <-agent.held:
		if got != "dep\n" {
			t.Errorf("the tree holds %q", got)
		}
	case <-time.After(60 * time.Second):
		t.Fatalf("never implemented: %s", v.get(at).Props["autopilot"])
	}
	for deadline := time.Now().Add(60 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if merged, _ := forge.merges(); len(merged) == 1 {
			sent := gitOut(t, repo.bare, nil, "ls-tree", "-r", "--name-only", merged[0])
			if strings.Contains(sent, "node_modules") || !strings.Contains(sent, "change-word.txt") {
				t.Errorf("sent:\n%s", sent)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("never merged: %s", v.get(at).Props["autopilot"])
		}
	}
	if base, _ := agent.of("change-word"); base == repo.base {
		t.Error("the run did not start from what the forge holds")
	}
}
