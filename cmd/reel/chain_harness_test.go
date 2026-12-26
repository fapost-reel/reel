package main

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/daemon"
	"github.com/fapost-reel/reel/adapters/forge/github"
	jig "github.com/fapost-reel/reel/adapters/tasks/jig"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// gitOut runs git with nothing of the person's configuration. It never refreshes an index, so
// that looking at a repository changes nothing in it.
func gitOut(t *testing.T, dir string, env []string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "core.hooksPath=/dev/null", "-c", "init.defaultBranch=main"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append([]string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_OPTIONAL_LOCKS=0"}, env...)
	out, err := cmd.Output()
	if err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			t.Errorf("git %v: %v: %s", args, err, exit.Stderr)
		} else {
			t.Errorf("git %v: %v", args, err)
		}
	}
	return string(out)
}

func put(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Error(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Error(err)
	}
}

// repository is a person's checkout, pushed to an origin whose address reads as GitHub's. bare is
// where a push of the test really goes.
type repository struct {
	path, bare, base string
}

func newRepository(t *testing.T) repository {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := repository{path: filepath.Join(root, "app"), bare: filepath.Join(root, "origin.git")}
	gitOut(t, root, nil, "init", "-q", "--bare", r.bare)
	gitOut(t, root, nil, "init", "-q", r.path)
	put(t, filepath.Join(r.path, ".gitignore"), ".ai/workspace\n.ai/runtime\n*.pid\n")
	put(t, filepath.Join(r.path, "code.txt"), "before\n")
	for _, name := range []string{"GLOSSARY.md", "ARCHITECTURE.md", "RULES.md"} {
		put(t, filepath.Join(r.path, ".ai", "knowledge", name), "# "+name+"\n")
	}
	gitOut(t, r.path, nil, "add", "-A")
	gitOut(t, r.path, []string{"GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@example.invalid", "GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@example.invalid"},
		"commit", "-qm", "first")
	gitOut(t, r.path, nil, "config", "user.name", "Ada Person")
	gitOut(t, r.path, nil, "config", "user.email", "ada@example.invalid")
	gitOut(t, r.path, nil, "remote", "add", "origin", r.bare)
	gitOut(t, r.path, nil, "push", "-q", "origin", "main")
	gitOut(t, r.path, nil, "remote", "set-url", "origin", "https://github.com/owner/name.git")
	r.base = strings.TrimSpace(gitOut(t, r.path, nil, "rev-parse", "HEAD"))
	return r
}

// checked names a profile that Reel runs: what Reel did not check itself is not merged unasked.
func (r *repository) checked(t *testing.T) {
	t.Helper()
	put(t, filepath.Join(r.path, ".ai", "config.yaml"), "profiles: [go]\n")
	gitOut(t, r.path, nil, "add", "-A")
	gitOut(t, r.path, nil, "commit", "-qm", "profiles")
	gitOut(t, r.path, nil, "push", "-q", r.bare, "main")
	gitOut(t, r.path, nil, "update-ref", "refs/remotes/origin/main", "HEAD")
	r.base = strings.TrimSpace(gitOut(t, r.path, nil, "rev-parse", "HEAD"))
}

// gitFiles is every file of the checkout's .git with its mode and content.
func (r repository) gitFiles(t *testing.T) map[string]string {
	t.Helper()
	all := map[string]string{}
	root := filepath.Join(r.path, ".git")
	if err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		content, err := os.ReadFile(path)
		name, _ := filepath.Rel(root, path)
		all[name] = info.Mode().String() + string(content)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return all
}

// fakeForge pushes to a local bare repository and keeps pull requests in memory.
type fakeForge struct {
	address string

	mu     sync.Mutex
	opened []forge.NewPullRequest
	// calls counts what was asked of the forge, the reading of an address aside.
	calls int
	// pending is how many looks find the checks still running; merged are the commits merged.
	pending int
	merged  []string
	// byHand has a person merge a pull request on the forge as soon as it is opened.
	byHand bool
	// unchecked says that no check runs in the repository.
	unchecked bool
	// mergedAt is when a commit was merged.
	mergedAt time.Time
}

func (f *fakeForge) called() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
}

func (f *fakeForge) Parse(ctx context.Context, remote string) (forge.Repository, bool, error) {
	return (&github.Forge{}).Parse(ctx, remote)
}
func (f *fakeForge) Words(r forge.Repository) forge.Words { return (&github.Forge{}).Words(r) }
func (f *fakeForge) Owns(r forge.Repository, address string) bool {
	return (&github.Forge{}).Owns(r, address)
}
func (f *fakeForge) Defuse(_ forge.Repository, text string) string { return text }
func (f *fakeForge) Accounts(context.Context, forge.Repository) ([]string, error) {
	f.called()
	return []string{"ada"}, nil
}
func (f *fakeForge) Check(context.Context, forge.Repository, string) (string, error) {
	f.called()
	return "main", nil
}
func (f *fakeForge) Remote(forge.Repository, string) (string, []string) {
	f.called()
	return f.address, nil
}

