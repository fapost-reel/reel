package gitlab

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/forge/gitlab/gitlabtest"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
)

var _ forge.Forge = (*Forge)(nil)

var ctx = context.Background()

// every makes each call of the port that asks the server.
func every(f *Forge, account string) []error {
	_, check := f.Check(ctx, repo, account)
	_, _, find := f.Find(ctx, repo, account, "work")
	_, open := f.Open(ctx, repo, account, forge.NewPullRequest{Title: "t", Head: "work", Base: "main"})
	_, state := f.State(ctx, repo, account, 1, nil)
	merge := f.Merge(ctx, repo, account, 1, strings.Repeat("ab", 20), nil)
	unchecked := f.MergeUnchecked(ctx, repo, account, 1, strings.Repeat("ab", 20))
	return []error{check, find, open, state, merge, unchecked}
}

func TestTheTokenStaysInMemory(t *testing.T) {
	// Not parallel: it sets variables of the process.
	home := t.TempDir()
	t.Setenv("HOME", home)
	f, s, glab := client(t)
	// A server that quotes what it was sent.
	s.Answer = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/api/v4/user" {
			return false
		}
		w.WriteHeader(422)
		io.WriteString(w, `{"message":"bad `+r.Header.Get("Authorization")+` and glpat-abcdefghij0123456789"}`)
		return true
	}
	for _, err := range every(f, "ada") {
		if err == nil || strings.Contains(err.Error(), gitlabtest.Token) || strings.Contains(err.Error(), "glpat-abc") {
			t.Errorf("error: %v", err)
		}
	}
	// glab itself fails and says the token.
	glab.Set("user", "")
	for _, err := range every(f, "ada") {
		if err == nil || strings.Contains(err.Error(), gitlabtest.Token) {
			t.Errorf("error: %v", err)
		}
	}
	glab.Set("user", "ada")
	// The server did get it, or nothing here shows anything.
	if !slices.ContainsFunc(s.Requests, func(r gitlabtest.Request) bool { return r.Authorization == "Bearer "+gitlabtest.Token }) {
		t.Errorf("never sent: %+v", s.Requests)
	}

	address, settings := f.Remote(repo, "ada")
	all := address + strings.Join(settings, " ")
	if strings.Contains(all, gitlabtest.Token) || strings.Contains(glab.Seen(), gitlabtest.Token) {
		t.Errorf("the token is out: %s\n%s", all, glab.Seen())
	}
	filepath.WalkDir(home, func(path string, d fs.DirEntry, err error) error {
		if b, _ := os.ReadFile(path); strings.Contains(string(b), gitlabtest.Token) {
			t.Errorf("%s holds the token", path)
		}
		return nil
	})
}

