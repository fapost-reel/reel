package ship

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/fapost-reel/reel/adapters/forge/github"
	projectgit "github.com/fapost-reel/reel/adapters/project/git"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
)

// pushingTo is the adapter of GitHub whose git goes to a repository on this disk.
type pushingTo struct {
	*github.Forge
	address string
}

func (f pushingTo) Remote(forge.Repository, string) (string, []string) { return f.address, nil }

type said = map[string]any

// onGitHub is a GitHub over the origin of a world: its pull request is the branch, what git says of
// the branch and main is its state, and each commit has checks of its own. Main has to be in a
// branch before it is merged.
type onGitHub struct {
	*world
	mu sync.Mutex
	// conclusions of the check of a commit: "" one that runs, no entry none at all.
	checks map[string]string
	// head is the last the pull request was seen with: it stays when the branch is deleted.
	head   string
	merged []string
}

func (g *onGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	reply := func(v any) { json.NewEncoder(w).Encode(v) }
	if at := g.onOrigin(); at != "" {
		g.head = at
	}
	path := strings.TrimPrefix(r.URL.Path, "/repos/owner/name")
	switch {
	case r.Method == "GET" && path == "":
		reply(said{"default_branch": "main", "allow_merge_commit": true, "permissions": said{"push": true}})
	case r.Method == "GET" && path == "/pulls/1":
		state := "clean"
		if _, err := tryGit(g.origin, "", "merge-tree", "--write-tree", g.head, "main"); err != nil {
			state = "dirty"
		} else if _, err := tryGit(g.origin, "", "merge-base", "--is-ancestor", "main", g.head); err != nil {
			state = "behind"
		}
		reply(said{"number": 1, "state": "open", "mergeable_state": state, "head": said{"sha": g.head}, "base": said{"ref": "main"}})
	case r.Method == "GET" && strings.HasSuffix(path, "/check-runs"):
		runs := []said{}
		if word, ran := g.checks[strings.Split(path, "/")[2]]; ran {
			status := "completed"
			if word == "" {
				status = "in_progress"
			}
			runs = append(runs, said{"id": 1, "name": "test", "status": status, "conclusion": word, "check_suite": said{"id": 1}, "app": said{"id": 1}})
		}
		reply(said{"total_count": len(runs), "check_runs": runs})
	case r.Method == "GET" && path == "/actions/runs":
		reply(said{"total_count": 0, "workflow_runs": []said{}})
	case r.Method == "GET" && strings.HasSuffix(path, "/statuses"):
		reply([]said{})
	case r.Method == "PUT" && path == "/pulls/1/merge":
		var body struct {
			SHA string `json:"sha"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		g.merged = append(g.merged, body.SHA)
		reply(said{"merged": body.SHA == g.head})
	default:
		w.WriteHeader(404)
	}
}

// behind is a world whose pull request holds one commit of a run, with a green check, while the
// default branch has moved on by another commit.
type behindWorld struct {
	*onGitHub
	pull artifacts.PullRequestContent
}

// commit adds a file to a branch of origin, from the node's clone.
func (g *onGitHub) commit(onto, from, name, content string) string {
	g.t.Helper()
	git(g.t, g.node, "fetch", "-q", g.origin, from)
	git(g.t, g.node, "checkout", "-q", "--detach", "FETCH_HEAD")
	write(g.t, g.node, name, content)
	git(g.t, g.node, "add", "-A")
	git(g.t, g.node, "commit", "-qm", "change "+name)
	git(g.t, g.node, "push", "-q", g.origin, "HEAD:refs/heads/"+onto)
	return git(g.t, g.node, "rev-parse", "HEAD")
}

func newBehind(t *testing.T, mine, theirs [2]string) *behindWorld {
	t.Helper()
	g := &onGitHub{world: newWorld(t), checks: map[string]string{}}
	gh := filepath.Join(t.TempDir(), "gh")
	// No other test may fork meanwhile: its child would hold the file open for writing.
	syscall.ForkLock.RLock()
	err := os.WriteFile(gh, []byte("#!/bin/sh\necho token-of-ada\n"), 0o755)
	syscall.ForkLock.RUnlock()
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(g)
	t.Cleanup(server.Close)
	g.ship.Forge = pushingTo{&github.Forge{BaseURL: server.URL, GH: gh}, g.origin}
	g.ship.Copies = projectgit.Copies{Dir: filepath.Join(g.ship.Data, "bases")}
	commit := g.commit(branch, "main", mine[0], mine[1])
	g.checks[commit] = "success"
	if theirs[0] != "" {
		g.commit("main", "main", theirs[0], theirs[1])
	}
	return &behindWorld{g, artifacts.PullRequestContent{URL: "https://github.com/owner/name/pull/1", Number: 1, Branch: branch, Commit: commit}}
}

func plain(t *testing.T) *behindWorld {
	return newBehind(t, [2]string{"code.go", "package a\n\n// mine\n"}, [2]string{"theirs.txt", "theirs\n"})
}

func (b *behindWorld) mainTip() string { return git(b.t, b.origin, "rev-parse", "main") }

// recorded is what an update was asked to record, the refusal to give it, and what it does first.
type recorded struct {
	calls  []string
	commit string
	base   string
	held   bool
	refuse error
	then   func()
}

func (n *recorded) record(commit, base string, held bool) error {
	n.calls = append(n.calls, commit)
	n.commit, n.base, n.held = commit, base, held
	if n.then != nil {
		n.then()
	}
	return n.refuse
}

func (b *behindWorld) update(base string, n *recorded) error {
	return b.ship.Update(context.Background(), b.person, "ada", b.pull, "main", base, n.record)
}

func (b *behindWorld) state() forge.State {
	b.t.Helper()
	s, err := b.ship.State(context.Background(), b.person, "ada", b.pull, nil)
	if err != nil {
		b.t.Fatal(err)
	}
	return s
}

func TestABranchThatFellBehindIsMergedAfterItsNewChecks(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	b := plain(t)
	mainTip, before := b.mainTip(), dotGit(t, b.world)
	if s := b.state(); !s.Behind || s.Head != b.pull.Commit || s.Base != "main" || s.Passed != 1 {
		t.Fatalf("%+v", s)
	}
	if err := b.ship.Merge(ctx, b.person, "ada", b.pull, nil); err == nil || errors.Is(err, forge.ErrRefused) || len(b.merged) != 0 {
		t.Fatalf("merged behind: %v %v", err, b.merged)
	}
	n := &recorded{}
	if err := b.update("", n); err != nil {
		t.Fatal(err)
	}
	now := b.onOrigin()
	if len(n.calls) != 1 || n.commit != now || n.base != mainTip || n.held || now == b.pull.Commit {
		t.Fatalf("recorded %+v, the branch holds %s", n, now)
	}
	if got := git(t, b.origin, "log", "-1", "--format=%P|%an|%ce|%s", now); got != b.pull.Commit+" "+mainTip+"|Ada Person|ada@example.invalid|Merge main into "+branch {
		t.Errorf("%q", got)
	}
	if got := git(t, b.origin, "show", now+":theirs.txt") + git(t, b.origin, "show", now+":code.go"); got != "theirspackage a\n\n// mine" {
		t.Errorf("%q", got)
	}
	unchanged(t, b.world, before)

	// The green of the commit before says nothing of the new one.
	s := b.state()
	if s.Head != now || s.Behind || s.Passed != 0 || s.Pending != 0 {
		t.Fatalf("%+v", s)
	}
	b.pull.Commit = now
	if err := b.ship.Merge(ctx, b.person, "ada", b.pull, nil); !errors.Is(err, forge.ErrRefused) {
		t.Errorf("no check: %v", err)
	}
	b.checks[now] = ""
	if err := b.ship.Merge(ctx, b.person, "ada", b.pull, nil); err == nil || len(b.merged) != 0 {
		t.Errorf("running: %v %v", err, b.merged)
	}
	b.checks[now] = "failure"
	if err := b.ship.Merge(ctx, b.person, "ada", b.pull, nil); !errors.Is(err, forge.ErrRefused) || len(b.merged) != 0 {
		t.Errorf("failed: %v %v", err, b.merged)
	}
	b.checks[now] = "success"
	if err := b.ship.Merge(ctx, b.person, "ada", b.pull, nil); err != nil || !slices.Equal(b.merged, []string{now}) {
		t.Errorf("%v, merged %v, want %s", err, b.merged, now)
	}
}

func TestAConflictLeavesTheBranch(t *testing.T) {
	t.Parallel()
	b := newBehind(t, [2]string{"code.go", "package a\n\n// mine\n"}, [2]string{"code.go", "package a\n\n// theirs\n"})
	n := &recorded{}
	if err := b.update("", n); !errors.Is(err, forge.ErrConflict) || len(n.calls) != 0 || b.onOrigin() != b.pull.Commit {
		t.Errorf("%v, recorded %v, the branch holds %s", err, n.calls, b.onOrigin())
	}
}

func TestAnUpdateThatWasCutShortMakesOneCommit(t *testing.T) {
	t.Parallel()
	b := plain(t)
	// Stopped between the record and the push.
	first := &recorded{refuse: errors.New("the daemon stopped")}
	if err := b.update("", first); !errors.Is(err, first.refuse) || b.onOrigin() != b.pull.Commit || len(first.calls) != 1 {
		t.Fatalf("%v, the branch holds %s", err, b.onOrigin())
	}
	// Main moves on meanwhile: the recorded base is the one.
	b.commit("main", "main", "later.txt", "later\n")
	second := &recorded{}
	if err := b.update(first.base, second); err != nil || second.commit != first.commit || b.onOrigin() != first.commit {
		t.Fatalf("%v: %s then %s, the branch holds %s", err, first.commit, second.commit, b.onOrigin())
	}
	// The push arrived and its answer was lost: the same call finds its own.
	third := &recorded{}
	if err := b.update(first.base, third); err != nil || third.commit != first.commit || b.onOrigin() != first.commit {
		t.Errorf("%v: %s, the branch holds %s", err, third.commit, b.onOrigin())
	}
}

// Under another name the commit is another one, which whoever keeps the record refuses.
func TestAnotherIdentityDoesNotPushAnotherCommit(t *testing.T) {
	t.Parallel()
	b := plain(t)
	first := &recorded{refuse: errors.New("the daemon stopped")}
	_ = b.update("", first)
	git(t, b.person, "config", "user.name", "Somebody Else")
	second := &recorded{refuse: errors.New("another commit than recorded")}
	if err := b.update(first.base, second); !errors.Is(err, second.refuse) || second.commit == first.commit || b.onOrigin() != b.pull.Commit {
		t.Errorf("%v: %s then %s, the branch holds %s", err, first.commit, second.commit, b.onOrigin())
	}
}

func TestAnUpdateOverwritesNothing(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		spoil func(*behindWorld)
		into  string
	}{
		"a commit of somebody's": {spoil: func(b *behindWorld) { b.commit(branch, branch, "extra.txt", "x\n") }},
		"the branch is deleted":  {spoil: func(b *behindWorld) { git(b.t, b.origin, "update-ref", "-d", "refs/heads/"+branch) }},
		"another base branch":    {spoil: func(*behindWorld) {}, into: "release"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := plain(t)
			c.spoil(b)
			held, n := b.onOrigin(), &recorded{}
			into := c.into
			if into == "" {
				into = "main"
			}
			err := b.ship.Update(context.Background(), b.person, "ada", b.pull, into, "", n.record)
			if !errors.Is(err, forge.ErrRefused) || len(n.calls) != 0 || b.onOrigin() != held {
				t.Errorf("%v, recorded %v, the branch holds %q, held %q", err, n.calls, b.onOrigin(), held)
			}
		})
	}
	t.Run("a commit that comes right before the push", func(t *testing.T) {
		t.Parallel()
		b := plain(t)
		theirs := ""
		n := &recorded{then: func() { theirs = b.commit(branch, branch, "extra.txt", "x\n") }}
		if err := b.update("", n); err == nil || b.onOrigin() != theirs {
			t.Errorf("%v, the branch holds %s, theirs is %s", err, b.onOrigin(), theirs)
		}
	})
}

func TestABaseThatIsInTheBranchIsNotJoinedAgain(t *testing.T) {
	t.Parallel()
	b := newBehind(t, [2]string{"code.go", "package a\n\n// mine\n"}, [2]string{})
	n := &recorded{}
	err := b.update("", n)
	if err == nil || errors.Is(err, forge.ErrRefused) || errors.Is(err, forge.ErrConflict) || executors.FailureOf(err).Kind != executors.Network {
		t.Errorf("%v", err)
	}
	if len(n.calls) != 0 || b.onOrigin() != b.pull.Commit {
		t.Errorf("recorded %v, the branch holds %s", n.calls, b.onOrigin())
	}
}

// Whether the new commit raises the version is read from it, against the base it joins.
func TestAnUpdatedReleaseIsHeld(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		file, content string
		held          bool
	}{"a raise": {"VERSION", "1.1.0\n", true}, "no raise": {"other.txt", "x\n", false}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := newBehind(t, [2]string{"code.go", "package a\n\n// mine\n"}, [2]string{"VERSION", "1.0.0\n"})
			git(t, b.origin, "update-ref", "-d", "refs/heads/"+branch)
			b.pull.Commit = b.commit(branch, "main", c.file, c.content)
			b.commit("main", "main", "later.txt", "later\n")
			n := &recorded{}
			if err := b.update("", n); err != nil || n.held != c.held {
				t.Errorf("held %v: %v", n.held, err)
			}
		})
	}
}
