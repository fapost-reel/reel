package claudecode

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/secrets"
	"github.com/fapost-reel/reel/domain/workspace"
	"github.com/fapost-reel/reel/internal/prepared"
)

// fakeSandbox runs no CLI: it replays a stream, does in the tree and the state directory what
// the script says a node did, and runs the short commands, git, with no limits at all.
type fakeSandbox struct {
	stream []byte
	// act is what the node did before it ended: tree and state are its two places.
	act func(tree, state string)
	// last is what a process still alive does until Stop has killed it.
	last func(state string)
	// hold keeps the CLI running until it is interrupted or stopped; deaf ignores the former.
	hold, deaf       bool
	stopErr          error
	checkErr, runErr error
	startErr         error
	// check says how a command of a check ends; the CLI is any other command that is started.
	check func(line, tree, state string) checked
	// checkedCalls are the commands of checks, checkEnv the environment of the last one.
	checkedCalls []string
	checkEnv     []string
	// git, when set, comes before each short command; an error from it is the command's.
	git func(ctx context.Context, args []string) error
	// path is the PATH a login shell of a check gives.
	path string
	// echo, when set, makes the stream from what the CLI was handed.
	echo func(handed string) []byte

	// handed is what the CLI read from its first extra file; handedToGit counts the short
	// commands that were given a file.
	handed      string
	handedToGit int

	mu          sync.Mutex
	limits      []workspace.Limits
	command     workspace.Command
	runEnv      []string
	prompt      []byte
	inputs      []string
	interrupted bool
	stops       int
	// stopped are the attempts Stop was asked about.
	stopped []string
	proc    *fakeProcess
	// procs are the last process of each attempt, checkLimits the limits of each command of a check.
	procs       map[string]*fakeProcess
	checkLimits []workspace.Limits
}

type fakeProcess struct {
	sandbox *fakeSandbox
	ended   chan struct{}
	once    sync.Once
	// out is the copy of stdout a descendant still holds; it is closed by Stop.
	out     *os.File
	written chan struct{}
	code    int
}

// checked is how a command of a check ends.
type checked struct {
	out  string
	code int
	// hang keeps it running until it is interrupted or stopped.
	hang bool
}

func (p *fakeProcess) end() { p.once.Do(func() { close(p.ended) }) }

func (p *fakeProcess) Interrupt() error {
	p.sandbox.mu.Lock()
	defer p.sandbox.mu.Unlock()
	p.sandbox.interrupted = true
	if !p.sandbox.deaf {
		p.end()
	}
	return nil
}

func (p *fakeProcess) Code() int { return p.code }

func (p *fakeProcess) Wait() error {
	<-p.ended
	return errors.New("exit status 1")
}

func (s *fakeSandbox) Check(context.Context) error { return s.checkErr }

// refuses is what the real sandbox refuses of the loopback.
func refuses(limits workspace.Limits) error {
	if limits.Loopback && len(limits.Closed) == 0 {
		return errors.New("the loopback without Reel's ports closed")
	}
	return nil
}

func (s *fakeSandbox) started(attempt string, p *fakeProcess) {
	if s.procs == nil {
		s.procs = map[string]*fakeProcess{}
	}
	s.proc, s.procs[attempt] = p, p
}

func (s *fakeSandbox) Start(_ context.Context, limits workspace.Limits, command workspace.Command) (workspace.Process, error) {
	if err := refuses(limits); err != nil {
		return nil, err
	}
	if s.startErr != nil {
		s.mu.Lock()
		s.command = command
		s.mu.Unlock()
		return nil, s.startErr
	}
	if command.Path == "/bin/zsh" {
		return s.startCheck(limits, command)
	}
	var handed []byte
	if len(command.Extra) > 0 {
		// It ends only when nobody can write to it any more.
		file := command.Extra[0]
		if err := file.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
			return nil, err
		}
		var err error
		if handed, err = io.ReadAll(file); err != nil {
			return nil, err
		}
	}
	fd, err := syscall.Dup(int(command.Stdout.Fd()))
	if err != nil {
		return nil, err
	}
	prompt := new(bytes.Buffer)
	if _, err := prompt.ReadFrom(command.Stdin); err != nil {
		return nil, err
	}
	p := &fakeProcess{sandbox: s, ended: make(chan struct{}), written: make(chan struct{}), out: os.NewFile(uintptr(fd), "stdout")}
	s.mu.Lock()
	s.limits, s.command, s.prompt = append(s.limits, limits), command, prompt.Bytes()
	s.started(limits.Attempt, p)
	s.handed = string(handed)
	stream := s.stream
	if s.echo != nil {
		stream = s.echo(s.handed)
	}
	s.inputs, _ = filepath.Glob(filepath.Join(limits.State, "in", "*"))
	s.mu.Unlock()
	if s.act != nil {
		s.act(limits.Tree, limits.State)
	}
	go func() {
		defer close(p.written)
		_, _ = p.out.Write(stream)
		if !s.hold {
			p.end()
		}
	}()
	return p, nil
}

