// Package turn holds scripts/in-turn, scripts/mac-passed and the hook of Claude Code to what they
// promise: a check of this project leaves room on the Mac, and nothing shipped that its tests did not pass on.
// It holds scripts/build-tools too: a build that lacks a tool says so before it begins.
package turn

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// root is Reel's own tree, whose scripts are under test.
func root(t *testing.T) string {
	t.Helper()
	dir, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// world is an environment with a home of its own, and a list of running checks of its own beside it.
// What an outer make passes down is dropped: the make of a test takes no variable of the person's command line.
func world(home string, more ...string) []string {
	env := slices.DeleteFunc(os.Environ(), func(v string) bool {
		name, _, _ := strings.Cut(v, "=")
		return slices.Contains([]string{"HOME", "CI", "REEL_IN_TURN", "GOFLAGS", "CLAUDE_PROJECT_DIR", "GOMAXPROCS", "REEL_CHECKS",
			"MAKEFLAGS", "MFLAGS", "MAKEOVERRIDES", "MAKELEVEL", "ALL", "DATA", "PORT", "DELAY", "BESIDE", "WORK", "NEXT_PORT"}, name) ||
			strings.HasPrefix(name, "GIT_")
	})
	env = append(env, "HOME="+home, "REEL_CHECKS="+home+".checks", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid")
	return append(env, more...)
}

func command(t *testing.T, dir string, env []string, name string, args ...string) *exec.Cmd {
	t.Helper()
	ctx, stop := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(stop)
	c := exec.CommandContext(ctx, name, args...)
	c.Dir, c.Env = dir, env
	c.WaitDelay = time.Second
	return c
}

type outcome struct {
	out, err string
	code     int
}

func do(t *testing.T, c *exec.Cmd) outcome {
	t.Helper()
	var out, errs bytes.Buffer
	c.Stdout, c.Stderr = &out, &errs
	err := c.Run()
	var exited *exec.ExitError
	if err != nil && !errors.As(err, &exited) {
		t.Fatal(err)
	}
	return outcome{out: out.String(), err: errs.String(), code: c.ProcessState.ExitCode()}
}

// repository is an empty checkout of its own.
func repository(t *testing.T, env []string) string {
	t.Helper()
	dir := t.TempDir()
	if r := do(t, command(t, dir, env, "git", "init", "-q")); r.code != 0 {
		t.Fatal(r)
	}
	return dir
}

// held is a check that runs until its input is closed.
type held struct {
	c  *exec.Cmd
	in io.WriteCloser
}

// hold starts a check in dir and returns once its command has begun.
func hold(t *testing.T, dir string, env []string) held {
	t.Helper()
	c := command(t, dir, env, filepath.Join(root(t), "scripts", "in-turn"), "sh", "-c", "echo began; read x || true")
	in, err := c.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := c.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	if line, err := bufio.NewReader(out).ReadString('\n'); line != "began\n" {
		t.Fatal(line, err)
	}
	return held{c, in}
}

func (h held) end(t *testing.T) {
	t.Helper()
	h.in.Close()
	if err := h.c.Wait(); err != nil {
		t.Error(err)
	}
}

// Checks of two checkouts run at once: the second ends while the first still runs, and says nothing of a wait.
func TestChecksRunSideBySide(t *testing.T) {
	t.Parallel()
	env := world(t.TempDir())
	first := hold(t, repository(t, env), env)
	script := filepath.Join(root(t), "scripts", "in-turn")
	if r := do(t, command(t, repository(t, env), env, script, "echo", "ran")); r.code != 0 || r.out != "ran\n" || r.err != "" {
		t.Errorf("the second, beside the first: %+v", r)
	}
	first.end(t)
}

// The second check of a checkout says that it waits, and begins once the first has ended.
func TestChecksOfOneCheckoutTakeTurns(t *testing.T) {
	t.Parallel()
	env := world(t.TempDir())
	dir := repository(t, env)
	first := hold(t, dir, env)
	second := command(t, dir, env, filepath.Join(root(t), "scripts", "in-turn"), "echo", "ran")
	var out bytes.Buffer
	second.Stdout = &out
	errs, err := second.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := second.Start(); err != nil {
		t.Fatal(err)
	}
	said := bufio.NewReader(errs)
	if line, err := said.ReadString('\n'); !strings.Contains(line, "another check of this checkout") {
		t.Fatalf("the second did not wait: %q %v, out %q", line, err, out.String())
	}
	// Longer than it waits between two looks.
	time.Sleep(1500 * time.Millisecond)
	// What the second wrote is read only once it has ended: that it still runs is asked of the system.
	if state := strings.TrimSpace(do(t, command(t, dir, env, "ps", "-o", "stat=", "-p", strconv.Itoa(second.Process.Pid))).out); state == "" || strings.HasPrefix(state, "Z") {
		t.Error("the second ended beside the first:", state)
	}
	first.end(t)
	rest, err := io.ReadAll(said)
	if err != nil {
		t.Fatal(err)
	}
	if err := second.Wait(); err != nil || out.String() != "ran\n" || len(rest) != 0 {
		t.Errorf("the second, after the first: %v %q %q", err, out.String(), rest)
	}
}

// A lock holds only while the process that took it is there: a number of a process is soon that of another.
func TestADeadHolderDoesNotBlock(t *testing.T) {
	t.Parallel()
	env := world(t.TempDir())
	script := filepath.Join(root(t), "scripts", "in-turn")
	for when, holder := range map[string]string{
		"a process that is gone":                  "999999 Thu Jan 1 00:00:00 2026",
		"its number, now that of another process": strconv.Itoa(os.Getpid()) + " Thu Jan 1 00:00:00 2026",
		"nothing": "",
	} {
		dir := repository(t, env)
		write(t, dir, ".git/reel-check", holder+"\n")
		began := time.Now()
		r := do(t, command(t, dir, env, script, "echo", "ran"))
		if r.code != 0 || r.out != "ran\n" || r.err != "" || time.Since(began) > 20*time.Second {
			t.Errorf("%s: %+v after %v", when, r, time.Since(began))
		}
		if left, err := filepath.Glob(filepath.Join(dir, ".git", "reel-check.*")); err != nil || len(left) != 0 {
			t.Error(when, left, err)
		}
	}
	// Nor does one that died while it took a dead lock over.
	claimed := repository(t, env)
	write(t, claimed, ".git/reel-check", "999999 Thu Jan 1 00:00:00 2026\n")
	write(t, claimed, ".git/reel-check.of-999999", "999998 Thu Jan 1 00:00:00 2026\n")
	if r := do(t, command(t, claimed, env, script, "echo", "ran")); r.code != 0 || r.out != "ran\n" || r.err != "" {
		t.Errorf("a claim of a dead process: %+v", r)
	}
	// What cannot be written holds nothing up.
	dir := repository(t, env)
	git := filepath.Join(dir, ".git")
	if err := os.Chmod(git, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(git, 0o700) })
	if r := do(t, command(t, dir, env, script, "echo", "ran")); r.code != 0 || r.out != "ran\n" || r.err != "" {
		t.Errorf("a folder that cannot be written: %+v", r)
	}
}

// A lone check has the whole processor; beside others, of any checkout, it has its share of it.
func TestTheShareOfTheProcessor(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	env := world(home)
	script := filepath.Join(root(t), "scripts", "in-turn")
	given := func(env []string) string {
		t.Helper()
		r := do(t, command(t, t.TempDir(), env, script, "sh", "-c", `echo "${GOMAXPROCS-unset}"`))
		if r.code != 0 || r.err != "" {
			t.Errorf("%+v", r)
		}
		return strings.TrimSpace(r.out)
	}
	share := func(n int) string { return strconv.Itoa(max(2, (runtime.NumCPU()+n-1)/n)) }
	if got := given(env); got != "unset" {
		t.Error("alone:", got)
	}
	// Neither a process that is gone counts, nor one whose number is now that of another.
	write(t, home+".checks", "999999", "Thu Jan 1 00:00:00 2026\n")
	write(t, home+".checks", strconv.Itoa(os.Getpid()), "Thu Jan 1 00:00:00 2026\n")
	if got := given(env); got != "unset" {
		t.Error("beside dead ones:", got)
	}
	first, second := hold(t, t.TempDir(), env), hold(t, repository(t, env), env)
	if got := given(env); got != share(3) {
		t.Errorf("beside two: %s, not %s", got, share(3))
	}
	if got := given(append(slices.Clone(env), "GOMAXPROCS=7")); got != "7" {
		t.Error("the person's own:", got)
	}
	var more []held
	for range runtime.NumCPU() {
		more = append(more, hold(t, t.TempDir(), env))
	}
	if got := given(env); got != "2" {
		t.Error("beside many:", got)
	}
	for _, h := range append(more, first, second) {
		h.end(t)
	}
	if got := given(env); got != "unset" {
		t.Error("alone again:", got)
	}
	// Of all that were, the last alone is still listed.
	if left, err := os.ReadDir(home + ".checks"); err != nil || len(left) != 1 {
		t.Error(left, err)
	}
}

func TestWhatARunIsGiven(t *testing.T) {
	t.Parallel()
	home, dir := t.TempDir(), t.TempDir()
	script := filepath.Join(root(t), "scripts", "in-turn")
	mine, err := syscall.Getpriority(syscall.PRIO_PROCESS, 0)
	if err != nil {
		t.Fatal(err)
	}
	r := do(t, command(t, dir, world(home, "GOFLAGS=-count=1"), script, "sh", "-c", `echo "$GOFLAGS"; ps -o nice= -p $$; exit 7`))
	lines := strings.Split(strings.TrimSpace(r.out), "\n")
	if r.code != 7 || len(lines) != 2 || lines[0] != "-count=1 -trimpath -p=4" || strings.TrimSpace(lines[1]) != strconv.Itoa(min(mine+10, 20)) {
		t.Errorf("%+v, own priority %d", r, mine)
	}
	// A run inside a run is given it once.
	r = do(t, command(t, dir, world(home), script, script, "sh", "-c", `echo "$GOFLAGS"; ps -o nice= -p $$`))
	if want := "-trimpath -p=4\n" + strconv.Itoa(min(mine+10, 20)); r.code != 0 || strings.Join(strings.Fields(r.out), " ") != strings.Join(strings.Fields(want), " ") || r.err != "" {
		t.Errorf("nested: %+v", r)
	}
}

func TestTheCommandRunsInCIAndInASandbox(t *testing.T) {
	t.Parallel()
	home, dir := t.TempDir(), t.TempDir()
	script := filepath.Join(root(t), "scripts", "in-turn")
	r := do(t, command(t, dir, world(home, "CI=true"), script, "sh", "-c", `echo "got:$GOFLAGS"`))
	if r.code != 0 || r.out != "got:\n" || r.err != "" {
		t.Errorf("in CI: %+v", r)
	}
	if left, err := os.ReadDir(home); err != nil || len(left) != 0 {
		t.Error("in CI:", left, err)
	}
	// A sandbox of this Mac that lets nothing be written. Inside another sandbox none starts.
	if do(t, command(t, dir, world(home), "sandbox-exec", "-p", "(version 1)(allow default)", "true")).code != 0 {
		t.Skip("no sandbox starts here")
	}
	r = do(t, command(t, dir, world(home), "sandbox-exec", "-p",
		`(version 1)(allow default)(deny file-write*)(allow file-write* (literal "/dev/null"))`, script, "echo", "ran"))
	// Reel reads "Operation not permitted" in a check's output as a refusal of its sandbox.
	if r.code != 0 || r.out != "ran\n" || r.err != "" {
		t.Errorf("in a sandbox: %+v", r)
	}
	// In a checkout too. The sandbox refuses ps, so neither a turn nor a share is asked for; a lock that cannot be
	// written is in TestADeadHolderDoesNotBlock.
	r = do(t, command(t, repository(t, world(home)), world(home), "sandbox-exec", "-p",
		`(version 1)(allow default)(deny file-write*)(allow file-write* (literal "/dev/null"))`, script, "echo", "ran"))
	if r.code != 0 || r.out != "ran\n" || r.err != "" {
		t.Errorf("in a sandbox, in a checkout: %+v", r)
	}
}

// fakeGo stands for go. "list" goes to the real one; it hangs where "hang" stands beside it, and fails
// for the imports of packages where "nodeps" does. Any other call is logged, runs "during" where that stands
// beside it, and fails where "broken" does. None may see the scratch index of scripts/mac-passed.
const fakeGo = `#!/bin/sh
[ -z "${GIT_INDEX_FILE+set}" ] || { echo "GIT_INDEX_FILE is set" >&2; exit 1; }
if [ "$1" = list ]; then
	if [ -e "TOOLS/hang" ]; then sleep 30; fi
	if [ -e "TOOLS/nodeps" ] && [ "$2" = -test ]; then echo "go list broke" >&2; exit 1; fi
	REAL "$@"
	exit
fi
echo "go $*" >>"TOOLS/log"
[ ! -x "TOOLS/during" ] || "TOOLS/during"
[ ! -e "TOOLS/broken" ]
`

// fakeNpm logs its call, and fails as fakeGo does.
const fakeNpm = `#!/bin/sh
[ -z "${GIT_INDEX_FILE+set}" ] || { echo "GIT_INDEX_FILE is set" >&2; exit 1; }
echo "npm $*" >>"TOOLS/log"
[ ! -e "TOOLS/broken" ]
`

// checkout is a repository with Reel's scripts, Makefile and hook, at origin's main. Its go and npm are fakes.
func checkout(t *testing.T) (dir, tools string, env []string, git func(...string) string) {
	t.Helper()
	dir, tools = t.TempDir(), t.TempDir()
	real, err := realGo()
	if err != nil {
		t.Fatal(err)
	}
	write(t, tools, "go", strings.ReplaceAll(strings.ReplaceAll(fakeGo, "TOOLS", tools), "REAL", real))
	write(t, tools, "npm", strings.ReplaceAll(fakeNpm, "TOOLS", tools))
	env = world(t.TempDir(), "PATH="+tools+":"+os.Getenv("PATH"))
	for _, file := range []string{"Makefile", "scripts/in-turn", "scripts/mac-passed", ".claude/hooks/before-command.sh"} {
		content, err := os.ReadFile(filepath.Join(root(t), file))
		if err != nil {
			t.Fatal(err)
		}
		if file == "Makefile" {
			content = []byte(withTinyLists(string(content)))
		}
		write(t, dir, file, string(content))
	}
	for file, content := range tiny {
		write(t, dir, file, content)
	}
	write(t, dir, "code.go", "package p\n")
	write(t, dir, "README.md", "read me\n")
	write(t, dir, ".gitignore", "*.log\nnode_modules/\n")
	git = func(args ...string) string {
		r := do(t, command(t, dir, env, "git", args...))
		if r.code != 0 {
			t.Fatal(args, r.err)
		}
		return r.out
	}
	git("init", "-q", "-b", "main")
	git("add", "-A")
	git("commit", "-qm", "first")
	git("update-ref", "refs/remotes/origin/main", "HEAD")
	return dir, tools, env, git
}

func write(t *testing.T, dir, file, content string) {
	t.Helper()
	path := filepath.Join(dir, file)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o700); err != nil {
		t.Fatal(err)
	}
}

