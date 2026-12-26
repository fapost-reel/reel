package main

import (
	"encoding/json"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	jig "github.com/fapost-reel/reel/adapters/tasks/jig"
	"github.com/fapost-reel/reel/domain/executors"
)

type shownPreview struct {
	Preview *struct {
		Old, New, Base, Digest, Level string
		Created                       bool
		Paths                         []struct {
			Path             string
			Ignored, Present bool
		}
	}
	Field, Reason string
}

type shownChange struct {
	State, Reason, URL, Branch string
	Number                     int
	UnderWay                   bool
}

// daemonWithForge serves a daemon over a forge whose merge moves the default branch, as GitHub's does.
func daemonWithForge(t *testing.T, repo repository) (*visitor, *fakeForge) {
	t.Helper()
	data := sandbox(t)
	forge := &fakeForge{address: repo.bare}
	// It fetches what the forge holds by then, as a run's base may be a merge of the test's.
	agent := &started{fakeAgent: newAgent(t, repo), forge: repo.bare, base: map[string]string{}, word: map[string]string{}}
	machines(t, data, func(string) *machine {
		return &machine{
			runtimes: map[string]executors.Runtime{"claude-code": agent}, sandbox: openSandbox{}, trees: plainTrees{t},
			forge: merging{forge, t},
			poll:  20 * time.Millisecond, mergePoll: 20 * time.Millisecond, queuePoll: 20 * time.Millisecond,
			mergeNoChecks: 200 * time.Millisecond,
		}
	})
	start(t, data, "--no-open")
	return visit(t, data), forge
}

func (v *visitor) teamPreview(at string, query url.Values) (out shownPreview) {
	v.t.Helper()
	res, err := v.client.Get(v.origin + at + "/settings/team/preview?" + query.Encode())
	if err != nil {
		v.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		v.t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &out); err != nil || out.Preview == nil {
		v.t.Fatalf("no preview: %s", raw)
	}
	return out
}

// sendAndMerge is the person's yes to a preview, and waits until the change is merged.
func (v *visitor) sendAndMerge(at string, query url.Values, got shownPreview) shownChange {
	v.t.Helper()
	v.post(at+"/settings", at+"/settings/team", map[string]any{
		"branch_template": query.Get("branch_template"), "carry": query["carry"],
		"base": got.Preview.Base, "digest": got.Preview.Digest,
	})
	var change shownChange
	for deadline := time.Now().Add(60 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if err := json.Unmarshal(v.get(at + "/settings").Props["teamChange"], &change); err != nil {
			v.t.Fatal(err)
		}
		if change.State == "merged" {
			return change
		}
		if !change.UnderWay || time.Now().After(deadline) {
			v.t.Fatalf("not merged: %+v", change)
		}
	}
}

