package main

// The rules of a release are tried on real git with an origin of its own; make, gh and GitHub alone
// are answered for. Origin's address is said to be GitHub's, and what is cloned from it is the origin
// in the test's folder: nothing here reaches another one.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/fapost-reel/reel/adapters/builds/local"
	"github.com/fapost-reel/reel/adapters/forge/github"
	"github.com/fapost-reel/reel/domain/builds"
)

type origin struct {
	t *testing.T
	// bare is the origin, repo the clone the commands are run in.
	bare, repo string
	// github is what the check comes to, checks what it comes to for one commit, mac what the tests of
	// this Mac do.
	github string
	checks map[string]string
	mac    func() error
	// onPush runs before a push, for what another run does meanwhile.
	onPush func()
	// asked are the commits GitHub was asked about, api the paths its server was sent, with the
	// authorization of each in authorization.
	asked, api, authorization []string
	forge                     *github.Forge
	gh                        func() string
	ran                       []string
	outputs                   string
	said                      bytes.Buffer
	when                      int
}

func newOrigin(t *testing.T) *origin {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GITHUB_ACTIONS", "true")
	o := &origin{t: t, bare: filepath.Join(dir, "origin.git"), repo: filepath.Join(dir, "repo"), github: "success", checks: map[string]string{}}
	// The file GitHub gives a step for its outputs.
	o.outputs = filepath.Join(dir, "outputs")
	if err := os.WriteFile(o.outputs, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GITHUB_OUTPUT", o.outputs)
	o.gitIn(dir, "init", "--quiet", "--bare", "--initial-branch", "main", o.bare)
	o.gitIn(dir, "clone", "--quiet", o.bare, o.repo)
	o.git("symbolic-ref", "HEAD", "refs/heads/main")
	o.git("config", "user.name", "A Person")
	o.git("config", "user.email", "person@example.invalid")
	o.git("config", "reel.account", namedLogin)
	o.serve()
	if url := o.git("remote", "get-url", "origin"); url != o.bare {
		t.Fatal("the origin of the test is", url)
	}
	o.commit("start", map[string]string{"VERSION": "0.0.0\n", "CHANGELOG.md": "# Changes\n"})
	return o
}

// serve gives the origin a gh and an API of GitHub that answers as answer says.
func (o *origin) serve() {
	o.t.Helper()
	var mu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		o.api = append(o.api, r.URL.Path)
		o.authorization = append(o.authorization, r.Header.Get("Authorization"))
		ref, _ := strings.CutPrefix(r.URL.Path, "/repos/o/r/commits/")
		ref, _ = strings.CutSuffix(ref, "/check-runs")
		// The branch is asked about only to prove that GitHub answers.
		if ref != "main" {
			o.asked = append(o.asked, ref)
		}
		said, err := o.answer(ref)
		if err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Write(said)
	}))
	o.t.Cleanup(server.Close)
	program, seen := fakeGH(o.t, bothAccounts)
	o.forge, o.gh = &github.Forge{BaseURL: server.URL, GH: program}, seen
}

func (o *origin) gitIn(dir string, args ...string) string {
	o.t.Helper()
	said, err := command(context.Background(), dir, nil, "git", args...)
	if err != nil {
		o.t.Fatal(args, err)
	}
	return strings.TrimSpace(string(said))
}

func (o *origin) git(args ...string) string { o.t.Helper(); return o.gitIn(o.repo, args...) }

// commit writes the files, commits them on the branch that is checked out and, on main, pushes. Each
// commit is an hour after the one before.
func (o *origin) commit(subject string, files map[string]string) string {
	o.t.Helper()
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(o.repo, name), []byte(content), 0o600); err != nil {
			o.t.Fatal(err)
		}
	}
	o.git("add", "-A")
	o.clock()
	o.git("commit", "--quiet", "--allow-empty", "-m", subject)
	o.push()
	return o.git("rev-parse", "HEAD")
}

func (o *origin) clock() {
	o.when++
	at := "2026-12-01T" + string([]byte{'0' + byte(o.when/10), '0' + byte(o.when%10)}) + ":00:00Z"
	o.t.Setenv("GIT_AUTHOR_DATE", at)
	o.t.Setenv("GIT_COMMITTER_DATE", at)
}

func (o *origin) push() {
	o.t.Helper()
	if o.git("symbolic-ref", "--short", "HEAD") == "main" {
		o.git("push", "--quiet", "origin", "main")
	}
}