func TestOnlyCodeThatPassedIsGreen(t *testing.T) {
	t.Parallel()
	dir, _, env, git := checkout(t)
	passed := func(args ...string) outcome {
		return do(t, command(t, dir, env, filepath.Join(dir, "scripts", "mac-passed"), args...))
	}
	want := func(green bool, when string) {
		t.Helper()
		if r := passed("check"); green && r.code != 0 || !green && (r.code != 1 || !strings.Contains(r.err, "make mac")) {
			t.Errorf("%s: %+v", when, r)
		}
	}
	hash := func() string {
		r := passed("hash")
		if r.code != 0 || r.out == "" {
			t.Fatal(r)
		}
		return strings.TrimSpace(r.out)
	}
	want(true, "as origin's main")
	write(t, dir, "README.md", "read me again\n")
	want(true, "documents only")
	write(t, dir, ".ai/knowledge/a.md", "a rule\n")
	want(true, "knowledge only")
	// go:embed takes such texts into the program.
	prompt := "domain/process/defaults/implement.md"
	write(t, dir, prompt, "do it\n")
	want(false, "a text that is built in")
	if err := os.Remove(filepath.Join(dir, prompt)); err != nil {
		t.Fatal(err)
	}
	write(t, dir, "new.go", "package p\n")
	want(false, "a file in no commit")
	before := hash()
	if r := passed("record", before); r.code != 0 {
		t.Fatal(r)
	}
	want(true, "recorded")
	if staged := git("diff", "--cached", "--name-only"); staged != "" {
		t.Error("the index changed:", staged)
	}
	git("add", "-A")
	git("commit", "-qm", "second")
	if hash() != before {
		t.Error("a commit changed the hash")
	}
	write(t, dir, "notes.md", "a note\n")
	write(t, dir, "out.log", "ignored\n")
	want(true, "a document and an ignored file")
	write(t, dir, "new.go", "package q\n")
	want(false, "edited")
	// The code changed while the tests ran: nothing is recorded, and nothing fails.
	if r := passed("record", before); r.code != 0 || r.err == "" {
		t.Error(r)
	}
	want(false, "changed under the tests")
}

