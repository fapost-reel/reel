package main

import (
	"context"
	"encoding/json"
	"errors"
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

	"github.com/coder/websocket"

	"github.com/fapost-reel/reel/adapters/delivery/daemon"
	"github.com/fapost-reel/reel/adapters/forge/github"
	jig "github.com/fapost-reel/reel/adapters/tasks/jig"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/internal/prepared"
)

// gitOut runs git with nothing of the person's configuration. It never refreshes an index, so
// that looking at a repository changes nothing in it.
func gitOut(t *testing.T, dir string, env []string, args ...string) string {
	t.Helper()
	out, err := tryGit(dir, env, args...)
	if err != nil {
		t.Errorf("git %v: %v", args, err)
	}
	return out
}

func tryGit(dir string, env []string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-c", "core.hooksPath=/dev/null", "-c", "init.defaultBranch=main"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append([]string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_OPTIONAL_LOCKS=0"}, env...)
	out, err := cmd.Output()
	if exit, ok := err.(*exec.ExitError); ok {
		err = fmt.Errorf("%w: %s", err, exit.Stderr)
	}
	return string(out), err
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

// preparedDir is where what the tests of this package build once is kept; TestMain sets it.
var preparedDir string

// builtRepository is the checkout and the origin, built once: each test gets copies of its own.
var builtRepository = sync.OnceValues(func() (built repository, err error) {
	root, err := os.MkdirTemp(preparedDir, "repository")
	if err == nil {
		root, err = filepath.EvalSymlinks(root)
	}
	if err != nil {
		return built, err
	}
	built = repository{path: filepath.Join(root, "app"), bare: filepath.Join(root, "origin.git")}
	run := func(dir string, env []string, args ...string) (out string) {
		if err == nil {
			if out, err = tryGit(dir, env, args...); err != nil {
				err = fmt.Errorf("git %v: %w", args, err)
			}
		}
		return out
	}
	put := func(name, content string) {
		path := filepath.Join(built.path, name)
		if err == nil {
			err = errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, []byte(content), 0o644))
		}
	}
	run(root, nil, "init", "-q", "--template=", "--bare", built.bare)
	run(root, nil, "init", "-q", "--template=", built.path)
	if err == nil {
		err = errors.Join(prepared.Quiet(built.bare), prepared.Quiet(filepath.Join(built.path, ".git")))
	}
	put(".gitignore", ".ai/workspace\n.ai/runtime\n*.pid\n")
	put("code.txt", "before\n")
	for _, name := range []string{"GLOSSARY.md", "ARCHITECTURE.md", "RULES.md"} {
		put(filepath.Join(".ai", "knowledge", name), "# "+name+"\n")
	}
	run(built.path, nil, "add", "-A")
	run(built.path, []string{"GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@example.invalid", "GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@example.invalid"},
		"commit", "-qm", "first")
	run(built.path, nil, "config", "user.name", "Ada Person")
	run(built.path, nil, "config", "user.email", "ada@example.invalid")
	run(built.path, nil, "remote", "add", "origin", built.bare)
	run(built.path, nil, "push", "-q", "origin", "main")
	run(built.path, nil, "remote", "set-url", "origin", "https://github.com/owner/name.git")
	built.base = strings.TrimSpace(run(built.path, nil, "rev-parse", "HEAD"))
	return built, err
})

