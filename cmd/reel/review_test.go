package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	jig "github.com/fapost-reel/reel/adapters/tasks/jig"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// reviewedAgent carries out the stages of a T2 and of a T3 route. Its change edits, removes, renames and adds
// files, one of them with a Cyrillic name, edits a knowledge document and a file a document links.
type reviewedAgent struct{ *fakeAgent }

func (a reviewedAgent) Start(_ context.Context, req executors.Request) (executors.Execution, error) {
	res := executors.Result{Status: executors.Completed, Kind: req.Output, Model: "fake", RuntimeVersion: "test", TreeHash: "tree"}
	switch req.Stage {
	case "discover":
		res.Artifact = []byte("The word is to be changed.\n")
	case "design":
		res.Artifact = []byte("# Design\n\nThe word is changed in code.txt.\n\n## Gate questions\n\nNone\n")
	case "architecture-review":
		res.Artifact = []byte("---\nresult: passed\nfindings: 1\n---\n# Review\n## Findings\n- P2 | code.txt:1 | the word has no test\n")
	case "analyze":
		res.Artifact = []byte("Change the word.\n")
	case "plan":
		res.Artifact = []byte("One step.\n")
	case "plan-check":
		res.Artifact = []byte("---\nfindings: 0\n---\nIt is complete.\n")
	case "implement":
		at := func(name string) string { return filepath.Join(req.Tree, name) }
		put(a.t, at("code.txt"), "after\n")
		put(a.t, at("docs/notes.md"), "notes, changed\n")
		put(a.t, at("файл.txt"), "новое\n")
		put(a.t, at(".ai/knowledge/features/code.md"), knowledgeDoc("code", "paths: [code.txt]\n")+"More.\n")
		// A document the change binds to its files only now: Jig chooses by what the change left.
		put(a.t, at(".ai/knowledge/features/late.md"), knowledgeDoc("late", "paths: [code.txt]\n"))
		if err := errors.Join(os.Remove(at("gone.txt")), os.Rename(at("moved.txt"), at("renamed.txt"))); err != nil {
			a.t.Error(err)
		}
		res.Artifact = a.change(req, "The word is changed.")
	case "review-behaviour":
		res.Artifact = []byte("---\nresult: passed\nfindings: 1\n---\n# Review\n## Findings\n- P2 | code.txt:1 | the word has no test\n")
	case "review-standards":
		res.Artifact = []byte("---\nresult: passed\nfindings: 0\n---\n# Review\n## Findings\nNone\n")
	case "verify":
		res.Artifact = []byte("---\nresult: passed\njudged: 1\n---\n\n## Checks run by Reel\n\ngo: tests (go test): pass\n\n## The agent's report\n\nIt is.\n\n## Judged\n\n- proven | the word | go test\n")
	case "consolidate":
		put(a.t, filepath.Join(req.Tree, ".ai", "knowledge", "word.md"), knowledgeDoc("word", "paths: [code.txt]\nsummary: The word.\n"))
		res.Artifact = a.change(req, "The word is written down.")
	}
	return done{res}, nil
}

func knowledgeDoc(id, fields string) string {
	return "---\nid: " + id + "\ntype: feature\nstatus: active\n" + fields + "---\n# " + id + "\n"
}

// jigIn runs this repository's Jig in the checkout, with nothing of the machine the test runs on.
// ok says whether it ended well.
func jigIn(t *testing.T, root, home string, args ...string) (out string, ok bool) {
	t.Helper()
	script, err := filepath.Abs("../../.ai/scripts/jig")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), patience)
	defer cancel()
	cmd := exec.CommandContext(ctx, script, args...)
	cmd.Dir, cmd.Env = root, []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null",
		"NODE_COMPILE_CACHE=" + filepath.Join(preparedDir, "node")}
	said, err := cmd.CombinedOutput()
	return string(said), err == nil
}