func TestMakeMacRecordsOnlyAPass(t *testing.T) {
	t.Parallel()
	dir, tools, env, _ := checkout(t)
	write(t, dir, "code.go", "package q\n")
	check := func() int {
		return do(t, command(t, dir, env, filepath.Join(dir, "scripts", "mac-passed"), "check")).code
	}
	write(t, tools, "broken", "")
	if r := do(t, command(t, dir, env, "make", "mac")); r.code == 0 || check() != 1 {
		t.Errorf("failed tests: %+v", r)
	}
	if err := os.Remove(filepath.Join(tools, "broken")); err != nil {
		t.Fatal(err)
	}
	if r := do(t, command(t, dir, env, "make", "mac")); r.code != 0 || check() != 0 {
		t.Errorf("passed tests: %+v", r)
	}
}

// It takes over 5 s for the hook's some 40 runs, and each ship among them starts git and mac-passed.
func TestTheHook(t *testing.T) {
	t.Parallel()
	dir, _, env, git := checkout(t)
	other := t.TempDir()
	if r := do(t, command(t, other, env, "git", "init", "-q")); r.code != 0 {
		t.Fatal(r)
	}
	hook := func(cwd, line string) outcome {
		t.Helper()
		// As Claude Code writes it: & < > stand as they are.
		input := &bytes.Buffer{}
		encoder := json.NewEncoder(input)
		encoder.SetEscapeHTML(false)
		if err := encoder.Encode(map[string]any{"cwd": cwd, "tool_name": "Bash", "tool_input": map[string]string{"command": line, "description": "Run it (go test)"}}); err != nil {
			t.Fatal(err)
		}
		c := command(t, other, append(slices.Clone(env), "CLAUDE_PROJECT_DIR="+dir), "bash", filepath.Join(dir, ".claude", "hooks", "before-command.sh"))
		c.Stdin = input
		return do(t, c)
	}
	refused := func(line, word string) {
		t.Helper()
		if r := hook(dir, line); r.code != 2 || !strings.Contains(r.err, word) {
			t.Errorf("%q passes: %+v", line, r)
		}
	}
	passes := func(cwd, line string) {
		t.Helper()
		if r := hook(cwd, line); r.code != 0 {
			t.Errorf("%q is refused: %+v", line, r)
		}
	}
	for _, line := range []string{
		"go test ./...", "cd x && FOO=1 go test -run X ./a", "ls; go test", "echo $(go test ./a)",
		"true\ngo test ./a", `GOFLAGS="-count=1 -v" go test ./a`, "for p in a b; do go test $p; done",
		"if go test ./a; then echo; fi", "! go test ./a", "env A=1 go test ./a",
	} {
		refused(line, "scripts/in-turn")
	}
	for _, line := range []string{
		"scripts/in-turn go test ./...", `git commit -m "fix: go test was slow; go test again"`, "grep -rn 'x|go test' .",
		"go vet ./...", "echo go test", "go testing",
		"cat > m <<'E'\nIt refuses a bare\ngo test, and more.\nE",
	} {
		passes(dir, line)
	}
	passes(other, "go test ./...")

	ship := ".ai/scripts/jig task ship x --message-file m"
	passes(dir, ship)
	write(t, dir, "code.go", "package q\n")
	refused(ship, "make mac")
	refused("jig verify && jig task ship x", "make mac")
	refused("bash .ai/scripts/jig task ship x", "make mac")
	refused("cat > m <<'E'\nwords\nE\njig task ship x", "make mac")
	// What cannot be told is not taken for a pass.
	index := filepath.Join(dir, ".git", "index")
	saved, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	write(t, dir, ".git/index", "broken")
	refused(ship, "not shipped")
	write(t, dir, ".git/index", string(saved))
	// A folder that is no checkout: the project's own is judged.
	if r := hook(t.TempDir(), ship); r.code != 2 {
		t.Errorf("no checkout: %+v", r)
	}
	passes(other, ship)
	passes(dir, `grep "jig task ship" AGENTS.md`)
	worktree := filepath.Join(t.TempDir(), "tree")
	git("worktree", "add", "-q", "--detach", worktree)
	write(t, worktree, "code.go", "package r\n")
	if r := hook(worktree, ship); r.code != 2 {
		t.Errorf("a worktree is judged by its own code: %+v", r)
	}
	// A command that goes to another tree first is judged there.
	clean := filepath.Join(t.TempDir(), "clean")
	git("worktree", "add", "-q", "--detach", clean)
	passes(dir, "cd "+clean+" && "+ship)
	if r := hook(clean, "cd "+dir+" && "+ship); r.code != 2 {
		t.Errorf("after cd: %+v", r)
	}
	// A tree from before these scripts has nothing to be held to.
	if err := os.RemoveAll(filepath.Join(worktree, "scripts")); err != nil {
		t.Fatal(err)
	}
	passes(worktree, ship)
	passes(worktree, "go test ./...")

	// After a pass of make mac the refusal of a test edit is handed on as it is.
	if r := do(t, command(t, dir, env, "make", "mac")); r.code != 0 {
		t.Fatal(r)
	}
	write(t, dir, "code_test.go", "package q\n")
	refused(ship, "scripts/mac-passed tests")
	if r := do(t, command(t, dir, env, filepath.Join(dir, "scripts", "mac-passed"), "tests")); r.code != 0 {
		t.Fatal(r)
	}
	passes(dir, ship)
}