// merge makes a commit on a branch and merges it into main as a pull request is merged: the commit
// is on main, but was never its tip. Where merged is false it stays on its branch.
func (o *origin) merge(subject string, files map[string]string, merged bool) string {
	o.t.Helper()
	branch := "side-" + strings.ReplaceAll(subject, " ", "-")
	o.git("checkout", "--quiet", "-b", branch)
	side := o.commit("work on "+subject, files)
	o.git("push", "--quiet", "origin", branch)
	o.git("checkout", "--quiet", "main")
	if merged {
		o.clock()
		o.git("merge", "--quiet", "--no-ff", "-m", subject, branch)
		o.push()
	}
	return side
}

func (o *origin) tag(name, commit string, annotated bool) {
	o.t.Helper()
	if annotated {
		o.git("tag", "--force", "-a", "-m", name, name, commit)
	} else {
		o.git("tag", name, commit)
	}
	o.git("push", "--quiet", "--force", "origin", "refs/tags/"+name)
}

func numbered(version string) map[string]string {
	return map[string]string{"VERSION": version + "\n", "CHANGELOG.md": "# Changes\n\n## " + version + "\n\n- what " + version + " brings\n"}
}

// release raises the number on main and tags the commit.
func (o *origin) release(version string) string {
	o.t.Helper()
	commit := o.commit("release "+version, numbered(version))
	o.tag("v"+version, commit, true)
	return commit
}

func (o *origin) run(ctx context.Context, dir string, out io.Writer, name string, args ...string) ([]byte, error) {
	what := filepath.Base(name) + " " + strings.Join(args, " ")
	o.ran = append(o.ran, what)
	switch filepath.Base(name) {
	case "git":
		if o.onPush != nil && slices.Contains(args, "push") {
			o.onPush()
		}
		switch {
		case slices.Equal(args, []string{"remote", "get-url", "origin"}):
			return []byte(githubs + "\n"), nil
		case args[0] == "clone":
			args = slices.Clone(args)
			if i := slices.Index(args, githubs); i >= 0 {
				args[i] = o.bare
			}
		}
		return command(ctx, dir, out, name, args...)
	case "gh":
		commit, _, _ := strings.Cut(what[strings.Index(what, "/commits/")+len("/commits/"):], "/")
		o.asked = append(o.asked, commit)
		return o.answer(commit)
	}
	switch args[0] {
	case "build":
		if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o700); err != nil {
			return nil, err
		}
		return nil, os.WriteFile(filepath.Join(dir, "bin", "reel"), []byte("program of "+o.gitIn(dir, "rev-parse", "HEAD")), 0o700)
	case "-n":
		return []byte("scripts/in-turn go test ./cmd/reel/\n"), nil
	}
	if o.mac != nil {
		return nil, o.mac()
	}
	return nil, nil
}

// answer is what GitHub says of a commit: the conclusion of its check, the status of one that has
// not ended, "absent" where it has none, "down" where GitHub does not answer, or the whole answer.
func (o *origin) answer(commit string) ([]byte, error) {
	state, ok := o.checks[commit]
	if !ok {
		state = o.github
	}
	status, conclusion := "completed", state
	switch {
	case state == "down":
		return nil, errors.New("exit status 1: gh: Service Unavailable (HTTP 503)")
	case state == "absent":
		return []byte(`{"check_runs":[]}`), nil
	case strings.HasPrefix(state, "{"):
		return []byte(state), nil
	case state == "queued" || state == "in_progress":
		status, conclusion = state, ""
	}
	return []byte("{\"check_runs\":[" + checkRun(1, commit, status, conclusion) + "]}"), nil
}

func checkRun(id int, commit, status, conclusion string) string {
	return fmt.Sprintf(`{"id":%d,"name":"checks","head_sha":%q,"status":%q,"conclusion":%q}`, id, commit, status, conclusion)
}

func (o *origin) did(what string) bool {
	return slices.ContainsFunc(o.ran, func(ran string) bool { return strings.HasPrefix(ran, what) })
}

func (o *origin) maker() maker {
	return maker{repo: o.repo, run: o.run, out: &o.said, forge: o.forge}
}

func (o *origin) make(data, kind string) error {
	o.t.Helper()
	o.said.Reset()
	return run(context.Background(), []string{kind, "--data", data}, o.maker())
}

func (o *origin) tags() string {
	return o.gitIn(o.bare, "for-each-ref", "--format=%(refname:short) %(objecttype)", "refs/tags")
}

func empty(t *testing.T, data string) {
	t.Helper()
	if entries, err := os.ReadDir(data); err != nil || len(entries) != 0 {
		t.Error("written:", entries, err)
	}
}