// AC-10: a change of the team's file goes from the page to a merge; one file and one line of it
// change, and what was shown is what was sent. The next run works by it. No check runs for the
// change, which the person saw in full.
func TestATeamChangeGoesFromThePageToAMerge(t *testing.T) {
	t.Parallel()
	repo := newRepository(t)
	const before = "# ours\ngit.branch_template: task/{id}   # ids\nx.unknown: 1\nprofiles: [go]\n"
	put(t, filepath.Join(repo.path, ".ai", "config.yaml"), before)
	gitOut(t, repo.path, nil, "add", "-A")
	gitOut(t, repo.path, []string{"GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@example.invalid", "GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@example.invalid"},
		"commit", "-qm", "settings")
	gitOut(t, repo.path, nil, "push", "-q", repo.bare, "main")
	first := gitOut(t, repo.bare, nil, "rev-parse", "main")
	v, forge := daemonWithForge(t, repo)
	at := addProject(t, v, repo, "change-word")
	mine := repo.gitFiles(t)

	query := url.Values{"branch_template": {"reel/{id}"}}
	got := v.teamPreview(at, query)
	want := "# ours\ngit.branch_template: reel/{id}   # ids\nx.unknown: 1\nprofiles: [go]\n"
	if got.Preview.Old != before || got.Preview.New != want || got.Preview.Created || got.Preview.Level != "merge" {
		t.Fatalf("%+v", got.Preview)
	}
	forge.mu.Lock()
	forge.unchecked = true
	forge.mu.Unlock()
	change := v.sendAndMerge(at, query, got)
	// The run's work has a check.
	forge.mu.Lock()
	forge.unchecked = false
	forge.mu.Unlock()

	commits, _ := forge.merges()
	if len(commits) != 1 || len(forge.pulls()) != 1 || forge.pulls()[0].Head != change.Branch || change.Number != 1 {
		t.Fatalf("merged %v, pulls %+v, %+v", commits, forge.pulls(), change)
	}
	if files := gitOut(t, repo.bare, nil, "diff-tree", "-r", "--name-only", first[:40], "main"); files != ".ai/config.yaml\n" {
		t.Errorf("changed %q", files)
	}
	if sent := gitOut(t, repo.bare, nil, "cat-file", "blob", "main:.ai/config.yaml"); sent != want {
		t.Errorf("sent %q", sent)
	}
	for name, content := range repo.gitFiles(t) {
		if mine[name] != content {
			t.Errorf(".git/%s changed", name)
		}
	}
	if got, err := os.ReadFile(filepath.Join(repo.path, ".ai", "config.yaml")); err != nil || string(got) != before {
		t.Errorf("the person's file: %q, %v", got, err)
	}
	// The page reads the new file before the person has fetched it.
	var team struct{ Template string }
	if err := json.Unmarshal(v.get(at + "/settings").Props["team"], &team); err != nil || team.Template != "reel/{id}" {
		t.Errorf("%+v, %v", team, err)
	}
	// And the autopilot works by it from its next run on.
	if err := (jig.Tasks{Now: time.Now}).Enqueue(repo.path, "change-word", 1); err != nil {
		t.Fatal(err)
	}
	v.post(at, at+"/autopilot", map[string]string{"to": "free"})
	for deadline := time.Now().Add(60 * time.Second); len(forge.pulls()) < 2; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("no run: %s", v.get(at).Props["autopilot"])
		}
	}
	if head := forge.pulls()[1].Head; head != "reel/change-word" {
		t.Errorf("the run's branch is %q", head)
	}
	for deadline := time.Now().Add(60 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if merged, _ := forge.merges(); len(merged) == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the run's work is not merged")
		}
	}
}

// AC-11, the daemon's half: a project without Jig and without the file is added, set up and gets
// .ai/config.yaml through a pull request.
func TestAProjectWithoutJigGetsItsSettings(t *testing.T) {
	t.Parallel()
	repo := newRepository(t)
	gitOut(t, repo.path, nil, "rm", "-qr", ".ai")
	put(t, filepath.Join(repo.path, ".gitignore"), ".ai/workspace\n.ai/runtime\n*.pid\nnode_modules/\nvendor/\n")
	gitOut(t, repo.path, nil, "add", "-A")
	gitOut(t, repo.path, []string{"GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@example.invalid", "GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@example.invalid"},
		"commit", "-qm", "no jig")
	gitOut(t, repo.path, nil, "push", "-q", repo.bare, "main")
	put(t, filepath.Join(repo.path, "node_modules", "dep", "index.js"), "dep\n")
	v, forge := daemonWithForge(t, repo)
	// Adding leads to the settings, where the step can be taken or left.
	added := v.post("/", "/projects", map[string]string{"path": repo.path})
	var team struct {
		State, Template string
		Found           []string
		Editable        bool
	}
	at := added.url[:len(added.url)-len("/settings")]
	if err := json.Unmarshal(v.get(added.url).Props["team"], &team); err != nil {
		t.Fatal(err)
	}
	if team.State != "absent" || !team.Editable || len(team.Found) != 1 || team.Found[0] != "node_modules" {
		t.Fatalf("%+v", team)
	}

	query := url.Values{"carry": {"node_modules", "vendor"}}
	got := v.teamPreview(at, query)
	const want = "git.base_branch: main\nworktree.carry: [node_modules, vendor]\n"
	if !got.Preview.Created || got.Preview.New != want {
		t.Fatalf("%+v", got.Preview)
	}
	if paths := got.Preview.Paths; len(paths) != 2 || !paths[0].Present || paths[1].Present || !paths[1].Ignored {
		t.Errorf("%+v", paths)
	}
	v.sendAndMerge(at, query, got)
	if sent := gitOut(t, repo.bare, nil, "cat-file", "blob", "main:.ai/config.yaml"); sent != want {
		t.Errorf("sent %q", sent)
	}
	if merged, _ := forge.merges(); len(merged) != 1 {
		t.Errorf("merged %v", merged)
	}
}