const (
	laravel  = "adapters/delivery/laravel"
	pageTest = laravel + "/resources/js/x.test.ts"
)

// shipped is a checkout with tests of Go and of the interface.
type shipped struct {
	dir, tools string
	env        []string
	git        func(...string) string
}

func withTests(t *testing.T) shipped {
	t.Helper()
	dir, tools, env, git := checkout(t)
	for _, file := range []string{"p/a.go", "p/a_test.go", "q/b.go", "q/b_test.go"} {
		write(t, dir, file, "package "+file[:1]+"\n")
	}
	write(t, dir, pageTest, "test\n")
	git("add", "-A")
	git("commit", "-qm", "tests")
	git("update-ref", "refs/remotes/origin/main", "HEAD")
	// Ahead of it by a change that reaches the list: else an edit of a light test needs nothing.
	write(t, dir, "dep/dep.go", "package dep\n")
	git("commit", "-qam", "ahead")
	return shipped{dir, tools, env, git}
}

// passedMac is withTests after make mac passed on it.
func passedMac(t *testing.T) shipped {
	t.Helper()
	s := withTests(t)
	if r := do(t, command(t, s.dir, s.env, "make", "mac")); r.code != 0 {
		t.Fatal(r)
	}
	s.ran(t)
	return s
}

func (s shipped) mac(t *testing.T, arg string) outcome {
	t.Helper()
	return do(t, command(t, s.dir, s.env, filepath.Join(s.dir, "scripts", "mac-passed"), arg))
}