func TestWithNoReleaseStableDoesNothing(t *testing.T) {
	o := newOrigin(t)
	data := t.TempDir()
	// Tags that are not of a version count for nothing.
	for _, tag := range []string{"v1.2", "v1.2.3-rc1", "1.2.3", "next"} {
		o.tag(tag, "HEAD", false)
	}
	err := o.make(data, "stable")
	if err == nil || !strings.Contains(err.Error(), "Reel has no release yet") || !strings.Contains(err.Error(), "raises VERSION") || !strings.Contains(err.Error(), "make build") {
		t.Error(err)
	}
	if o.did("make") || len(o.asked) != 0 {
		t.Error(o.ran)
	}
	empty(t, data)
}

// A tag alone makes no release, and a newest tag that is none is not passed over for an older one.
func TestWhatIsNoRelease(t *testing.T) {
	for name, c := range map[string]struct {
		make func(o *origin)
		why  string
	}{
		"merged but never the tip of main": {func(o *origin) { o.tag("v0.2.0", o.merge("feature", numbered("0.2.0"), true), true) }, "main"},
		"not on main":                      {func(o *origin) { o.tag("v0.2.0", o.merge("feature", numbered("0.2.0"), false), true) }, "main"},
		"another number in VERSION":        {func(o *origin) { o.tag("v0.2.0", o.commit("x", numbered("0.3.0")), true) }, "VERSION"},
		"no section": {func(o *origin) {
			o.tag("v0.2.0", o.commit("x", map[string]string{"VERSION": "0.2.0\n"}), false)
		}, "CHANGELOG.md"},
		"an empty section": {func(o *origin) {
			o.tag("v0.2.0", o.commit("x", map[string]string{"VERSION": "0.2.0\n", "CHANGELOG.md": "## 0.2.0\n\n## 0.1.0\n- one\n"}), false)
		}, "CHANGELOG.md"},
	} {
		t.Run(name, func(t *testing.T) {
			o := newOrigin(t)
			o.release("0.1.0")
			c.make(o)
			data := t.TempDir()
			err := o.make(data, "stable")
			if err == nil || !strings.Contains(err.Error(), "v0.2.0") || !strings.Contains(err.Error(), c.why) {
				t.Error(err)
			}
			if o.did("make") {
				t.Error(o.ran)
			}
			empty(t, data)
		})
	}
}

// Stable is the release with the highest number, not the tip of main, with its notes beside it.
func TestStableTakesTheNewestRelease(t *testing.T) {
	o := newOrigin(t)
	o.tag("v0.9.0", o.commit("nine", numbered("0.9.0")), false)
	ten := o.commit("ten", map[string]string{"VERSION": "0.10.0\n", "CHANGELOG.md": "## 0.11.0\n- later\n## 0.10.0\n- ten\n## 0.9.0\n- nine\n"})
	o.tag("v0.10.0", ten, true)
	o.commit("past the release", map[string]string{"new": "x"})
	data := t.TempDir()
	if err := o.make(data, "stable"); err != nil {
		t.Fatal(err)
	}
	folder := local.Folder{Data: data}
	if s, ok, err := folder.Load(); !ok || err != nil || s.Current != ten {
		t.Fatal(s, ok, err)
	}
	b, err := folder.Read(ten)
	if err != nil || b.Release == nil || b.Release.Version != "0.10.0" || len(b.Release.News) != 2 || b.Release.News[0].Text != "- ten" {
		t.Fatalf("%+v %v", b.Release, err)
	}
	if program, err := os.ReadFile(filepath.Join(folder.Dir(ten), "reel")); err != nil || string(program) != "program of "+ten {
		t.Error(string(program), err)
	}
}

// Once stable is there a newer release is put among the builds, for the button, and one that lacks a
// check can be asked about again.
func TestANewerReleaseWaitsForTheButton(t *testing.T) {
	o := newOrigin(t)
	one := o.release("0.1.0")
	data := t.TempDir()
	folder := local.Folder{Data: data}
	if err := o.make(data, "stable"); err != nil {
		t.Fatal(err)
	}
	two := o.release("0.2.0")
	o.mac = func() error { return errors.New("a test failed") }
	if err := o.make(data, "stable"); err == nil || !strings.Contains(err.Error(), "make stable") {
		t.Fatal(err)
	}
	if b, err := folder.Read(two); err != nil || builds.Number(b) != "0.2.0" || b.Mac != builds.Failed {
		t.Fatalf("%+v %v", b, err)
	}
	o.mac, o.ran = nil, nil
	if err := o.make(data, "stable"); err != nil || !strings.Contains(o.said.String(), "This Mac") {
		t.Fatal(err, o.said.String())
	}
	if s, _, err := folder.Load(); err != nil || s.Current != one {
		t.Fatal(s, err)
	}
	if b, err := folder.Read(two); err != nil || len(builds.Missing(b)) != 0 {
		t.Fatalf("%+v %v", b, err)
	}
}

