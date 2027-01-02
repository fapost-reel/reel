package ship

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/forge/github"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/internal/prepared"
)

var _ executors.Runtime = (*Runtime)(nil)

// fakeForge pushes to a local bare repository and keeps pull requests in memory.
type fakeForge struct {
	address  string
	accounts []string

	mu     sync.Mutex
	opened []forge.NewPullRequest
	pulls  map[string]forge.PullRequest
	// What each call does before its own work; nil does nothing.
	check, find, open func(context.Context) error
	asked             []string
	// What was asked about a pull request that is there, and what it answers.
	outbox []string
	// signed are the branches that take only signed commits.
	signed []string
	stands forge.State
	// over are the pull requests that are merged or closed, by their number.
	over map[int]forge.State
	// unread is what asking about an open one fails with.
	unread error
	// hanging are open pull requests beside those of pulls, numbered from 9.
	hanging []forge.NewPullRequest
	// closing is what a closing does before its own work; nil does nothing.
	closing func() error
	// ended is how the pull request ended, nil while it is open, and commits are those it holds.
	ended   *forge.Ending
	commits []string
}

func (f *fakeForge) Parse(ctx context.Context, remote string) (forge.Repository, bool, error) {
	return (&github.Forge{}).Parse(ctx, remote)
}

// The words and the shapes of addresses are GitHub's, as its adapter has them.
func (f *fakeForge) Words(r forge.Repository) forge.Words { return (&github.Forge{}).Words(r) }

func (f *fakeForge) Owns(r forge.Repository, address string) bool {
	return (&github.Forge{}).Owns(r, address)
}

func (f *fakeForge) Defuse(_ forge.Repository, text string) string { return text }

func (f *fakeForge) Accounts(context.Context, forge.Repository) ([]string, error) {
	return f.accounts, nil
}

func (f *fakeForge) call(ctx context.Context, what func(context.Context) error, account string) error {
	f.mu.Lock()
	f.asked = append(f.asked, account)
	f.mu.Unlock()
	if what == nil {
		return nil
	}
	return what(ctx)
}

func (f *fakeForge) Check(ctx context.Context, _ forge.Repository, account string) (string, error) {
	return "main", f.call(ctx, f.check, account)
}

func (f *fakeForge) Remote(forge.Repository, string) (string, []string) { return f.address, nil }

func (f *fakeForge) Find(ctx context.Context, _ forge.Repository, account, head string) (forge.PullRequest, bool, error) {
	if err := f.call(ctx, f.find, account); err != nil {
		return forge.PullRequest{}, false, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	pr, ok := f.pulls[head]
	if _, over := f.over[pr.Number]; over {
		return forge.PullRequest{}, false, nil
	}
	return pr, ok, nil
}

func (f *fakeForge) All(ctx context.Context, _ forge.Repository, account, head string) ([]forge.PullRequest, error) {
	if err := f.call(ctx, f.find, account); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if pr, ok := f.pulls[head]; ok {
		return []forge.PullRequest{pr}, nil
	}
	return nil, nil
}

func (f *fakeForge) create(p forge.NewPullRequest) forge.PullRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.opened = append(f.opened, p)
	pr := forge.PullRequest{URL: "https://github.com/owner/name/pull/" + strconv.Itoa(len(f.opened)), Number: len(f.opened)}
	f.pulls[p.Head] = pr
	return pr
}

func (f *fakeForge) Open(ctx context.Context, _ forge.Repository, account string, p forge.NewPullRequest) (forge.PullRequest, error) {
	if err := f.call(ctx, f.open, account); err != nil {
		return forge.PullRequest{}, err
	}
	return f.create(p), nil
}

func (f *fakeForge) State(_ context.Context, r forge.Repository, account string, number int, _ []string) (forge.State, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.outbox = append(f.outbox, fmt.Sprintf("state %s/%s %s %d", r.Owner, r.Name, account, number))
	if over, ok := f.over[number]; ok {
		return over, nil
	}
	return f.stands, f.unread
}

// Ending is open until a test says otherwise; a merged one holds the commits it names.
func (f *fakeForge) Ending(_ context.Context, r forge.Repository, account string, number int, commit string) (forge.Ending, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.outbox = append(f.outbox, fmt.Sprintf("ending %s/%s %s %d %s", r.Owner, r.Name, account, number, commit))
	if f.ended == nil {
		return forge.Ending{Open: true}, nil
	}
	end := *f.ended
	end.Holds = end.Merged && slices.Contains(f.commits, commit)
	return end, nil
}

// Reviews has an author and nothing else.
func (f *fakeForge) Reviews(_ context.Context, r forge.Repository, account string, number int) (forge.Reviews, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.outbox = append(f.outbox, fmt.Sprintf("reviews %s/%s %s %d", r.Owner, r.Name, account, number))
	return forge.Reviews{Author: "author"}, nil
}

// Asked shows the numbers it was asked for.
func (f *fakeForge) Asked(_ context.Context, r forge.Repository, account string, numbers []int) (out []forge.Asked, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.outbox = append(f.outbox, fmt.Sprintf("asked %s/%s %s %v", r.Owner, r.Name, account, numbers))
	for _, n := range numbers {
		out = append(out, forge.Asked{PullRequest: forge.PullRequest{URL: "https://github.com/owner/name/pull/" + strconv.Itoa(n), Number: n}})
	}
	return out, nil
}

func (f *fakeForge) Number(r forge.Repository, address string) (int, bool) {
	return (&github.Forge{}).Number(r, address)
}

func (f *fakeForge) ChecksRun(_ context.Context, r forge.Repository, account, base string) (forge.ChecksRun, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.outbox = append(f.outbox, fmt.Sprintf("checks %s/%s %s %s", r.Owner, r.Name, account, base))
	return forge.ChecksRun{Seen: true, Looked: 1}, nil
}

