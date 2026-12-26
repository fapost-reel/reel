package main

// The rules of a release are tried on real git with an origin of its own; make and GitHub alone are
// answered for. Nothing here reaches another origin than the one in the test's folder.

import (
	"bytes"
	"context"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/adapters/builds/local"
	"github.com/fapost-reel/reel/domain/builds"
)

type origin struct {
	t *testing.T
	// bare is the origin, repo the clone the commands are run in.
	bare, repo string
	// github is what the check comes to, mac what the tests of this Mac do.
	github string
	mac    func() error
	// typed is what the person types when asked, after before, which runs first.
	typed    string
	noTyping bool
	before   func()
	asked    []string
	ran      []string
	said     bytes.Buffer
	when     int
}

func newOrigin(t *testing.T) *origin {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	o := &origin{t: t, bare: filepath.Join(dir, "origin.git"), repo: filepath.Join(dir, "repo"), github: "success"}
	o.gitIn(dir, "init", "--quiet", "--bare", "--initial-branch", "main", o.bare)
	o.gitIn(dir, "clone", "--quiet", o.bare, o.repo)
	o.git("symbolic-ref", "HEAD", "refs/heads/main")
	o.git("config", "user.name", "A Person")
	o.git("config", "user.email", "person@example.invalid")
	if url := o.git("remote", "get-url", "origin"); url != o.bare {
		t.Fatal("the origin of the test is", url)
	}
	o.commit("start", map[string]string{"VERSION": "0.0.0\n", "CHANGELOG.md": "# Changes\n"})
	return o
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
		return command(ctx, dir, out, name, args...)
	case "jig":
		commit, _, _ := strings.Cut(what[strings.Index(what, "/commits/")+len("/commits/"):], "/")
		return []byte(`{"check_runs":[{"id":1,"name":"checks","head_sha":"` + commit + `","status":"completed","conclusion":"` + o.github + `"}]}`), nil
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

func (o *origin) did(what string) bool {
	return slices.ContainsFunc(o.ran, func(ran string) bool { return strings.HasPrefix(ran, what) })
}

func (o *origin) maker() maker {
	return maker{repo: o.repo, run: o.run, out: &o.said, ask: func(prompt string) (string, error) {
		o.asked = append(o.asked, prompt)
		if o.before != nil {
			o.before()
		}
		if o.noTyping {
			return "", errors.New("there is no terminal")
		}
		return o.typed, nil
	}}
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
	if err == nil || !strings.Contains(err.Error(), "Reel has no release yet") || !strings.Contains(err.Error(), "make release") || !strings.Contains(err.Error(), "make build") {
		t.Error(err)
	}
	if o.did("make") || o.did("jig") {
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
	o.ran = nil
	if err := o.make(data, "stable"); err != nil || o.did("make build") {
		t.Fatal(err, o.ran)
	}
	if err := o.make(data, "next"); err != nil {
		t.Fatal(err)
	}
	if b, err := folder.Read(one); err != nil || builds.Number(b) != "0.1.0" {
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

func (o *origin) releasing(args ...string) error {
	o.t.Helper()
	o.said.Reset()
	return run(context.Background(), append([]string{"release"}, args...), o.maker())
}

// The tag is put only by a person who types the number, and it is the only thing sent.
func TestMakeReleaseTagsOnTheTypedNumber(t *testing.T) {
	o := newOrigin(t)
	o.commit("before the raise", map[string]string{"a": "1"})
	o.merge("raise", numbered("0.1.0"), true)
	o.merge("said too late", map[string]string{"b": "1"}, true)
	tip := o.git("rev-parse", "HEAD")
	// A tag the person has locally is not sent along.
	o.git("tag", "mine")
	o.noTyping = true
	if err := o.releasing(); err == nil || o.tags() != "" {
		t.Fatal(err, o.tags())
	}
	o.noTyping = false
	for _, typed := range []string{"", "y", "v0.1.0", "0.1.1"} {
		o.typed = typed
		if err := o.releasing(); err == nil || o.tags() != "" {
			t.Fatal(typed, err, o.tags())
		}
	}
	o.typed, o.ran = "0.1.0", nil
	if err := o.releasing(); err != nil {
		t.Fatal(err)
	}
	said := o.said.String()
	for _, want := range []string{"0.1.0", tip, "what 0.1.0 brings", "said too late"} {
		if !strings.Contains(said, want) {
			t.Errorf("%q is not said:\n%s", want, said)
		}
	}
	if strings.Contains(said, "before the raise") {
		t.Error("what came before the raise is in its notes:", said)
	}
	if got := o.tags(); got != "v0.1.0 tag" {
		t.Error(got)
	}
	if got := o.gitIn(o.bare, "rev-parse", "v0.1.0^{commit}"); got != tip {
		t.Error(got)
	}
	if got := o.gitIn(o.bare, "tag", "-l", "--format=%(contents) by %(taggername)", "v0.1.0"); !strings.Contains(got, "Reel 0.1.0") || !strings.Contains(got, "what 0.1.0 brings") || !strings.Contains(got, "by A Person") {
		t.Error(got)
	}
	// Both the clone and the push ask for the access of this clone's account, never the one gh has active.
	for _, what := range []string{" clone ", " push "} {
		i := slices.IndexFunc(o.ran, func(ran string) bool { return strings.Contains(ran, what) })
		if i < 0 || !strings.Contains(o.ran[i], "-c credential.helper= -c credential.helper=!cd '") || !strings.Contains(o.ran[i], ".ai/scripts/jig gh auth git-credential") {
			t.Error(what, o.ran)
		} else if what == " push " && !strings.HasSuffix(o.ran[i], "push origin refs/tags/v0.1.0") {
			t.Error(o.ran[i])
		}
	}
	if err := o.releasing(); err == nil || o.tags() != "v0.1.0 tag" {
		t.Error("released twice", err)
	}
}

func TestWhatMakeReleaseRefuses(t *testing.T) {
	for name, c := range map[string]struct {
		make func(o *origin) []string
		why  string
	}{
		"a check that failed": {func(o *origin) []string { o.commit("x", numbered("0.2.0")); o.github = "failure"; return nil }, "checks"},
		"not on main": {func(o *origin) []string {
			return []string{"--commit", o.merge("feature", numbered("0.2.0"), true)}
		}, "main"},
		"no number yet": {func(o *origin) []string { o.commit("x", map[string]string{"VERSION": "0.0.0\n"}); return nil }, "VERSION"},
		"no notes":      {func(o *origin) []string { o.commit("x", map[string]string{"VERSION": "0.2.0\n"}); return nil }, "CHANGELOG.md"},
		"a number that is not higher": {func(o *origin) []string {
			o.tag("v0.3.0", "HEAD", false)
			o.commit("x", numbered("0.2.0"))
			return nil
		}, "v0.3.0"},
	} {
		t.Run(name, func(t *testing.T) {
			o := newOrigin(t)
			args := c.make(o)
			before := o.tags()
			o.typed = "0.2.0"
			if err := o.releasing(args...); err == nil || !strings.Contains(err.Error(), c.why) || len(o.asked) != 0 || o.tags() != before {
				t.Error(err, o.asked, o.tags())
			}
		})
	}
}

// An earlier tip of main may be released, and a tag another put meanwhile is not overwritten.
func TestMakeReleaseOfAnEarlierCommit(t *testing.T) {
	o := newOrigin(t)
	raised := o.commit("raise", numbered("0.1.0"))
	o.commit("past it", numbered("0.2.0"))
	o.typed = "0.1.0"
	o.before = func() { o.tag("v0.1.0", "HEAD", false); o.git("tag", "-d", "v0.1.0") }
	if err := o.releasing("--commit", raised); err == nil || o.tags() != "v0.1.0 commit" {
		t.Fatal(err, o.tags())
	}
	o.gitIn(o.bare, "tag", "-d", "v0.1.0")
	o.before = nil
	if err := o.releasing("--commit", raised[:10]); err != nil {
		t.Fatal(err)
	}
	if got := o.gitIn(o.bare, "rev-parse", "v0.1.0^{commit}"); got != raised {
		t.Error(got)
	}
}

// Only a terminal is asked: a script or an agent gets a refusal, not a release.
func TestNoTerminalNoAnswer(t *testing.T) {
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer read.Close()
	if _, err := write.WriteString("0.1.0\n"); err != nil {
		t.Fatal(err)
	}
	write.Close()
	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()
	for name, in := range maps.All(map[string]*os.File{"a pipe": read, "nothing": null}) {
		if typed, err := terminal(in, io.Discard)("Type: "); err == nil {
			t.Errorf("%s answered %q", name, typed)
		}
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
		return run(context.Background(), []string{"next", "--data", data}, maker{repo: o.repo, run: o.run, out: io.Discard})
	}
	if err := o.make(data, "stable"); err != nil {
		t.Fatal(err)
	}
	folder := local.Folder{Data: data}
	b, err := folder.Read(one)
	if _, missing := folder.Program(one); err != nil || missing != nil || builds.Number(b) != "0.1.0" {
		t.Error(b, err, missing)
	}
	if entries, err := os.ReadDir(folder.Builds()); err != nil || len(entries) != 1 {
		t.Error("left behind:", entries, err)
	}
}