// A tag that was moved would give two builds one number.
func TestAMovedTagIsRefused(t *testing.T) {
	o := newOrigin(t)
	one := o.release("0.1.0")
	data := t.TempDir()
	if err := o.make(data, "stable"); err != nil {
		t.Fatal(err)
	}
	other := o.commit("again", map[string]string{"new": "x"})
	o.tag("v0.1.0", other, true)
	o.ran = nil
	if err := o.make(data, "stable"); err == nil || !strings.Contains(err.Error(), "another commit") || o.did("make") {
		t.Fatal(err, o.ran)
	}
	if list, err := (local.Folder{Data: data}).List(); err != nil || len(list) != 1 || list[0].Commit != one {
		t.Error(list, err)
	}
}

// A release made from an earlier commit than the build that runs would never be offered.
func TestAReleaseOlderThanTheBuildThatRunsIsNotBuilt(t *testing.T) {
	o := newOrigin(t)
	o.release("0.1.0")
	past := o.commit("past the release", map[string]string{"new": "x"})
	data := t.TempDir()
	if err := o.make(data, "next"); err != nil {
		t.Fatal(err)
	}
	if err := (local.Folder{Data: data}).Save(builds.State{Current: past}); err != nil {
		t.Fatal(err)
	}
	o.ran = nil
	if err := o.make(data, "stable"); err == nil || !strings.Contains(err.Error(), "next release") || o.did("make") {
		t.Error(err, o.ran)
	}
}

// What "make next" built is not built again to become a release, and "make next" goes on taking main
// and leaves the number where it is.
func TestABuildOfNextBecomesTheRelease(t *testing.T) {
	o := newOrigin(t)
	one := o.release("0.1.0")
	data := t.TempDir()
	folder := local.Folder{Data: data}
	if err := o.make(data, "next"); err != nil {
		t.Fatal(err)
	}
	if b, err := folder.Read(one); err != nil || b.Release != nil {
		t.Fatalf("%+v %v", b.Release, err)
	}
	if !strings.Contains(o.said.String(), "stable takes only a release") {
		t.Error(o.said.String())
	}
	// Next ran no tests, so stable builds and tests the commit, and keeps the program next runs.
	program := filepath.Join(folder.Dir(one), "reel")
	if err := os.WriteFile(program, []byte("next's program"), 0o700); err != nil {
		t.Fatal(err)
	}
	o.ran = nil
	if err := o.make(data, "stable"); err != nil || !o.did("make build") {
		t.Fatal(err, o.ran)
	}
	// A release's clone differs from origin's main in nothing: without ALL=1 no test would run.
	if !slices.Contains(o.ran, "make -n mac ALL=1") || !slices.Contains(o.ran, "make mac ALL=1") {
		t.Fatal("not the whole list:", o.ran)
	}
	if kept, err := os.ReadFile(program); err != nil || string(kept) != "next's program" {
		t.Error("the program was replaced:", string(kept), err)
	}
	if err := o.make(data, "next"); err != nil {
		t.Fatal(err)
	}
	if b, err := folder.Read(one); err != nil || b.Mac != builds.Passed || builds.Number(b) != "0.1.0" {
		t.Fatalf("%+v %v", b, err)
	}
	tip := o.commit("past the release", map[string]string{"new": "x"})
	if err := o.make(data, "next"); err != nil {
		t.Fatal(err)
	}
	if b, err := folder.Read(tip); err != nil || b.Release != nil {
		t.Fatalf("%+v %v", b.Release, err)
	}
}

// Another run that put the same commit there while this one tested it keeps its folder.
func TestABuildPutMeanwhileStays(t *testing.T) {
	o := newOrigin(t)
	one := o.release("0.1.0")
	data := t.TempDir()
	folder := local.Folder{Data: data}
	o.mac = func() error {
		dir := folder.Dir(one)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, "reel"), []byte("the other"), 0o700); err != nil {
			return err
		}
		return local.Describe(dir, builds.Build{Commit: one, GitHub: builds.Passed, Mac: builds.Unknown})
	}
	if err := o.make(data, "stable"); err != nil {
		t.Fatal(err)
	}
	program, err := os.ReadFile(filepath.Join(folder.Dir(one), "reel"))
	b, failed := folder.Read(one)
	if err != nil || failed != nil || string(program) != "the other" || builds.Number(b) != "0.1.0" || len(builds.Missing(b)) != 0 {
		t.Error(string(program), err, b, failed)
	}
}

// tagging runs the command of CI, told that the commit passed its checks in this run.
func (o *origin) tagging(checked string) error {
	o.t.Helper()
	o.said.Reset()
	o.ran, o.asked = nil, nil
	return run(context.Background(), []string{"tag", "--checked", checked}, o.maker())
}