// fill asks git for the credential of the address, in an environment that holds what a person's might.
func fill(t *testing.T, settings []string, address, dir string, env ...string) (string, error) {
	t.Helper()
	c := exec.Command("git", append(slices.Clone(settings), "credential", "fill")...)
	c.Env = append([]string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_TERMINAL_PROMPT=0"}, env...)
	c.Dir = dir
	c.Stdin = strings.NewReader("url=" + address + "\n\n")
	out, err := c.Output()
	return string(out), err
}

func TestNoTokenOfTheEnvironmentOrOfARepositoryIsTaken(t *testing.T) {
	// Not parallel: it sets variables of the process.
	others := []string{"GITLAB_TOKEN", "GITLAB_ACCESS_TOKEN", "OAUTH_TOKEN"}
	for _, name := range append(others, "GITLAB_HOST", "CI_JOB_TOKEN", "CI") {
		t.Setenv(name, "persons-own-token")
	}
	// A repository that brings a login of its own, which the adapter may not be started in.
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".git", "glab-cli"), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, ".git", "glab-cli", "config.yml"), []byte("x"), 0o600)
	t.Chdir(dir)
	f, s, glab := client(t)
	if _, err := f.Check(ctx, repo, "ada"); err != nil {
		t.Fatal(err)
	}
	for _, r := range s.Requests {
		if r.Authorization != "Bearer "+gitlabtest.Token {
			t.Errorf("sent %q", r.Authorization)
		}
	}
	if log := glab.Seen(); strings.Contains(log, "persons-own-token") || !strings.Contains(log, "cwd: /\n") ||
		!strings.Contains(log, "GLAB_CHECK_UPDATE=false") || !strings.Contains(log, "GLAB_SEND_TELEMETRY=false") {
		t.Errorf("glab saw:\n%s", log)
	}

	// The helper of git, started by git inside that repository with those variables.
	address, settings := f.Remote(repo, "ada")
	gitDir := t.TempDir()
	exec.Command("git", "init", "-q", gitDir).Run()
	os.MkdirAll(filepath.Join(gitDir, ".git", "glab-cli"), 0o755)
	os.WriteFile(filepath.Join(gitDir, ".git", "glab-cli", "config.yml"), []byte("x"), 0o600)
	env := []string{"GITLAB_TOKEN=persons-own-token", "OAUTH_TOKEN=persons-own-token", "GITLAB_ACCESS_TOKEN=persons-own-token"}
	out, err := fill(t, settings, address, gitDir, env...)
	if err != nil || !strings.Contains(out, "username=oauth2\n") || !strings.Contains(out, "password="+gitlabtest.Token+"\n") {
		t.Errorf("git was given %q %v", out, err)
	}
	// Another login than the chosen one is given nothing.
	glab.Set("user", "bob")
	if out, err := fill(t, settings, address, gitDir); err == nil || strings.Contains(out, gitlabtest.Token) {
		t.Errorf("another login: %q", out)
	}
}

func TestTheTokenGoesToItsOwnServerAlone(t *testing.T) {
	t.Parallel()
	var elsewhere atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { elsewhere.Add(1) }))
	t.Cleanup(other.Close)

	f, s, glab := client(t)
	s.Away = other.URL
	for _, err := range every(f, "ada") {
		if err == nil {
			t.Error("a redirect was followed")
		}
	}
	s.Away = ""
	if len(s.Requests) == 0 || s.Requests[0].Authorization != "Bearer "+gitlabtest.Token {
		t.Errorf("the server itself was not asked: %+v", s.Requests)
	}
	// Whatever glab has as its API's address is not asked for and not used.
	if strings.Contains(glab.Seen(), "api_host") || elsewhere.Load() != 0 {
		t.Errorf("asked elsewhere: %d\n%s", elsewhere.Load(), glab.Seen())
	}
	// Plain http is for this machine alone, and the refusal comes before a token is asked for.
	asked := glab.Seen()
	f.BaseURL = "http://gitlab.example"
	if _, err := f.Check(ctx, repo, "ada"); err == nil || glab.Seen() != asked {
		t.Errorf("http: %v", err)
	}
	f.BaseURL = s.URL
	// An address of a merge request on another host is not taken.
	for _, address := range []string{"https://evil.example/g/s/p/-/merge_requests/1", "http://gitlab.example/g/s/p/-/merge_requests/1",
		"https://u:p@gitlab.example/g/s/p/-/merge_requests/1"} {
		s.Lock()
		s.Merges = nil
		s.Add("work", "main", "opened", strings.Repeat("ab", 20), gitlabtest.ProjectID)
		s.Merges[0].WebURL = address
		s.Unlock()
		if pr, found, err := f.Find(ctx, repo, "ada", "work"); err == nil || found {
			t.Errorf("%s: %+v %v", address, pr, err)
		}
	}
}

