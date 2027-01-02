package main

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/store/sqlite"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/settings"
	"github.com/fapost-reel/reel/domain/workspace"
)

// fakeAgent does in the tree what a node of each stage would, and returns its artifact. It takes
// the patch of its work with a repository of its own, as nothing of a node writes the .git of the
// checkout.
type fakeAgent struct {
	t      *testing.T
	shadow string
}

func newAgent(t *testing.T, repo repository) *fakeAgent {
	t.Helper()
	shadow := filepath.Join(t.TempDir(), "shadow.git")
	gitOut(t, repo.path, nil, "clone", "-q", "--bare", repo.path, shadow)
	return &fakeAgent{t, shadow}
}

func (a *fakeAgent) change(req executors.Request, summary string) []byte {
	a.t.Helper()
	git := func(args ...string) string {
		return gitOut(a.t, req.Tree, []string{"GIT_INDEX_FILE=" + filepath.Join(a.shadow, "work-index")},
			append([]string{"--git-dir=" + a.shadow, "--work-tree=" + req.Tree}, args...)...)
	}
	git("read-tree", req.BaseCommit)
	git("add", "-A")
	tree := strings.TrimSpace(git("write-tree"))
	content, err := artifacts.EncodeChange(artifacts.ChangeContent{
		Summary: summary, Base: req.BaseCommit, Tree: tree,
		Patch: git("diff", "--binary", "--full-index", "--no-renames", req.BaseCommit, tree),
	})
	if err != nil {
		a.t.Error(err)
	}
	return content
}

func (a *fakeAgent) Capabilities(context.Context) (executors.Capabilities, error) {
	return executors.Capabilities{Cancel: true}, nil
}
func (a *fakeAgent) Validate(context.Context, executors.Request) error { return nil }

func (a *fakeAgent) Start(_ context.Context, req executors.Request) (executors.Execution, error) {
	res := executors.Result{Status: executors.Completed, Kind: req.Output, Model: "fake", RuntimeVersion: "test", TreeHash: "tree"}
	switch req.Stage {
	case "classify":
		res.Artifact = []byte("---\nclass: T1\nclass_reason: one word\n---\nA word is changed.\n")
	case "analyze":
		res.Artifact = []byte("Change the word in code.txt.\n")
	case "implement":
		put(a.t, filepath.Join(req.Tree, "code.txt"), "after\n")
		res.Artifact = a.change(req, "The word is changed.")
	case "verify":
		// The person's, made meanwhile.
		put(a.t, filepath.Join(req.Tree, "notes.txt"), "mine\n")
		res.Artifact = []byte("---\nresult: passed\njudged: 1\n---\n\n## Checks run by Reel\n\ngo: tests (go test): pass\n\n## The agent's report\n\nIt is.\n\n## Judged\n\n- proven | the word | go test\n")
	case "consolidate":
		put(a.t, filepath.Join(req.Tree, ".ai", "knowledge", "word.md"), knowledgeDoc("word", "paths: [code.txt]\nsummary: The word.\n"))
		res.Artifact = a.change(req, "The word is written down.")
	}
	return done{res}, nil
}

// done is an execution that has ended.
type done struct{ res executors.Result }

func (d done) Observe() <-chan executors.Event {
	events := make(chan executors.Event)
	close(events)
	return events
}
func (d done) Cancel(context.Context) error                     { return nil }
func (d done) Result(context.Context) (executors.Result, error) { return d.res, nil }

// openSandbox confines nothing: the portable chain has no process to confine.
type openSandbox struct{}

func (openSandbox) Check(context.Context) error { return nil }
func (openSandbox) Start(context.Context, workspace.Limits, workspace.Command) (workspace.Process, error) {
	return nil, errors.New("no process starts here")
}
func (openSandbox) Run(context.Context, workspace.Limits, workspace.Command) ([]byte, error) {
	return nil, errors.New("no process starts here")
}
func (openSandbox) Alive(context.Context, string) (bool, error) { return false, nil }
func (openSandbox) Stop(context.Context, string) error          { return nil }

// plainTrees is the main checkout through plain git, for systems without APFS. A tree of its own is
// a clone there.
type plainTrees struct{ t *testing.T }