func (f *fakeForge) All(context.Context, forge.Repository, string, string) ([]forge.PullRequest, error) {
	return nil, nil
}

func (f *fakeForge) Find(context.Context, forge.Repository, string, string) (forge.PullRequest, bool, error) {
	f.called()
	return forge.PullRequest{}, false, nil
}

func (f *fakeForge) Open(ctx context.Context, _ forge.Repository, _ string, p forge.NewPullRequest) (forge.PullRequest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.opened = append(f.opened, p)
	if f.byHand {
		head, err := exec.CommandContext(ctx, "git", "--git-dir="+f.address, "rev-parse", "refs/heads/"+p.Head).Output()
		if err != nil {
			return forge.PullRequest{}, err
		}
		f.merged, f.mergedAt = append(f.merged, strings.TrimSpace(string(head))), time.Now()
	}
	return forge.PullRequest{URL: "https://github.com/owner/name/pull/" + strconv.Itoa(len(f.opened)), Number: len(f.opened)}, nil
}

// State shows the pull request's branch as the bare repository holds it.
func (f *fakeForge) State(ctx context.Context, _ forge.Repository, _ string, number int) (forge.State, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	head, err := exec.CommandContext(ctx, "git", "--git-dir="+f.address, "rev-parse", "refs/heads/"+f.opened[number-1].Head).Output()
	s := forge.State{Head: strings.TrimSpace(string(head)), Passed: 1}
	s.Merged = slices.Contains(f.merged, s.Head)
	if f.unchecked {
		s.Passed = 0
	}
	if f.pending > 0 {
		f.pending--
		s.Passed, s.Pending = 0, 1
	}
	return s, err
}

// Ending is merged once the head of the branch was, and holds what that head has in it.
func (f *fakeForge) Ending(ctx context.Context, _ forge.Repository, _ string, number int, commit string) (forge.Ending, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	head, err := exec.CommandContext(ctx, "git", "--git-dir="+f.address, "rev-parse", "refs/heads/"+f.opened[number-1].Head).Output()
	if err != nil {
		return forge.Ending{}, err
	}
	at := strings.TrimSpace(string(head))
	if !slices.Contains(f.merged, at) {
		return forge.Ending{Open: true}, nil
	}
	holds := exec.CommandContext(ctx, "git", "--git-dir="+f.address, "merge-base", "--is-ancestor", commit, at).Run() == nil
	return forge.Ending{Merged: true, Base: "main", At: f.mergedAt, Holds: holds}, nil
}

// Merge refuses a commit with no check as GitHub's adapter does; MergeUnchecked takes it.
func (f *fakeForge) Merge(ctx context.Context, r forge.Repository, account string, number int, commit string) error {
	f.mu.Lock()
	unchecked := f.unchecked
	f.mu.Unlock()
	if unchecked {
		return fmt.Errorf("%w: no check ran", forge.ErrRefused)
	}
	return f.MergeUnchecked(ctx, r, account, number, commit)
}

func (f *fakeForge) MergeUnchecked(_ context.Context, _ forge.Repository, _ string, _ int, commit string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.merged, f.mergedAt = append(f.merged, commit), time.Now()
	return nil
}

func (f *fakeForge) merges() ([]string, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.merged), f.calls
}

func (f *fakeForge) pulls() []forge.NewPullRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.opened)
}

// machines gives the daemon on the data directory at data the test's machine.
func machines(t *testing.T, data string, make func(data string) *machine) {
	t.Helper()
	testMachines.Store(data, make)
	t.Cleanup(func() { testMachines.Delete(data) })
}

// visitor is a person's browser on the page of a serving daemon.
type visitor struct {
	t      *testing.T
	client *http.Client
	origin string
}