// AC-03: a board has the token glab holds for its own server and for no other, and never a login through the browser.
// Whose it is the client of the board asks, so the server is asked nothing here.
func TestTheTokenOfABoardIsThatOfItsServer(t *testing.T) {
	t.Parallel()
	f, s, glab := client(t)
	glab.Set("host", host+":8443")
	for _, account := range []string{"ada", ""} {
		token, err := f.BoardToken(ctx, "https://"+host+":8443", account)
		if err != nil || string(token) != gitlabtest.Token {
			t.Errorf("%q: %q %v", account, token, err)
		}
	}
	for _, address := range []string{"https://" + host, "https://elsewhere.example:8443"} {
		for _, account := range []string{"ada", ""} {
			if token, err := f.BoardToken(ctx, address, account); !errors.Is(err, forge.ErrAccount) || token != nil || !strings.Contains(err.Error(), "glab auth login --hostname "+strings.TrimPrefix(address, "https://")) {
				t.Errorf("%s as %q: %q %v", address, account, token, err)
			}
		}
	}
	asked := glab.Seen()
	for _, address := range []string{"", "http://" + host + ":8443", "https://", "https://" + host + ":8443/gitlab", "https://a b", "https://" + host + ":8443\nusername=root"} {
		if token, err := f.BoardToken(ctx, address, "ada"); err == nil || token != nil {
			t.Errorf("%q: %q %v", address, token, err)
		}
	}
	for _, account := range []string{"-x", "a b", "a\nb"} {
		if token, err := f.BoardToken(ctx, "https://"+host+":8443", account); !errors.Is(err, forge.ErrAccount) || token != nil {
			t.Errorf("%q: %q %v", account, token, err)
		}
	}
	if glab.Seen() != asked {
		t.Error("glab was asked about what is no server or no login")
	}
	glab.Set("oauth", "true")
	for _, account := range []string{"ada", ""} {
		if token, err := f.BoardToken(ctx, "https://"+host+":8443", account); !errors.Is(err, forge.ErrAccount) || token != nil || !strings.Contains(err.Error(), "through the browser") {
			t.Errorf("a login through the browser: %q %v", token, err)
		}
	}
	if len(s.Requests) != 0 {
		t.Errorf("the server was asked: %+v", s.Requests)
	}
}

func TestABrowserLoginIsRefused(t *testing.T) {
	t.Parallel()
	f, s, glab := client(t)
	glab.Set("oauth", "true")
	for _, err := range every(f, "ada") {
		if !errors.Is(err, forge.ErrAccount) || !strings.Contains(err.Error(), "glab auth login --hostname "+host) {
			t.Errorf("%v", err)
		}
	}
	if len(s.Requests) != 0 || strings.Contains(glab.Seen(), "git-credential") {
		t.Errorf("%+v\n%s", s.Requests, glab.Seen())
	}
	address, settings := f.Remote(repo, "ada")
	dir := t.TempDir()
	if out, err := fill(t, settings, address, dir); err == nil {
		t.Errorf("the helper gave %q", out)
	}
}

func TestOnlyTheChosenAccountActs(t *testing.T) {
	t.Parallel()
	f, s, glab := client(t)
	s.User = "someone-else"
	for _, err := range every(f, "ada") {
		if !errors.Is(err, forge.ErrAccount) || !strings.Contains(err.Error(), "someone-else") {
			t.Errorf("%v", err)
		}
	}
	for _, r := range s.Requests {
		if r.Path != "/api/v4/user" {
			t.Errorf("asked %s", r.Path)
		}
	}
	s.User = "Ada"
	if _, err := f.Check(ctx, repo, "ada"); err != nil {
		t.Error("a login is the same in any case:", err)
	}
	s.Requests = nil
	glab.Set("user", "")
	if _, err := f.Check(ctx, repo, "ada"); !errors.Is(err, forge.ErrAccount) {
		t.Errorf("no login: %v", err)
	}
	for _, login := range []string{"", "-x", "a b", "a;rm -rf /", "$(id)", "a\nb"} {
		if _, err := f.Check(ctx, repo, login); !errors.Is(err, forge.ErrAccount) {
			t.Errorf("%q: %v", login, err)
		}
		_, settings := f.Remote(repo, login)
		if login != "" && strings.Contains(strings.Join(settings, " "), login) {
			t.Errorf("%q is in the settings", login)
		}
	}
	if len(s.Requests) != 0 {
		t.Errorf("%+v", s.Requests)
	}
}

func TestAccountsAreTheLoginOfTheHost(t *testing.T) {
	t.Parallel()
	f, _, glab := client(t)
	if got, err := f.Accounts(ctx, repo); err != nil || !slices.Equal(got, []string{"ada"}) {
		t.Errorf("%v %v", got, err)
	}
	glab.Set("user", "")
	if got, err := f.Accounts(ctx, repo); err != nil || len(got) != 0 {
		t.Errorf("%v %v", got, err)
	}
}