func (p plainTrees) Create(_ context.Context, run, repo, _, commit string, _ []string) (workspace.Tree, error) {
	dir := filepath.Join(p.t.TempDir(), "tree")
	gitOut(p.t, repo, nil, "clone", "-q", "--no-hardlinks", repo, dir)
	gitOut(p.t, dir, nil, "checkout", "-q", "--detach", commit)
	return workspace.Tree{Run: run, Path: dir}, nil
}

func (p plainTrees) Fill(context.Context, workspace.Tree, string, settings.Derived) ([]workspace.Left, error) {
	return nil, nil
}

func (p plainTrees) Place(_ context.Context, tree workspace.Tree, _ string) (workspace.Tree, error) {
	return tree, errors.New("a fake tree is not placed")
}

func (p plainTrees) Main(ctx context.Context, run, repo, commit string) (workspace.Tree, error) {
	changes, err := p.Changes(ctx, repo)
	if err == nil && (len(changes) > 0 || strings.TrimSpace(gitOut(p.t, repo, nil, "rev-parse", "HEAD")) != commit) {
		err = &workspace.Changed{Files: changes, Err: workspace.ErrBusy}
	}
	return workspace.Tree{Run: run, Path: repo}, err
}

func (p plainTrees) List(context.Context) ([]workspace.Tree, error) { return nil, nil }

func (p plainTrees) Restore(_ context.Context, repo string, patch []byte, keep []string) error {
	args := []string{"apply", "-R", "--whitespace=nowarn"}
	for _, path := range keep {
		args = append(args, "--exclude="+path)
	}
	cmd := exec.Command("git", args...)
	cmd.Dir, cmd.Stdin = repo, strings.NewReader(string(patch))
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_OPTIONAL_LOCKS=0"}
	if out, err := cmd.CombinedOutput(); err != nil {
		return errors.Join(workspace.ErrBusy, errors.New(string(out)))
	}
	return nil
}

func (p plainTrees) Changes(_ context.Context, repo string) (paths []string, err error) {
	for line := range strings.SplitSeq(gitOut(p.t, repo, nil, "status", "--porcelain", "--untracked-files=all"), "\n") {
		if len(line) > 3 {
			paths = append(paths, line[3:])
		}
	}
	return paths, nil
}

func (p plainTrees) Remove(context.Context, workspace.Tree) error { return nil }

func (p plainTrees) Put(_ context.Context, tree workspace.Tree, _ string, patch []byte) (string, error) {
	cmd := exec.Command("git", "apply", "--index", "--whitespace=nowarn")
	cmd.Dir, cmd.Stdin = tree.Path, strings.NewReader(string(patch))
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1"}
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", errors.New(string(out))
	}
	return strings.TrimSpace(gitOut(p.t, tree.Path, nil, "write-tree")), nil
}

