package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/store/sqlite"
	jig "github.com/fapost-reel/reel/adapters/tasks/jig"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// bindingAgent is reviewedAgent whose consolidation binds a document to the change's files and
// replaces a decision.
type bindingAgent struct{ reviewedAgent }

func (a bindingAgent) Start(ctx context.Context, req executors.Request) (executors.Execution, error) {
	if req.Stage != "consolidate" {
		return a.reviewedAgent.Start(ctx, req)
	}
	put(a.t, filepath.Join(req.Tree, ".ai", "knowledge", "features", "bound.md"), boundDoc)
	// A document of the base that only now binds the change's files.
	put(a.t, filepath.Join(req.Tree, ".ai", "knowledge", "features", "loose.md"), knowledgeDoc("loose", "summary: S.\npaths: [code.txt]\ndomains: [billing]\n"))
	put(a.t, filepath.Join(req.Tree, ".ai", "knowledge", "adr", "0002-new.md"), decisionDoc("two"))
	return done{executors.Result{Status: executors.Completed, Kind: req.Output, Model: "fake", RuntimeVersion: "test", TreeHash: "tree",
		Artifact: a.change(req, "Written down.\n\n## Supersedes\n\n- one | two\n")}}, nil
}

const boundDoc = "---\nid: bound\ntype: feature\nstatus: active\nsummary: S.\npaths: [code.txt]\n---\n# bound\n"

func decisionDoc(id string) string {
	return "---\nid: " + id + "\ntype: adr\nstatus: accepted\ndate: 2026-12-01\nsummary: S.\ndomains: [billing]\n---\n# " + id + "\n"
}

// What the program writes into the knowledge is sent, and does not keep a reviewed task from being
// closed after the merge.
func TestASettledConsolidationIsSentAndItsTaskClosed(t *testing.T) {
	for _, class := range []process.Class{process.T2, process.T3} {
		t.Run(string(class), func(t *testing.T) { settledAndClosed(t, class) })
	}
}

func settledAndClosed(t *testing.T, class process.Class) {
	data := sandbox(t)
	repo := newRepository(t)
	identity := []string{"GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@example.invalid", "GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@example.invalid"}
	git := func(args ...string) string { return gitOut(t, repo.path, identity, args...) }
	untouched := knowledgeDoc("still", "paths: [moved.txt]\nsummary: S.\n")
	for path, content := range map[string]string{
		".ai/config.yaml":                 "git.base_branch: main\nprofiles: [go]\n",
		".ai/knowledge/features/code.md":  knowledgeDoc("code", "paths: [code.txt]\n"),
		".ai/knowledge/features/late.md":  knowledgeDoc("late", "paths: [nothing.txt]\n"),
		".ai/knowledge/features/still.md": untouched,
		".ai/knowledge/features/loose.md": knowledgeDoc("loose", "summary: S.\n"),
		".ai/knowledge/adr/0001-old.md":   decisionDoc("one"),
		"docs/notes.md":                   "notes\n",
		"gone.txt":                        "gone\n",
		"moved.txt":                       "moved\n",
	} {
		put(t, filepath.Join(repo.path, path), content)
	}
	git("add", "-A")
	git("commit", "-qm", "knowledge")
	git("push", "-q", repo.bare, "main")
	git("update-ref", "refs/remotes/origin/main", "HEAD")

	forge := &fakeForge{address: repo.bare}
	agent := bindingAgent{reviewedAgent{newAgent(t, repo)}}
	machines(t, data, func(string) *machine {
		return &machine{
			runtimes: map[string]executors.Runtime{"claude-code": agent}, sandbox: openSandbox{}, trees: plainTrees{t}, forge: forge,
			poll: 20 * time.Millisecond, mergePoll: 20 * time.Millisecond, queuePoll: 20 * time.Millisecond,
		}
	})
	start(t, data, "--no-open")
	v := visit(t, data)
	at, _ := strings.CutSuffix(v.post("/", "/projects", map[string]string{"path": repo.path}).url, "/settings")
	const task = "change-word"
	tasks := jig.Tasks{Now: time.Now}
	if err := tasks.Create(repo.path, nodes.NewTask{ID: task, Title: "Change the word", Goal: "The word is another.", Class: class}); err != nil {
		t.Fatal(err)
	}
	if err := tasks.Enqueue(repo.path, task, 1); err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	v.post(at, at+"/autopilot", map[string]string{"to": "free"})

	var runs []struct{ ID, Status, Reason string }
	for deadline := time.Now().Add(patience); ; time.Sleep(50 * time.Millisecond) {
		if err := json.Unmarshal(v.look(at, "runs").Props["runs"], &runs); err != nil {
			t.Fatal(err)
		}
		if len(runs) > 0 && runs[0].Status == "completed" {
			break
		}
		if time.Now().After(deadline) || len(runs) > 0 && (runs[0].Status == "failed" || runs[0].Status == "waiting") {
			t.Fatalf("not completed: %+v", runs)
		}
	}
	runAt := at + "/runs/" + runs[0].ID
	v.until(runAt, "merged", func(r shownRun) bool { return r.Merge != nil && r.Merge.Merged })

	merged, _ := forge.merges()
	sent := func(path string) string { return gitOut(t, repo.bare, nil, "show", merged[0]+":"+path) }
	// The day the run stamped: midnight may have passed since, or while it ran.
	stamp := "\nreviewed_at: " + began.Format(time.DateOnly) + "\n"
	if today := "\nreviewed_at: " + time.Now().Format(time.DateOnly) + "\n"; strings.Contains(sent(".ai/knowledge/features/bound.md"), today) {
		stamp = today
	}
	for path, wants := range map[string][]string{
		".ai/knowledge/features/bound.md": {stamp},
		".ai/knowledge/features/loose.md": {stamp, "\npaths: [code.txt]\n"},
		".ai/knowledge/adr/0002-new.md":   {stamp, "\nsupersedes: one\n"},
		".ai/knowledge/adr/0001-old.md":   {"\nstatus: superseded\n"},
	} {
		for _, want := range wants {
			if got := sent(path); !strings.Contains(got, want) {
				t.Errorf("%s lacks %q:\n%s", path, want, got)
			}
		}
	}
	if got := sent(".ai/knowledge/features/still.md"); got != untouched {
		t.Errorf("a document nobody touched: %q", got)
	}
	state := filepath.Join(repo.path, ".ai", "workspace", "tasks", task, "state")
	for deadline := time.Now().Add(patience); ; time.Sleep(50 * time.Millisecond) {
		closed, err := os.ReadFile(state)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(closed), "\nstatus: consolidated\n") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("not closed: %s\n%s", closed, v.get(runAt).Props["journal"])
		}
	}
	store, err := sqlite.Open(context.Background(), data)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	var closing []journal.Event
	for deadline := time.Now().Add(patience); len(closing) == 0 && time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if err := store.Read(context.Background(), func(tx nodes.Tx) (err error) {
			closing, err = tx.RunEvents(nodes.EventFilter{Run: runs[0].ID, Types: []string{nodes.TaskClosed}})
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	if len(closing) != 1 {
		t.Errorf("task.closed: %v", closing)
	}
}