// Signed says so of the branches in signed.
func (f *fakeForge) Signed(_ context.Context, r forge.Repository, account, branch string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.outbox = append(f.outbox, fmt.Sprintf("signed %s/%s %s %s", r.Owner, r.Name, account, branch))
	return slices.Contains(f.signed, branch), nil
}

func (f *fakeForge) CheckNames(context.Context, forge.Repository, string, string) ([]string, error) {
	return nil, nil
}

func (f *fakeForge) MergeUnchecked(ctx context.Context, r forge.Repository, account string, number int, commit string) error {
	return f.Merge(ctx, r, account, number, commit, nil)
}

func (f *fakeForge) Touching(ctx context.Context, _ forge.Repository, account, branch string) ([]forge.PullRequest, error) {
	if err := f.call(ctx, f.find, account); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var all []forge.PullRequest
	if pr, ok := f.pulls[branch]; ok {
		if _, over := f.over[pr.Number]; !over {
			all = append(all, pr)
		}
	}
	for i, p := range f.hanging {
		if p.Head == branch || p.Base == branch {
			all = append(all, forge.PullRequest{URL: "https://github.com/owner/name/pull/" + strconv.Itoa(9+i), Number: 9 + i})
		}
	}
	return all, nil
}

// Close leaves the pull request closed, as State and Find then show it.
func (f *fakeForge) Close(_ context.Context, r forge.Repository, account string, number int, commit string) error {
	f.mu.Lock()
	f.outbox = append(f.outbox, fmt.Sprintf("close %s/%s %s %d %s", r.Owner, r.Name, account, number, commit))
	closing := f.closing
	f.mu.Unlock()
	if closing != nil {
		if err := closing(); err != nil {
			return err
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	// As the adapters refuse it: a merged one, and an open one with another last commit.
	switch over, ended := f.over[number]; {
	case ended && over.Merged:
		return forge.ErrRefused
	case !ended && f.stands.Head != "" && f.stands.Head != commit:
		return forge.ErrRefused
	}
	if f.over == nil {
		f.over = map[int]forge.State{}
	}
	f.over[number] = forge.State{Closed: true, Head: commit}
	return nil
}

func (f *fakeForge) Merge(_ context.Context, r forge.Repository, account string, number int, commit string, _ []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.outbox = append(f.outbox, fmt.Sprintf("merge %s/%s %s %d %s", r.Owner, r.Name, account, number, commit))
	return nil
}

// git is the test's own git: nothing of the person's configuration.
func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := tryGit(dir, "", args...)
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(out)
}

// tryGit lets git tidy a repository only before it returns: a commit otherwise leaves that to a
// process of its own, which changes .git while a test compares it.
func tryGit(dir, stdin string, args ...string) (string, error) {
	c := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.invalid",
		"-c", "core.hooksPath=/dev/null", "-c", "init.defaultBranch=main", "-c", "core.autocrlf=false",
		"-c", "maintenance.autoDetach=false", "-c", "gc.autoDetach=false"}, args...)...)
	c.Dir = dir
	c.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1"}
	c.Stdin = strings.NewReader(stdin)
	out, err := c.CombinedOutput()
	return string(out), err
}

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// files is every file under a directory with its mode and content, to tell that nothing changed.
func files(t *testing.T, dir string) map[string]string {
	t.Helper()
	all := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		var content []byte
		if info.Mode()&fs.ModeSymlink == 0 {
			content, err = os.ReadFile(path)
		}
		name, _ := filepath.Rel(dir, path)
		all[name] = info.Mode().String() + string(content)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return all
}

const password = "hunter2-lantern"

// world is a person's checkout pushed to an origin, and the clone a node worked in.
type world struct {
	t                    *testing.T
	person, origin, node string
	base                 string
	forge                *fakeForge
	ship                 *Runtime
}

// preparedDir is where what the tests of this package build once is kept; TestMain sets it.
var preparedDir string

// builtWorld is the three repositories of a world, built once: each test gets copies of its own.
var builtWorld = sync.OnceValues(func() (built struct{ dir, base string }, err error) {
	// git writes a path as it was given, and the node's config is rewritten by this one.
	if built.dir, err = os.MkdirTemp(preparedDir, "world"); err != nil {
		return built, err
	}
	person, origin, node := filepath.Join(built.dir, "person"), filepath.Join(built.dir, "origin.git"), filepath.Join(built.dir, "node")
	run := func(dir string, args ...string) (out string) {
		if err != nil {
			return ""
		}
		if out, err = tryGit(dir, "", args...); err != nil {
			err = fmt.Errorf("git %v: %w: %s", args, err, out)
		}
		return strings.TrimSpace(out)
	}
	put := func(name, content string) {
		path := filepath.Join(person, name)
		if err == nil {
			err = errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, []byte(content), 0o644))
		}
	}
	run(built.dir, "init", "-q", "--template=", "--bare", origin)
	run(built.dir, "init", "-q", "--template=", person)
	if err == nil {
		err = errors.Join(prepared.Quiet(origin), prepared.Quiet(filepath.Join(person, ".git")))
	}
	for name, content := range map[string]string{
		"code.go": "package a\n", "crlf.txt": "a\r\nb\r\n", "bin": "\x00\x01\x02\xff", "old.txt": "old\n",
		"run.sh": "#!/bin/sh\n", "moving.txt": "one\ntwo\nthree\n",
		".ai/knowledge/RULES.md": "# Rules\n", ".ai/knowledge/gone.md": "gone\n",
	} {
		put(name, content)
	}
	run(person, "add", "-A")
	run(person, "commit", "-qm", "first")
	put("code.go", "package a\n\n// second\n")
	run(person, "commit", "-qam", "second")
	built.base = run(person, "rev-parse", "HEAD")
	run(person, "config", "user.name", "Ada Person")
	run(person, "config", "user.email", "ada@example.invalid")
	run(person, "remote", "add", "origin", origin)
	run(person, "push", "-q", "origin", "main")
	run(person, "remote", "set-url", "origin", "https://ada:"+password+"@github.com/owner/name.git")
	run(built.dir, "clone", "-q", "--template=", person, node)
	if err == nil {
		err = prepared.Quiet(filepath.Join(node, ".git"))
	}
	return built, err
})

