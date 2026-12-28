package git

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/attach"
	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/internal/prepared"
)

// runGit is git of a person in a folder.
func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("/usr/bin/env", append([]string{"git"}, args...)...)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + realPath, "HOME=" + dir, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null"}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// realPath is the PATH before a test puts a git of its own in front.
var realPath = os.Getenv("PATH")

func lay(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		at := filepath.Join(root, name)
		if err := errors.Join(os.MkdirAll(filepath.Dir(at), 0o755), os.WriteFile(at, []byte(content), 0o644)); err != nil {
			t.Fatal(err)
		}
	}
}

const jigsPart = "<!-- jig:begin -->\nUse jig.\n<!-- jig:end -->\n"

// ownedByJig is a repository on main with Jig in it, files of its own in Jig's folders, and what git
// does not hold.
func ownedByJig(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	jigs := map[string]string{
		".ai/scripts/jig": "#!/bin/sh\necho jig\n", ".ai/profiles/go/profile.yaml": "name: go\n",
		".claude/skills/jig-task/SKILL.md": "the skill\n",
	}
	list := ""
	for _, name := range slices.Sorted(maps.Keys(jigs)) {
		list += jigformat.BlobHash("", []byte(jigs[name])) + " " + name + "\n"
	}
	lay(t, root, jigs)
	lay(t, root, map[string]string{
		".ai/manifest": fmt.Sprintf("jig.version: 1.5.0\njig.mode: copy\nadapters: [claude]\ninstructions.section: %s AGENTS.md\n---\n%s",
			jigformat.BlobHash("", []byte("Use jig.\n")), list),
		"AGENTS.md": "# Ours\n" + jigsPart, ".gitignore": ".ai/workspace\n",
		".claude/skills/jig-task/ours.md": "ours\n", ".ai/scripts/ours": "ours\n", ".ai/knowledge/RULES.md": "rules\n",
		"Makefile": "check:\n\t.ai/scripts/jig verify\n", ".ai/workspace/queue": "# jig queue 1\n",
	})
	if err := os.Chmod(filepath.Join(root, ".ai/scripts/jig"), 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, root, "init", "-q", "-b", "main")
	runGit(t, root, "config", "user.name", "Ada Person")
	runGit(t, root, "config", "user.email", "ada@example.invalid")
	runGit(t, root, "add", "-A")
	runGit(t, root, "commit", "-qm", "first")
	return root
}

func commitAll(t *testing.T, root, message string) {
	t.Helper()
	runGit(t, root, "add", "-A")
	runGit(t, root, "commit", "-qm", message)
}