// Jig reads a task Reel reviewed and sent as reviewed: its receipt is current on the sent branch
// and lets a T2 be ready, and a T3 with its design approved, an edit and a merge make it stale, and
// a person closes it there.
func TestJigReadsTheReviewOfASentRun(t *testing.T) {
	t.Parallel()
	// A receipt is the same whether git quotes a path or not: a design approved runs under git's
	// default, which quotes, and the other has it write paths plain.
	t.Run("plain paths", func(t *testing.T) {
		t.Parallel()
		sentAndReviewed(t, process.T2, "review", "false")
	})
	t.Run("a design approved", func(t *testing.T) {
		t.Parallel()
		sentAndReviewed(t, process.T3, "architecture-review", "")
	})
}

func sentAndReviewed(t *testing.T, class process.Class, review, quotePath string) {
	data := sandbox(t)
	repo := newRepository(t)
	identity := []string{"GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@example.invalid", "GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@example.invalid"}
	for path, content := range map[string]string{
		".ai/config.yaml":                   "git.base_branch: main\n",
		".ai/knowledge/features/code.md":    knowledgeDoc("code", "paths: [code.txt]\n"),
		".ai/knowledge/features/linked.md":  knowledgeDoc("linked", "paths: [code.txt]\nsource: docs/notes.md\n"),
		".ai/knowledge/features/billing.md": knowledgeDoc("billing", "domains: [billing]\n"),
		".ai/knowledge/features/moved.md":   knowledgeDoc("moved", "paths: [gone.txt, renamed.txt, файл.txt]\n"),
		".ai/knowledge/features/late.md":    knowledgeDoc("late", "paths: [nothing.txt]\n"),
		"docs/notes.md":                     "notes\n",
		"gone.txt":                          "gone\n",
		"moved.txt":                         "moved\n",
	} {
		put(t, filepath.Join(repo.path, path), content)
	}
	git := func(args ...string) string { return gitOut(t, repo.path, identity, args...) }
	git("add", "-A")
	git("commit", "-qm", "knowledge")
	git("push", "-q", repo.bare, "main")
	git("update-ref", "refs/remotes/origin/main", "HEAD")
	if quotePath != "" {
		git("config", "core.quotePath", quotePath)
	}

	forge := &fakeForge{address: repo.bare}
	agent := reviewedAgent{newAgent(t, repo)}
	machines(t, data, func(string) *machine {
		return &machine{
			runtimes: map[string]executors.Runtime{"claude-code": agent}, sandbox: openSandbox{}, trees: plainTrees{t}, forge: forge,
			poll: 20 * time.Millisecond,
		}
	})
	start(t, data, "--no-open")
	v := visit(t, data)
	at, _ := strings.CutSuffix(v.post("/", "/projects", map[string]string{"path": repo.path}).url, "/settings")
	const task = "change-word"
	if err := (jig.Tasks{Now: time.Now}).Create(repo.path, nodes.NewTask{ID: task, Title: "Change the word", Goal: "The word is another.", Class: class}); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(repo.path, ".ai", "workspace", "tasks", task)
	state, err := os.ReadFile(filepath.Join(folder, "state"))
	if err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(folder, "state"), string(state)+"domains: billing\n")

	runAt := v.post(at, at+"/runs", map[string]string{"task": task}).url
	if class == process.T3 {
		page, _ := v.until(runAt, "at its gate", func(r shownRun) bool {
			if r.Status == "failed" || r.Status == "completed" {
				t.Fatalf("the run is %s: %s", r.Status, v.get(runAt).Props["journal"])
			}
			return r.Status == "waiting" && r.Need == "gate"
		})
		var waiting struct {
			Node string
			Stop int64
			Gate struct{ Digest string }
		}
		if err := json.Unmarshal(page.Props["waiting"], &waiting); err != nil {
			t.Fatal(err)
		}
		shownAt := page.run(t).ID
		v.post(runAt, at+"/runs/"+shownAt+"/approve", map[string]any{"node": waiting.Node, "stop": waiting.Stop, "digest": waiting.Gate.Digest})
	}
	v.seeAndSend(runAt)
	v.until(runAt, "completed", func(r shownRun) bool {
		if r.Status == "waiting" || r.Status == "failed" || r.Status == "cancelled" {
			t.Fatalf("the run is %s %s: %s", r.Status, r.Need, v.get(runAt).Props["journal"])
		}
		return r.Status == "completed"
	})
	for deadline := time.Now().Add(patience); git("status", "--porcelain") != ""; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the checkout stays changed: %s", git("status", "--porcelain"))
		}
	}

	receipt, err := os.ReadFile(filepath.Join(folder, "receipt"))
	if err != nil {
		t.Fatalf("%v\n%s", err, v.get(runAt).Props["journal"])
	}
	for _, want := range []string{"stages: " + review + "\n", "review_session: -\n", "context_doc: .ai/knowledge/features/billing.md ",
		"context_doc: docs/notes.md ", "context_doc: .ai/knowledge/features/moved.md ", "context_doc: .ai/knowledge/features/late.md ", "context_doc: .ai/knowledge/RULES.md "} {
		if !strings.Contains(string(receipt), want) {
			t.Errorf("the receipt lacks %q:\n%s", want, receipt)
		}
	}

	home := t.TempDir()
	says := func(fails bool, want string, args ...string) {
		t.Helper()
		if out, ok := jigIn(t, repo.path, home, args...); ok == fails || !strings.Contains(out, want) {
			t.Fatalf("jig %s: %v\n%s\nthe receipt of Reel:\n%s", strings.Join(args, " "), ok, out, receipt)
		}
	}
	acknowledge := func() {
		t.Helper()
		out, ok := jigIn(t, repo.path, home, "context", "--task", task, "--format", "paths")
		var docs []string
		for line := range strings.SplitSeq(out, "\n") {
			if line != "" && !strings.HasPrefix(line, ".ai/workspace/") {
				docs = append(docs, line)
			}
		}
		if !ok {
			t.Fatal(out)
		}
		says(false, "acknowledged", "context", "acknowledge", "--task", task, "--stage", review, "--files", strings.Join(docs, ","))
	}
	says(false, "F1", "task", "findings", task)
	says(false, task+" F1 P2 code.txt:1 the word has no test", "task", "findings", "--deferred")

	// The sent work in the checkout.
	branch := forge.pulls()[0].Head
	git("fetch", "-q", repo.bare, branch+":"+branch)
	git("checkout", "-q", branch)
	says(false, "receipt: current", "task", "receipt", task, "--check")
	// What Reel wrote is what it asks of a task it closes after the merge; the state is put back.
	held, err := os.ReadFile(filepath.Join(folder, "state"))
	if err != nil {
		t.Fatal(err)
	}
	if err := (jig.Tasks{Now: time.Now}).Close(repo.path, task); err != nil {
		t.Errorf("Reel does not close the task it reviewed: %v", err)
	}
	put(t, filepath.Join(folder, "state"), string(held))
	says(true, "not acknowledged", "task", "set", task, "status", "ready")
	acknowledge()
	says(false, "", "task", "set", task, "status", "ready")

	put(t, filepath.Join(repo.path, "code.txt"), "after, again\n")
	says(true, "receipt: stale (diff", "task", "receipt", task, "--check")
	git("checkout", "-q", "--", "code.txt")
	says(false, "receipt: current", "task", "receipt", task, "--check")

	// After the merge the change is no longer the checkout's own, so a person signs and closes.
	git("checkout", "-q", "main")
	git("merge", "-q", "--no-ff", "-m", "merge", branch)
	git("update-ref", "refs/remotes/origin/main", "HEAD")
	says(true, "receipt: stale (diff", "task", "receipt", task, "--check")
	says(false, "stage: "+review, "task", "receipt", task, "--stage", review)
	acknowledge()
	says(false, "", "task", "set", task, "status", "ready")
	says(false, "", "task", "set", task, "knowledge_consolidated", "true")
	says(false, "", "task", "set", task, "status", "consolidated")
	closed, err := os.ReadFile(filepath.Join(folder, "state"))
	if err != nil || !strings.Contains(string(closed), "class: "+string(class)+"\n") {
		t.Errorf("%s %v", closed, err)
	}
	if !strings.Contains(string(closed), "status: consolidated\n") {
		t.Errorf("%s", closed)
	}
}