func newWorld(t *testing.T) *world {
	t.Helper()
	built, err := builtWorld()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	w := &world{t: t, person: filepath.Join(root, "person"), origin: filepath.Join(root, "origin.git"), node: filepath.Join(root, "node"), base: built.base}
	for _, name := range []string{"person", "origin.git", "node"} {
		if err := prepared.Copy(filepath.Join(built.dir, name), filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
	}
	// The node is a clone of the person's checkout and names it.
	err = errors.Join(prepared.Rewrite(filepath.Join(w.node, ".git", "config"), built.dir, root),
		prepared.Refresh(w.person), prepared.Refresh(w.node))
	if err != nil {
		t.Fatal(err)
	}
	w.forge = &fakeForge{address: w.origin, accounts: []string{"ada"}, pulls: map[string]forge.PullRequest{}}
	w.ship = &Runtime{Forge: w.forge, Data: filepath.Join(root, "data")}
	return w
}

// snapshot is the node's tree as an artifact of a change from the base commit.
func (w *world) snapshot(summary string) []byte {
	w.t.Helper()
	git(w.t, w.node, "add", "-A")
	return w.fromIndex(summary)
}

func (w *world) fromIndex(summary string) []byte {
	w.t.Helper()
	tree := git(w.t, w.node, "write-tree")
	patch, err := tryGit(w.node, "", "diff", "--binary", "--full-index", "--no-renames", w.base, tree)
	if err != nil {
		w.t.Fatal(patch)
	}
	content, err := artifacts.EncodeChange(artifacts.ChangeContent{Summary: summary, Base: w.base, Tree: tree, Patch: patch})
	if err != nil {
		w.t.Fatal(err)
	}
	return content
}

func treeOf(t *testing.T, change []byte) string {
	t.Helper()
	c, err := artifacts.ParseChange(change)
	if err != nil {
		t.Fatal(err)
	}
	return c.Tree
}

// implement is what the implementing node did, with every kind of change a patch carries.
func (w *world) implement() []byte {
	w.t.Helper()
	write(w.t, w.node, "code.go", "package a\n\n// done\n")
	write(w.t, w.node, "crlf.txt", "a\r\nc\r\n")
	write(w.t, w.node, "bin", "\x00\x03\xfe")
	write(w.t, w.node, "new dir/ünïcode.bin", "\x00new")
	if err := errors.Join(
		os.Remove(filepath.Join(w.node, "old.txt")),
		os.Chmod(filepath.Join(w.node, "run.sh"), 0o755),
		os.Rename(filepath.Join(w.node, "moving.txt"), filepath.Join(w.node, "moved.txt")),
		os.Symlink("code.go", filepath.Join(w.node, "link")),
	); err != nil {
		w.t.Fatal(err)
	}
	return w.snapshot("Did the thing.")
}

const brief = "---\nclass: T1\n---\n# Add the thing\n\n## Goal\n\nThe thing is there.\n\n## Notes\n\nnot sent\n"

const passed = "---\nresult: passed\n---\nThe tests pass.\n"

func (w *world) request(change, knowledge []byte) executors.Request {
	return executors.Request{
		Attempt: "attempt-1", Executor: executors.Executor{Runtime: executors.Reel}, Stage: "ship",
		Inputs: []executors.Input{
			{Kind: artifacts.Brief, Content: []byte(brief)},
			{Kind: artifacts.Specification, Content: []byte("spec")},
			{Kind: artifacts.Change, Content: change},
			{Kind: artifacts.Verification, Content: []byte(passed)},
			{Kind: artifacts.Knowledge, Content: knowledge},
		},
		Output: artifacts.PullRequest, BaseCommit: w.base,
		Run: executors.RunInfo{ID: "01jrun0000abcdef12", Task: "add-thing", Repository: w.person,
			StartedAt: time.Date(2026, 12, 22, 15, 4, 5, 123, time.FixedZone("x", 5*3600))},
	}
}

// simple is a run whose work is one edited file.
func (w *world) simple() executors.Request {
	w.t.Helper()
	write(w.t, w.node, "code.go", "package a\n\n// done\n")
	change := w.snapshot("Did the thing.")
	return w.request(change, change)
}

const branch = "reel/add-thing-abcdef12"

// onOrigin is the commit the branch holds, or "".
func (w *world) onOrigin() string {
	out, err := tryGit(w.origin, "", "rev-parse", "--verify", "-q", "refs/heads/"+branch)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

func run(t *testing.T, r *Runtime, req executors.Request) (executors.Result, []executors.Event) {
	t.Helper()
	execution, err := r.Start(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	return end(t, execution)
}

func end(t *testing.T, execution executors.Execution) (executors.Result, []executors.Event) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var events []executors.Event
	seen := make(chan struct{})
	go func() {
		defer close(seen)
		for e := range execution.Observe() {
			events = append(events, e)
		}
	}()
	result, err := execution.Result(ctx)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-seen:
	case <-ctx.Done():
		t.Fatal("Observe was not closed")
	}
	return result, events
}

func completed(t *testing.T, result executors.Result) artifacts.PullRequestContent {
	t.Helper()
	if result.Status != executors.Completed || result.Kind != artifacts.PullRequest {
		t.Fatalf("%s %s: %s", result.Status, result.Failure.Kind, result.Failure.Message)
	}
	p, err := artifacts.ParsePullRequest(result.Artifact)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func failedAs(t *testing.T, name string, result executors.Result, kind executors.ErrorKind, say ...string) {
	t.Helper()
	if result.Status != executors.Failed || result.Failure.Kind != kind || len(result.Artifact) != 0 {
		t.Errorf("%s: %s %s: %s", name, result.Status, result.Failure.Kind, result.Failure.Message)
	}
	for _, s := range append(say, "") {
		if !strings.Contains(result.Failure.Message, s) {
			t.Errorf("%s: %q does not say %q", name, result.Failure.Message, s)
		}
	}
	if strings.Contains(result.Failure.Message, password) {
		t.Errorf("%s: the password is in %q", name, result.Failure.Message)
	}
}

func TestShipsWhatWasVerified(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	change := w.implement()
	write(t, w.node, ".ai/knowledge/RULES.md", "# Rules\n\nOne more.\n")
	write(t, w.node, ".ai/knowledge/new/doc.md", "new\n")
	if err := os.Remove(filepath.Join(w.node, ".ai", "knowledge", "gone.md")); err != nil {
		t.Fatal(err)
	}
	write(t, w.node, "coverage.out", "junk\n")
	// Not the knowledge folder, though it reads like it.
	blob := git(t, w.node, "rev-parse", "HEAD:old.txt")
	git(t, w.node, "add", "-A")
	git(t, w.node, "update-index", "--add", "--cacheinfo", "100644,"+blob+",.ai/Knowledge2/x.md")
	knowledge := w.fromIndex("Noted the rule.")
	git(t, w.node, "update-index", "--force-remove", "coverage.out", ".ai/Knowledge2/x.md")
	want := git(t, w.node, "write-tree")

	before := files(t, w.person)
	req := w.request(change, knowledge)
	req.Inputs[0].Content = []byte(strings.Replace(brief, "# Add the thing", "# Add the thing, closes #3 for @bob", 1))
	result, events := run(t, w.ship, req)
	pr := completed(t, result)

	commit := w.onOrigin()
	if commit == "" || pr.Commit != commit || pr.Branch != branch || pr.Number != 1 || result.TreeHash != want {
		t.Fatalf("%+v, origin holds %q, tree %s, want %s", pr, commit, result.TreeHash, want)
	}
	if left := []string{".ai/Knowledge2/x.md", "coverage.out"}; !slices.Equal(pr.LeftOut, left) {
		t.Errorf("left out %q", pr.LeftOut)
	}
	if !slices.ContainsFunc(events, func(e executors.Event) bool { return strings.Contains(e.Message, "coverage.out") }) {
		t.Errorf("no event names what was left out: %v", events)
	}
	got := git(t, w.origin, "log", "-1", "--format=%T %P|%an <%ae> %ad|%cn <%ce> %cd", "--date=raw", commit)
	at := fmt.Sprintf("%d +0000", req.Run.StartedAt.Unix())
	if expect := want + " " + w.base + "|Ada Person <ada@example.invalid> " + at + "|Ada Person <ada@example.invalid> " + at; got != expect {
		t.Errorf("commit\n%s\nwant\n%s", got, expect)
	}
	message := git(t, w.origin, "log", "-1", "--format=%B", commit)
	if !strings.HasPrefix(message, "Add the thing, closes #\u200b3 for @\u200bbob\n\nReel run 01jrun0000abcdef12, task add-thing") ||
		strings.Contains(message, "Co-Authored") {
		t.Errorf("message %q", message)
	}
	opened := w.forge.opened[0]
	if opened.Head != branch || opened.Base != "main" || opened.Title != "Add the thing, closes #\u200b3 for @\u200bbob" {
		t.Errorf("%+v", opened)
	}
	// The title is told on its own, for what runs after the merge.
	if !slices.ContainsFunc(events, func(e executors.Event) bool { return e.Type == "titled" && e.Message == opened.Title }) {
		t.Errorf("the title is not told: %v", events)
	}
	for _, part := range []string{"The thing is there.\n\n**Left out**", "coverage.out",
		"**Knowledge.** .ai/knowledge/RULES.md, .ai/knowledge/gone.md, .ai/knowledge/new/doc.md", "\nReel run 01jrun0000abcdef12"} {
		if !strings.Contains(opened.Body, part) {
			t.Errorf("the body lacks %q:\n%s", part, opened.Body)
		}
	}
	// No report of a stage is in it.
	if strings.Contains(opened.Body, "Did the thing.") || strings.Contains(opened.Body, "The tests pass.") {
		t.Errorf("body:\n%s", opened.Body)
	}
	if asked := slices.Compact(slices.Clone(w.forge.asked)); !slices.Equal(asked, []string{"ada"}) {
		t.Errorf("asked as %q", asked)
	}
	if all := opened.Body + string(result.Artifact) + fmt.Sprint(events); strings.Contains(all, password) {
		t.Error("the password of origin is shown")
	}
	if !maps.Equal(files(t, w.person), before) {
		t.Error("the person's checkout or its .git changed")
	}
	if left, err := os.ReadDir(filepath.Join(w.ship.Data, "ship")); err != nil || len(left) != 0 {
		t.Errorf("left %v %v", left, err)
	}
}

func TestAShallowCheckoutShips(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	shallow := filepath.Join(t.TempDir(), "shallow")
	git(t, w.person, "clone", "-q", "--depth=1", "file://"+w.person, shallow)
	git(t, shallow, "config", "user.name", "Ada Person")
	git(t, shallow, "config", "user.email", "ada@example.invalid")
	git(t, shallow, "remote", "set-url", "origin", "git@github.com:owner/name.git")
	req := w.simple()
	req.Run.Repository = shallow
	before := files(t, shallow)
	result, _ := run(t, w.ship, req)
	if pr := completed(t, result); pr.Commit != w.onOrigin() {
		t.Errorf("%+v", pr)
	}
	if !maps.Equal(files(t, shallow), before) {
		t.Error("the checkout changed")
	}
}

func TestWhatChangedAfterVerificationIsNotSent(t *testing.T) {
	t.Parallel()
	for name, spoil := range map[string]func(*world){
		"a changed file":  func(w *world) { write(w.t, w.node, "code.go", "package b\n") },
		"a restored file": func(w *world) { write(w.t, w.node, "code.go", "package a\n\n// second\n") },
		"a removed file": func(w *world) {
			if err := os.Remove(filepath.Join(w.node, "code.go")); err != nil {
				w.t.Fatal(err)
			}
		},
		"a mode": func(w *world) {
			if err := os.Chmod(filepath.Join(w.node, "code.go"), 0o755); err != nil {
				w.t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			write(t, w.node, "code.go", "package a\n\n// done\n")
			change := w.snapshot("Did the thing.")
			spoil(w)
			write(t, w.node, ".ai/knowledge/RULES.md", "# Rules\n\nOne more.\n")
			result, _ := run(t, w.ship, w.request(change, w.snapshot("Noted.")))
			failedAs(t, name, result, executors.Validation, "code.go")
			if w.onOrigin() != "" || len(w.forge.opened) != 0 {
				t.Error("something was sent")
			}
		})
	}
}

// added is a change artifact whose patch adds one file at any path, with a tree of no meaning.
func (w *world) added(path, tree string) []byte {
	w.t.Helper()
	blob := git(w.t, w.node, "rev-parse", "HEAD:old.txt")
	patch := "diff --git a/" + path + " b/" + path + "\nnew file mode 100644\nindex " + strings.Repeat("0", 40) + ".." + blob +
		"\n--- /dev/null\n+++ b/" + path + "\n@@ -0,0 +1 @@\n+old\n"
	content, err := artifacts.EncodeChange(artifacts.ChangeContent{Summary: "s", Base: w.base, Tree: tree, Patch: patch})
	if err != nil {
		w.t.Fatal(err)
	}
	return content
}

func TestAHostilePatchIsRefused(t *testing.T) {
	t.Parallel()
	type spoil func(w *world, req *executors.Request)
	other := strings.Repeat("1", 40)
	paths := func(path string) spoil {
		return func(w *world, req *executors.Request) {
			req.Inputs[2].Content = w.added(path, other)
			req.Inputs[4].Content = req.Inputs[2].Content
		}
	}
	rebased := func(i int) spoil {
		return func(w *world, req *executors.Request) {
			c, _ := artifacts.ParseChange(req.Inputs[i].Content)
			c.Base = other
			req.Inputs[i].Content, _ = artifacts.EncodeChange(c)
		}
	}
	retreed := func(i int) spoil {
		return func(w *world, req *executors.Request) {
			c, _ := artifacts.ParseChange(req.Inputs[i].Content)
			c.Tree = other
			req.Inputs[i].Content, _ = artifacts.EncodeChange(c)
		}
	}
	noted := func(edit func(*world)) spoil {
		return func(w *world, req *executors.Request) {
			edit(w)
			req.Inputs[4].Content = w.snapshot("Noted.")
		}
	}
	// Each is refused for its own reason: a patch that applied would still miss the made-up tree.
	says := map[string]string{
		"a path above": "does not apply", "a path far above": "does not apply", "an absolute path": "does not apply",
		"into .git": "does not apply", "into .git by another case": "does not apply", "a nested .git": "does not apply",
		"another tree": "change does not give its tree", "another knowledge tree": "knowledge does not give its tree",
		"another base": "base commit", "another knowledge base": "base commit",
		"a failed verification": "did not pass", "an unproven verification": "did not pass", "unproven beside ci": "did not pass", "no verification": "no verification", "a change that is none": "the change:",
		"a link among the knowledge": "not a regular file", "knowledge under a name in another case": "differs only in case",
	}
	for name, c := range map[string]spoil{
		"a path above":              paths("../evil"),
		"a path far above":          paths("a/../../../evil"),
		"an absolute path":          paths("/tmp/evil"),
		"into .git":                 paths(".git/hooks/evil"),
		"into .git by another case": paths(".GIT/hooks/evil"),
		"a nested .git":             paths("a/.git/config"),
		"another tree":              retreed(2),
		"another knowledge tree":    retreed(4),
		"another base":              rebased(2),
		"another knowledge base":    rebased(4),
		"a failed verification": func(_ *world, req *executors.Request) {
			req.Inputs[3].Content = []byte("---\nresult: failed\n---\nno\n")
		},
		"an unproven verification": func(_ *world, req *executors.Request) {
			req.Inputs[3].Content = []byte("---\nresult: unproven\n---\n## Not proven\n\n- x | y\n")
		},
		"unproven beside ci": func(_ *world, req *executors.Request) {
			req.Inputs[3].Content = judgedBy("- ci | AC-01 | go: tests | checks", "- unproven | AC-02 | no browser here")
		},
		"no verification":       func(_ *world, req *executors.Request) { req.Inputs = slices.Delete(req.Inputs, 3, 4) },
		"a change that is none": func(_ *world, req *executors.Request) { req.Inputs[2].Content = []byte("x") },
		"a link among the knowledge": noted(func(w *world) {
			if err := os.Symlink("/etc/hosts", filepath.Join(w.node, ".ai", "knowledge", "hosts.md")); err != nil {
				w.t.Fatal(err)
			}
		}),
		"knowledge under a name in another case": noted(func(w *world) {
			blob := git(w.t, w.node, "rev-parse", "HEAD:old.txt")
			git(w.t, w.node, "update-index", "--add", "--cacheinfo", "100644,"+blob+",.ai/knowledge/rules.md")
			// On a disk that tells the two names apart the file has to be there, or it counts as removed.
			path := filepath.Join(w.node, ".ai", "knowledge", "rules.md")
			if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
				if err := os.WriteFile(path, []byte("another\n"), 0o644); err != nil {
					w.t.Fatal(err)
				}
			}
		}),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			req := w.simple()
			c(w, &req)
			before := files(t, w.person)
			result, _ := run(t, w.ship, req)
			failedAs(t, name, result, executors.Validation, says[name])
			if w.onOrigin() != "" || len(w.forge.opened) != 0 {
				t.Error("something was sent")
			}
			if !maps.Equal(files(t, w.person), before) {
				t.Error("the person's checkout changed")
			}
			filepath.WalkDir(filepath.Dir(w.person), func(path string, d fs.DirEntry, _ error) error {
				if d != nil && d.Name() == "evil" {
					t.Errorf("written: %s", path)
				}
				return nil
			})
		})
	}
}

