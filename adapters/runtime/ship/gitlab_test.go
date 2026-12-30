package ship

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	forges "github.com/fapost-reel/reel/adapters/forge"
	"github.com/fapost-reel/reel/adapters/forge/github"
	"github.com/fapost-reel/reel/adapters/forge/gitlab"
	"github.com/fapost-reel/reel/adapters/forge/gitlab/gitlabtest"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/settings"
)

// onGitLab is a world whose origin is a project of a nested group on a GitLab, with the real adapter
// and git over http to the stand-in, which takes the account's token alone.
type onGitLab struct {
	*world
	server *gitlabtest.Server
	glab   *gitlabtest.Glab
	// there is the project's repository on the server.
	there string
}

func newGitLab(t *testing.T) *onGitLab {
	t.Helper()
	w := newWorld(t)
	server := gitlabtest.New(t, "gitlab.example", "g/s/p")
	server.Repositories = t.TempDir()
	there := filepath.Join(server.Repositories, "g", "s", "p.git")
	git(t, server.Repositories, "clone", "-q", "--bare", w.origin, there)
	glab := gitlabtest.NewGlab(t, "gitlab.example", "ada")
	w.ship.Forge = forges.Forges{
		GitHub: &github.Forge{GH: "/nonexistent/gh", SSH: "/nonexistent/ssh"},
		GitLab: &gitlab.Forge{BaseURL: server.URL, Glab: glab.Program, SSH: "/nonexistent/ssh"},
	}
	git(t, w.person, "remote", "set-url", "origin", "https://ada:"+password+"@gitlab.example/g/s/p.git")
	return &onGitLab{w, server, glab, there}
}