func visit(t *testing.T, data string) *visitor {
	t.Helper()
	link, err := daemon.Connect(data).Open(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	client, origin := enter(t, link)
	return &visitor{t, client, origin}
}

var (
	pageData  = regexp.MustCompile(`(?s)<script[^>]*data-page="app"[^>]*>(.*?)</script>`)
	pageToken = regexp.MustCompile(`<meta name="csrf-token" content="([^"]*)">`)
)

type shown struct {
	// url is the path the browser ends at.
	url, token string
	Props      map[string]json.RawMessage `json:"props"`
}

func (v *visitor) read(res *http.Response, err error) (out shown) {
	v.t.Helper()
	if err != nil {
		v.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		v.t.Fatal(err)
	}
	data, token := pageData.FindSubmatch(raw), pageToken.FindSubmatch(raw)
	if res.StatusCode != http.StatusOK || data == nil || token == nil {
		v.t.Fatalf("%s answers %d: %.300s", res.Request.URL.Path, res.StatusCode, raw)
	}
	if err := json.Unmarshal(data[1], &out); err != nil {
		v.t.Fatal(err)
	}
	out.url, out.token = res.Request.URL.Path, html.UnescapeString(string(token[1]))
	return out
}

func (v *visitor) get(path string) shown {
	v.t.Helper()
	return v.read(v.client.Get(v.origin + path))
}

// post sends what a button of the page at from would, and fails the test on a refusal.
func (v *visitor) post(from, path string, body any) shown {
	v.t.Helper()
	page, refused := v.submit(from, path, body)
	if len(refused) > 0 {
		v.t.Fatalf("%s is refused: %v", path, refused)
	}
	return page
}

// submit is post for an answer that may be a refusal.
func (v *visitor) submit(from, path string, body any) (shown, map[string]string) {
	v.t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		v.t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, v.origin+path, strings.NewReader(string(b)))
	if err != nil {
		v.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", v.origin)
	req.Header.Set("Referer", v.origin+from)
	req.Header.Set("X-CSRF-TOKEN", v.get(from).token)
	page := v.read(v.client.Do(req))
	var refused map[string]string
	_ = json.Unmarshal(page.Props["errors"], &refused)
	return page, refused
}

type shownRun struct {
	ID, Status, Need string
	// Asked is the merge the person is asked about.
	Asked *struct{ Commit, URL string }
	Merge *struct {
		Merged bool
		Reason string
	}
	Stages []struct {
		Name  string
		Nodes []struct {
			Attempts []struct{ ID, Status string }
		}
	}
}

func (s shown) run(t *testing.T) (r shownRun) {
	t.Helper()
	if err := json.Unmarshal(s.Props["run"], &r); err != nil {
		t.Fatal(err)
	}
	return r
}

// attempts are those of the run, in the order of the route.
func (r shownRun) attempts() (ids []string) {
	for _, s := range r.Stages {
		for _, n := range s.Nodes {
			for _, a := range n.Attempts {
				ids = append(ids, a.ID)
			}
		}
	}
	return ids
}

// until reads the page until ok says so.
func (v *visitor) until(path, what string, ok func(shownRun) bool) (shown, shownRun) {
	v.t.Helper()
	for deadline := time.Now().Add(60 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		page := v.get(path)
		run := page.run(v.t)
		if ok(run) {
			return page, run
		}
		if time.Now().After(deadline) {
			v.t.Fatalf("the run is never %s: %+v, journal %s", what, run, page.Props["journal"])
		}
	}
}

// addProject adds the repository on the page, files a task as jig does and returns the project's
// address.
func addProject(t *testing.T, v *visitor, repo repository, task string) string {
	t.Helper()
	return addTask(t, v, repo, task, "Change the word", "The word is another.")
}

func addTask(t *testing.T, v *visitor, repo repository, task, title, goal string) string {
	t.Helper()
	// Adding leads to the project's settings; the tests act on the project's own address.
	at, onSettings := strings.CutSuffix(v.post("/", "/projects", map[string]string{"path": repo.path}).url, "/settings")
	if !strings.HasPrefix(at, "/projects/") || !onSettings {
		t.Fatalf("the project leads to %s", at)
	}
	if err := (jig.Tasks{Now: time.Now}).Create(repo.path, nodes.NewTask{
		ID: task, Title: title, Goal: goal, Class: process.T1,
	}); err != nil {
		t.Fatal(err)
	}
	return at
}

// shownFirst is what a run that waits to be seen says it would send.
type shownFirst struct {
	Error, Title, Body, Branch, Base, Digest, Repository, Account string
	Files                                                         []string
}

// preview reads what the run of the address would send.
func (v *visitor) preview(runAt string) (out shownFirst) {
	v.t.Helper()
	res, err := v.client.Get(v.origin + runAt + "/preview")
	if err != nil {
		v.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil || out.Error != "" {
		v.t.Fatalf("%v %q", err, out.Error)
	}
	return out
}

// send is the person's yes to what was shown to them.
func (v *visitor) send(runAt, digest string) {
	v.t.Helper()
	page := v.get(runAt)
	run := page.run(v.t)
	var waiting struct {
		Node string
		Stop int64
	}
	if err := json.Unmarshal(page.Props["waiting"], &waiting); err != nil {
		v.t.Fatal(err)
	}
	v.post(runAt, "/projects/"+strings.Split(runAt, "/")[2]+"/runs/"+run.ID+"/send", map[string]any{"node": waiting.Node, "stop": waiting.Stop, "digest": digest})
}

// seeAndSend waits for the run to ask before it sends, and says yes to what it shows.
func (v *visitor) seeAndSend(runAt string) {
	v.t.Helper()
	v.until(runAt, "waiting to send", func(r shownRun) bool {
		if r.Status == "failed" || r.Status == "cancelled" || r.Status == "completed" || r.Status == "waiting" && r.Need != "send" {
			v.t.Fatalf("the run is %s %s: %s", r.Status, r.Need, v.get(runAt).Props["journal"])
		}
		return r.Status == "waiting"
	})
	v.send(runAt, v.preview(runAt).Digest)
}