func TestARepeatedShipFindsItsOwn(t *testing.T) {
	t.Parallel()

	t.Run("the same commit and pull request", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		req := w.simple()
		first, _ := run(t, w.ship, req)
		req.Attempt = "attempt-2"
		second, _ := run(t, w.ship, req)
		if a, b := completed(t, first), completed(t, second); a.URL != b.URL || a.Commit != b.Commit || a.Branch != b.Branch {
			t.Errorf("%+v and %+v", a, b)
		}
		if len(w.forge.opened) != 1 {
			t.Errorf("opened %d", len(w.forge.opened))
		}
	})

	// A push without force would move a branch that holds an earlier commit.
	for name, held := range map[string]func(*world) string{
		"the base commit": func(w *world) string { return w.base },
		"another commit": func(w *world) string {
			return git(w.t, w.person, "commit-tree", "-p", w.base, "-m", "theirs", w.base+"^{tree}")
		},
	} {
		t.Run("a branch that holds "+name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			theirs := held(w)
			git(t, w.person, "push", "-q", w.origin, theirs+":refs/heads/"+branch)
			result, _ := run(t, w.ship, w.simple())
			failedAs(t, name, result, executors.Validation, branch)
			if got := w.onOrigin(); got != theirs {
				t.Errorf("the branch holds %s", got)
			}
			if len(w.forge.opened) != 0 {
				t.Error("a pull request was opened")
			}
		})
	}

	t.Run("an answer that was lost", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		w.forge.open = func(context.Context) error {
			w.forge.create(forge.NewPullRequest{Head: branch})
			return fmt.Errorf("lost: %w", forge.ErrUnknown)
		}
		result, _ := run(t, w.ship, w.simple())
		if pr := completed(t, result); pr.Number != 1 {
			t.Errorf("%+v", pr)
		}
	})

	for name, c := range map[string]struct {
		set    func(*fakeForge)
		status executors.Status
		kind   executors.ErrorKind
	}{
		"nobody knows": {func(f *fakeForge) {
			f.open = func(context.Context) error { return fmt.Errorf("lost: %w", forge.ErrUnknown) }
		}, executors.Undetermined, executors.Unknown},
		"refused": {func(f *fakeForge) {
			f.open = func(context.Context) error { return errors.New("no") }
		}, executors.Failed, executors.Validation},
		"no account": {func(f *fakeForge) {
			f.check = func(context.Context) error { return forge.ErrAccount }
		}, executors.Failed, executors.Authentication},
		"a forge that knows why": {func(f *fakeForge) {
			f.find = func(context.Context) error { return fault{executors.Network} }
		}, executors.Failed, executors.Network},
		"no origin to reach": {func(f *fakeForge) { f.address = "/nowhere/at/all.git" }, executors.Failed, executors.Network},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			c.set(w.forge)
			result, _ := run(t, w.ship, w.simple())
			if result.Status != c.status || result.Failure.Kind != c.kind || len(result.Artifact) != 0 {
				t.Errorf("%s %s: %s", result.Status, result.Failure.Kind, result.Failure.Message)
			}
		})
	}

	t.Run("a push the origin refuses", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		// A branch "reel" leaves no room for one under it.
		git(t, w.person, "push", "-q", w.origin, w.base+":refs/heads/reel")
		result, _ := run(t, w.ship, w.simple())
		failedAs(t, "refused", result, executors.Validation)
	})

	t.Run("no name to commit under", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		git(t, w.person, "config", "user.name", "")
		result, _ := run(t, w.ship, w.simple())
		failedAs(t, "identity", result, executors.Configuration, "user.name")
	})
}

