package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/store/sqlite"
	"github.com/fapost-reel/reel/adapters/tasks/jig"
	"github.com/fapost-reel/reel/domain/attach"
	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/jigformat/jigtest"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/workspace"
	"github.com/fapost-reel/reel/internal/prepared"
)

// jigsProject is a repository with the Jig of jigtest installed, and this repository's own knowledge,
// specifications, settings and hooks, committed on main.
func jigsProject(t *testing.T) string {
	t.Helper()
	here, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for name := range strings.SplitSeq(gitOut(t, here, nil, "ls-files", "-z", "--",
		".ai/knowledge", ".ai/specs", ".ai/config.yaml", ".ai/profiles", ".ai/verify", ".claude/hooks",
		"CLAUDE.md", ".gitignore", ".gitattributes"), "\x00") {
		if name = strings.TrimSpace(name); name == "" {
			continue
		}
		from := filepath.Join(here, name)
		info, err := os.Stat(from)
		if err != nil {
			t.Fatal(err)
		}
		content, err := os.ReadFile(from)
		at := filepath.Join(root, name)
		if err = errors.Join(err, os.MkdirAll(filepath.Dir(at), 0o755), os.WriteFile(at, content, info.Mode())); err != nil {
			t.Fatal(err)
		}
	}
	jigtest.Install(t, root)
	gitOut(t, root, nil, "init", "-q", "-b", "main")
	// Else git packs so many new files in the background, while the test removes the folder.
	if err := prepared.Quiet(filepath.Join(root, ".git")); err != nil {
		t.Fatal(err)
	}
	commitIn(t, root, "a project with Jig")
	return root
}

// openInUse are the tasks of projectInUse that are open, in the order of their ids.
var openInUse = []string{"ended", "lapsed", "parked", "paused", "taken"}

// projectInUse is a project Jig was at work in: queued tasks that sessions hold or held, a paused one, one parked on the
// staging flow, and two worktrees, the folder of one already deleted.
func projectInUse(t *testing.T) string {
	t.Helper()
	root := jigsProject(t)
	put(t, filepath.Join(root, ".ai/config.yaml"), "git.flow: staging\ngit.staging_branch: dev\n")
	commitIn(t, root, "the staging flow")
	gitOut(t, root, nil, "update-ref", "refs/remotes/origin/main", "HEAD")
	trees := t.TempDir()
	for _, name := range []string{"stays", "gone"} {
		gitOut(t, root, nil, "worktree", "add", "-q", "-b", "task/"+name, filepath.Join(trees, name))
	}
	if err := os.RemoveAll(filepath.Join(trees, "gone")); err != nil {
		t.Fatal(err)
	}
	tasks := jig.Tasks{Now: time.Now}
	for _, id := range openInUse {
		made := nodes.NewTask{ID: id, Title: id, Goal: "A goal.", Class: process.T1}
		if err := errors.Join(tasks.Create(root, made), tasks.Enqueue(root, id, 2)); err != nil {
			t.Fatal(err)
		}
	}
	record := "checkout: " + root + "\nsince: 2026-10-30T15:09:12Z\n"
	for id, more := range map[string]string{"taken": "", "ended": "ended: 2026-10-30T16:00:00Z\n", "lapsed": ""} {
		put(t, filepath.Join(root, ".ai/runtime/taken", id, "s1"), record+more)
	}
	old := time.Now().Add(-13 * time.Hour)
	if err := os.Chtimes(filepath.Join(root, ".ai/runtime/taken/lapsed/s1"), old, old); err != nil {
		t.Fatal(err)
	}
	amend := func(id, was, now string) {
		t.Helper()
		at := filepath.Join(root, ".ai/workspace/tasks", id, "state")
		content, err := os.ReadFile(at)
		if err != nil || !strings.Contains(string(content), was) {
			t.Fatalf("%s: %v\n%s", id, err, content)
		}
		put(t, at, strings.Replace(string(content), was, now, 1))
	}
	amend("paused", "status: active\n", "status: active\npaused: true\n")
	amend("parked", "status: active\n", "status: ready\nbranch: task/parked\npr_url: https://example.invalid/1\n")
	put(t, filepath.Join(root, ".ai/runtime/forge-cache"), "task/parked\tdev\tmerged\t-\t1\t-\thttps://example.invalid/1\n")
	return root
}