// ran gives the calls of go and npm that ran tests since the last time it was asked.
func (s shipped) ran(t *testing.T) []string {
	t.Helper()
	log := filepath.Join(s.tools, "log")
	content, err := os.ReadFile(log)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	remove(t, s.tools, "log")
	return strings.Split(strings.TrimSpace(string(content)), "\n")
}

func (s shipped) green(t *testing.T, when string) {
	t.Helper()
	if r := s.mac(t, "check"); r.code != 0 {
		t.Errorf("%s: %+v", when, r)
	}
}

// asksForTests holds the refusal to naming the command and the files, and not make mac.
func (s shipped) asksForTests(t *testing.T, when string, files ...string) {
	t.Helper()
	r := s.mac(t, "check")
	if r.code != 1 || !strings.Contains(r.err, "scripts/mac-passed tests") || strings.Contains(r.err, "make mac") {
		t.Errorf("%s: %+v", when, r)
	}
	for _, file := range files {
		if !strings.Contains(r.err, file) {
			t.Errorf("%s: %s is not named: %q", when, file, r.err)
		}
	}
}

// asksForMac holds both check and tests to asking for make mac, with no test run.
func (s shipped) asksForMac(t *testing.T, when string) {
	t.Helper()
	if r := s.mac(t, "check"); r.code != 1 || !strings.Contains(r.err, "make mac") || strings.Contains(r.err, "mac-passed tests") {
		t.Errorf("%s: check: %+v", when, r)
	}
	if r := s.mac(t, "tests"); r.code != 1 || !strings.Contains(r.err, "make mac") {
		t.Errorf("%s: tests: %+v", when, r)
	}
	if ran := s.ran(t); ran != nil {
		t.Errorf("%s: ran %q", when, ran)
	}
}