type fault struct{ kind executors.ErrorKind }

func (fault) Error() string              { return "fault" }
func (f fault) Fault() executors.Failure { return executors.Failure{Kind: f.kind, Message: "fault"} }

// await waits until a ship is where the test holds it: one that failed before would never get there.
func await(t *testing.T, entered <-chan struct{}) {
	t.Helper()
	select {
	case <-entered:
	case <-time.After(30 * time.Second):
		t.Fatal("the ship did not get there")
	}
}

// hold makes a call of the forge wait until the test lets it go, or its context ends.
func hold() (call func(context.Context) error, entered, release chan struct{}) {
	entered, release = make(chan struct{}), make(chan struct{})
	return func(ctx context.Context) error {
		close(entered)
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return fmt.Errorf("%w: %w", ctx.Err(), forge.ErrUnknown)
		}
	}, entered, release
}

func TestCancelBeforeThePush(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	call, entered, _ := hold()
	w.forge.check = call
	execution, err := w.ship.Start(context.Background(), w.simple())
	if err != nil {
		t.Fatal(err)
	}
	await(t, entered)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := execution.Cancel(ctx); err != nil {
		t.Fatal(err)
	}
	result, _ := end(t, execution)
	if result.Status != executors.Stopped || w.onOrigin() != "" || len(w.forge.opened) != 0 {
		t.Errorf("%s %s, origin %q", result.Status, result.Failure.Message, w.onOrigin())
	}
}