// A task a session of Jig holds does not keep the command from showing its plan.
func TestAttachShowsItsPlanOfAProjectInUse(t *testing.T) {
	t.Parallel()
	said, err := move(t, projectInUse(t), t.TempDir(), "n\n", false)
	if !errors.Is(err, errNo) || !strings.Contains(said, "  "+strings.Join(openInUse, "\n  ")+"\n") {
		t.Errorf("%v\n%s", err, said)
	}
}

func commitIn(t *testing.T, root, message string) {
	t.Helper()
	gitOut(t, root, nil, "add", "-A")
	gitOut(t, root, nil, "-c", "user.name=Ada", "-c", "user.email=ada@example.invalid", "commit", "-qm", message)
}

// move runs one of the commands with what a person types.
func move(t *testing.T, root, data, typed string, detach bool) (string, error) {
	t.Helper()
	var out output
	err := moving{detach: detach, folder: root, records: []string{data}, in: strings.NewReader(typed), out: &out, person: true}.run(t.Context())
	return out.String(), err
}

func branches(t *testing.T, root string) string {
	t.Helper()
	return gitOut(t, root, nil, "for-each-ref", "--format=%(refname)", "refs/heads/reel")
}

// ownData is everything of a project that is its own: what a move leaves alone to the byte.
func ownData(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, dir := range []string{".ai/knowledge", ".ai/specs", ".ai/workspace", ".ai/runtime/queue", ".ai/config.yaml"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, e os.DirEntry, err error) error {
			if err != nil || e.IsDir() {
				return err
			}
			content, err := os.ReadFile(path)
			out[path] = string(content)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return out
}

func sameData(t *testing.T, when string, was, now map[string]string) {
	t.Helper()
	for path, content := range was {
		if now[path] != content {
			t.Errorf("%s: %s is another", when, path)
		}
	}
	if len(was) != len(now) {
		t.Errorf("%s: %d files of data, not %d", when, len(now), len(was))
	}
}

// Attach, work, detach: Jig is as clean as before, and the project's data is the same to the byte.
// It takes long: Jig is started three times and git copies its 3 MB.
func TestAttachWorkDetachLeavesJigClean(t *testing.T) {
	t.Parallel()
	root, home, data := jigsProject(t), t.TempDir(), t.TempDir()
	was, ok := jigIn(t, root, home, "status")
	if !ok || !strings.Contains(was, "drift: 0 modified, 0 missing") {
		t.Fatalf("before:\n%s", was)
	}
	tree := gitOut(t, root, nil, "rev-parse", "HEAD^{tree}")
	tasks := jig.Tasks{Now: time.Now}
	made := nodes.NewTask{ID: "one", Title: "One", Goal: "A goal.", Class: process.T1}
	if err := errors.Join(tasks.Create(root, made), tasks.Enqueue(root, "one", 2)); err != nil {
		t.Fatal(err)
	}
	// What a newer Jig may write.
	for file, line := range map[string]string{".ai/workspace/tasks/one/state": "from_tomorrow: 1\n", ".ai/runtime/queue": "omen\tone\tx\n"} {
		at := filepath.Join(root, file)
		content, err := os.ReadFile(at)
		if err == nil {
			err = os.WriteFile(at, append(content, line...), 0o644)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	before := ownData(t, root)

	said, err := move(t, root, data, "y\n", false)
	if err != nil {
		t.Fatalf("%v\n%s", err, said)
	}
	for _, part := range []string{"Jig stops working for everyone", ".claude/skills/", "Open tasks", "one"} {
		if !strings.Contains(said, part) {
			t.Errorf("not said: %q\n%s", part, said)
		}
	}
	gitOut(t, root, nil, "merge", "-q", "--ff-only", "reel/attach")
	sameData(t, "attached", before, ownData(t, root))
	for _, name := range []string{".ai/scripts", ".ai/manifest", ".claude/skills/jig-task", ".codex/skills/jig-task"} {
		if _, err := os.Lstat(filepath.Join(root, name)); err == nil {
			t.Errorf("%s is still there", name)
		}
	}
	if _, err := move(t, root, data, "y\n", false); err == nil {
		t.Error("attached twice")
	}

	// Work: a commit of the team's, and the task closed by Reel.
	put(t, filepath.Join(root, "code.txt"), "work\n")
	commitIn(t, root, "work")
	if err := tasks.Close(root, "one"); err != nil {
		t.Fatal(err)
	}
	before = ownData(t, root)
	if said, err = move(t, root, data, "y\n", true); err != nil {
		t.Fatalf("%v\n%s", err, said)
	}
	gitOut(t, root, nil, "merge", "-q", "--ff-only", "reel/detach")
	sameData(t, "detached", before, ownData(t, root))
	gitOut(t, root, nil, "rm", "-q", "code.txt")
	commitIn(t, root, "the work taken out")
	if now := gitOut(t, root, nil, "rev-parse", "HEAD^{tree}"); now != tree {
		t.Errorf("the files are others:\n%s", gitOut(t, root, nil, "diff", "--stat", tree, now))
	}
	// The one thing new is the task that was finished in between.
	now, ok := jigIn(t, root, home, "status")
	if now = regexp.MustCompile(`(?m)^(\(1 finished; |next: none ).*\n`).ReplaceAllString(now, ""); !ok || now != was {
		t.Errorf("jig status before:\n%s\nafter:\n%s", was, now)
	}
	if listed, _ := jigIn(t, root, home, "task", "list", "--all"); !regexp.MustCompile(`one\b.*consolidated`).MatchString(listed) {
		t.Errorf("jig task list:\n%s", listed)
	}
}

func TestANoLeavesTheProjectAsItWas(t *testing.T) {
	t.Parallel()
	root, data := jigsProject(t), t.TempDir()
	for _, name := range []string{".claude/skills/jig-task/SKILL.md", ".ai/scripts/jig-check-hook"} {
		content, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		// An escape that would clear the person's screen, and hide what goes.
		put(t, filepath.Join(root, name), string(content)+"an edit of ours \x1b[2J\u202e\n")
	}
	commitIn(t, root, "edits")
	head := gitOut(t, root, nil, "rev-parse", "HEAD")
	for typed, asked := range map[string]int{"": 1, "n\n": 1, "\n": 1, "y": 1, "y\nno\n": 2, "y\ny\n": 2, "y\ny\nn\n": 2} {
		said, err := move(t, root, data, typed, false)
		if !errors.Is(err, errNo) {
			t.Errorf("%q: %v", typed, err)
		}
		if n := strings.Count(said, "Let it go?"); n != asked {
			t.Errorf("%q: %d questions", typed, n)
		}
		if !strings.Contains(said, `+an edit of ours \x1b[2J\u202e`) || strings.ContainsAny(said, "\x1b\u202e") {
			t.Errorf("%q: the edit is shown as\n%s", typed, said)
		}
	}
	if got := branches(t, root); got != "" || gitOut(t, root, nil, "rev-parse", "HEAD") != head || gitOut(t, root, nil, "status", "--porcelain") != "" {
		t.Errorf("something changed: %q", got)
	}
	if _, err := move(t, root, data, "y\ny\ny\n", false); err != nil || branches(t, root) == "" {
		t.Errorf("with every yes: %v", err)
	}
}

// Nobody at a terminal: the plan is shown and nothing is made, whatever stands on the input.
func TestWithoutAPersonNothingIsMade(t *testing.T) {
	t.Parallel()
	root := jigsProject(t)
	data := t.TempDir()
	var out output
	err := moving{folder: root, records: []string{data}, in: strings.NewReader("y\ny\ny\n"), out: &out}.run(t.Context())
	if !errors.Is(err, errNoPerson) || !strings.Contains(out.String(), ".claude/skills/") {
		t.Errorf("%v\n%s", err, out.String())
	}
	if strings.Contains(out.String(), "Will not work here") {
		t.Errorf("a limit of a project that has none:\n%s", out.String())
	}
	put(t, filepath.Join(root, ".ai/scripts/jig-check-hook"), "ours\n")
	commitIn(t, root, "an edit")
	gitOut(t, root, nil, "update-index", "--add", "--cacheinfo", "160000,"+strings.TrimSpace(gitOut(t, root, nil, "rev-parse", "HEAD"))+",lib\x1b[2J")
	gitOut(t, root, nil, "-c", "user.name=Ada", "-c", "user.email=ada@example.invalid", "commit", "-qm", "a submodule")
	code, said, errs := reel("attach", root, "--data", data)
	if code != 1 || !strings.Contains(errs, "needs a person") || !strings.Contains(said, "+ours") {
		t.Errorf("%d %s\n%s", code, errs, said)
	}
	if !strings.Contains(said, "Will not work here:\n  Submodules. ") || !strings.Contains(said, `"lib\x1b[2J"`) || strings.Contains(said, "\x1b") {
		t.Errorf("the submodule is said as\n%s", said)
	}
	if got := branches(t, root); got != "" {
		t.Error(got)
	}
	if code, _, _ := reel("detach", root, root, "--data", data); code != 2 {
		t.Errorf("two folders: %d", code)
	}
}

func TestReelsOwnWorkHoldsAMoveBack(t *testing.T) {
	t.Parallel()
	root, data := jigsProject(t), t.TempDir()
	store, err := sqlite.Open(t.Context(), data)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	set := func(p nodes.Project) {
		t.Helper()
		if err := store.Write(t.Context(), func(tx nodes.Tx) error { return tx.UpdateProject(p) }); err != nil {
			t.Fatal(err)
		}
	}
	p := nodes.Project{ID: "p", Path: root, Autopilot: nodes.Off, Reach: "ask", Parallel: 1, ChecksWait: 30, Depth: process.Full, Access: "closed", Conversations: "one"}
	if err := store.Write(t.Context(), func(tx nodes.Tx) error { return tx.InsertProject(p) }); err != nil {
		t.Fatal(err)
	}
	p.Autopilot = nodes.Free
	set(p)
	if _, err := move(t, root, data, "y\n", true); err == nil || !strings.Contains(err.Error(), "autopilot is on") {
		t.Errorf("with the autopilot on: %v", err)
	}
	// Git may run what a check changed: it is not started.
	p.Autopilot, p.Tampered = nodes.Off, ".git/config"
	set(p)
	t.Cleanup(func() { workspace.ReleaseGit(root) })
	said, err := move(t, root, data, "y\n", false)
	if !errors.Is(err, workspace.ErrGitHeld) || said != "" {
		t.Errorf("held: %v %s", err, said)
	}
	broken := t.TempDir()
	put(t, filepath.Join(broken, sqlite.File), "not a database, and long enough to be taken for one")
	if _, err := move(t, root, broken, "y\n", false); err == nil || !strings.Contains(err.Error(), "not known") {
		t.Errorf("with records nobody can read: %v", err)
	}
}

func TestATaskGoesOverWithNoRunUnderWay(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		of     sqlite.Standing
		detach bool
		why    string
	}{
		{sqlite.Standing{Autopilot: "off", Unfinished: []string{"one"}}, true, "unfinished runs here: one"},
		{sqlite.Standing{Autopilot: "stops"}, true, "autopilot is on"},
		{sqlite.Standing{Autopilot: "off"}, true, ""},
		{sqlite.Standing{Autopilot: "free", Unfinished: []string{"one"}}, false, ""},
	} {
		err := moving{detach: c.detach}.may(c.of)
		if c.why == "" && err != nil || c.why != "" && (err == nil || !strings.Contains(err.Error(), c.why)) {
			t.Errorf("%+v: %v", c, err)
		}
	}
}

// An error quotes the project's files too.
func TestAnErrorDoesNotDriveTheTerminal(t *testing.T) {
	t.Parallel()
	root, data := jigsProject(t), t.TempDir()
	put(t, filepath.Join(root, ".codex/config.toml"), "mcp_servers = \"\x1b[2J\"\n")
	commitIn(t, root, "a file of ours")
	if code, _, errs := reel("attach", root, "--data", data); code != 1 || strings.Contains(errs, "\x1b") || !strings.Contains(errs, `\x1b[2J`) {
		t.Errorf("%d %q", code, errs)
	}
}

func TestAnotherFormatIsRefused(t *testing.T) {
	t.Parallel()
	root, data := jigsProject(t), t.TempDir()
	put(t, filepath.Join(root, ".ai/runtime/queue"), "# jig queue 9\n")
	if _, err := move(t, root, data, "y\n", false); err == nil {
		t.Error("a queue of another format was taken")
	}
	put(t, filepath.Join(root, ".ai/runtime/queue"), "# jig queue 1\n")
	at := filepath.Join(root, jigformat.ManifestPath)
	content, err := os.ReadFile(at)
	if err != nil {
		t.Fatal(err)
	}
	put(t, at, strings.Replace(string(content), "jig.version: 1.", "jig.version: 2.", 1))
	commitIn(t, root, "another Jig")
	if _, err := move(t, root, data, "y\n", false); !errors.Is(err, jigformat.ErrUnknownFormat) || branches(t, root) != "" {
		t.Errorf("%v", err)
	}
}

// A folder without Jig is connected on the page alone: the documents are agreed to there.
func TestTheCommandConnectsNoFolderWithoutJig(t *testing.T) {
	t.Parallel()
	root := bareProject(t)
	said, err := move(t, root, t.TempDir(), "y\n", false)
	if !errors.Is(err, attach.ErrNoJig) || !strings.Contains(fmt.Sprint(err), "Connect project") || branches(t, root) != "" {
		t.Errorf("%v\n%s", err, said)
	}
}