func TestParse(t *testing.T) {
	t.Parallel()
	f, _, _ := client(t)
	want := func(h, owner, name string) forge.Repository {
		return forge.Repository{Host: h, Owner: owner, Name: name, Kind: Kind}
	}
	for address, r := range map[string]forge.Repository{
		"https://gitlab.com/o/n":                  want("gitlab.com", "o", "n"),
		"https://user:hunter2@gitlab.com/o/n.git": want("gitlab.com", "o", "n"),
		"git@gitlab.com:group/sub/project.git":    want("gitlab.com", "group/sub", "project"),
		"ssh://git@altssh.gitlab.com:443/o/n.git": want("gitlab.com", "o", "n"),
		"ssh://git@gitlab.acme.test:2222/g/s/p":   want("gitlab.acme.test", "g/s", "p"),
		"https://GitLab.acme.test:8443/g/p":       want("gitlab.acme.test:8443", "g", "p"),
		"https://gitlab.example/g/s/p.git":        repo,
		"git@gitlab.example:g/s/p.git":            repo,
	} {
		if got, ok, err := f.Parse(ctx, address); !ok || err != nil || got != r {
			t.Errorf("%q: %+v %v %v", address, got, ok, err)
		}
	}
	for _, address := range []string{
		"", "/srv/git/p.git", "file:///g/p", "http://gitlab.com/g/p", "git://gitlab.com/g/p", "https://gitlab.com/p",
		"https://gitlab.com/g/../p", "https://gitlab.com/g/p?x=1", "ada@gitlab.com:g/p", "https://unknown.example/g/p",
		"https://evil.example/gitlab.com/g/p", "https://mygitlab.com.evil.example/g/p",
	} {
		if got, ok, err := f.Parse(ctx, address); ok || err != nil {
			t.Errorf("%q: %+v %v %v", address, got, ok, err)
		}
	}
	// With no glab, a server known by its name alone is another forge's.
	f.Glab = "/nonexistent/glab"
	if _, ok, err := f.Parse(ctx, "https://unknown.example/g/p"); ok || err != nil {
		t.Errorf("%v %v", ok, err)
	}
}

func TestAGlabThatDoesNotAnswerIsNoNo(t *testing.T) {
	t.Parallel()
	slow := filepath.Join(t.TempDir(), "glab")
	writeProgram(t, slow, "#!/bin/sh\nexec sleep 30\n")
	f := &Forge{Glab: slow, limit: 200 * time.Millisecond, SSH: "/nonexistent/ssh"}
	began := time.Now()
	_, ok, err := f.Parse(ctx, "https://code.acme.test/g/p")
	if ok || err == nil || executors.FailureOf(err).Kind != executors.Network {
		t.Errorf("%v %v", ok, err)
	}
	if time.Since(began) > 10*time.Second {
		t.Error("it waited")
	}
}

func TestAnSSHThatDoesNotAnswerIsNoNo(t *testing.T) {
	t.Parallel()
	f, _, _ := client(t)
	f.SSH, f.limit = filepath.Join(t.TempDir(), "ssh"), 2*time.Second
	writeProgram(t, f.SSH, "#!/bin/sh\nexec sleep 30\n")
	if _, ok, err := f.Parse(ctx, "git@work:g/p.git"); ok || err == nil || executors.FailureOf(err).Kind != executors.Network {
		t.Errorf("%v %v", ok, err)
	}
}