func newRepository(t *testing.T) repository {
	t.Helper()
	built, err := builtRepository()
	if err != nil {
		t.Fatal(err)
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := repository{path: filepath.Join(root, "app"), bare: filepath.Join(root, "origin.git"), base: built.base}
	err = errors.Join(prepared.Copy(built.path, r.path), prepared.Copy(built.bare, r.bare))
	if err == nil {
		err = prepared.Refresh(r.path)
	}
	if err != nil {
		t.Fatal(err)
	}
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
func (f *fakeForge) State(ctx context.Context, _ forge.Repository, _ string, number int, _ []string) (forge.State, error) {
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

// Reviews has none, and ends as Ending says.
func (f *fakeForge) Reviews(ctx context.Context, r forge.Repository, account string, number int) (forge.Reviews, error) {
	end, err := f.Ending(ctx, r, account, number, "HEAD")
	if err != nil {
		return forge.Reviews{}, err
	}
	out := forge.Reviews{Author: "author"}
	if !end.Open {
		out.Ended = f.mergedAt
	}
	return out, nil
}

// Asked is nobody.
func (f *fakeForge) Asked(context.Context, forge.Repository, string, []int) ([]forge.Asked, error) {
	f.called()
	return nil, nil
}

func (f *fakeForge) Number(r forge.Repository, address string) (int, bool) {
	return (&github.Forge{}).Number(r, address)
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

func (f *fakeForge) ChecksRun(context.Context, forge.Repository, string, string) (forge.ChecksRun, error) {
	f.called()
	return forge.ChecksRun{Seen: true, Looked: 1}, nil
}

func (f *fakeForge) Signed(context.Context, forge.Repository, string, string) (bool, error) {
	f.called()
	return false, nil
}

// Merge refuses a commit with no check as GitHub's adapter does; MergeUnchecked takes it.
func (f *fakeForge) CheckNames(context.Context, forge.Repository, string, string) ([]string, error) {
	return nil, nil
}

func (f *fakeForge) Merge(ctx context.Context, r forge.Repository, account string, number int, commit string, _ []string) error {
	f.mu.Lock()
	unchecked := f.unchecked
	f.mu.Unlock()
	if unchecked {
		return fmt.Errorf("%w: no check ran", forge.ErrRefused)
	}
	return f.MergeUnchecked(ctx, r, account, number, commit)
}

func (f *fakeForge) Touching(context.Context, forge.Repository, string, string) ([]forge.PullRequest, error) {
	return nil, errors.New("no connection is taken back in this test")
}

func (f *fakeForge) Close(context.Context, forge.Repository, string, int, string) error {
	return errors.New("no connection is taken back in this test")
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
	// whole is the last whole load of each path, which a refresh of it names.
	whole sync.Map
}

func visit(t *testing.T, data string) *visitor {
	t.Helper()
	link, err := daemon.Connect(data).Open(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	client, origin := enter(t, link)
	return &visitor{t: t, client: client, origin: origin}
}

var (
	pageData  = regexp.MustCompile(`(?s)<script[^>]*data-page="app"[^>]*>(.*?)</script>`)
	pageToken = regexp.MustCompile(`<meta name="csrf-token" content="([^"]*)">`)
)

type shown struct {
	// url is the path the browser ends at.
	url, token string
	Component  string                     `json:"component"`
	Version    string                     `json:"version"`
	Props      map[string]json.RawMessage `json:"props"`
}

// request is what the page at from posts to path, with its token.
func (v *visitor) request(from, path, body string) *http.Request {
	v.t.Helper()
	req, err := http.NewRequest(http.MethodPost, v.origin+path, strings.NewReader(body))
	if err != nil {
		v.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", v.origin)
	req.Header.Set("X-CSRF-TOKEN", v.get(from).token)
	return req
}

// next is the next frame, "" once the socket is closed. binary is what the terminal showed.
func next(t *testing.T, conn *websocket.Conn) (frame string, binary bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), patience)
	defer cancel()
	kind, data, err := conn.Read(ctx)
	if ctx.Err() != nil {
		t.Fatal("no frame came")
	}
	if err != nil {
		return "", false
	}
	return string(data), kind == websocket.MessageBinary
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
	page := v.read(v.client.Get(v.origin + path))
	v.whole.Store(path, page)
	return page
}

// patience is how long a test waits for what the daemon or a program of it is to do. A busy Mac does
// not reach it, and a hang is told before go test gives up at ten minutes.
const patience = 3 * time.Minute

// refresh reads props of a page again as its live refresh does, which asks neither git nor the forge
// for the page's words. An answer that lacks one of them is no answer: a wait would look at nothing.
func (v *visitor) refresh(of shown, props ...string) (out shown, err error) {
	req, err := http.NewRequest(http.MethodGet, v.origin+of.url, nil)
	if err != nil {
		return out, err
	}
	req.Header.Set("X-Inertia", "true")
	req.Header.Set("X-Inertia-Version", of.Version)
	req.Header.Set("X-Inertia-Partial-Component", of.Component)
	req.Header.Set("X-Inertia-Partial-Data", strings.Join(props, ","))
	res, err := v.client.Do(req)
	if err != nil {
		return out, err
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(raw, &out); res.StatusCode != http.StatusOK || err != nil {
		return out, fmt.Errorf("a refresh of %s answers %d: %.300s", of.url, res.StatusCode, raw)
	}
	for _, name := range props {
		if _, ok := out.Props[name]; !ok {
			return out, fmt.Errorf("a refresh of %s holds no %s: %.300s", of.url, name, raw)
		}
	}
	out.url, out.token = of.url, of.token
	return out, nil
}

// look is what the page at path shows of props, for a wait that asks again and again: whole the first
// time, then as the page's refresh reads it.
func (v *visitor) look(path string, props ...string) shown {
	v.t.Helper()
	whole, ok := v.whole.Load(path)
	if !ok {
		return v.get(path)
	}
	out, err := v.refresh(whole.(shown), props...)
	if err != nil {
		v.t.Fatal(err)
	}
	return out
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

// add is a person's adding of a project and their yes to it.
func (v *visitor) add(path string) shown {
	v.t.Helper()
	page := v.post("/", "/projects", map[string]string{"path": path})
	id := strings.Split(strings.TrimSuffix(page.url, "/settings"), "/")
	v.trust(`{"project":"` + id[len(id)-1] + `","yes":true}`)
	return page
}

// trust is a person's answer on the page.
func (v *visitor) trust(body string) {
	v.t.Helper()
	res, err := v.client.Do(v.request("/", "/trust", body))
	must(v.t, err)
	defer func() { _ = res.Body.Close() }()
	said, err := io.ReadAll(res.Body)
	must(v.t, err)
	if res.StatusCode != http.StatusOK || !strings.HasPrefix(string(said), `{"error":"",`) {
		v.t.Fatalf("the answer was not taken: %d %s", res.StatusCode, said)
	}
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
	for deadline := time.Now().Add(patience); ; time.Sleep(50 * time.Millisecond) {
		run := v.look(path, "run").run(v.t)
		if ok(run) {
			// What the test reads next is of the whole page.
			page := v.get(path)
			if run = page.run(v.t); ok(run) {
				return page, run
			}
		}
		if time.Now().After(deadline) {
			v.t.Fatalf("the run is never %s: %+v, journal %s", what, run, v.get(path).Props["journal"])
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
	at, onSettings := strings.CutSuffix(v.add(repo.path).url, "/settings")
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
	Changes                                                       []struct{ Path string }
}

// files are the names of what would be sent.
func (s shownFirst) files() (out []string) {
	for _, c := range s.Changes {
		out = append(out, c.Path)
	}
	return out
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