// wholeChain takes a task from the page's "Run" to a pull request with the given sandbox and
// trees, a fake agent and a fake forge.
func wholeChain(t *testing.T, where func(data string) (workspace.Sandbox, workspace.Trees)) {
	t.Helper()
	data := sandbox(t)
	repo := newRepository(t)
	forge := &fakeForge{address: repo.bare}
	agent := newAgent(t, repo)
	machines(t, data, func(data string) *machine {
		box, trees := where(data)
		return &machine{
			runtimes: map[string]executors.Runtime{"claude-code": agent}, sandbox: box, trees: trees, forge: forge,
			poll: 20 * time.Millisecond,
		}
	})
	start(t, data, "--no-open")
	v := visit(t, data)
	at := addProject(t, v, repo, "change-word")
	before := repo.gitFiles(t)

	// The request of the list's button.
	runAt := v.post(at, at+"/runs", map[string]string{"task": "change-word"}).url
	// Nothing leaves the machine before the person saw it and said yes.
	v.seeAndSend(runAt)
	_, run := v.until(runAt, "completed", func(r shownRun) bool {
		if r.Status == "waiting" || r.Status == "failed" || r.Status == "cancelled" {
			t.Fatalf("the run is %s %s: %s", r.Status, r.Need, v.get(runAt).Props["journal"])
		}
		return r.Status == "completed"
	})
	// What each agent was given is in the journal on disk.
	store, err := sqlite.Open(context.Background(), data)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	var given []journal.Event
	if err := store.Read(context.Background(), func(tx nodes.Tx) (err error) {
		given, err = tx.RunEvents(nodes.EventFilter{Run: run.ID, Types: []string{"knowledge.given"}})
		return err
	}); err != nil || len(given) != 4 || !strings.Contains(given[0].Reason, "\t.ai/knowledge/RULES.md\tglobal") {
		t.Errorf("%+v, %v", given, err)
	}

	var stages []string
	for _, s := range run.Stages {
		stages = append(stages, s.Name)
	}
	if got := strings.Join(stages, " "); got != "analyze implement verify consolidate ship" {
		t.Errorf("the route is %s", got)
	}
	var node struct {
		Output struct {
			Pull struct{ URL, Branch, Commit string }
		}
	}
	if err := json.Unmarshal(v.get(runAt).Props["node"], &node); err != nil {
		t.Fatal(err)
	}
	pull := node.Output.Pull
	if pull.URL != "https://github.com/owner/name/pull/1" || len(forge.pulls()) != 1 || forge.pulls()[0].Head != pull.Branch {
		t.Fatalf("the pull request: %+v, opened %+v", pull, forge.pulls())
	}
	// What was pushed holds the change and the knowledge, on the base.
	if got := strings.TrimSpace(gitOut(t, repo.bare, nil, "rev-parse", "refs/heads/"+pull.Branch)); got != pull.Commit {
		t.Errorf("the branch holds %s", got)
	}
	// Reel marked the document, in what is sent and in the checkout, which the reverse patch then fits.
	if word := gitOut(t, repo.bare, nil, "show", pull.Commit+":.ai/knowledge/word.md"); !strings.Contains(word, "\nreviewed_at: ") {
		t.Errorf("not marked: %q", word)
	}
	changed := strings.Fields(gitOut(t, repo.bare, nil, "diff", "--name-only", repo.base, pull.Commit))
	if strings.Join(changed, " ") != ".ai/knowledge/word.md code.txt" || gitOut(t, repo.bare, nil, "show", pull.Commit+":code.txt") != "after\n" {
		t.Errorf("the commit changes %v", changed)
	}

	// The checkout is as it was, but for the person's own file, and its .git untouched.
	for deadline := time.Now().Add(patience); gitOut(t, repo.path, nil, "status", "--porcelain", "--untracked-files=all") != "?? notes.txt\n"; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the checkout stays changed: %s", gitOut(t, repo.path, nil, "status", "--porcelain"))
		}
	}
	after := repo.gitFiles(t)
	if !maps.Equal(before, after) {
		for name, content := range after {
			if before[name] != content {
				t.Errorf(".git/%s changed", name)
			}
		}
		t.Errorf(".git held %d files and holds %d", len(before), len(after))
	}
}

// AC-01: the chain from the page to the pull request, on the real daemon, database, files, git and
// jig tasks. It runs on every system: the sandbox and the trees stand in.
func TestARunFromThePageToThePullRequest(t *testing.T) {
	t.Parallel()
	wholeChain(t, func(string) (workspace.Sandbox, workspace.Trees) { return openSandbox{}, plainTrees{t} })
}

// A wait reads what it looks at as the page's live refresh does, which asks neither git nor the forge
// for the page's words. An answer that lacks it fails the wait: it would else never end, or pass at once.
func TestAWaitReadsThePageAsItsRefreshDoes(t *testing.T) {
	t.Parallel()
	repo := newRepository(t)
	v, _ := daemonWithForge(t, repo)
	at := addProject(t, v, repo, "change-word")
	whole := v.get(at)
	again, err := v.refresh(whole, "runs")
	if err != nil || again.Props["runs"] == nil || whole.Props["forge"] == nil || again.Props["forge"] != nil {
		t.Errorf("%v: runs %s, forge %s", err, again.Props["runs"], again.Props["forge"])
	}
	if _, err := v.refresh(whole, "runs", "nothing"); err == nil {
		t.Error("an answer without a prop passed")
	}
	other := whole
	other.Version = "another"
	if _, err := v.refresh(other, "runs"); err == nil {
		t.Error("an answer of another page passed")
	}
}