func (o *origin) tip() string { o.t.Helper(); return o.git("rev-parse", "HEAD") }

// at is the tag of origin: its object and the commit it is on.
func (o *origin) at(tag string) (object, commit string) {
	o.t.Helper()
	return o.gitIn(o.bare, "rev-parse", "refs/tags/"+tag), o.gitIn(o.bare, "rev-parse", "refs/tags/"+tag+"^{commit}")
}

const bot = "github-actions[bot] <41898282+github-actions[bot]@users.noreply.github.com>"

// message is what an annotated tag of origin says and who made it.
func (o *origin) message(tag string) (text, by string) {
	o.t.Helper()
	said, err := command(context.Background(), o.bare, nil, "git", "cat-file", "tag", tag)
	if err != nil {
		o.t.Fatal(err)
	}
	head, text, _ := strings.Cut(string(said), "\n\n")
	_, by, _ = strings.Cut(head, "\ntagger ")
	return text, by[:strings.LastIndex(by, ">")+1]
}

// The tag stands on the merge that raised the number, with the notes that commit has of it, though
// more was merged since and the change log was edited; a changed line end is no raise; and a second
// run changes nothing.
func TestTagStandsOnTheMergeThatRaised(t *testing.T) {
	o := newOrigin(t)
	o.commit("before the raise", map[string]string{"a": "1"})
	o.merge("raise", map[string]string{"VERSION": "0.1.0\n", "CHANGELOG.md": "# Changes\n\n## 0.1.0\n\n- what 0.1.0 brings\n\n## 0.0.1\n\n- older\n"}, true)
	raised := o.tip()
	o.merge("said too late", map[string]string{"b": "1", "CHANGELOG.md": "# Changes\n\n## 0.1.0\n\n- added after\n"}, true)
	o.commit("line ends", map[string]string{"VERSION": "0.1.0\r\n"})
	o.merge("more", map[string]string{"c": "1"}, true)
	if err := o.tagging(o.tip()); err != nil {
		t.Fatal(err)
	}
	object, commit := o.at("v0.1.0")
	if commit != raised || o.tags() != "v0.1.0 tag" {
		t.Error("on", commit, "not", raised, o.tags())
	}
	if text, by := o.message("v0.1.0"); text != "Reel 0.1.0\n\n- what 0.1.0 brings\n" || by != bot {
		t.Errorf("%q by %q", text, by)
	}
	if !slices.Equal(o.asked, []string{raised}) || !o.did("gh api ") || len(o.api) != 0 || o.gh() != "" {
		t.Error("GitHub was asked about", o.asked, o.ran)
	}
	if err := o.tagging(o.tip()); err != nil {
		t.Fatal(err)
	}
	if again, _ := o.at("v0.1.0"); again != object || len(o.asked) != 0 || strings.Contains(strings.Join(o.ran, "\n"), "push") {
		t.Error("a second run:", again, o.asked, o.ran)
	}
}

func (o *origin) output() string {
	o.t.Helper()
	said, err := os.ReadFile(o.outputs)
	if err != nil {
		o.t.Fatal(err)
	}
	return string(said)
}

// The job that builds the program is told of a tag by the run that sent it, and of no tag of an earlier commit.
func TestTagSaysWhatItTagged(t *testing.T) {
	o := newOrigin(t)
	raised := o.commit("raise", numbered("0.1.0"))
	o.commit("past it", map[string]string{"new": "x"})
	if err := o.tagging(o.tip()); err != nil {
		t.Fatal(err)
	}
	want := "version=0.1.0\ncommit=" + raised + "\n"
	if got := o.output(); got != want {
		t.Errorf("%q, not %q", got, want)
	}
	if err := o.tagging(o.tip()); err != nil || o.output() != want {
		t.Errorf("a second run said more: %v %q", err, o.output())
	}
}

// The run of the released commit itself says the tag each time: it may be run again after the program could
// not be built, and a tag sent by hand, or whose sending was answered by nobody, has no other run.
func TestTagIsSaidByTheRunOfItsOwnCommit(t *testing.T) {
	o := newOrigin(t)
	raised := o.commit("raise", numbered("0.1.0"))
	said := "version=0.1.0\ncommit=" + raised + "\n"
	for _, want := range []string{said, said + said} {
		if err := o.tagging(raised); err != nil || o.output() != want {
			t.Errorf("%v %q, not %q", err, o.output(), want)
		}
	}
}