func TestCancelDuringThePushLetsItFinish(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	call, entered, release := hold()
	w.forge.open = call
	started, stop := context.WithCancel(context.Background())
	execution, err := w.ship.Start(started, w.simple())
	if err != nil {
		t.Fatal(err)
	}
	// The context of the start bounds the start alone.
	stop()
	await(t, entered)
	short, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := execution.Cancel(short); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Cancel returned before the end: %v", err)
	}
	close(release)
	if err := execution.Cancel(context.Background()); err != nil {
		t.Error(err)
	}
	result, _ := end(t, execution)
	completed(t, result)
}

// A person stops the sending and runs it again: stopped before the push it sent nothing, and stopped
// after it the repeat finds what was sent. Either way there is one pull request.
func TestAStoppedSendingIsSentOnce(t *testing.T) {
	t.Parallel()
	for _, after := range []bool{false, true} {
		t.Run(fmt.Sprintf("after the push %v", after), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			call, entered, release := hold()
			if after {
				w.forge.open = call
			} else {
				w.forge.check = call
			}
			execution, err := w.ship.Start(context.Background(), w.simple())
			if err != nil {
				t.Fatal(err)
			}
			await(t, entered)
			stopped := make(chan error, 1)
			go func() { stopped <- execution.Cancel(context.Background()) }()
			if after {
				close(release)
			}
			if err := <-stopped; err != nil {
				t.Fatal(err)
			}
			result, _ := end(t, execution)
			if after {
				completed(t, result)
			} else if result.Status != executors.Stopped || w.onOrigin() != "" || len(w.forge.opened) != 0 {
				t.Fatalf("%s %s, origin %q", result.Status, result.Failure.Message, w.onOrigin())
			}
			w.forge.open, w.forge.check = nil, nil
			again, _ := run(t, w.ship, w.simple())
			completed(t, again)
			if len(w.forge.opened) != 1 {
				t.Errorf("%d pull requests", len(w.forge.opened))
			}
		})
	}
}

