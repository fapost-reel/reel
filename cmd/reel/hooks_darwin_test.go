package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	claudecode "github.com/fapost-reel/reel/adapters/runtime/claude-code"
	"github.com/fapost-reel/reel/adapters/sandbox/seatbelt"
	"github.com/fapost-reel/reel/adapters/trees/apfs"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
)

// withGates is the fake agent beside the real runner of the project's scripts.
type withGates struct {
	*fakeAgent
	executors.Gates
}

func (g withGates) Start(ctx context.Context, req executors.Request) (executors.Execution, error) {
	// The file the fake verification makes would block the gate: it is no part of the change.
	if req.Stage == "verify" {
		return done{executors.Result{Status: executors.Completed, Kind: artifacts.Verification, Artifact: []byte("---\nresult: passed\njudged: 1\n---\nIt is.\n\n## Judged\n\n- proven | the word | go test\n")}}, nil
	}
	return g.fakeAgent.Start(ctx, req)
}

// The two real adapters together: a script of hooks.ship refuses in the sandbox before the branch is
// pushed, a person sets it aside on the page, and what is sent names that.
func TestAScriptOfTheProjectHoldsTheSending(t *testing.T) {
	t.Parallel()
	data := sandbox(t)
	repo := newRepository(t)
	put(t, filepath.Join(repo.path, ".ai", "config.yaml"), "hooks.ship: [check.sh]\n")
	put(t, filepath.Join(repo.path, "check.sh"), "test \"$JIG_GATE $JIG_TASK_ID $(cat code.txt)\" = 'ship change-word after' || exit 0\n"+
		"test -s \"$JIG_TASK_DIR/task.md\" && test -s .ai/knowledge/word.md && exit 3\n")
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
	page, run := v.until(runAt, "refused", func(r shownRun) bool {
		if r.Status == "completed" || r.Status == "waiting" && r.Need != "send" && r.Need != "hooks" {
			t.Fatalf("the run is %s %s: %s", r.Status, r.Need, v.get(runAt).Props["journal"])
		}
		return r.Need == "hooks"
	})
	var waiting struct {
		Node  string
		Stop  int64
		Hooks []struct{ Gate, Path string }
	}
	if err := json.Unmarshal(page.Props["waiting"], &waiting); err != nil {
		t.Fatal(err)
	}
	if len(waiting.Hooks) != 1 || waiting.Hooks[0].Gate != "ship" || waiting.Hooks[0].Path != "check.sh" {
		t.Fatalf("the stop names %+v", waiting.Hooks)
	}
	if refs := strings.Fields(gitOut(t, repo.bare, nil, "for-each-ref", "--format=%(refname)")); len(refs) != 1 || len(forge.pulls()) != 0 {
		t.Fatalf("sent before the script let it: %v, %v", refs, forge.pulls())
	}
	v.post(runAt, at+"/runs/"+run.ID+"/waive", map[string]any{"node": waiting.Node, "stop": waiting.Stop, "gate": "ship", "path": "check.sh", "reason": "known"})
	// Another text goes out now, so it is shown again.
	v.seeAndSend(runAt)
	v.until(runAt, "completed", func(r shownRun) bool {
		if r.Status == "waiting" && r.Need != "send" || r.Status == "failed" {
			t.Fatalf("the run is %s %s: %s", r.Status, r.Need, v.get(runAt).Props["journal"])
		}
		return r.Status == "completed"
	})
	const item = "\n- hooks.ship check.sh: known"
	if pulls := forge.pulls(); len(pulls) != 1 || strings.Count(pulls[0].Body, "**Hook waivers**"+item) != 1 ||
		strings.Count(gitOut(t, repo.bare, nil, "log", "-1", "--format=%B", "refs/heads/"+pulls[0].Head), "Hook waivers:"+item) != 1 {
		t.Errorf("the waiver is not named: %+v", pulls)
	}
}
