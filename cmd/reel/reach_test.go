package main

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/executors"
)

// chain is a task on the page of a project whose level was chosen, with the fake agent and forge.
type chain struct {
	repo      repository
	forge     *fakeForge
	v         *visitor
	at, runAt string
	before    map[string]string
}

func chainAt(t *testing.T, level string, repo repository, pending int) *chain {
	t.Helper()
	data := sandbox(t)
	forge := &fakeForge{address: repo.bare, pending: pending}
	agent := newAgent(t, repo)
	machines(t, func(string) *machine {
		return &machine{
			runtimes: map[string]executors.Runtime{"claude-code": agent}, sandbox: openSandbox{}, trees: plainTrees{t}, forge: forge,
			poll: 20 * time.Millisecond, mergePoll: 20 * time.Millisecond,
		}
	})
	start(t, data, "--no-open")
	v := visit(t, data)
	at := addProject(t, v, repo, "change-word")
	v.post(at, at+"/reach", map[string]any{"level": level, "confirmed": true})
	c := &chain{repo: repo, forge: forge, v: v, at: at, before: repo.gitFiles(t)}
	c.runAt = v.post(at, at+"/runs", map[string]string{"task": "change-word"}).url
	return c
}

func (c *chain) until(t *testing.T, what string, ok func(shownRun) bool) shownRun {
	t.Helper()
	_, run := c.v.until(c.runAt, what, func(r shownRun) bool {
		if r.Status == "failed" || r.Status == "cancelled" || r.Status == "waiting" && r.Need != "send" {
			t.Fatalf("the run is %s %s: %s", r.Status, r.Need, c.v.get(c.runAt).Props["journal"])
		}
		return ok(r)
	})
	return run
}

type sentPull struct {
	URL, Branch, Commit string
	Local               bool
}

func (c *chain) sent(t *testing.T) sentPull {
	t.Helper()
	c.until(t, "completed", func(r shownRun) bool { return r.Status == "completed" })
	var node struct{ Output struct{ Pull sentPull } }
	if err := json.Unmarshal(c.v.get(c.runAt).Props["node"], &node); err != nil {
		t.Fatal(err)
	}
	return node.Output.Pull
}

// restored waits until only the person's own file is left in the checkout.
func (c *chain) restored(t *testing.T) {
	t.Helper()
	for deadline := time.Now().Add(30 * time.Second); gitOut(t, c.repo.path, nil, "status", "--porcelain", "--untracked-files=all") != "?? notes.txt\n"; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the checkout stays changed: %s", gitOut(t, c.repo.path, nil, "status", "--porcelain"))
		}
	}
}

// A commit needs no forge and no origin: the checkout's .git gets a branch of its own and nothing
// else is touched.
func TestTheChainAsFarAsACommit(t *testing.T) {
	for name, remote := range map[string][]string{
		"no origin":           {"remote", "remove", "origin"},
		"an origin not on it": {"remote", "set-url", "origin", "https://example.invalid/owner/name.git"},
	} {
		t.Run(name, func(t *testing.T) {
			repo := newRepository(t)
			gitOut(t, repo.path, nil, remote...)
			c := chainAt(t, "commit", repo, 0)
			pull := c.sent(t)
			if !pull.Local || pull.URL != "" || !strings.HasPrefix(pull.Branch, "reel/change-word-") {
				t.Fatalf("%+v", pull)
			}
			c.restored(t)
			if _, calls := c.forge.merges(); calls != 0 {
				t.Errorf("the forge was asked %d times", calls)
			}
			if got := strings.TrimSpace(gitOut(t, repo.path, nil, "rev-parse", "refs/heads/"+pull.Branch)); got != pull.Commit {
				t.Errorf("the branch holds %s", got)
			}
			if got := gitOut(t, repo.path, nil, "show", pull.Commit+":code.txt"); got != "after\n" {
				t.Errorf("the commit holds %q", got)
			}
			after := repo.gitFiles(t)
			for name, content := range c.before {
				if after[name] != content {
					t.Errorf(".git/%s changed", name)
				}
			}
			for name := range after {
				if _, was := c.before[name]; !was && !strings.HasPrefix(name, "objects/") &&
					name != "refs/heads/"+pull.Branch && name != "logs/refs/heads/"+pull.Branch {
					t.Errorf(".git/%s is new", name)
				}
			}
		})
	}
}

func TestTheChainAsFarAsABranch(t *testing.T) {
	repo := newRepository(t)
	c := chainAt(t, "branch", repo, 0)
	pull := c.sent(t)
	if pull.Local || pull.URL != "" || len(c.forge.pulls()) != 0 {
		t.Fatalf("%+v, opened %+v", pull, c.forge.pulls())
	}
	if got := strings.TrimSpace(gitOut(t, repo.bare, nil, "rev-parse", "refs/heads/"+pull.Branch)); got != pull.Commit {
		t.Errorf("the branch holds %s", got)
	}
	c.restored(t)
}

// What is shown before the yes is what is opened after it.
func TestTheChainShownFirst(t *testing.T) {
	repo := newRepository(t)
	c := chainAt(t, "ask", repo, 0)
	c.until(t, "waiting", func(r shownRun) bool { return r.Status == "waiting" })
	run := c.v.get(c.runAt).run(t)
	res, err := c.v.client.Get(c.v.origin + c.runAt + "/preview")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	var shown struct {
		Error, Title, Body, Branch, Base, Digest, Repository, Account string
		Files                                                         []string
	}
	if err := json.NewDecoder(res.Body).Decode(&shown); err != nil || shown.Error != "" {
		t.Fatalf("%v %q", err, shown.Error)
	}
	if len(c.forge.pulls()) != 0 || strings.TrimSpace(gitOut(t, repo.bare, nil, "branch", "--list", "reel/*")) != "" {
		t.Fatal("sent before the yes")
	}
	var waiting struct {
		Node string
		Stop int64
	}
	if err := json.Unmarshal(c.v.get(c.runAt).Props["waiting"], &waiting); err != nil {
		t.Fatal(err)
	}
	c.v.post(c.runAt, "/projects/"+strings.Split(c.runAt, "/")[2]+"/runs/"+run.ID+"/send", map[string]any{"node": waiting.Node, "stop": waiting.Stop, "digest": shown.Digest})
	pull := c.sent(t)
	opened := c.forge.pulls()
	if len(opened) != 1 || opened[0].Title != shown.Title || opened[0].Body != shown.Body || opened[0].Head != shown.Branch || opened[0].Base != shown.Base || pull.Branch != shown.Branch {
		t.Errorf("shown %+v, opened %+v", shown, opened)
	}
	files := strings.Fields(gitOut(t, repo.bare, nil, "diff", "--name-only", repo.base, pull.Commit))
	slices.Sort(shown.Files)
	if !slices.Equal(files, shown.Files) || shown.Repository != "github.com/owner/name" || shown.Account != "ada" {
		t.Errorf("shown %+v, sent %v", shown, files)
	}
}

// Merging waits for the checks, then merges the commit that was verified.
func TestTheChainToAMerge(t *testing.T) {
	repo := newRepository(t)
	c := chainAt(t, "merge", repo, 3)
	pull := c.sent(t)
	run := c.until(t, "merged", func(r shownRun) bool { return r.Merge != nil })
	merged, _ := c.forge.merges()
	if !run.Merge.Merged || !slices.Equal(merged, []string{pull.Commit}) {
		t.Errorf("%+v, merged %v of %s", run.Merge, merged, pull.Commit)
	}
}