// pass runs the changed tests, which must be these calls, and leaves the check green.
func (s shipped) pass(t *testing.T, when string, calls ...string) {
	t.Helper()
	if r := s.mac(t, "tests"); r.code != 0 {
		t.Errorf("%s: %+v", when, r)
	}
	if ran := s.ran(t); !slices.Equal(ran, calls) {
		t.Errorf("%s: ran %q, not %q", when, ran, calls)
	}
	s.green(t, when)
}

func remove(t *testing.T, dir, file string) {
	t.Helper()
	if err := os.Remove(filepath.Join(dir, file)); err != nil {
		t.Fatal(err)
	}
}

func TestAfterMakeMacTheChangedTestsAreEnough(t *testing.T) {
	t.Parallel()
	s := passedMac(t)
	write(t, s.dir, "p/a_test.go", "package p // edited\n")
	s.asksForTests(t, "edited", "p/a_test.go")
	s.pass(t, "edited", "go test ./p")
	write(t, s.dir, "p/a_test.go", "package p // edited again\n")
	s.asksForTests(t, "edited after its pass", "p/a_test.go")
	s.pass(t, "edited after its pass", "go test ./p")
	if err := os.Chmod(filepath.Join(s.dir, "p/a_test.go"), 0o600); err != nil {
		t.Fatal(err)
	}
	s.asksForTests(t, "another mode", "p/a_test.go")
	s.pass(t, "another mode", "go test ./p")

	write(t, s.dir, "r/c_test.go", "package r\n")
	s.asksForTests(t, "added", "r/c_test.go")
	s.pass(t, "added", "go test ./r")
	// The other tests of the package may have leaned on what the file held.
	remove(t, s.dir, "q/b_test.go")
	s.asksForTests(t, "deleted", "q/b_test.go")
	s.pass(t, "deleted", "go test ./q")
	// Nothing is left of the package to run.
	remove(t, s.dir, "r/c_test.go")
	s.asksForTests(t, "the last file of a package deleted", "r/c_test.go")
	s.pass(t, "the last file of a package deleted")

	write(t, s.dir, "p/a_test.go", "package p // with another\n")
	write(t, s.dir, "q/d_test.go", "package q\n")
	s.asksForTests(t, "two packages", "p/a_test.go", "q/d_test.go")
	s.pass(t, "two packages", "go test ./p ./q")
	// Documents beside the tests ask for nothing.
	write(t, s.dir, "README.md", "read me again\n")
	s.green(t, "a document")
	s.git("add", "-A")
	s.git("commit", "-qm", "tests again")
	s.green(t, "committed")
	if staged := s.git("diff", "--cached", "--name-only"); staged != "" {
		t.Error("the index changed:", staged)
	}
}