func TestCheck(t *testing.T) {
	t.Parallel()
	access := func(level int) map[string]any { return map[string]any{"access_level": level} }
	for name, c := range map[string]struct {
		set  map[string]any
		says string
	}{
		"may write":       {},
		"through a group": {set: map[string]any{"permissions": map[string]any{"project_access": access(10), "group_access": access(30)}}},
		"cannot be told":  {set: map[string]any{"permissions": map[string]any{"project_access": nil, "group_access": nil}}},
		// Access through a group the project is shared with is not shown beside a lower one.
		"less is shown": {set: map[string]any{"permissions": map[string]any{"project_access": nil, "group_access": access(10)}}},
		"archived":      {set: map[string]any{"archived": true}, says: "archived"},
		"no branch":     {set: map[string]any{"default_branch": nil}, says: "default branch"},
		"no requests":   {set: map[string]any{"merge_requests_access_level": "disabled"}, says: "merge requests"},
	} {
		t.Run(name, func(t *testing.T) {
			f, s, _ := client(t)
			for k, v := range c.set {
				s.Info[k] = v
			}
			base, err := f.Check(ctx, repo, "ada")
			if c.says == "" {
				if err != nil || base != "main" {
					t.Errorf("%q %v", base, err)
				}
			} else if !errors.Is(err, forge.ErrAccount) || !strings.Contains(err.Error(), c.says) {
				t.Errorf("%v", err)
			}
		})
	}
}

// Where a text was cut differs with the number of a request in it, so that has to show (external.SameWhy).
func TestALongRefusalShowsThatItWasCut(t *testing.T) {
	t.Parallel()
	for times, cut := range map[int]bool{40: true, 1: false} {
		f, s, _ := client(t)
		s.Answer = func(w http.ResponseWriter, r *http.Request) bool {
			if !strings.Contains(r.URL.Path, "/projects/") {
				return false
			}
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, `{"message":"Request 8F2A:01 came too soon. `+strings.Repeat("wait a while ", times)+`"}`)
			return true
		}
		if _, err := f.Check(ctx, repo, "ada"); err == nil || strings.HasSuffix(err.Error(), "…") != cut || len(err.Error()) > 400 {
			t.Errorf("%d: %v", times, err)
		}
	}
}

func TestStateTellsOnlyWhatIsOver(t *testing.T) {
	t.Parallel()
	f, s, _ := client(t)
	sha := strings.Repeat("cd", 20)
	s.Add("a", "main", "merged", sha, gitlabtest.ProjectID)
	s.Add("b", "main", "closed", sha, gitlabtest.ProjectID)
	s.Add("c", "main", "opened", sha, gitlabtest.ProjectID)
	s.Add("d", "main", "locked", sha, gitlabtest.ProjectID)
	s.Add("e", "main", "someday", sha, gitlabtest.ProjectID)
	if got, err := f.State(ctx, repo, "ada", 1, nil); err != nil || !got.Merged || got.Closed || got.Head != sha {
		t.Errorf("merged: %+v %v", got, err)
	}
	if got, err := f.State(ctx, repo, "ada", 2, nil); err != nil || got.Merged || !got.Closed || got.Head != sha {
		t.Errorf("closed: %+v %v", got, err)
	}
	for _, n := range []int{4, 5} {
		got, err := f.State(ctx, repo, "ada", n, nil)
		if err == nil || errors.Is(err, forge.ErrRefused) || got.Closed || executors.FailureOf(err).Kind != executors.Network {
			t.Errorf("%d: %+v %v", n, got, err)
		}
	}
}

func TestListsAreReadToTheEnd(t *testing.T) {
	t.Parallel()
	f, s, _ := client(t)
	for range 101 {
		s.Add("work", "main", "closed", strings.Repeat("ab", 20), gitlabtest.ProjectID)
	}
	if got, err := f.All(ctx, repo, "ada", "work"); err != nil || len(got) != 101 {
		t.Errorf("%d %v", len(got), err)
	}
	for range 1000 {
		s.Add("work", "main", "closed", strings.Repeat("ab", 20), gitlabtest.ProjectID)
	}
	if _, err := f.All(ctx, repo, "ada", "work"); err == nil {
		t.Error("a list that does not end is taken for whole")
	}
}

// writeProgram writes a script while no other test forks, as gitlabtest does.
func writeProgram(t *testing.T, path, script string) {
	t.Helper()
	syscall.ForkLock.RLock()
	err := os.WriteFile(path, []byte(script), 0o755)
	syscall.ForkLock.RUnlock()
	if err != nil {
		t.Fatal(err)
	}
}