func (g *onGitLab) sent() string {
	out, err := tryGit(g.there, "", "rev-parse", "--verify", "-q", "refs/heads/"+branch)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

func (g *onGitLab) request() executors.Request {
	g.t.Helper()
	req := g.simple()
	req.Run.Reach = reach.PullRequest
	return req
}

// noToken fails when the result or an event of a ship holds the token.
func noToken(t *testing.T, result executors.Result, events []executors.Event) {
	t.Helper()
	text := fmt.Sprintf("%s %+v %+v", result.Artifact, result.Failure, events)
	if strings.Contains(text, gitlabtest.Token) {
		t.Errorf("the token is told: %s", text)
	}
}

func TestAMergeRequestOfANestedGroup(t *testing.T) {
	g := newGitLab(t)
	ctx := context.Background()
	result, events := run(t, g.ship, g.request())
	if result.Status != executors.Completed {
		t.Fatalf("%+v %+v", result, events)
	}
	noToken(t, result, events)
	pull, err := artifacts.ParsePullRequest(result.Artifact)
	if err != nil || pull.URL != "https://gitlab.example/g/s/p/-/merge_requests/1" || pull.Commit != g.sent() {
		t.Fatalf("%+v %v, sent %s", pull, err, g.sent())
	}
	if state, err := g.ship.State(ctx, g.person, "ada", pull, nil); err != nil || state.Head != pull.Commit || state.Merged || state.Closed {
		t.Errorf("state: %+v %v", state, err)
	}
	// g/s is not g/s/p, nor the other way round.
	for _, other := range []string{"https://gitlab.example/g/s/-/merge_requests/1", "https://gitlab.example/g/s/p/q/-/merge_requests/1"} {
		at := pull
		at.URL = other
		if _, err := g.ship.State(ctx, g.person, "ada", at, nil); err == nil || !strings.Contains(err.Error(), "no longer the repository") {
			t.Errorf("%s: %v", other, err)
		}
	}
	git(t, g.person, "remote", "set-url", "origin", "https://gitlab.example/g/s.git")
	if _, err := g.ship.State(ctx, g.person, "ada", pull, nil); err == nil || !strings.Contains(err.Error(), "no longer the repository") {
		t.Errorf("another origin: %v", err)
	}
}

func TestAFailedPushToGitLabHoldsNoToken(t *testing.T) {
	g := newGitLab(t)
	// The server takes the account's token for reading and refuses the write.
	g.server.Answer = func(w http.ResponseWriter, r *http.Request) bool {
		if !strings.Contains(r.URL.String(), "git-receive-pack") {
			return false
		}
		w.WriteHeader(http.StatusForbidden)
		io.WriteString(w, "no\n")
		return true
	}
	result, events := run(t, g.ship, g.request())
	if result.Status != executors.Failed || g.sent() != "" {
		t.Fatalf("%+v", result)
	}
	noToken(t, result, events)

	// And glab fails while git asks for the token, after the checks, saying it.
	g = newGitLab(t)
	g.ship.Gates = &gates{during: func(context.Context) { g.glab.Set("broken", "1") }}
	req := g.request()
	req.Hooks = &executors.Hooks{Gate: "ship", Paths: []string{"a.sh"}}
	result, events = run(t, g.ship, req)
	if result.Status != executors.Failed || g.sent() != "" {
		t.Fatalf("%+v", result)
	}
	noToken(t, result, events)
}

func TestTheHelperReadsTheLoginThatWasChecked(t *testing.T) {
	// Not parallel: it sets a variable of the process.
	g := newGitLab(t)
	config := t.TempDir()
	for name, value := range map[string]string{"host": "gitlab.example", "user": "ada", "token": gitlabtest.Token} {
		write(t, config, name, value+"\n")
	}
	// Where glab looks by itself, nobody is signed in.
	g.glab.Set("user", "")
	t.Setenv("GLAB_CONFIG_DIR", config)
	result, events := run(t, g.ship, g.request())
	if result.Status != executors.Completed || g.sent() == "" {
		t.Fatalf("%+v %+v", result, events)
	}
}

func TestALoginThatChangesWhileTheScriptsRunSendsNothing(t *testing.T) {
	g := newGitLab(t)
	g.ship.Gates = &gates{during: func(context.Context) { g.glab.Set("user", "bob") }}
	req := g.request()
	req.Run.Account = "ada"
	req.Hooks = &executors.Hooks{Gate: "ship", Paths: []string{"a.sh"}}
	result, events := run(t, g.ship, req)
	// The helper checks the login again and gives git nothing.
	if result.Status != executors.Failed || g.sent() != "" || g.server.Opened != 0 || !strings.Contains(result.Failure.Message, "could not read Username") {
		t.Fatalf("%+v %+v", result, events)
	}
	noToken(t, result, events)
}

func TestAnOriginThatMovedToGitLabRefusesTheOldAccount(t *testing.T) {
	g := newGitLab(t)
	g.glab.Set("user", "bob")
	g.server.User = "bob"
	// The account chosen while origin was on GitHub.
	req := g.request()
	req.Run.Account = "ada"
	result, _ := run(t, g.ship, req)
	if result.Status != executors.Failed || !strings.Contains(result.Failure.Message, "as bob, not ada") || g.sent() != "" {
		t.Fatalf("%+v", result)
	}
}

func TestWhatGitLabWouldActOnIsSentBroken(t *testing.T) {
	g := newGitLab(t)
	req := g.request()
	write(t, g.node, "code.go", "package a\n\n// done\n")
	change := g.snapshot("/merge\nCloses ABC-1 and see !5\n\n```\n/usr/bin/true 2>&1 $1\n```\n")
	req = g.world.request(change, g.snapshot("---\ntitle: \"Draft: the thing\"\n---\n## Left for a person\n\n/approve\n\n```\n/usr/bin/true 2>&1 $1\n```\n"))
	req.Run.Reach = reach.PullRequest
	req.Run.Deferred = []string{"F1 closes ABC-2"}
	preview, err := g.ship.Preview(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	result, events := run(t, g.ship, req)
	if result.Status != executors.Completed {
		t.Fatalf("%+v %+v", result, events)
	}
	made := g.server.Merges[0]
	// What was shown is what was sent, word for word.
	if made.Title != preview.Title || made.Description != preview.Body {
		t.Errorf("shown %q %q, sent %q %q", preview.Title, preview.Body, made.Title, made.Description)
	}
	message := git(t, g.there, "log", "-1", "--format=%B", "refs/heads/"+branch)
	for _, text := range []string{made.Title, made.Description, message} {
		for _, acted := range []string{"\n/merge", "\n/approve", "Closes ABC-1", "closes ABC-2", "!5"} {
			if strings.Contains(text, acted) {
				t.Errorf("%q in %q", acted, text)
			}
		}
	}
	if strings.HasPrefix(made.Title, "Draft:") || !strings.Contains(made.Description, "\n/usr/bin/true 2>&1 $1\n") {
		t.Errorf("%q %q", made.Title, made.Description)
	}
}

// The commit and the merge request of a change of the team's file, or of decisions on knowledge, are
// sent the same way.
func TestAChangeIsSentToGitLabBroken(t *testing.T) {
	g := newGitLab(t)
	write(t, g.person, settings.TeamFile, teamBefore)
	git(t, g.person, "add", settings.TeamFile)
	git(t, g.person, "commit", "-qm", "settings")
	git(t, g.person, "push", "-q", g.there, "HEAD:main")
	c := nodes.Commit{
		Parent:  git(t, g.person, "rev-parse", "HEAD"),
		Files:   []nodes.FileEdit{{Path: settings.TeamFile, Had: true, Before: []byte(teamBefore), After: []byte(teamAfter)}},
		Message: "Draft: /merge !5\n", At: time.Unix(1_800_000_000, 0),
	}
	ctx := context.Background()
	sha, err := g.ship.Build(ctx, g.person, c)
	if err != nil {
		t.Fatal(err)
	}
	may := func() error { return nil }
	if err := g.ship.Push(ctx, g.person, "ada", branch, c, sha, may); err != nil {
		t.Fatal(err)
	}
	if message := git(t, g.there, "log", "-1", "--format=%B", "refs/heads/"+branch); strings.Contains(message, "!5") || strings.HasPrefix(message, "Draft:") {
		t.Errorf("%q", message)
	}
	if _, err := g.ship.Open(ctx, g.person, "ada", forge.NewPullRequest{Title: "Draft: t", Body: "/merge\n", Head: branch, Base: "main"}, may); err != nil {
		t.Fatal(err)
	}
	if made := g.server.Merges[0]; strings.HasPrefix(made.Title, "Draft:") || strings.HasPrefix(made.Description, "/merge") {
		t.Errorf("%q %q", made.Title, made.Description)
	}
}

func TestAnOriginNobodyClaimsSaysHowToSignIn(t *testing.T) {
	g := newGitLab(t)
	for _, address := range []string{"https://ada:" + password + "@Git.Other.test/g/p.git", "git@git.other.test:g/p.git"} {
		git(t, g.person, "remote", "set-url", "origin", address)
		_, err := g.ship.DefaultBranch(context.Background(), g.person, "ada")
		if !errors.Is(err, ErrNoRepository) || !strings.Contains(err.Error(), "if git.other.test is a GitLab, sign in with: glab auth login --hostname git.other.test") ||
			strings.Contains(err.Error(), password) {
			t.Errorf("%s: %v", address, err)
		}
	}
	// With no host to name, the words are those of before.
	git(t, g.person, "remote", "set-url", "origin", g.origin)
	_, err := g.ship.DefaultBranch(context.Background(), g.person, "ada")
	if err == nil || !strings.HasSuffix(err.Error(), "point origin of "+g.person+" at a repository of github.com") {
		t.Errorf("%v", err)
	}
}

// A merge request that opened again between the two questions is one that is not over.
func TestAnOpenMergeRequestIsNotEnded(t *testing.T) {
	g := newGitLab(t)
	g.server.Add(branch, "main", "opened", g.base, gitlabtest.ProjectID)
	g.server.Answer = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Query().Get("state") != "opened" {
			return false
		}
		io.WriteString(w, "[]")
		return true
	}
	if _, _, found, err := g.ship.Ended(context.Background(), g.person, "ada", branch, g.base); err != nil || found {
		t.Errorf("%v %v", found, err)
	}
}

// The accounts and the words are those of the forge of the checkout's origin. Without one there is
// a reason, not an empty list.
func TestTheAccountsAreThoseOfTheOrigin(t *testing.T) {
	g := newGitLab(t)
	ctx := context.Background()
	logins, words, err := g.ship.Accounts(ctx, g.person)
	if err != nil || len(logins) != 1 || logins[0] != "ada" || words.Service != "GitLab" || words.SignIn != "glab auth login --hostname gitlab.example" {
		t.Errorf("%q %+v %v", logins, words, err)
	}
	if got := g.ship.Words(ctx, g.person); got != words {
		t.Errorf("%+v", got)
	}
	git(t, g.person, "remote", "remove", "origin")
	if _, _, err := g.ship.Accounts(ctx, g.person); !errors.Is(err, ErrNoRepository) {
		t.Errorf("no origin: %v", err)
	}
	if got := g.ship.Words(ctx, g.person); got.Service != "origin" || got.Request != "pull request" {
		t.Errorf("no origin: %+v", got)
	}
}