// A tag that nobody hears of would have no program, so none is made.
func TestTagWantsAPlaceForItsOutputs(t *testing.T) {
	for name, file := range map[string]func(t *testing.T) string{
		"not set":        func(*testing.T) string { return "" },
		"no such file":   func(t *testing.T) string { return filepath.Join(t.TempDir(), "missing") },
		"it is a folder": func(t *testing.T) string { return t.TempDir() },
	} {
		t.Run(name, func(t *testing.T) {
			o := newOrigin(t)
			o.commit("raise", numbered("0.1.0"))
			t.Setenv("GITHUB_OUTPUT", file(t))
			err := o.tagging(o.tip())
			if err == nil || !strings.Contains(err.Error(), "GITHUB_OUTPUT") {
				t.Error(err)
			}
			if o.tags() != "" || o.git("tag") != "" || strings.Contains(strings.Join(o.ran, "\n"), " push ") {
				t.Error("tagged all the same:", o.tags(), o.ran)
			}
		})
	}
}

// The commit of this run passed its checks, or the job would not have begun: GitHub is not asked.
func TestTagOfTheCommitOfThisRunAsksNobody(t *testing.T) {
	o := newOrigin(t)
	o.commit("raise", numbered("0.1.0"))
	o.github = "down"
	if err := o.tagging(o.tip()); err != nil {
		t.Fatal(err)
	}
	if _, commit := o.at("v0.1.0"); commit != o.tip() || len(o.asked) != 0 {
		t.Error(commit, o.asked)
	}
}

// An earlier commit is tagged only when GitHub says that its check passed. One that still runs is
// left to its own run, or to the next push.
func TestTagWaitsForTheCheckOfTheRaise(t *testing.T) {
	o := newOrigin(t)
	raised := o.commit("raise", numbered("0.1.0"))
	o.commit("past it", map[string]string{"new": "x"})
	for name, c := range map[string]struct {
		state  func(raised string) string
		tagged bool
		why    string
	}{
		"passed":        {func(string) string { return "success" }, true, ""},
		"queued":        {func(string) string { return "queued" }, false, ""},
		"running":       {func(string) string { return "in_progress" }, false, ""},
		"failed":        {func(string) string { return "failure" }, false, "failure"},
		"cancelled":     {func(string) string { return "cancelled" }, false, "cancelled"},
		"skipped":       {func(string) string { return "skipped" }, false, "skipped"},
		"never run":     {func(string) string { return "absent" }, false, "no run"},
		"not answering": {func(string) string { return "down" }, false, "Service Unavailable"},
		"of another commit": {func(string) string {
			return "{\"check_runs\":[" + checkRun(1, "2222", "completed", "success") + "]}"
		}, false, "no run"},
		"run again and failed": {func(r string) string {
			return "{\"check_runs\":[" + checkRun(2, r, "completed", "failure") + "," + checkRun(1, r, "completed", "success") + "]}"
		}, false, "failure"},
		"run again and passed": {func(r string) string {
			return "{\"check_runs\":[" + checkRun(1, r, "completed", "failure") + "," + checkRun(2, r, "completed", "success") + "]}"
		}, true, ""},
	} {
		t.Run(name, func(t *testing.T) {
			o.t = t
			// The case before this one may have tagged.
			if o.tags() != "" {
				o.gitIn(o.bare, "tag", "-d", "v0.1.0")
			}
			o.checks[raised] = c.state(raised)
			err := o.tagging(o.tip())
			if c.why == "" && err != nil || c.why != "" && (err == nil || !strings.Contains(err.Error(), c.why)) {
				t.Error(err)
			}
			if got := o.tags(); c.tagged != (got == "v0.1.0 tag") || !c.tagged && got != "" {
				t.Error("tags:", got)
			}
			if !slices.Equal(o.asked, []string{raised}) {
				t.Error("asked about", o.asked)
			}
		})
	}
}

func TestWhatTagRefuses(t *testing.T) {
	for name, c := range map[string]struct {
		make func(o *origin)
		why  string
	}{
		"no number":   {func(o *origin) { o.commit("x", map[string]string{"VERSION": "0.2\n"}) }, "VERSION"},
		"no notes":    {func(o *origin) { o.commit("x", map[string]string{"VERSION": "0.2.0\n"}) }, "CHANGELOG.md"},
		"a lower one": {func(o *origin) { o.release("0.3.0"); o.commit("x", numbered("0.2.0")) }, "0.3.0"},
		"0.0.0 after a release": {func(o *origin) {
			o.release("0.3.0")
			o.commit("x", map[string]string{"VERSION": "0.0.0\n"})
		}, "0.3.0"},
	} {
		t.Run(name, func(t *testing.T) {
			o := newOrigin(t)
			c.make(o)
			before := o.tags()
			if err := o.tagging(o.tip()); err == nil || !strings.Contains(err.Error(), c.why) || o.tags() != before {
				t.Error(err, o.tags())
			}
		})
	}
}