// startCheck stands for a command of a check: "-lc", the script, "zsh" and the command itself.
func (s *fakeSandbox) startCheck(limits workspace.Limits, command workspace.Command) (workspace.Process, error) {
	if len(limits.Hosts)+len(limits.Own) > 0 {
		return nil, errors.New("a command of a check with a network")
	}
	line := strings.Join(command.Args[3:], " ")
	fd, err := syscall.Dup(int(command.Stdout.Fd()))
	if err != nil {
		return nil, err
	}
	p := &fakeProcess{sandbox: s, ended: make(chan struct{}), written: make(chan struct{}), out: os.NewFile(uintptr(fd), "stdout")}
	s.mu.Lock()
	s.limits, s.checkLimits = append(s.limits, limits), append(s.checkLimits, limits)
	s.started(limits.Attempt, p)
	s.checkedCalls, s.checkEnv = append(s.checkedCalls, line), command.Env
	s.mu.Unlock()
	var c checked
	if s.check != nil {
		c = s.check(line, limits.Tree, limits.State)
	}
	p.code = c.code
	if c.hang {
		p.code = -1
	}
	go func() {
		defer close(p.written)
		_, _ = p.out.WriteString(c.out)
		if !c.hang {
			p.end()
		}
	}()
	return p, nil
}

func (s *fakeSandbox) Run(ctx context.Context, limits workspace.Limits, command workspace.Command) ([]byte, error) {
	if len(limits.Hosts)+len(limits.Own) > 0 {
		return nil, errors.New("a short command with a network")
	}
	if limits.Loopback {
		return nil, errors.New("a short command gets no loopback")
	}
	s.mu.Lock()
	s.limits, s.runEnv = append(s.limits, limits), command.Env
	s.handedToGit += len(command.Extra)
	s.mu.Unlock()
	if s.runErr != nil {
		return nil, s.runErr
	}
	if s.git != nil {
		if err := s.git(ctx, command.Args); err != nil {
			return nil, err
		}
	}
	// The one short command that is not git's asks for the PATH; no machine of CI has to have zsh.
	if command.Path == "/bin/zsh" {
		return []byte(s.path + "\n"), nil
	}
	cmd := exec.CommandContext(ctx, command.Path, command.Args...)
	cmd.Dir, cmd.Env = limits.Tree, command.Env
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("%w: %s", err, stderr.String())
	}
	return out, nil
}

func (s *fakeSandbox) Alive(context.Context, string) (bool, error) { return false, nil }

func (s *fakeSandbox) Stop(_ context.Context, attempt string) error {
	// git's own commands are stopped too; only a started process is waited for.
	s.mu.Lock()
	s.stops++
	s.stopped = append(s.stopped, attempt)
	p, failure := s.procs[attempt], s.stopErr
	s.mu.Unlock()
	if failure != nil || p == nil {
		return failure
	}
	if s.last != nil {
		s.last(s.limits[len(s.limits)-1].State)
		s.last = nil
	}
	p.end()
	<-p.written
	_ = p.out.Close()
	return nil
}

// fakeStore holds one secret, the token.
type fakeStore struct {
	mu                sync.Mutex
	saved             time.Time
	value             []byte
	savedErr, readErr error
	// onSavedAt and onRead come before the answer.
	onSavedAt, onRead func()
	calls             []string
	// given are the slices handed out, to see that they are cleared.
	given [][]byte
}

func (s *fakeStore) SavedAt(_ context.Context, name secrets.Name) (time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, "SavedAt "+string(name))
	if s.onSavedAt != nil {
		s.onSavedAt()
	}
	return s.saved, s.savedErr
}

func (s *fakeStore) Read(_ context.Context, name secrets.Name) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, "Read "+string(name))
	if s.onRead != nil {
		s.onRead()
	}
	if s.readErr != nil {
		return nil, s.readErr
	}
	value := bytes.Clone(s.value)
	s.given = append(s.given, value)
	return value, nil
}

// fakeToken has the shape of a token and is none. It is put together here, so that no file of the
// repository holds one.
func fakeToken() string {
	return "sk-" + "ant-" + "oat01-" + (rand.Text() + rand.Text() + rand.Text() + rand.Text())[:95]
}

// --- a repository, a request and a runtime ---------------------------------------------

func realDir(t testing.TB) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// git runs git with nothing of the person's own configuration.
func git(t testing.TB, dir string, args ...string) string {
	t.Helper()
	out, err := tryGit(dir, args...)
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return out
}