func TestAShipOverItsTimeIsUnknown(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	call, _, _ := hold()
	w.forge.open = call
	w.ship.bound = 3 * time.Second
	result, _ := run(t, w.ship, w.simple())
	if result.Status != executors.Undetermined || result.Failure.Kind != executors.Unknown {
		t.Errorf("%s %s: %s", result.Status, result.Failure.Kind, result.Failure.Message)
	}
}

func TestThePortOfARuntime(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newWorld(t)
	good := w.simple()
	caps, err := w.ship.Capabilities(ctx)
	if err != nil || caps != (executors.Capabilities{Cancel: true}) {
		t.Errorf("%+v %v", caps, err)
	}
	if err := w.ship.Validate(ctx, good); err != nil {
		t.Errorf("control: %v", err)
	}
	for name, spoil := range map[string]func(*executors.Request){
		"another runtime":     func(r *executors.Request) { r.Executor.Runtime = "claude-code" },
		"a path for an id":    func(r *executors.Request) { r.Attempt = "../x" },
		"no run":              func(r *executors.Request) { r.Run = executors.RunInfo{} },
		"a short commit":      func(r *executors.Request) { r.BaseCommit = w.base[:12] },
		"another output":      func(r *executors.Request) { r.Output = artifacts.Change },
		"no repository":       func(r *executors.Request) { r.Run.Repository = w.node + "-none" },
		"a task of no branch": func(r *executors.Request) { r.Run.Task = "a..b~c" },
	} {
		req := good
		spoil(&req)
		if err := w.ship.Validate(ctx, req); err == nil {
			t.Errorf("%s: valid", name)
		}
		execution, err := w.ship.Start(ctx, req)
		if execution != nil || err == nil || executors.FailureOf(err).Kind != executors.Configuration {
			t.Errorf("%s: %v", name, err)
		}
	}
	result, _ := run(t, w.ship, good)
	completed(t, result)
	if result.Usage != nil {
		t.Errorf("usage nobody measured: %v", result.Usage)
	}
}