// A commit that was never the tip of main is no release, whatever it is said to have passed.
func TestTagRefusesACommitThatWasNeverTheTipOfMain(t *testing.T) {
	o := newOrigin(t)
	side := o.merge("raise", numbered("0.1.0"), true)
	if err := o.tagging(side); err == nil || !strings.Contains(err.Error(), "never the tip") || o.tags() != "" {
		t.Error(err, o.tags())
	}
}

// Before the first raise every push is green and tags nothing.
func TestTagOfNoReleaseYetDoesNothing(t *testing.T) {
	o := newOrigin(t)
	o.commit("work", map[string]string{"a": "1"})
	if err := o.tagging(o.tip()); err != nil || o.tags() != "" {
		t.Error(err, o.tags())
	}
}

// A number that has its tag is done with, wherever the tag stands: it is never moved.
func TestTagLeavesATagWhereItStands(t *testing.T) {
	for name, annotated := range map[string]bool{"annotated": true, "lightweight": false} {
		t.Run(name, func(t *testing.T) {
			o := newOrigin(t)
			o.commit("raise", numbered("0.1.0"))
			o.commit("past it", map[string]string{"new": "x"})
			o.tag("v0.1.0", o.tip(), annotated)
			object, _ := o.at("v0.1.0")
			if err := o.tagging(o.tip()); err != nil {
				t.Fatal(err)
			}
			if again, _ := o.at("v0.1.0"); again != object {
				t.Error("moved to", again)
			}
		})
	}
}

// Only origin's tags count, and only the new one is sent.
func TestTagAsksOriginAndSendsOneTag(t *testing.T) {
	o := newOrigin(t)
	start := o.tip()
	raised := o.commit("raise", numbered("0.1.0"))
	for _, stray := range []string{"v0.1.0", "v9.9.9", "mine"} {
		o.git("tag", "-a", "-m", "stray", stray, start)
	}
	o.git("config", "push.followTags", "true")
	if err := o.tagging(o.tip()); err != nil {
		t.Fatal(err)
	}
	if _, commit := o.at("v0.1.0"); commit != raised || o.tags() != "v0.1.0 tag" {
		t.Error(commit, o.tags())
	}
	if text, _ := o.message("v0.1.0"); !strings.Contains(text, "what 0.1.0 brings") {
		t.Error(text)
	}
}

// Another run may put the tag between the reading and the push: on the same commit that is what was
// wanted, on another one it stays where it is and the run is red.
func TestTagPutMeanwhile(t *testing.T) {
	for name, same := range map[string]bool{"on the same commit": true, "on another commit": false} {
		t.Run(name, func(t *testing.T) {
			o := newOrigin(t)
			start := o.tip()
			raised := o.commit("raise", numbered("0.1.0"))
			on := raised
			if !same {
				on = start
			}
			var rival string
			o.onPush = func() {
				o.onPush = nil
				o.gitIn(o.bare, "-c", "user.name=Rival", "-c", "user.email=rival@example.invalid", "tag", "-a", "-m", "the other run", "v0.1.0", on)
				rival, _ = o.at("v0.1.0")
			}
			// Of a later push too: no other run may hear of the tag.
			err := o.tagging(o.commit("past it", map[string]string{"new": "x"}))
			if same && err != nil || !same && (err == nil || !strings.Contains(err.Error(), "rejected")) {
				t.Error(err)
			}
			if object, _ := o.at("v0.1.0"); rival == "" || object != rival {
				t.Error("moved:", object, rival)
			}
			// It may have been this very run, whose push nobody answered: better built twice than never.
			if said := o.output(); (said != "") != same {
				t.Errorf("said %q", said)
			}
			reads := 0
			for _, ran := range o.ran {
				if strings.Contains(ran, "ls-remote") {
					reads++
				}
			}
			if reads != 2 {
				t.Error("origin was read", reads, "times:", o.ran)
			}
		})
	}
}