// Without origin a change stands on the default branch, whatever is checked out: what a person has
// not finished elsewhere is not read and does not come with the branch the change is kept in.
func TestAChangeWithoutOriginStandsOnTheDefaultBranch(t *testing.T) {
	t.Parallel()
	repo := newRepository(t)
	signed := []string{"GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@example.invalid", "GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@example.invalid"}
	commit := func(content string) {
		put(t, filepath.Join(repo.path, ".ai", "config.yaml"), content)
		gitOut(t, repo.path, nil, "add", "-A")
		gitOut(t, repo.path, signed, "commit", "-qm", "settings")
	}
	const before = "git.branch_template: task/{id}\n"
	commit(before)
	gitOut(t, repo.path, nil, "remote", "remove", "origin")
	main := strings.TrimSpace(gitOut(t, repo.path, nil, "rev-parse", "main"))
	gitOut(t, repo.path, nil, "checkout", "-q", "-b", "feature")
	commit(before + "x.unfinished: 1\n")
	v, _ := daemonWithForge(t, repo)
	at := addProject(t, v, repo, "change-word")

	query := url.Values{"branch_template": {"reel/{id}"}}
	got := v.teamPreview(at, query)
	if got.Preview.Old != before || got.Preview.Base != main || got.Preview.Level != "commit" {
		t.Fatalf("%+v", got.Preview)
	}
	v.post(at+"/settings", at+"/settings/team", map[string]any{"branch_template": "reel/{id}", "carry": []string{}, "base": got.Preview.Base, "digest": got.Preview.Digest})
	var change shownChange
	for deadline := time.Now().Add(60 * time.Second); change.State != "kept"; time.Sleep(50 * time.Millisecond) {
		if err := json.Unmarshal(v.get(at + "/settings").Props["teamChange"], &change); err != nil {
			t.Fatal(err)
		}
		if time.Now().After(deadline) {
			t.Fatalf("not kept: %+v", change)
		}
	}
	if parent := strings.TrimSpace(gitOut(t, repo.path, nil, "rev-parse", change.Branch+"^")); parent != main {
		t.Errorf("stands on %s, main is %s", parent, main)
	}
}

// A branch that is on the forge and was never fetched holds its name as one of the person's own does,
// so the run is given another before anything is spent on it.
func TestARunDoesNotTakeABranchOnlyTheForgeHas(t *testing.T) {
	t.Parallel()
	repo := newRepository(t)
	gitOut(t, repo.bare, nil, "update-ref", "refs/heads/task/change-word", "refs/heads/main")
	v, forge := daemonWithForge(t, repo)
	at := addProject(t, v, repo, "change-word")
	if err := (jig.Tasks{Now: time.Now}).Enqueue(repo.path, "change-word", 1); err != nil {
		t.Fatal(err)
	}
	v.post(at, at+"/autopilot", map[string]string{"to": "free"})
	for deadline := time.Now().Add(60 * time.Second); len(forge.pulls()) == 0; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("no pull request: %s", v.get(at).Props["autopilot"])
		}
	}
	if head := forge.pulls()[0].Head; !strings.HasPrefix(head, "task/change-word-") {
		t.Errorf("the run's branch is %q", head)
	}
}
