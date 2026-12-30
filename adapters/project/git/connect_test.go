package git

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/attach"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/settings"
)

// kept is what a refusal or a stop must not change besides what standing reads: the branches and the
// settings of the repository.
func kept(t *testing.T, root string) string {
	t.Helper()
	config, err := os.ReadFile(filepath.Join(root, ".git/config"))
	if err != nil {
		t.Fatal(err)
	}
	return standing(t, root) + string(config) + runGit(t, root, "for-each-ref", "--format=%(refname) %(objectname)")
}

func branchOf(t *testing.T, root string) attach.Branch {
	t.Helper()
	b, err := BranchOf(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// withOrigin is the last fetched default branch of origin, at the commit.
func withOrigin(t *testing.T, root, commit string) {
	t.Helper()
	runGit(t, root, "update-ref", "refs/remotes/origin/main", commit)
}

func TestABranchIsReadAsItIs(t *testing.T) {
	root := ownedByJig(t)
	base := runGit(t, root, "rev-parse", "HEAD")
	if b := branchOf(t, root); b.State != attach.BranchNone || b.On != "main" || b.Tip != base {
		t.Fatalf("before: %+v", b)
	}
	commit := attachIt(t, root)
	b := branchOf(t, root)
	if b.State != attach.BranchWaits || b.Commit != commit || b.Parent != base || b.Files < 3 || b.Since.IsZero() {
		t.Fatalf("made: %+v", b)
	}
	// Whatever is checked out.
	runGit(t, root, "checkout", "-q", "-b", "work")
	if b := branchOf(t, root); b.State != attach.BranchWaits || b.On != "main" {
		t.Errorf("on another branch: %+v", b)
	}
	runGit(t, root, "checkout", "-q", "main")
	lay(t, root, map[string]string{"main.go": "package main\n"})
	commitAll(t, root, "work")
	if b := branchOf(t, root); b.State != attach.BranchBehind || b.Tip == base {
		t.Errorf("main moved on: %+v", b)
	}
}

func TestAMergedConnectionIsConnectedOrOld(t *testing.T) {
	for _, how := range []string{"ff", "merge", "squash"} {
		t.Run(how, func(t *testing.T) {
			root := ownedByJig(t)
			attachIt(t, root)
			switch how {
			case "ff":
				runGit(t, root, "merge", "-q", "--ff-only", "reel/attach")
			case "merge":
				runGit(t, root, "merge", "-q", "--no-ff", "-m", "merge", "reel/attach")
			case "squash":
				runGit(t, root, "merge", "-q", "--squash", "reel/attach")
				runGit(t, root, "commit", "-qm", "squashed")
			}
			if b := branchOf(t, root); b.State != attach.Connected {
				t.Fatalf("merged: %+v", b)
			}
			runGit(t, root, "rm", "-rq", ".reel")
			runGit(t, root, "commit", "-qm", "Jig again")
			if b := branchOf(t, root); b.State != attach.BranchOld {
				t.Errorf("taken back: %+v", b)
			}
		})
	}
}

func TestABranchThatIsNotOursIsNotWaiting(t *testing.T) {
	t.Run("parent left main", func(t *testing.T) {
		root := ownedByJig(t)
		attachIt(t, root)
		runGit(t, root, "commit", "-q", "--amend", "-m", "first, rewritten")
		if b := branchOf(t, root); b.State != attach.BranchOld {
			t.Errorf("%+v", b)
		}
	})
	t.Run("another commit", func(t *testing.T) {
		root := ownedByJig(t)
		runGit(t, root, "branch", "reel/attach", "HEAD")
		if b := branchOf(t, root); b.State != attach.BranchForeign || b.Parent != "" {
			t.Errorf("%+v", b)
		}
	})
	t.Run("work on top", func(t *testing.T) {
		root := ownedByJig(t)
		attachIt(t, root)
		runGit(t, root, "checkout", "-q", "reel/attach")
		runGit(t, root, "commit", "-q", "--allow-empty", "-m", "more")
		runGit(t, root, "checkout", "-q", "main")
		if b := branchOf(t, root); b.State != attach.BranchForeign {
			t.Errorf("%+v", b)
		}
	})
}

func TestAColleaguesConnectionIsSeenAsLastFetched(t *testing.T) {
	root := ownedByJig(t)
	commit := attachIt(t, root)
	runGit(t, root, "branch", "-D", "reel/attach")
	withOrigin(t, root, commit)
	if b := branchOf(t, root); b.State != attach.Pull {
		t.Fatalf("%+v", b)
	}
	runGit(t, root, "merge", "-q", "--ff-only", commit)
	if b := branchOf(t, root); b.State != attach.Connected {
		t.Errorf("%+v", b)
	}
}

func TestReadingChangesNothing(t *testing.T) {
	root := ownedByJig(t)
	lay(t, root, map[string]string{"Makefile": "edited\n", "new.txt": "new\n", "also.txt": "new\n"})
	before := kept(t, root)
	p, err := Propose(t.Context(), root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.Uncommitted != 3 || p.Jig != "1.5.0" || p.On != "main" || p.Branch != "reel/attach" || p.Unpushed != nil || len(p.Preview()) == 0 {
		t.Errorf("%+v", p)
	}
	if kept(t, root) != before {
		t.Error("the folder was changed")
	}
	withOrigin(t, root, runGit(t, root, "rev-parse", "HEAD"))
	commitAll(t, root, "not pushed yet")
	if p, err = Propose(t.Context(), root, nil); err != nil || len(p.Unpushed) != 1 || p.Unpushed[0].Title != "not pushed yet" || p.Uncommitted != 0 {
		t.Errorf("%+v %v", p.Unpushed, err)
	}
	// What is committed after a branch was made does not travel with it.
	if got, err := Unpushed(t.Context(), root, "main", "HEAD~1"); err != nil || len(got) != 0 {
		t.Errorf("up to the commit before: %+v %v", got, err)
	}
}

func TestARefusalOrAnotherPlanMakesNothing(t *testing.T) {
	root := ownedByJig(t)
	lay(t, root, map[string]string{".claude/skills/jig-task/SKILL.md": "mine now\n"})
	commitAll(t, root, "edited")
	p, err := Propose(t.Context(), root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Questions) != 1 {
		t.Fatalf("%+v", p.Questions)
	}
	yes := map[string]bool{p.Questions[0].ID: true}
	for name, try := range map[string]func() error{
		"no answer": func() error {
			_, err := CommitShown(t.Context(), root, attach.Answer{Base: p.Base, Digest: p.Digest()})
			return err
		},
		"another digest": func() error {
			_, err := CommitShown(t.Context(), root, attach.Answer{Base: p.Base, Digest: "0", Yes: yes})
			return err
		},
		"another base": func() error {
			_, err := CommitShown(t.Context(), root, attach.Answer{Base: "0", Digest: p.Digest(), Yes: yes})
			return err
		},
	} {
		before := kept(t, root)
		if err := try(); err == nil {
			t.Errorf("%s: done", name)
		}
		if kept(t, root) != before {
			t.Errorf("%s: the folder was changed", name)
		}
	}
	lay(t, root, map[string]string{"main.go": "package main\n"})
	commitAll(t, root, "main moved")
	before := kept(t, root)
	if _, err := CommitShown(t.Context(), root, attach.Answer{Base: p.Base, Digest: p.Digest(), Yes: yes}); !errors.Is(err, attach.ErrMoved) {
		t.Errorf("after main moved: %v", err)
	}
	if kept(t, root) != before {
		t.Error("the folder was changed")
	}
	if p, err = Propose(t.Context(), root, nil); err != nil {
		t.Fatal(err)
	}
	commit, err := CommitShown(t.Context(), root, attach.Answer{Base: p.Base, Digest: p.Digest(), Yes: yes})
	if err != nil || runGit(t, root, "rev-parse", "reel/attach") != commit {
		t.Fatalf("%q %v", commit, err)
	}
}

// A stop at any start of git, reading or committing, leaves the project as it was, or with the whole branch.
func TestAStopWhileConnectingLeavesNoHalf(t *testing.T) {
	root := ownedByJig(t)
	p, err := Propose(t.Context(), root, nil)
	if err != nil {
		t.Fatal(err)
	}
	digest := p.Digest()
	shim := t.TempDir()
	lay(t, shim, map[string]string{"git": `#!/bin/sh
n=$(($(cat "` + shim + `/count") + 1)); echo $n >"` + shim + `/count"
[ $n -lt $(cat "` + shim + `/last") ] || exit 9
PATH="` + realPath + `" exec git "$@"
`})
	if err := os.Chmod(filepath.Join(shim, "git"), 0o755); err != nil {
		t.Fatal(err)
	}
	before := kept(t, root)
	path := os.Getenv("PATH")
	for last := 1; ; last++ {
		lay(t, shim, map[string]string{"count": "0", "last": fmt.Sprint(last)})
		t.Setenv("PATH", shim+":"+realPath)
		_, err := CommitShown(t.Context(), root, attach.Answer{Base: p.Base, Digest: digest})
		t.Setenv("PATH", path)
		after := kept(t, root)
		if err != nil {
			if after != before {
				t.Fatalf("stopped at %d the folder is another", last)
			}
			continue
		}
		made := runGit(t, root, "for-each-ref", "--format=%(refname)", "refs/heads/reel")
		if last < 8 || !slices.Equal([]string{"refs/heads/reel/attach"}, []string{made}) {
			t.Fatalf("done after %d starts, the branches %q", last, made)
		}
		return
	}
}

// neverJig is a repository Jig was never in.
func neverJig(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	runGit(t, root, "init", "-q", "-b", "main")
	runGit(t, root, "config", "user.name", "Ada Person")
	runGit(t, root, "config", "user.email", "ada@example.invalid")
	lay(t, root, map[string]string{"package.json": "{}\n", "main.js": "// .ai/scripts/jig\n", "AGENTS.md": "# Ours\n"})
	commitAll(t, root, "first")
	return root
}

func proposed(t *testing.T, root string) attach.Proposal {
	t.Helper()
	p, err := Propose(t.Context(), root, nil)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestAFolderWithoutJigIsConnectedByOneCommit(t *testing.T) {
	root := neverJig(t)
	p := proposed(t, root)
	if !p.Bare || p.Jig != "" || p.Total != 3 || len(p.Mentions) != 0 || len(p.Questions) != 0 || string(p.Was["AGENTS.md"]) != "# Ours\n" || len(p.Was) != 1 {
		t.Fatalf("%+v", p)
	}
	if got := string(p.Overview); !strings.HasPrefix(got, "Documents asked for: glossary, architecture, rules.\n") || !strings.Contains(got, "package.json") {
		t.Errorf("overview: %q", got)
	}
	before := standing(t, root)
	text := "# Glossary\n\nA word.\n"
	commit, err := CommitShown(t.Context(), root, attach.Answer{Base: p.Base, Digest: p.Digest(), Knowledge: map[string]string{attach.Glossary: text}})
	if err != nil {
		t.Fatal(err)
	}
	if standing(t, root) != before {
		t.Error("the checkout was touched")
	}
	// What was shown is what is made, to the byte, and nothing else.
	var shown []string
	for _, c := range p.Preview() {
		shown = append(shown, c.Path)
		want := string(c.Content)
		if c.Path == attach.Glossary {
			want = text
		}
		if got, err := git(t.Context(), root, nil, "cat-file", "blob", commit+":"+c.Path); err != nil || string(got) != want {
			t.Errorf("%s is %q: %v", c.Path, got, err)
		}
	}
	changed := strings.Split(runGit(t, root, "diff", "--no-renames", "--name-only", p.Base, commit), "\n")
	slices.Sort(shown)
	slices.Sort(changed)
	if !slices.Equal(shown, changed) {
		t.Errorf("shown %v, made %v", shown, changed)
	}
	if b := branchOf(t, root); b.State != attach.BranchWaits || !b.Bare {
		t.Errorf("%+v", b)
	}
	if subject := runGit(t, root, "log", "-1", "--format=%s", commit); strings.Contains(subject, "Jig") {
		t.Errorf("subject: %q", subject)
	}
	// The command connects no such folder: nobody was shown its documents.
	if _, err := PlanAttach(t.Context(), neverJig(t)); !errors.Is(err, attach.ErrNoJig) {
		t.Errorf("the command: %v", err)
	}
}

func TestARefusalLeavesAFolderWithoutJigAsItWas(t *testing.T) {
	root := neverJig(t)
	p := proposed(t, root)
	answer := attach.Answer{Base: p.Base, Digest: p.Digest()}
	refused := func(name string, a attach.Answer) {
		t.Helper()
		before := kept(t, root)
		if _, err := CommitShown(t.Context(), root, a); err == nil {
			t.Errorf("%s: done", name)
		}
		if kept(t, root) != before {
			t.Errorf("%s: the folder was changed", name)
		}
	}
	refused("another digest", attach.Answer{Base: p.Base, Digest: "0"})
	refused("another base", attach.Answer{Base: "0", Digest: p.Digest()})
	other := answer
	other.Knowledge = map[string]string{"package.json": "# Glossary\n"}
	refused("a text for another file", other)
	lay(t, root, map[string]string{"CLAUDE.md": "mine\n"})
	refused("an untracked file in the way", answer)
	if err := os.Remove(filepath.Join(root, "CLAUDE.md")); err != nil {
		t.Fatal(err)
	}
	lay(t, root, map[string]string{"new.js": "x\n"})
	commitAll(t, root, "main moved")
	refused("main moved", answer)
	lay(t, root, map[string]string{".ai/scripts/jig": "#!/bin/sh\n"})
	commitAll(t, root, "a trace of Jig")
	refused("a trace of Jig", answer)
	if _, err := Propose(t.Context(), root, nil); !errors.Is(err, attach.ErrRefused) || errors.Is(err, attach.ErrNoJig) {
		t.Errorf("a trace: %v", err)
	}
	// A plan of Jig's takes no document of an agent.
	owned := ownedByJig(t)
	p = proposed(t, owned)
	before := kept(t, owned)
	_, err := CommitShown(t.Context(), owned, attach.Answer{Base: p.Base, Digest: p.Digest(), Knowledge: map[string]string{attach.Glossary: "# Glossary\n"}})
	if !errors.Is(err, attach.ErrMoved) || kept(t, owned) != before {
		t.Errorf("with Jig: %v", err)
	}
}

// A stop at any start of git leaves a folder without Jig as it was, or with the whole branch.
func TestAStopWhileConnectingWithoutJigLeavesNoHalf(t *testing.T) {
	root := neverJig(t)
	p := proposed(t, root)
	answer := attach.Answer{Base: p.Base, Digest: p.Digest()}
	shim := t.TempDir()
	lay(t, shim, map[string]string{"git": `#!/bin/sh
n=$(($(cat "` + shim + `/count") + 1)); echo $n >"` + shim + `/count"
[ $n -lt $(cat "` + shim + `/last") ] || exit 9
PATH="` + realPath + `" exec git "$@"
`})
	if err := os.Chmod(filepath.Join(shim, "git"), 0o755); err != nil {
		t.Fatal(err)
	}
	before := kept(t, root)
	path := os.Getenv("PATH")
	for last := 1; ; last++ {
		lay(t, shim, map[string]string{"count": "0", "last": fmt.Sprint(last)})
		t.Setenv("PATH", shim+":"+realPath)
		_, err := CommitShown(t.Context(), root, answer)
		t.Setenv("PATH", path)
		after := kept(t, root)
		if err != nil {
			if after != before {
				t.Fatalf("stopped at %d the folder is another", last)
			}
			continue
		}
		if last < 8 || runGit(t, root, "for-each-ref", "--format=%(refname)", "refs/heads/reel") != "refs/heads/reel/attach" {
			t.Fatalf("done after %d starts", last)
		}
		return
	}
}

func TestDetachingAFolderThatNeverHadJig(t *testing.T) {
	root := neverJig(t)
	p := proposed(t, root)
	if _, err := CommitShown(t.Context(), root, attach.Answer{Base: p.Base, Digest: p.Digest()}); err != nil {
		t.Fatal(err)
	}
	runGit(t, root, "merge", "-q", "--ff-only", "reel/attach")
	m, err := PlanDetach(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	commit, err := m.Commit(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if subject := runGit(t, root, "log", "-1", "--format=%s", commit); strings.Contains(subject, "Jig") {
		t.Errorf("subject: %q", subject)
	}
	got := runGit(t, root, "ls-tree", "-r", "--name-only", commit)
	for _, stays := range []string{".ai/config.yaml", ".ai/knowledge/RULES.md", ".gitignore", "AGENTS.md"} {
		if !strings.Contains(got, stays) {
			t.Errorf("%s is gone:\n%s", stays, got)
		}
	}
	for _, goes := range []string{".reel/", "SKILL.md", ".mcp.json", ".codex/", "CLAUDE.md"} {
		if strings.Contains(got, goes) {
			t.Errorf("%s stays:\n%s", goes, got)
		}
	}
	if was := runGit(t, root, "cat-file", "blob", commit+":AGENTS.md"); was != "# Ours" {
		t.Errorf("AGENTS.md: %q", was)
	}
}

// What Reel reads of a project after the merge reads in the skeleton.
func TestARunReadsAProjectConnectedWithoutJig(t *testing.T) {
	root := neverJig(t)
	p := proposed(t, root)
	commit, err := CommitShown(t.Context(), root, attach.Answer{Base: p.Base, Digest: p.Digest()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (Source{}).Process(t.Context(), root, commit); err != nil {
		t.Error(err)
	}
	team, err := settings.ParseTeam([]byte(runGit(t, root, "cat-file", "blob", commit+":.ai/config.yaml")))
	if err != nil {
		t.Errorf("%+v %v", team, err)
	}
}

// planted is a program that only leaves a mark that it ran, and whether the mark is there, which it
// takes away again.
func planted(t *testing.T) (program string, ran func() bool) {
	t.Helper()
	dir := t.TempDir()
	program, mark := filepath.Join(dir, "program"), filepath.Join(dir, "ran")
	if err := os.WriteFile(program, []byte("#!/bin/sh\necho ran >> '"+mark+"'\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return program, func() bool { return os.Remove(mark) == nil }
}

// readingTheFolder is git as anyone runs it, settings of the folder and all: the control of a test of
// what must not run. What it says does not matter.
func readingTheFolder(root string, args ...string) {
	cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_OPTIONAL_LOCKS=0"}
	_ = cmd.Run()
}

// signedOnTop puts a commit with a signature on main.
func signedOnTop(t *testing.T, root string) {
	t.Helper()
	at := "a <a@example.invalid> 1700000000 +0000\n"
	commit := "tree " + runGit(t, root, "rev-parse", "HEAD^{tree}") + "\nparent " + runGit(t, root, "rev-parse", "HEAD") +
		"\nauthor " + at + "committer " + at + "gpgsig -----BEGIN PGP SIGNATURE-----\n \n aGVsbG8=\n -----END PGP SIGNATURE-----\n\nsigned\n"
	file := filepath.Join(t.TempDir(), "commit")
	if err := os.WriteFile(file, []byte(commit), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit(t, root, "update-ref", "refs/heads/main", runGit(t, root, "hash-object", "-t", "commit", "-w", file))
}

func TestAProposalStartsNoProgramOfTheFolder(t *testing.T) {
	root := ownedByJig(t)
	withOrigin(t, root, runGit(t, root, "rev-parse", "HEAD"))
	signedOnTop(t, root)
	lay(t, root, map[string]string{".git/info/attributes": "Makefile filter=x\n", "new.txt": "new\n"})
	program, ran := planted(t)
	runGit(t, root, "config", "filter.x.clean", program)
	runGit(t, root, "config", "log.showSignature", "true")
	runGit(t, root, "config", "gpg.program", program)
	// Touched, so that git reads it again.
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(root, "Makefile"), later, later); err != nil {
		t.Fatal(err)
	}
	for _, control := range [][]string{{"status", "--porcelain"}, {"log", "-1", "--format=%s"}} {
		if readingTheFolder(root, control...); !ran() {
			t.Fatalf("the control of git %v starts nothing", control)
		}
	}
	p, err := Propose(t.Context(), root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if ran() {
		t.Error("the folder's program ran")
	}
	if p.Uncommitted != 1 || len(p.Unpushed) != 1 || p.Unpushed[0].Title != "signed" {
		t.Errorf("uncommitted %d, unpushed %+v", p.Uncommitted, p.Unpushed)
	}
}

// git 2.54 and later run a hook the settings name when a ref is written.
func TestAConnectionIsCommittedWithoutTheFoldersHook(t *testing.T) {
	if found, err := exec.Command("/usr/bin/xcrun", "--find", "git").Output(); err == nil {
		t.Setenv("PATH", filepath.Dir(strings.TrimSpace(string(found)))+string(os.PathListSeparator)+os.Getenv("PATH"))
	}
	root := ownedByJig(t)
	program, ran := planted(t)
	runGit(t, root, "config", "hook.x.command", program)
	runGit(t, root, "config", "hook.x.event", "reference-transaction")
	if readingTheFolder(root, "update-ref", "refs/heads/control", "HEAD"); !ran() {
		t.Skip("no git here runs a hook of the settings: it takes 2.54 or later")
	}
	p, err := Propose(t.Context(), root, nil)
	if err != nil {
		t.Fatal(err)
	}
	commit, err := CommitShown(t.Context(), root, attach.Answer{Base: p.Base, Digest: p.Digest()})
	if err != nil || ran() {
		t.Fatalf("%q: %v", commit, err)
	}
	// Asked with the hook off, or the question itself would start it.
	if got := runGit(t, root, "-c", "hook.x.enabled=false", "rev-parse", "reel/attach"); got != commit {
		t.Errorf("the branch holds %s, not %s", got, commit)
	}
}

func TestWhatIsNotCommittedIsCountedAsGitCountsIt(t *testing.T) {
	root := ownedByJig(t)
	agree := func(want int) {
		t.Helper()
		got, err := Uncommitted(t.Context(), root)
		plain := runGit(t, root, "--no-optional-locks", "status", "--porcelain", "--untracked-files=all")
		if lines := len(strings.FieldsFunc(plain, func(r rune) bool { return r == '\n' })); err != nil || got != want || got != lines {
			t.Errorf("%d, %v; git itself lists %q", got, err, plain)
		}
	}
	agree(0)
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(root, "Makefile"), later, later); err != nil {
		t.Fatal(err)
	}
	agree(0)
	lay(t, root, map[string]string{"Makefile": "edited\n", "new.txt": "new\n"})
	agree(2)
}

// chosen is a board a person set up for the cards of a folder, with names that YAML would read as something else.
func chosen(short string) *attach.Tracker {
	board := drawn()
	board.Moves.Stages = nil
	return &attach.Tracker{Board: board, Numbers: external.Numbers{Example: short + "-1", Pattern: regexp.QuoteMeta(short) + "-[0-9]+"}}
}

func proposedWith(t *testing.T, root string, with *attach.Tracker) attach.Proposal {
	t.Helper()
	p, err := Propose(t.Context(), root, with)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// planned are the files a plan writes, by their paths.
func planned(p attach.Proposal) map[string]string {
	out := map[string]string{}
	for _, c := range p.Preview() {
		out[c.Path] = string(c.Content)
	}
	return out
}

const (
	processFile = ".reel/process.yaml"
	configFile  = ".ai/config.yaml"
)

// AC-01: who chose no tracker gets the plan there always was, and a tracker adds to it nothing but its section and, in
// a config that Reel begins, the pattern of its issues.
func TestATrackerAddsNothingButItsSection(t *testing.T) {
	bare, jig := neverJig(t), ownedByJig(t)
	plain, with := planned(proposed(t, bare)), planned(proposedWith(t, bare, chosen("BOOK")))
	if want := "# How this project's process differs from Reel's usual routes. Nothing yet.\nschema: 1\n"; plain[processFile] != want {
		t.Errorf("without a tracker: %q", plain[processFile])
	}
	if strings.Contains(plain[configFile], "issue_pattern") {
		t.Errorf("without a tracker: %q", plain[configFile])
	}
	if section, found := strings.CutPrefix(with[processFile], plain[processFile]+"\nboard:\n"); !found || section == "" {
		t.Errorf("the process file: %q", with[processFile])
	}
	if with[configFile] != plain[configFile]+"task.issue_pattern: 'BOOK-[0-9]+'\n" {
		t.Errorf("the config: %q", with[configFile])
	}
	for path, content := range plain {
		if path != processFile && path != configFile && with[path] != content {
			t.Errorf("%s is another", path)
		}
	}
	if len(with) != len(plain) {
		t.Errorf("%d files, not %d", len(with), len(plain))
	}
	// Where the numbers are plain ones the config knows them too, in a text that YAML does not read as a list.
	numbered := chosen("")
	numbered.Numbers = external.Numbers{Example: "1", Pattern: "[0-9]+"}
	config := planned(proposedWith(t, bare, numbered))[configFile]
	known, err := jigformat.IssuePatternOf([]byte(config))
	if err != nil || known.In("12") != "12" || known.Of("12-fix-login") != "12" || known.Of("fix-login") != "" || config != plain[configFile]+"task.issue_pattern: '[0-9]+'\n" {
		t.Errorf("the config with plain numbers: %q %v", config, err)
	}

	plain, with = planned(proposed(t, jig)), planned(proposedWith(t, jig, chosen("BOOK")))
	if _, there := plain[processFile]; there {
		t.Error("a folder with Jig got a process file without a tracker")
	}
	if !strings.HasPrefix(with[processFile], "schema: 1\n\nboard:\n") || len(with) != len(plain)+1 {
		t.Errorf("with Jig: %d files, not %d: %q", len(with), len(plain), with[processFile])
	}
}

// AC-02: a yes is to the section that was shown. Another one, another file or none is another plan.
func TestOnlyTheSectionThatWasShownIsCommitted(t *testing.T) {
	for name, make := range map[string]func(*testing.T) string{"without Jig": neverJig, "with Jig": ownedByJig} {
		t.Run(name, func(t *testing.T) {
			root := make(t)
			lay(t, root, map[string]string{processFile: "schema: 1\n"})
			commitAll(t, root, "a process of our own")
			plain, p := proposed(t, root), proposedWith(t, root, chosen("BOOK"))
			if p.NoBoard != nil || p.Board == nil || !p.Board.Had || string(p.Board.Old) != "schema: 1\n" || string(p.Board.New) != planned(p)[processFile] || p.Board.Setup.Digest == "" {
				t.Fatalf("%+v %v", p.Board, p.NoBoard)
			}
			another := chosen("BOOK")
			another.Board.Moves.Started = "- x"
			before := kept(t, root)
			for what, a := range map[string]attach.Answer{
				"another section":           {Digest: p.Digest(), Tracker: another},
				"no section":                {Digest: p.Digest()},
				"a section nobody saw":      {Digest: plain.Digest(), Tracker: chosen("BOOK")},
				"a section on another base": {Digest: p.Digest(), Tracker: chosen("BOOK"), Base: "0"},
			} {
				if a.Base == "" {
					a.Base = p.Base
				}
				if _, err := CommitShown(t.Context(), root, a); !errors.Is(err, attach.ErrMoved) {
					t.Errorf("%s: %v", what, err)
				}
			}
			if kept(t, root) != before {
				t.Fatal("the folder was changed")
			}
			commit, err := CommitShown(t.Context(), root, attach.Answer{Base: p.Base, Digest: p.Digest(), Tracker: chosen("BOOK")})
			if err != nil {
				t.Fatal(err)
			}
			if got := runGit(t, root, "cat-file", "blob", commit+":"+processFile); got != strings.TrimSpace(string(p.Board.New)) {
				t.Errorf("%q", got)
			}
			// The file is another by now, so is the plan.
			runGit(t, root, "branch", "-D", "reel/attach")
			lay(t, root, map[string]string{processFile: "schema: 1\n# more\n"})
			commitAll(t, root, "more")
			if _, err := CommitShown(t.Context(), root, attach.Answer{Base: runGit(t, root, "rev-parse", "HEAD"), Digest: p.Digest(), Tracker: chosen("BOOK")}); !errors.Is(err, attach.ErrMoved) {
				t.Errorf("another file: %v", err)
			}
		})
	}
}

// AC-03: what a project's own process file says stands to the byte, it is shown among what changes, and a file the
// section does not fit in gives a reason and the plan without it.
func TestASectionLeavesTheRestOfTheFile(t *testing.T) {
	for name, make := range map[string]func(*testing.T) string{"without Jig": neverJig, "with Jig": ownedByJig} {
		for end, was := range map[string]string{"\n": stageOutside, "\r\n": strings.ReplaceAll(stageOutside, "\n", "\r\n")} {
			t.Run(fmt.Sprintf("%s, %q", name, end), func(t *testing.T) {
				root := make(t)
				lay(t, root, map[string]string{processFile: was})
				commitAll(t, root, "a process of our own")
				with := chosen("BOOK")
				with.Board.Moves.Stages = drawn().Moves.Stages
				p := proposedWith(t, root, with)
				if p.NoBoard != nil || p.Board == nil {
					t.Fatalf("no section: %v", p.NoBoard)
				}
				added, found := strings.CutPrefix(string(p.Board.New), was)
				if !found || strings.Count(added, "\n") != strings.Count(added, end) || strings.Count(added, "board:") != 1 {
					t.Errorf("%q", p.Board.New)
				}
				if slices.Contains(p.Kept, processFile) || p.Bare && string(p.Was[processFile]) != was {
					t.Errorf("kept %q, was %q", p.Kept, p.Was[processFile])
				}
			})
		}
		t.Run(name+", no place for it", func(t *testing.T) {
			for what, was := range map[string]string{
				"a board":           "schema: 1\nboard:\n  server: x\n",
				"not plain lines":   "{schema: 1}\n",
				"stops the runs":    "schema: 1\nnope: 1\n",
				"a link":            "schema: 1\n",
				"no file by itself": "",
			} {
				root := make(t)
				lay(t, root, map[string]string{processFile: was})
				if was == "" || what == "a link" {
					if err := os.Remove(filepath.Join(root, processFile)); err != nil {
						t.Fatal(err)
					}
				}
				if was == "" {
					lay(t, root, map[string]string{processFile + "/x": "x\n"})
				} else if what == "a link" {
					// What git keeps of it reads as a process of its own.
					if err := os.Symlink("schema: 1", filepath.Join(root, processFile)); err != nil {
						t.Fatal(err)
					}
				}
				commitAll(t, root, "a process of our own")
				plain, err := Propose(t.Context(), root, nil)
				if was == "" && err != nil {
					continue // Nothing connects such a folder, with a board or without.
				} else if err != nil {
					t.Fatal(err)
				}
				p := proposedWith(t, root, chosen("BOOK"))
				if p.NoBoard == nil || p.Board != nil || p.Digest() != plain.Digest() {
					t.Errorf("%s: %+v %v", what, p.Board, p.NoBoard)
				}
				if _, err := CommitShown(t.Context(), root, attach.Answer{Base: p.Base, Digest: p.Digest(), Tracker: chosen("BOOK")}); !errors.Is(err, attach.ErrMoved) {
					t.Errorf("%s: committed without the section: %v", what, err)
				}
			}
		})
	}
}

// The merge would write over a process file that git does not hold, and say nothing where git ignores it.
func TestAProcessFileGitDoesNotHoldIsNotWrittenOver(t *testing.T) {
	root := ownedByJig(t)
	lay(t, root, map[string]string{processFile: "schema: 1\n# mine\n"})
	if _, err := Propose(t.Context(), root, nil); err != nil {
		t.Fatalf("without a tracker nothing is written there: %v", err)
	}
	if _, err := Propose(t.Context(), root, chosen("BOOK")); !errors.Is(err, attach.ErrRefused) || !strings.Contains(err.Error(), processFile) {
		t.Errorf("not held: %v", err)
	}
	lay(t, root, map[string]string{".git/info/exclude": processFile + "\n"})
	if err := os.Remove(filepath.Join(root, processFile)); err != nil {
		t.Fatal(err)
	}
	if _, err := Propose(t.Context(), root, chosen("BOOK")); !errors.Is(err, attach.ErrRefused) || !strings.Contains(err.Error(), "ignores") {
		t.Errorf("ignored: %v", err)
	}
}

// The pattern of the issues goes into the config that Reel begins, and is known there; the team's own stays as it is.
func TestThePatternOfTheIssuesGoesOnlyIntoReelsOwnConfig(t *testing.T) {
	root := neverJig(t)
	for short, issue := range map[string]string{"BOOK": "BOOK-1", "A.B": "A.B-1"} {
		p := proposedWith(t, root, chosen(short))
		if p.NoBoard != nil || !p.Board.Pattern {
			t.Fatalf("%s: %+v %v", short, p.Board, p.NoBoard)
		}
		pattern, err := jigformat.IssuePatternOf([]byte(planned(p)[configFile]))
		if err != nil || pattern.Of(issue) != issue || pattern.Of("AXB-1") != "" {
			t.Errorf("%s: %v %v", short, pattern, err)
		}
		if _, err := settings.ParseTeam([]byte(planned(p)[configFile])); err != nil {
			t.Errorf("%s: %v", short, err)
		}
	}
	for _, short := range []string{"", "BO'OK", "BOOK\nagent.git: merge", "КНИГА", strings.Repeat("B", 60)} {
		p := proposedWith(t, root, chosen(short))
		if p.NoBoard == nil || p.Board != nil || strings.Contains(planned(p)[configFile], "issue_pattern") || strings.Contains(planned(p)[processFile], "board") {
			t.Errorf("%q: %+v %v\n%s", short, p.Board, p.NoBoard, planned(p)[configFile])
		}
	}
	for name, root := range map[string]string{"with Jig": ownedByJig(t), "a config of its own": neverJig(t)} {
		if name == "a config of its own" {
			lay(t, root, map[string]string{configFile: "git.base_branch: main\n"})
			commitAll(t, root, "a config")
		}
		p := proposedWith(t, root, chosen("BOOK"))
		if _, changed := planned(p)[configFile]; changed || p.Board == nil || p.Board.Pattern {
			t.Errorf("%s: the team's config is changed: %+v %v", name, p.Board, p.NoBoard)
		}
	}
}

// A connected folder says whether its default branch describes a board, a faulty one too: its settings say what is
// wrong with it.
func TestAFolderSaysWhetherItsDefaultBranchHasABoard(t *testing.T) {
	alone := neverJig(t)
	lay(t, alone, map[string]string{processFile: "schema: 1\nboard:\n  policy: sideways\n"})
	commitAll(t, alone, "a board of the team's")
	if b := branchOf(t, alone); b.State != attach.BranchNone || !b.Board {
		t.Errorf("not connected: %+v", b)
	}
	for name, one := range map[string]struct {
		with *attach.Tracker
		then string
		want bool
	}{
		"none":     {},
		"a board":  {with: chosen("BOOK"), want: true},
		"a faulty": {then: "schema: 1\nboard:\n  policy: sideways\n", want: true},
		"unread":   {then: "schema: 1\nnope: 1\n"},
	} {
		root := neverJig(t)
		p := proposedWith(t, root, one.with)
		if _, err := CommitShown(t.Context(), root, attach.Answer{Base: p.Base, Digest: p.Digest(), Tracker: one.with}); err != nil {
			t.Fatal(err)
		}
		if b := branchOf(t, root); b.Board {
			t.Errorf("%s: before the merge", name)
		}
		runGit(t, root, "merge", "-q", "--ff-only", "reel/attach")
		if one.then != "" {
			lay(t, root, map[string]string{processFile: one.then})
			commitAll(t, root, "another process")
		}
		if b := branchOf(t, root); b.State != attach.Connected || b.Board != one.want {
			t.Errorf("%s: %+v", name, b)
		}
	}
}