// What origin says when it refuses the tag stands in the job's log.
func TestTagThatOriginRefuses(t *testing.T) {
	o := newOrigin(t)
	o.commit("raise", numbered("0.1.0"))
	if err := os.WriteFile(filepath.Join(o.bare, "hooks", "pre-receive"), []byte("#!/bin/sh\necho 'without workflows permission' >&2\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := o.tagging(o.tip()); err == nil || !strings.Contains(err.Error(), "without workflows permission") || o.tags() != "" {
		t.Error(err, o.tags())
	}
}

// In a shallow checkout the oldest commit it has would seem to have raised the number.
func TestTagRefusesAShallowCheckout(t *testing.T) {
	o := newOrigin(t)
	o.commit("raise", numbered("0.1.0"))
	o.commit("past it", map[string]string{"new": "x"})
	shallow := filepath.Join(t.TempDir(), "shallow")
	o.gitIn(o.repo, "clone", "--quiet", "--depth", "1", "file://"+o.bare, shallow)
	o.repo = shallow
	if err := o.tagging(o.tip()); err == nil || !strings.Contains(err.Error(), "fetch-depth: 0") || o.tags() != "" {
		t.Error(err, o.tags())
	}
}

// Only CI tags: not a person and not an agent on a Mac.
func TestTagOutsideGitHubActionsIsRefused(t *testing.T) {
	o := newOrigin(t)
	o.commit("raise", numbered("0.1.0"))
	for _, value := range []string{"", "false"} {
		t.Setenv("GITHUB_ACTIONS", value)
		if err := o.tagging(o.tip()); err == nil || !strings.Contains(err.Error(), "GitHub Actions") || o.tags() != "" || len(o.ran) != 0 {
			t.Error(value, err, o.tags(), o.ran)
		}
	}
}

func TestTagWantsTheCheckedCommit(t *testing.T) {
	o := newOrigin(t)
	o.commit("raise", numbered("0.1.0"))
	for _, args := range [][]string{{"tag"}, {"tag", "--checked", ""}, {"tag", "--checked", "0000000000000000000000000000000000000000"}} {
		if err := run(context.Background(), args, o.maker()); err == nil || o.tags() != "" {
			t.Error(args, err, o.tags())
		}
	}
}

// "make stable" takes what CI tagged, with the notes of its number.
func TestStableTakesWhatCITagged(t *testing.T) {
	o := newOrigin(t)
	o.merge("raise", numbered("0.1.0"), true)
	raised := o.tip()
	o.commit("past it", map[string]string{"new": "x"})
	if err := o.tagging(o.tip()); err != nil {
		t.Fatal(err)
	}
	// CI asks with its job's token, never as an account.
	if len(o.api) != 0 || o.gh() != "" {
		t.Error("tag asked for an account:", o.api, o.gh())
	}
	o.ran = nil
	data := t.TempDir()
	if err := o.make(data, "stable"); err != nil {
		t.Fatal(err)
	}
	b, err := (local.Folder{Data: data}).Read(raised)
	if err != nil || b.Release == nil || b.Release.Version != "0.1.0" || len(b.Release.News) != 1 || b.Release.News[0].Text != "- what 0.1.0 brings" {
		t.Fatalf("%+v %v", b.Release, err)
	}
	if o.did("gh ") || !slices.Contains(o.api, "/repos/o/r/commits/"+raised+"/check-runs") ||
		slices.ContainsFunc(o.authorization, func(a string) bool { return a != "Bearer "+namedToken }) {
		t.Error("stable asks as this clone's account:", o.ran, o.api)
	}
	// The clone asks for the access of this clone's account too, never the one gh has active.
	i := slices.IndexFunc(o.ran, func(ran string) bool { return strings.HasPrefix(ran, "git clone ") })
	key := "-c credential.https://github.com.helper="
	if i < 0 || !strings.Contains(o.ran[i], key+" "+key+"!") || !strings.Contains(o.ran[i], "auth token --hostname github.com --user "+namedLogin+")") || !strings.Contains(o.ran[i], " "+githubs+" ") {
		t.Error("the clone of stable:", o.ran)
	}
}

// Two runs of one commit at once, as "make next" while "make stable" tests: neither takes away what
// the other builds in.
func TestTwoRunsOfOneCommit(t *testing.T) {
	o := newOrigin(t)
	one := o.release("0.1.0")
	data := t.TempDir()
	o.mac = func() error {
		o.mac = nil
		return run(context.Background(), []string{"next", "--data", data}, maker{repo: o.repo, run: o.run, out: io.Discard, forge: o.forge})
	}
	if err := o.make(data, "stable"); err != nil {
		t.Fatal(err)
	}
	folder := local.Folder{Data: data}
	b, err := folder.Read(one)
	// The next that ran meanwhile tested nothing, and takes nothing back.
	if _, missing := folder.Program(one); err != nil || missing != nil || builds.Number(b) != "0.1.0" || b.Mac != builds.Passed {
		t.Error(b, err, missing)
	}
	if entries, err := os.ReadDir(folder.Builds()); err != nil || len(entries) != 1 {
		t.Error("left behind:", entries, err)
	}
}

// commitOnly commits on the branch that is checked out and sends nothing.
func (o *origin) commitOnly(subject string) {
	o.t.Helper()
	o.clock()
	o.git("commit", "--quiet", "--allow-empty", "-m", subject)
}

func mustRemove(t *testing.T, path string) {
	t.Helper()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
}
