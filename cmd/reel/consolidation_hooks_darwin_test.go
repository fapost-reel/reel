package main

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	claudecode "github.com/fapost-reel/reel/adapters/runtime/claude-code"
	"github.com/fapost-reel/reel/adapters/sandbox/seatbelt"
	"github.com/fapost-reel/reel/adapters/trees/apfs"
	"github.com/fapost-reel/reel/domain/executors"
)

// The gate of a sending holds the run's tree to what is sent, so what Reel writes into the knowledge
// stands in the tree too, and the project's script sees it there.
func TestTheSendingGateSeesWhatReelWroteIntoTheKnowledge(t *testing.T) {
	t.Parallel()
	data := sandbox(t)
	repo := newRepository(t)
	put(t, filepath.Join(repo.path, ".ai", "config.yaml"), "hooks.ship: [check.sh]\n")
	put(t, filepath.Join(repo.path, "check.sh"), "grep -q '^reviewed_at: ' .ai/knowledge/word.md || exit 3\n")
	gitOut(t, repo.path, nil, "add", "-A")
	gitOut(t, repo.path, nil, "commit", "-qm", "a script")
	gitOut(t, repo.path, nil, "push", "-q", repo.bare, "main")

	forge := &fakeForge{address: repo.bare}
	agent := newAgent(t, repo)
	machines(t, data, func(data string) *machine {
		box := seatbelt.New()
		return &machine{
			runtimes: map[string]executors.Runtime{"claude-code": withGates{agent, &claudecode.Runtime{Sandbox: box, Data: data, Program: "/bin/zsh"}}},
			sandbox:  box, trees: apfs.New(filepath.Join(data, "trees"), box), forge: forge, poll: 20 * time.Millisecond,
		}
	})
	start(t, data, "--no-open")
	v := visit(t, data)
	at := addProject(t, v, repo, "change-word")
	runAt := v.post(at, at+"/runs", map[string]string{"task": "change-word"}).url
	v.seeAndSend(runAt)
	v.until(runAt, "completed", func(r shownRun) bool {
		if r.Status == "waiting" && r.Need != "send" || r.Status == "failed" {
			t.Fatalf("the run is %s %s: %s", r.Status, r.Need, v.get(runAt).Props["journal"])
		}
		return r.Status == "completed"
	})
	if journal := string(v.get(runAt).Props["journal"]); !strings.Contains(journal, "hooks.ship: check.sh: pass") {
		t.Errorf("the script did not run: %s", journal)
	}
}