func TestWhatIsNotATestAsksForMakeMac(t *testing.T) {
	t.Parallel()
	s := passedMac(t)
	for _, files := range [][]string{
		{"p/a_test.go", "p/a.go"},
		{"Makefile"},
		{"p/helpers.go"},
		{"p/testdata/x_test.go"},
		{laravel + "/resources/js/testdata/y.test.ts"},
		{"web/y.test.ts"},
		{"p/é_test.go"},
		{"p/a b_test.go"},
	} {
		for _, file := range files {
			content := "package p // changed\n"
			if file == "Makefile" {
				content = "# changed\n" + s.git("show", "HEAD:Makefile")
			}
			write(t, s.dir, file, content)
		}
		s.asksForMac(t, strings.Join(files, " and "))
		s.git("checkout", "-q", "--", ".")
		s.git("clean", "-qfd")
	}
	if err := os.Symlink("a.go", filepath.Join(s.dir, "p/l_test.go")); err != nil {
		t.Fatal(err)
	}
	s.asksForMac(t, "a symlink")
	remove(t, s.dir, "p/l_test.go")
	s.green(t, "all taken back")
}

func TestTestsAloneDoNotStandForMakeMac(t *testing.T) {
	t.Parallel()
	s := withTests(t)
	write(t, s.dir, "p/a_test.go", "package p // edited\n")
	s.asksForMac(t, "make mac never passed here")
	// The record of an earlier scripts/mac-passed: one hash.
	write(t, s.dir, ".git/reel-mac-passed", "e69de29bb2d1d6434b8b29ae775ad8c2e48c5391\n")
	s.asksForMac(t, "an old record")
}