func attachIt(t *testing.T, root string) string {
	t.Helper()
	m, err := PlanAttach(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	commit, err := m.Commit(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	return commit
}

// standing is everything of a checkout that a command must leave alone.
func standing(t *testing.T, root string) string {
	t.Helper()
	index, err := os.ReadFile(filepath.Join(root, ".git/index"))
	if err != nil {
		t.Fatal(err)
	}
	out := string(index) + runGit(t, root, "rev-parse", "--symbolic-full-name", "HEAD") + runGit(t, root, "rev-parse", "HEAD")
	err = filepath.WalkDir(root, func(path string, e os.DirEntry, err error) error {
		if err != nil || path == filepath.Join(root, ".git") {
			return errors.Join(err, filepath.SkipDir)
		}
		if !e.IsDir() {
			content, err := os.ReadFile(path)
			out += path + "\n" + string(content)
			return err
		}
		return nil
	})
	if err != nil && !errors.Is(err, filepath.SkipDir) {
		t.Fatal(err)
	}
	return out
}

func TestTheCommitTakesOnlyWhatTheManifestNames(t *testing.T) {
	root := ownedByJig(t)
	before := standing(t, root)
	base := runGit(t, root, "rev-parse", "HEAD")
	commit := attachIt(t, root)
	if standing(t, root) != before {
		t.Error("the checkout was touched")
	}
	if runGit(t, root, "rev-parse", "refs/heads/reel/attach") != commit || runGit(t, root, "rev-parse", commit+"^") != base {
		t.Error("the branch is not one commit on main")
	}
	if who := runGit(t, root, "log", "-1", "--format=%an <%ae> %cn", commit); who != "Ada Person <ada@example.invalid> Ada Person" {
		t.Error(who)
	}
	want := "D\t.ai/manifest\nD\t.ai/scripts/jig\nA\t.claude/skills/reel/SKILL.md\nD\t.claude/skills/jig-task/SKILL.md\nA\t.mcp.json\nA\t.reel/attached.json\nM\tAGENTS.md"
	got := strings.Split(runGit(t, root, "diff", "--no-renames", "--name-status", base, commit), "\n")
	wanted := strings.Split(want, "\n")
	slices.Sort(got)
	slices.Sort(wanted)
	if !slices.Equal(got, wanted) {
		t.Errorf("changed:\n%s", strings.Join(got, "\n"))
	}
}

func TestDetachingGivesTheSameTree(t *testing.T) {
	root := ownedByJig(t)
	was := runGit(t, root, "rev-parse", "HEAD^{tree}")
	attachIt(t, root)
	// As the team merges it, with work of others beside it.
	lay(t, root, map[string]string{"main.go": "package main\n"})
	commitAll(t, root, "work")
	runGit(t, root, "merge", "-q", "--no-ff", "-m", "merge", "reel/attach")
	runGit(t, root, "rm", "-q", "main.go")
	runGit(t, root, "commit", "-qm", "work taken back")
	m, err := PlanDetach(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	commit, err := m.Commit(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if now := runGit(t, root, "rev-parse", commit+"^{tree}"); now != was {
		t.Errorf("the tree is another:\n%s", runGit(t, root, "diff", was, now))
	}
}

// A stop at any start of git leaves the project as it was, or with the whole branch.
func TestAStopAtAnyStepLeavesNoHalf(t *testing.T) {
	root := ownedByJig(t)
	shim := t.TempDir()
	lay(t, shim, map[string]string{"git": `#!/bin/sh
n=$(($(cat "` + shim + `/count") + 1)); echo $n >"` + shim + `/count"
[ $n -lt $(cat "` + shim + `/last") ] || exit 9
PATH="` + realPath + `" exec git "$@"
`})
	if err := os.Chmod(filepath.Join(shim, "git"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", shim+":"+realPath)
	before := standing(t, root)
	for last := 1; ; last++ {
		lay(t, shim, map[string]string{"count": "0", "last": fmt.Sprint(last)})
		m, err := PlanAttach(t.Context(), root)
		if err == nil {
			_, err = m.Commit(t.Context(), nil)
		}
		if standing(t, root) != before {
			t.Fatalf("stopped at %d the checkout is another", last)
		}
		branch := runGit(t, root, "for-each-ref", "refs/heads/reel")
		if err == nil {
			if last < 8 || branch == "" {
				t.Fatalf("done after %d starts, the branch %q", last, branch)
			}
			return
		}
		if branch != "" {
			t.Fatalf("stopped at %d there is %s", last, branch)
		}
	}
}

// A sandbox that closes the home folder names other settings; git gives up on a file it cannot read.
func TestWhoCommitsIsFoundWhereTheHomesSettingsCannotBeRead(t *testing.T) {
	root, home := ownedByJig(t), t.TempDir()
	runGit(t, root, "config", "user.name", "Ada")
	runGit(t, root, "config", "user.email", "ada@example.com")
	lay(t, home, map[string]string{".gitconfig": "[user"})
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	if name, email, err := identity(t.Context(), root); err != nil || name != "Ada" || email != "ada@example.com" {
		t.Fatalf("got %q, %q, %v", name, email, err)
	}
	os.Unsetenv("GIT_CONFIG_GLOBAL")
	if _, _, err := identity(t.Context(), root); !errors.Is(err, attach.ErrRefused) || !strings.Contains(err.Error(), "bad config") {
		t.Fatalf("git's own failure is told as %v", err)
	}
}

func TestABranchThatIsThereIsNotMoved(t *testing.T) {
	root := ownedByJig(t)
	first, err := PlanAttach(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	commit := attachIt(t, root)
	if _, err := first.Commit(t.Context(), nil); err == nil {
		t.Error("a second commit was made")
	}
	if _, err := PlanAttach(t.Context(), root); !errors.Is(err, attach.ErrRefused) {
		t.Errorf("a second plan: %v", err)
	}
	if runGit(t, root, "rev-parse", "reel/attach") != commit {
		t.Error("the branch moved")
	}
}

func TestTheCommitStandsOnTheDefaultBranch(t *testing.T) {
	refused := func(root, why string) {
		t.Helper()
		if _, err := PlanAttach(t.Context(), root); !errors.Is(err, attach.ErrRefused) || !strings.Contains(err.Error(), why) {
			t.Errorf("%s: %v", why, err)
		}
	}
	root := ownedByJig(t)
	runGit(t, root, "checkout", "-qb", "task/one")
	refused(root, "main")
	runGit(t, root, "checkout", "-q", "--detach")
	refused(root, "main")
	runGit(t, root, "checkout", "-q", "main")
	runGit(t, root, "worktree", "add", "-q", filepath.Join(root, "../beside"), "task/one")
	refused(filepath.Join(root, "../beside"), "working copy")

	// main is behind what is known of origin.
	runGit(t, root, "checkout", "-qb", "ahead")
	lay(t, root, map[string]string{"new": "x"})
	commitAll(t, root, "ahead")
	runGit(t, root, "update-ref", "refs/remotes/origin/main", "ahead")
	runGit(t, root, "checkout", "-q", "main")
	refused(root, "behind")
}

// What detaching does is read from the history, so an edit of the record deletes and hides nothing.
func TestTheRecordSaysNothingOfFiles(t *testing.T) {
	root := ownedByJig(t)
	attachIt(t, root)
	runGit(t, root, "merge", "-q", "--ff-only", "reel/attach")
	lay(t, root, map[string]string{
		".reel/attached.json":          `{"schema":1,"jig":"1.5.0","added":[".ai/knowledge/RULES.md"],"merged":[{"path":"Makefile","before":""}]}`,
		".claude/skills/reel/SKILL.md": "edited\n",
	})
	commitAll(t, root, "an edit of the record")
	m, err := PlanDetach(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Questions) != 1 || m.Questions[0].Path != ".claude/skills/reel/SKILL.md" {
		t.Errorf("asked %+v", m.Questions)
	}
	for _, c := range m.Preview() {
		if c.Path == "Makefile" || strings.Contains(c.Path, "knowledge") {
			t.Errorf("%s would change", c.Path)
		}
	}
}

func TestHistoryWithoutJigIsRefused(t *testing.T) {
	root := ownedByJig(t)
	attachIt(t, root)
	runGit(t, root, "merge", "-q", "--ff-only", "reel/attach")
	shallow := filepath.Join(t.TempDir(), "shallow")
	runGit(t, root, "clone", "-q", "--depth", "1", "file://"+root, shallow)
	if _, err := PlanDetach(t.Context(), shallow); !errors.Is(err, attach.ErrRefused) || !strings.Contains(err.Error(), "history") {
		t.Errorf("a shallow clone: %v", err)
	}
	if got := runGit(t, shallow, "for-each-ref", "refs/heads/reel"); got != "" {
		t.Error(got)
	}
}

func TestAnEditedFileIsShownWithWhatItWas(t *testing.T) {
	root := ownedByJig(t)
	lay(t, root, map[string]string{".ai/scripts/jig": "#!/bin/sh\necho mine\n"})
	commitAll(t, root, "an edit")
	m, err := PlanAttach(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Questions) != 1 || string(m.Questions[0].Was) != "#!/bin/sh\necho jig\n" {
		t.Fatalf("asked %+v", m.Questions)
	}
	diff, err := Difference(t.Context(), m.Questions[0].Was, m.Questions[0].Now)
	if err != nil || !strings.Contains(diff, "-echo jig\n+echo mine\n") {
		t.Errorf("%s %v", diff, err)
	}
	if _, err := m.Commit(t.Context(), nil); !errors.Is(err, attach.ErrUnanswered) {
		t.Errorf("with no answer: %v", err)
	}
	if got := runGit(t, root, "for-each-ref", "refs/heads/reel"); got != "" {
		t.Error(got)
	}
	if !slices.Contains(m.Mentions, "Makefile") {
		t.Errorf("still name Jig: %v", m.Mentions)
	}
}

// git shows nothing of a text it takes for binary, and nobody can say yes to that.
func TestAnEditGitTakesForBinaryIsShown(t *testing.T) {
	diff, err := Difference(t.Context(), []byte("one\n"), []byte("o\x00n\x00e\x00"))
	if err != nil || !strings.Contains(diff, "-one") || !strings.Contains(diff, "+o\x00n") {
		t.Errorf("%q %v", diff, err)
	}
}

// A merge writes over what git ignores and says nothing, here and at every colleague's.
func TestAFileGitDoesNotHoldIsNotWrittenOver(t *testing.T) {
	for name, stands := range map[string]bool{"ignored and there": true, "ignored alone": false} {
		root := ownedByJig(t)
		lay(t, root, map[string]string{".gitignore": ".ai/workspace\n.mcp.json\n"})
		commitAll(t, root, "ignored")
		if stands {
			lay(t, root, map[string]string{".mcp.json": `{"mcpServers":{"mine":{"env":{"TOKEN":"x"}}}}`})
		}
		if _, err := PlanAttach(t.Context(), root); !errors.Is(err, attach.ErrRefused) || !strings.Contains(err.Error(), ".mcp.json") {
			t.Errorf("%s: %v", name, err)
		}
	}
	root := ownedByJig(t)
	lay(t, root, map[string]string{".mcp.json": "{}"})
	if _, err := PlanAttach(t.Context(), root); !errors.Is(err, attach.ErrRefused) {
		t.Errorf("not added: %v", err)
	}
	// On the way back a file somebody left where Jig's belongs.
	root = ownedByJig(t)
	attachIt(t, root)
	runGit(t, root, "merge", "-q", "--ff-only", "reel/attach")
	lay(t, root, map[string]string{".ai/scripts/jig": "left\n"})
	if _, err := PlanDetach(t.Context(), root); !errors.Is(err, attach.ErrRefused) || !strings.Contains(err.Error(), ".ai/scripts/jig") {
		t.Errorf("left over: %v", err)
	}
}

// The same for what stands where a folder is to be made: the merge puts the folder in its place.
func TestWhatStandsInAFoldersPlaceIsNotWrittenOver(t *testing.T) {
	for _, link := range []bool{false, true} {
		stand := func(root, at string) {
			t.Helper()
			// Only this clone ignores it, as a person's own settings may.
			lay(t, root, map[string]string{".git/info/exclude": at + "\n"})
			at = filepath.Join(root, at)
			if err := os.RemoveAll(at); err != nil {
				t.Fatal(err)
			}
			if !link {
				lay(t, filepath.Dir(at), map[string]string{filepath.Base(at): "mine\n"})
			} else if err := os.Symlink(t.TempDir(), at); err != nil {
				t.Fatal(err)
			}
		}
		refused := func(err error, name string) {
			t.Helper()
			if !errors.Is(err, attach.ErrRefused) || !strings.Contains(err.Error(), name+" stands in the folder") {
				t.Errorf("%s, a link %v: %v", name, link, err)
			}
		}
		root := ownedByJig(t)
		runGit(t, root, "rm", "-rq", ".claude")
		runGit(t, root, "commit", "-qm", "no skills")
		stand(root, ".claude")
		_, err := PlanAttach(t.Context(), root)
		refused(err, ".claude")

		root = ownedByJig(t)
		runGit(t, root, "rm", "-q", ".ai/scripts/ours")
		runGit(t, root, "commit", "-qm", "nothing of ours")
		attachIt(t, root)
		runGit(t, root, "merge", "-q", "--ff-only", "reel/attach")
		stand(root, ".ai/scripts")
		_, err = PlanDetach(t.Context(), root)
		refused(err, ".ai/scripts")
	}
}

func TestDetachingToAnIgnoredPathIsRefused(t *testing.T) {
	root := ownedByJig(t)
	attachIt(t, root)
	runGit(t, root, "merge", "-q", "--ff-only", "reel/attach")
	lay(t, root, map[string]string{".gitignore": ".ai/workspace\n.ai/scripts/jig\n"})
	commitAll(t, root, "ignored")
	if _, err := PlanDetach(t.Context(), root); !errors.Is(err, attach.ErrRefused) || !strings.Contains(err.Error(), "git ignores .ai/scripts/jig") {
		t.Error(err)
	}
}

func TestNoProgramOfTheRepositoryRuns(t *testing.T) {
	root := ownedByJig(t)
	ran := filepath.Join(t.TempDir(), "ran")
	program := filepath.Join(t.TempDir(), "program")
	lay(t, filepath.Dir(program), map[string]string{"program": "#!/bin/sh\ntouch '" + ran + "'\n"})
	hook := filepath.Join(root, ".git/hooks/reference-transaction")
	if err := errors.Join(os.Chmod(program, 0o755), os.MkdirAll(filepath.Dir(hook), 0o755), prepared.Copy(program, hook)); err != nil {
		t.Fatal(err)
	}
	runGit(t, root, "config", "core.fsmonitor", program)
	_ = os.Remove(ran)
	attachIt(t, root)
	if _, err := os.Stat(ran); err == nil {
		t.Error("it ran")
	}
}

func TestARunReadsAnAttachedProject(t *testing.T) {
	root := ownedByJig(t)
	commit := attachIt(t, root)
	if _, err := (Source{}).Process(context.Background(), root, commit); err != nil {
		t.Error(err)
	}
}
