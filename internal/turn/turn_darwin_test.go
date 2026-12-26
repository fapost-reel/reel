// Package turn holds scripts/in-turn, scripts/mac-passed and the hook of Claude Code to what they
// promise: one check of this project at a time on a Mac, and nothing shipped that its tests did not pass on.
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

// world is an environment with a home, and so a turn, of its own.
func world(home string, more ...string) []string {
	env := slices.DeleteFunc(os.Environ(), func(v string) bool {
		name, _, _ := strings.Cut(v, "=")
		return slices.Contains([]string{"HOME", "CI", "REEL_IN_TURN", "GOFLAGS", "CLAUDE_PROJECT_DIR", "MAKEFLAGS", "MAKELEVEL"}, name) ||
			strings.HasPrefix(name, "GIT_")
	})
	env = append(env, "HOME="+home, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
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

// running is a command that has the turn until it is released.
type running struct {
	cmd *exec.Cmd
	in  io.WriteCloser
}

func hold(t *testing.T, dir string, env []string) running {
	t.Helper()
	c := command(t, dir, env, filepath.Join(root(t), "scripts", "in-turn"), "sh", "-c", "echo held; read x || true")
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
	if line, err := bufio.NewReader(out).ReadString('\n'); line != "held\n" {
		t.Fatal(line, err)
	}
	return running{c, in}
}

func (r running) release(t *testing.T) {
	t.Helper()
	r.in.Close()
	if err := r.cmd.Wait(); err != nil {
		t.Error(err)
	}
}

// follower starts a second run and gives the first line it says before the command ran.
func follower(t *testing.T, dir string, env []string) (*exec.Cmd, string, *bufio.Reader, *bytes.Buffer) {
	t.Helper()
	c := command(t, dir, env, filepath.Join(root(t), "scripts", "in-turn"), "echo", "ran")
	out := &bytes.Buffer{}
	c.Stdout = out
	pipe, err := c.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	said := bufio.NewReader(pipe)
	line, _ := said.ReadString('\n')
	return c, line, said, out
}

func TestOneRunAtATime(t *testing.T) {
	t.Parallel()
	home, first, second := t.TempDir(), t.TempDir(), t.TempDir()
	env := world(home)
	holder := hold(t, first, env)
	// A TERM to the script does not give the turn away while the command lives.
	if err := holder.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)

	c, line, said, out := follower(t, second, env)
	if !strings.Contains(line, "waiting") || !strings.Contains(line, filepath.Base(filepath.Dir(first))+"/"+filepath.Base(first)) || !strings.Contains(line, "since") {
		t.Errorf("the second says %q", line)
	}
	time.Sleep(200 * time.Millisecond)
	if out.Len() != 0 {
		t.Error("the second ran beside the first")
	}
	holder.release(t)
	rest, _ := io.ReadAll(said)
	if err := c.Wait(); err != nil {
		t.Fatal(err)
	}
	if out.String() != "ran\n" || !strings.Contains(string(rest), "waited") {
		t.Errorf("%q %q", out, rest)
	}
}

// Several sessions wait at once, for minutes: a wait that asks for the turn without a pause takes a
// whole core each. The test takes the 2 seconds it measures.
func TestAWaitForTheTurnTakesNoCPU(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	env := world(home)
	holder := hold(t, t.TempDir(), env)
	c, _, said, _ := follower(t, t.TempDir(), env)
	time.Sleep(2 * time.Second)
	holder.release(t)
	_, _ = io.Copy(io.Discard, said)
	if err := c.Wait(); err != nil {
		t.Fatal(err)
	}
	if took := c.ProcessState.UserTime() + c.ProcessState.SystemTime(); took > 700*time.Millisecond {
		t.Errorf("a wait of 2 s took %s of CPU", took)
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
	// A run inside a run does not wait for its own parent.
	r = do(t, command(t, dir, world(home), script, script, "sh", "-c", `echo "$GOFLAGS"`))
	if r.code != 0 || r.out != "-trimpath -p=4\n" || r.err != "" {
		t.Errorf("nested: %+v", r)
	}
}

func TestAChildLeftBehindDoesNotHoldTheTurn(t *testing.T) {
	t.Parallel()
	home, dir := t.TempDir(), t.TempDir()
	script := filepath.Join(root(t), "scripts", "in-turn")
	r := do(t, command(t, dir, world(home), script, "sh", "-c", "sleep 30 >/dev/null 2>&1 & echo $!"))
	child, err := strconv.Atoi(strings.TrimSpace(r.out))
	if err != nil {
		t.Fatal(r)
	}
	t.Cleanup(func() { _ = syscall.Kill(child, syscall.SIGKILL) })
	if err := syscall.Kill(child, 0); err != nil {
		t.Fatal("the child is gone:", err)
	}
	if r = do(t, command(t, dir, world(home), script, "true")); r.code != 0 || r.err != "" {
		t.Errorf("%+v", r)
	}
}

func TestWithoutATurnTheCommandStillRuns(t *testing.T) {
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
	if r.code != 0 || r.out != "ran\n" || !strings.Contains(r.err, "no turn") || strings.Contains(r.err, "not permitted") || strings.Count(r.err, "\n") != 1 {
		t.Errorf("in a sandbox: %+v", r)
	}
}

// checkout is a repository with Reel's scripts, Makefile and hook, at origin's main. Its go is a fake
// that passes, or fails where the file "broken" stands beside it in tools.
func checkout(t *testing.T) (dir, tools string, env []string, git func(...string) string) {
	t.Helper()
	dir, tools = t.TempDir(), t.TempDir()
	write(t, tools, "go", "#!/bin/sh\n[ ! -e \""+tools+"/broken\" ]\n")
	env = world(t.TempDir(), "PATH="+tools+":"+os.Getenv("PATH"))
	for _, file := range []string{"Makefile", "scripts/in-turn", "scripts/mac-passed", ".claude/hooks/before-command.sh"} {
		content, err := os.ReadFile(filepath.Join(root(t), file))
		if err != nil {
			t.Fatal(err)
		}
		write(t, dir, file, string(content))
	}
	write(t, dir, "code.go", "package p\n")
	write(t, dir, "README.md", "read me\n")
	write(t, dir, ".gitignore", "*.log\n")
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