func TestATestFileThatIsNotBuiltAsksForMakeMac(t *testing.T) {
	t.Parallel()
	s := passedMac(t)
	for file, content := range map[string]string{
		"p/never_test.go": "//go:build never\n\npackage p\n",
		"p/_x_test.go":    "package p\n",
		"p/a_test.go":     "//go:build never\n\npackage p\n",
	} {
		write(t, s.dir, file, content)
		if r := s.mac(t, "tests"); r.code != 1 || !strings.Contains(r.err, "make mac") || !strings.Contains(r.err, file) {
			t.Errorf("%s: %+v", file, r)
		}
		if ran := s.ran(t); ran != nil {
			t.Errorf("%s: ran %q", file, ran)
		}
		if r := s.mac(t, "check"); r.code != 1 {
			t.Errorf("%s: recorded: %+v", file, r)
		}
		s.git("checkout", "-q", "--", ".")
		s.git("clean", "-qfd")
	}
}

func TestOnlyTestsThatPassedAreRecorded(t *testing.T) {
	t.Parallel()
	s := passedMac(t)
	write(t, s.dir, "p/a_test.go", "package p // edited\n")
	write(t, s.tools, "broken", "")
	if r := s.mac(t, "tests"); r.code == 0 {
		t.Errorf("failed tests: %+v", r)
	}
	s.asksForTests(t, "failed tests", "p/a_test.go")
	remove(t, s.tools, "broken")
	s.ran(t)

	write(t, s.tools, "during", "#!/bin/sh\necho '// more' >>p/a_test.go\n")
	if r := s.mac(t, "tests"); r.code == 0 || !strings.Contains(r.err, "changed while") {
		t.Errorf("changed under the tests: %+v", r)
	}
	s.asksForTests(t, "changed under the tests", "p/a_test.go")
	remove(t, s.tools, "during")
	s.ran(t)
	s.pass(t, "at last", "go test ./p")
}

func TestTheChangedTestsOfTheInterface(t *testing.T) {
	t.Parallel()
	s := passedMac(t)
	write(t, s.dir, pageTest, "test more\n")
	s.asksForTests(t, "edited", pageTest)
	// npm would fetch vitest where it is not installed.
	if r := s.mac(t, "tests"); r.code != 1 || !strings.Contains(r.err, "npm --prefix "+laravel+" ci") {
		t.Errorf("without node_modules: %+v", r)
	}
	if ran := s.ran(t); ran != nil {
		t.Errorf("without node_modules: ran %q", ran)
	}
	write(t, s.dir, laravel+"/node_modules/.bin/vitest", "")
	vitest := "npm --prefix " + laravel + " exec -- vitest run --passWithNoTests=false --root " + laravel + " "
	write(t, s.tools, "broken", "")
	if r := s.mac(t, "tests"); r.code == 0 {
		t.Errorf("failed tests: %+v", r)
	}
	s.asksForTests(t, "failed tests", pageTest)
	remove(t, s.tools, "broken")
	s.ran(t)
	s.pass(t, "edited", vitest+"resources/js/x.test.ts")

	write(t, s.dir, "p/a_test.go", "package p // edited\n")
	write(t, s.dir, laravel+"/resources/js/sub/z.test.ts", "test\n")
	s.pass(t, "both", "go test ./p", vitest+"resources/js/sub/z.test.ts")
	remove(t, s.dir, pageTest)
	s.asksForTests(t, "deleted", pageTest)
	s.pass(t, "deleted")
}

// The hook holds nobody unless Claude Code is told of it, and the shared cache needs GOFLAGS there.
func TestClaudeCodeIsToldOfTheHook(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile(filepath.Join(root(t), ".claude", "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var settings struct {
		Env   map[string]string
		Hooks map[string][]struct {
			Matcher string
			Hooks   []struct{ Command string }
		}
	}
	if err := json.Unmarshal(raw, &settings); err != nil {
		t.Fatal(err)
	}
	wired := false
	for _, entry := range settings.Hooks["PreToolUse"] {
		for _, h := range entry.Hooks {
			wired = wired || entry.Matcher == "Bash" && strings.Contains(h.Command, ".claude/hooks/before-command.sh")
		}
	}
	if !wired {
		t.Error("no PreToolUse hook on Bash runs .claude/hooks/before-command.sh")
	}
	if !strings.Contains(settings.Env["GOFLAGS"], "-trimpath") {
		t.Error("env.GOFLAGS has no -trimpath")
	}
}