func tryGit(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@example.invalid", "GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@example.invalid"}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("%w: %s", err, stderr.String())
	}
	return strings.TrimSpace(string(out)), nil
}

// stub writes a program to be run at once. No other test may fork meanwhile: its child would hold
// the file open for writing, and Linux refuses to run such a file.
func stub(t testing.TB, path, text string) {
	t.Helper()
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
		t.Fatal(err)
	}
}

func write(t testing.TB, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Error(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Error(err)
	}
}

// noted is a repository that holds the note alone, built once: nearly every test starts with one.
var noted = sync.OnceValues(func() (built struct{ tree, base string }, err error) {
	built.tree = filepath.Join(builtDir, "noted")
	if err = os.MkdirAll(built.tree, 0o700); err != nil {
		return built, err
	}
	err = os.WriteFile(filepath.Join(built.tree, "note.txt"), []byte(note), 0o644)
	if err == nil {
		_, err = tryGit(built.tree, "init", "-q", "--template=")
	}
	if err == nil {
		err = prepared.Quiet(filepath.Join(built.tree, ".git"))
	}
	for _, args := range [][]string{{"add", "-A"}, {"commit", "-q", "-m", "base"}, {"rev-parse", "HEAD"}} {
		if err == nil {
			built.base, err = tryGit(built.tree, args...)
		}
	}
	return built, err
})

const note = "The word is lantern.\n"

func repository(t testing.TB, files map[string]string) (tree, base string) {
	t.Helper()
	tree = realDir(t)
	if len(files) == 0 {
		built, err := noted()
		for _, name := range []string{".git", "note.txt"} {
			if err == nil {
				err = prepared.Copy(filepath.Join(built.tree, name), filepath.Join(tree, name))
			}
		}
		if err == nil {
			err = prepared.Refresh(tree)
		}
		if err != nil {
			t.Fatal(err)
		}
		return tree, built.base
	}
	git(t, tree, "init", "-q")
	write(t, filepath.Join(tree, "note.txt"), note)
	for name, content := range files {
		write(t, filepath.Join(tree, name), content)
	}
	git(t, tree, "add", "-A")
	git(t, tree, "commit", "-q", "-m", "base")
	return tree, git(t, tree, "rev-parse", "HEAD")
}

type fixtureRun struct {
	runtime *Runtime
	sandbox *fakeSandbox
	store   *fakeStore
	request executors.Request
}

// instruction is a stage's text, with what a prompt must not reshape.
var instruction = []byte("# Stage contract\n\nDo the %s {stage}.\n\n## Project notes\n")

func newRun(t testing.TB, stream []byte, output artifacts.Kind) *fixtureRun {
	t.Helper()
	tree, base := repository(t, nil)
	program := filepath.Join(realDir(t), "claude")
	stub(t, program, "#!/bin/sh\nexit 1\n")
	sandbox := &fakeSandbox{stream: stream}
	store := &fakeStore{saved: time.Now().Add(-time.Hour), value: []byte(fakeToken())}
	return &fixtureRun{
		store: store,
		runtime: &Runtime{
			Sandbox: sandbox, Secrets: store, Data: realDir(t), Program: program, grace: 100 * time.Millisecond,
		},
		sandbox: sandbox,
		request: executors.Request{
			Attempt: "attempt-1", Executor: executors.Executor{Runtime: "claude-code", Provider: "subscription", Model: "haiku"},
			Stage: "analyze", Instruction: instruction, InstructionVersion: artifacts.Digest(instruction), Inputs: []executors.Input{{Kind: artifacts.Brief, Content: []byte("# Brief\n")}},
			Output: output, Tree: tree, BaseCommit: base,
		},
	}
}

// outputs is a node that wrote the named files into its output directory.
func outputs(t testing.TB, files map[string]string) func(tree, state string) {
	return func(_, state string) {
		for name, content := range files {
			write(t, filepath.Join(state, "out", name), content)
		}
	}
}

func (f *fixtureRun) start(t testing.TB) executors.Execution {
	t.Helper()
	execution, err := f.runtime.Start(context.Background(), f.request)
	if err != nil {
		t.Fatal(err)
	}
	return execution
}

func result(t testing.TB, execution executors.Execution) executors.Result {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	res, err := execution.Result(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range res.Usage {
		if err := m.Validate(); err != nil {
			t.Error(err)
		}
	}
	return res
}

func observed(execution executors.Execution) (events []executors.Event) {
	for event := range execution.Observe() {
		events = append(events, event)
	}
	return events
}

func types(events []executors.Event) (out []string) {
	for _, e := range events {
		out = append(out, e.Type)
	}
	return slices.Compact(out)
}

func recording(t testing.TB, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// lines is a stream written in a test for a shape that was never recorded.
func lines(all ...string) []byte { return []byte(strings.Join(all, "\n") + "\n") }