func TestReadyRefuses(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, c := range map[string]struct {
		spoil   func(*world)
		account string
		commit  func(*world) string
		is      error
		say     string
	}{
		"ready":                   {},
		"a chosen account":        {spoil: func(w *world) { w.forge.accounts = []string{"a", "b"} }, account: "b"},
		"several accounts":        {spoil: func(w *world) { w.forge.accounts = []string{"a", "b"} }, is: ErrChooseAccount},
		"no account":              {spoil: func(w *world) { w.forge.accounts = nil }, is: forge.ErrAccount, say: "gh auth login"},
		"an account that may not": {spoil: func(w *world) { w.forge.check = func(context.Context) error { return forge.ErrAccount } }, is: forge.ErrAccount},
		"no origin":               {spoil: func(w *world) { git(w.t, w.person, "remote", "remove", "origin") }, is: ErrNoRepository, say: "origin"},
		"another forge": {spoil: func(w *world) {
			git(w.t, w.person, "remote", "set-url", "origin", "https://u:"+password+"@gitlab.com/o/n")
		}, is: ErrNoRepository},
		"an origin out of reach": {spoil: func(w *world) { w.forge.address = "/nowhere.git" }},
		"a commit not pushed":    {commit: unpushed, is: ErrNotOnForge, say: "push"},
		"a commit of another branch": {commit: func(w *world) string {
			sha := unpushed(w)
			git(w.t, w.person, "push", "-q", w.origin, sha+":refs/heads/side")
			return sha
		}, is: ErrNotOnForge},
		"a default branch ahead of what is known here": {spoil: ahead},
		"not pushed, the branch ahead":                 {spoil: ahead, commit: unpushed, is: ErrNotOnForge, say: "fetch"},
		"an origin with no default branch":             {spoil: func(w *world) { git(w.t, w.origin, "update-ref", "-d", "refs/heads/main") }, is: ErrNotOnForge},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			if c.spoil != nil {
				c.spoil(w)
			}
			commit := w.base
			if c.commit != nil {
				commit = c.commit(w)
			}
			before := files(t, filepath.Join(w.person, ".git"))
			err := w.ship.Ready(ctx, w.person, c.account, commit, reach.Default)
			switch {
			case name == "an origin out of reach":
				if err == nil || executors.FailureOf(err).Kind != executors.Network {
					t.Errorf("%v", err)
				}
			case c.is == nil && err != nil, c.is != nil && !errors.Is(err, c.is):
				t.Errorf("%v", err)
			}
			if err != nil && (!strings.Contains(err.Error(), c.say) || strings.Contains(err.Error(), password)) {
				t.Errorf("says %q", err)
			}
			// Commits of the checkout alone are told from a forge without the branch, and both keep their kind.
			if c.is == ErrNotOnForge && (errors.Is(err, forge.ErrUnpushed) != (c.commit != nil) || executors.FailureOf(err).Kind != executors.Configuration) {
				t.Errorf("unpushed: %v", err)
			}
			var choose *ChooseAccount
			if c.is == ErrChooseAccount && (!errors.As(err, &choose) || !slices.Equal(choose.Logins, []string{"a", "b"})) {
				t.Errorf("no logins to choose from: %v", err)
			}
			if !maps.Equal(files(t, filepath.Join(w.person, ".git")), before) {
				t.Error(".git changed")
			}
		})
	}
}

// unpushed commits in the checkout and keeps it there.
func unpushed(w *world) string {
	git(w.t, w.person, "commit", "-q", "--allow-empty", "-m", "mine")
	return git(w.t, w.person, "rev-parse", "HEAD")
}

// ahead moves the default branch of the origin on, by somebody else.
func ahead(w *world) {
	theirs := filepath.Join(w.t.TempDir(), "theirs")
	git(w.t, w.person, "clone", "-q", w.origin, theirs)
	git(w.t, theirs, "commit", "-q", "--allow-empty", "-m", "theirs")
	git(w.t, theirs, "push", "-q", "origin", "main")
}

// The findings of review that were left are named in the pull request and, the deferred ones, in the
// commit: one line each whatever an agent wrote, calling nobody, and the same on a repeat.
func TestTheLeftFindingsAreNamed(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	req := w.simple()
	req.Run.Deferred = []string{"F1 P2 a.go:1 — ask @bob about #7 <!--", "F2 P3 - — two\n\n## Verification\nlines"}
	req.Run.Dismissed = []string{"F3 P1 b.go — wrong: it cannot happen"}
	first, _ := run(t, w.ship, req)
	req.Attempt = "attempt-2"
	second, _ := run(t, w.ship, req)
	commit := completed(t, first).Commit
	if completed(t, second).Commit != commit || len(w.forge.opened) != 1 {
		t.Fatalf("a repeat sends another commit")
	}
	deferred := "Deferred findings:\n- F1 P2 a.go:1 — ask @\u200bbob about #\u200b7 <\u200b!--\n- F2 P3 - — two ## Verification lines"
	body := w.forge.opened[0].Body
	want := "**Deferred findings**\n- F1 P2 a.go:1 — ask @\u200bbob about #\u200b7 <\u200b!--\n- F2 P3 - — two ## Verification lines\n\n**Dismissed findings**\n- F3 P1 b.go — wrong: it cannot happen\n\nReel run"
	if !strings.Contains(body, want) {
		t.Errorf("the body:\n%q", body)
	}
	message := git(t, w.origin, "log", "-1", "--format=%B", commit)
	if !strings.HasSuffix(message, "task add-thing\n\n"+deferred) || strings.Contains(message, "Dismissed") {
		t.Errorf("message %q", message)
	}
}

func TestNothingLeftNamesNothing(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	result, _ := run(t, w.ship, w.simple())
	message := git(t, w.origin, "log", "-1", "--format=%B", completed(t, result).Commit)
	if all := message + w.forge.opened[0].Body; strings.Contains(all, "findings") || strings.Contains(all, "**") {
		t.Errorf("%q", all)
	}
}

// judgedBy is a verification of work that could not be proven here, with these rows.
func judgedBy(rows ...string) []byte {
	return []byte(fmt.Sprintf("---\nresult: unproven\njudged: %d\n---\n## Judged\n\n%s\n", len(rows), strings.Join(rows, "\n")))
}

// The words of a press reach the pull request as the person's.
func TestWhatAPersonPressedReachesThePullRequest(t *testing.T) {
	const words = "Proven well enough for me, I accept it: seen myself"
	body := pullBody(bodyParts{run: "r", verification: judgedBy("- accepted | AC-01 | " + words)})
	if !strings.Contains(body, "**Accepted by the person**\n- AC-01: "+words) {
		t.Errorf("%q", body)
	}
}
