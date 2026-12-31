package claudecode

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/workspace"
)

// talkSandbox starts no CLI: it holds the terminal open as a running one would, until a stop.
type talkSandbox struct {
	workspace.Sandbox
	// last is what a process does while it is being stopped.
	last    func()
	stopErr error

	mu      sync.Mutex
	limits  []workspace.Limits
	command workspace.Command
	handed  string
	slave   *os.File
	ended   chan struct{}
	stops   int
	// code is what the process that ends now ended with.
	code int
	// started is every command that was started, on a terminal.
	started []workspace.Command
}

// Run runs git for real: the patch of a conversation is applied by it.
func (s *talkSandbox) Run(ctx context.Context, l workspace.Limits, c workspace.Command) ([]byte, error) {
	cmd := exec.CommandContext(ctx, c.Path, c.Args...)
	cmd.Dir, cmd.Env = l.Tree, c.Env
	out, err := cmd.Output()
	var failed *exec.ExitError
	if errors.As(err, &failed) {
		err = fmt.Errorf("%w: %s", err, failed.Stderr)
	}
	return out, err
}

func (s *talkSandbox) starts() []workspace.Command {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.started)
}

func (s *talkSandbox) Check(context.Context) error { return nil }

func (s *talkSandbox) Start(_ context.Context, l workspace.Limits, c workspace.Command) (workspace.Process, error) {
	handed, err := io.ReadAll(c.Extra[0])
	if err != nil {
		return nil, err
	}
	fd, err := syscall.Dup(int(c.Stdout.Fd()))
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.limits, s.command, s.handed = append(s.limits, l), c, string(handed)
	s.slave, s.ended = os.NewFile(uintptr(fd), "slave"), make(chan struct{})
	s.started, s.code = append(s.started, c), 0
	return talkProcess{s.ended, s}, nil
}

func (s *talkSandbox) Stop(context.Context, string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stops++
	if s.last != nil {
		s.last()
		s.last = nil
	}
	if s.stopErr != nil {
		return s.stopErr
	}
	s.end()
	return nil
}

// end is the agent's exit; the caller holds mu.
func (s *talkSandbox) end() {
	if s.slave == nil {
		return
	}
	_ = s.slave.Close()
	s.slave = nil
	close(s.ended)
}

func (s *talkSandbox) exit() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.end()
}

// startsOnly keeps the limits of what is started.
type startsOnly struct {
	workspace.Sandbox
	limits []workspace.Limits
}

func (r *startsOnly) Start(ctx context.Context, l workspace.Limits, c workspace.Command) (workspace.Process, error) {
	r.limits = append(r.limits, l)
	return r.Sandbox.Start(ctx, l, c)
}

type talkProcess struct {
	ended chan struct{}
	of    *talkSandbox
}

func (p talkProcess) Interrupt() error { return nil }
func (p talkProcess) Wait() error      { <-p.ended; return nil }
func (p talkProcess) Code() int {
	p.of.mu.Lock()
	defer p.of.mu.Unlock()
	return p.of.code
}

type talking struct {
	*testing.T
	runtime *Runtime
	box     *talkSandbox
	store   *fakeStore
	talk    executors.Talk
	state   string
	out     string

	mu     sync.Mutex
	judged []string
}

// newTalking is a runtime whose checker refuses whatever says "refuse me".
func newTalking(t *testing.T) *talking {
	t.Helper()
	f := newRun(t, nil, artifacts.Specification)
	k := &talking{T: t, runtime: f.runtime, box: &talkSandbox{}, store: f.store}
	k.runtime.Sandbox, k.runtime.look = k.box, 10*time.Millisecond
	k.talk = executors.Talk{
		Attempt: "dialog-ONE", Executor: f.request.Executor, Tree: f.request.Tree,
		Instruction: []byte("# A conversation\n"), Files: []executors.File{{Name: "1-opening.md", Content: []byte("Title: a filter\n")}}, Result: "brief.json",
		Check: func(_ context.Context, content []byte) error {
			k.mu.Lock()
			defer k.mu.Unlock()
			k.judged = append(k.judged, string(content))
			if strings.Contains(string(content), "refuse me") {
				return errors.New("the brief is refused")
			}
			return nil
		},
	}
	data, err := filepath.EvalSymlinks(k.runtime.Data)
	if err != nil {
		t.Fatal(err)
	}
	k.state = filepath.Join(data, "state", k.talk.Attempt)
	k.out = filepath.Join(k.state, "out", "brief.json")
	return k
}

func (k *talking) start() executors.Conversation {
	k.Helper()
	c, err := k.runtime.Talk(context.Background(), k.talk)
	if err != nil {
		k.Fatal(err)
	}
	k.Cleanup(func() {
		k.box.mu.Lock()
		k.box.stopErr = nil
		k.box.mu.Unlock()
		_ = c.Close(context.Background())
		k.box.exit()
	})
	return c
}

// leave writes the result as the instruction says: beside it, then renamed.
func (k *talking) leave(content string) {
	k.Helper()
	write(k.T, k.out+".tmp", content)
	if err := os.Rename(k.out+".tmp", k.out); err != nil {
		k.Fatal(err)
	}
}

func (k *talking) notice(c executors.Conversation) string {
	k.Helper()
	select {
	case n := <-c.Notices():
		return n
	case <-c.Done():
		k.Fatal("the conversation ended")
	case <-time.After(10 * time.Second):
		k.Fatal("no notice came")
	}
	return ""
}

func (k *talking) ended(c executors.Conversation) ([]byte, error) {
	k.Helper()
	select {
	case <-c.Done():
	case <-time.After(10 * time.Second):
		k.Fatal("the conversation goes on")
	}
	return c.Result()
}

// goesOn gives the runtime several looks and says that it neither ended nor spoke.
func (k *talking) goesOn(c executors.Conversation) {
	k.Helper()
	select {
	case <-c.Done():
		k.Error("the conversation ended")
	case n := <-c.Notices():
		k.Errorf("a notice: %s", n)
	case <-time.After(200 * time.Millisecond):
	}
}

func (k *talking) refused() string {
	k.Helper()
	b, err := os.ReadFile(filepath.Join(k.state, "refused.md"))
	if err != nil {
		k.Fatal(err)
	}
	return string(b)
}

func gone(path string) bool {
	_, err := os.Lstat(path)
	return errors.Is(err, fs.ErrNotExist)
}

// A conversation is bound exactly as a stage is: the same limits, the same environment but for
// what a terminal needs, the token on its descriptor alone.
func TestATalkIsBoundAsAStage(t *testing.T) {
	k := newTalking(t)

	stream, err := os.ReadFile(filepath.Join("testdata", "success.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	stage := newRun(t, stream, artifacts.Specification)
	// The commits of two trees are one only when they were made in the same second.
	stage.request.Tree, stage.request.BaseCommit = k.talk.Tree, git(t, k.talk.Tree, "rev-parse", "HEAD")
	stage.runtime.Data, stage.runtime.Program = k.runtime.Data, k.runtime.Program
	starts := &startsOnly{Sandbox: stage.sandbox}
	stage.runtime.Sandbox = starts
	execution, err := stage.runtime.Start(context.Background(), stage.request)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := execution.Result(context.Background()); err != nil {
		t.Fatal(err)
	}

	k.start()
	// The CLI is the one command a stage starts; git is run.
	want := starts.limits[0]
	want.Attempt, want.State = k.talk.Attempt, k.state
	if got := k.box.limits[0]; !reflect.DeepEqual(got, want) {
		t.Errorf("the limits of a talk are %+v, a stage has %+v", got, want)
	}

	c := k.box.command
	if !c.Terminal || c.Stdin == nil || c.Stdin != c.Stdout || c.Stdin != c.Stderr || len(c.Extra) != 1 {
		t.Errorf("the command has no terminal of its own, or more than its token: %+v", c)
	}
	token := string(k.store.value)
	if k.box.handed != token || strings.Contains(strings.Join(append(c.Env, c.Args...), "\n"), token) {
		t.Error("the token does not go by its descriptor alone")
	}
	for _, pair := range []string{
		"TERM=xterm-256color", "CLAUDE_CODE_OAUTH_TOKEN_FILE_DESCRIPTOR=3", "CLAUDE_CONFIG_DIR=" + filepath.Join(k.state, "claude"),
		"CLAUDE_CODE_SKIP_PROMPT_HISTORY=1", "CLAUDE_CODE_DISABLE_CLAUDE_MDS=1", "CLAUDE_CODE_DISABLE_AUTO_MEMORY=1",
		"CLAUDE_CODE_DISABLE_ALTERNATE_SCREEN=1", "CLAUDE_CODE_DISABLE_TERMINAL_TITLE=1", "TMPDIR=" + filepath.Join(k.state, "tmp"),
	} {
		name, _, _ := strings.Cut(pair, "=")
		var has []string
		for _, e := range c.Env {
			if strings.HasPrefix(e, name+"=") {
				has = append(has, e)
			}
		}
		if len(has) != 1 || has[0] != pair {
			t.Errorf("the environment has %q, want %q", has, pair)
		}
	}
	value := func(flag string) string {
		if i := slices.Index(c.Args, flag); i >= 0 && i+1 < len(c.Args) {
			return c.Args[i+1]
		}
		return "absent"
	}
	prompt := filepath.Join(k.state, "prompt.md")
	instruction := filepath.Join(k.state, "instruction.md")
	for flag, want := range map[string]string{
		"--model": "haiku", "--setting-sources": "", "--permission-mode": "bypassPermissions",
		"--tools": "Bash,Read,Edit,Write,Glob,Grep", "--append-system-prompt-file": prompt,
		"--session-id": "absent", "--resume": "absent",
	} {
		if got := value(flag); got != want {
			t.Errorf("%s is %q, want %q", flag, got, want)
		}
	}
	// The settings are Reel's three and no more: the greeting of the mode, and where the CLI notes
	// what the conversation cost and whose turn it is.
	var settings map[string]any
	if err := json.Unmarshal([]byte(value("--settings")), &settings); err != nil || len(settings) != 3 || settings["hooks"] == nil ||
		settings["skipDangerousModePermissionPrompt"] != true || !strings.Contains(fmt.Sprint(settings["statusLine"]), filepath.Join(k.state, "status.json")) {
		t.Errorf("the settings are %s", value("--settings"))
	}
	// --tools takes several values: a flag stands between it and the first line. A directory added
	// with --add-dir has the CLI ask the person whether they trust it.
	if n := len(c.Args); !slices.Contains(c.Args, "--strict-mcp-config") || !slices.Contains(c.Args, "--disable-slash-commands") ||
		slices.Contains(c.Args, "-p") || slices.Contains(c.Args, "--add-dir") || c.Args[n-3] != "--append-system-prompt-file" ||
		!strings.Contains(c.Args[n-1], instruction) || strings.HasPrefix(c.Args[n-1], "-") {
		t.Errorf("the arguments: %q", c.Args)
	}

	// The system prompt says nothing of this conversation: a session that goes on keeps it.
	if said, err := os.ReadFile(prompt); err != nil || strings.Contains(string(said), k.state) || strings.Contains(string(said), "# A conversation\n\n## This") {
		t.Errorf("the system prompt is %q, %v", said, err)
	}
	said, err := os.ReadFile(instruction)
	if err != nil {
		t.Fatal(err)
	}
	opening := filepath.Join(k.state, "in", "1-opening.md")
	for _, want := range []string{"# A conversation\n", opening, "Result file: " + k.out, filepath.Join(k.state, "refused.md")} {
		if !strings.Contains(string(said), want) {
			t.Errorf("the instruction lacks %q:\n%s", want, said)
		}
	}
	if b, _ := os.ReadFile(opening); string(b) != "Title: a filter\n" {
		t.Errorf("the opening is %q", b)
	}
	var config struct {
		Onboarded bool   `json:"hasCompletedOnboarding"`
		Theme     string `json:"theme"`
		Projects  map[string]struct {
			Trusted bool `json:"hasTrustDialogAccepted"`
		} `json:"projects"`
	}
	b, err := os.ReadFile(filepath.Join(k.state, "claude", ".claude.json"))
	if err == nil {
		err = json.Unmarshal(b, &config)
	}
	tree, _ := filepath.EvalSymlinks(k.talk.Tree)
	if info, serr := os.Stat(filepath.Join(k.state, "claude", ".claude.json")); err != nil || serr != nil || info.Mode().Perm() != 0o600 ||
		!config.Onboarded || config.Theme != "dark" || len(config.Projects) != 1 || !config.Projects[tree].Trusted {
		t.Errorf("the config of the CLI is %s: %v %v", b, err, serr)
	}
}

func TestATerminalCarriesBothWays(t *testing.T) {
	k := newTalking(t)
	c := k.start()
	if _, err := k.box.slave.WriteString("from the agent\n"); err != nil {
		t.Fatal(err)
	}
	lines := bufio.NewReader(c)
	if line, err := lines.ReadString('\n'); strings.TrimSpace(line) != "from the agent" {
		t.Errorf("read %q, %v", line, err)
	}
	if _, err := c.Write([]byte("by the person\n")); err != nil {
		t.Fatal(err)
	}
	if line, err := bufio.NewReader(k.box.slave).ReadString('\n'); line != "by the person\n" {
		t.Errorf("the agent read %q, %v", line, err)
	}
	if err := c.Resize(120, 40); err != nil {
		t.Error(err)
	}
	k.box.exit()
	// The reading ends by itself once the agent is gone, and says no more than that.
	for {
		if _, err := lines.ReadString('\n'); err != nil {
			if err != io.EOF {
				t.Errorf("the reading ended with %v", err)
			}
			break
		}
	}
}

func TestABriefThatIsTakenEndsTheTalk(t *testing.T) {
	k := newTalking(t)
	c := k.start()
	k.leave(`{"title":"t"}`)
	got, err := k.ended(c)
	if err != nil || string(got) != `{"title":"t"}` {
		t.Errorf("the result is %q, %v", got, err)
	}
	if k.box.stops == 0 || !gone(k.state) {
		t.Errorf("stops %d, the state is gone: %v", k.box.stops, gone(k.state))
	}
	if len(k.judged) != 2 {
		t.Errorf("checked %d times, want once while the agent lived and once after", len(k.judged))
	}
	if err := errors.Join(c.Close(context.Background()), c.Close(context.Background())); err != nil {
		t.Error(err)
	}
}

// What the agent wrote while it was being stopped is read again and judged again.
func TestTheBriefIsReadAgainAfterTheStop(t *testing.T) {
	k := newTalking(t)
	c := k.start()
	k.box.last = func() { write(k.T, k.out, `{"title":"refuse me"}`) }
	k.leave(`{"title":"t"}`)
	got, err := k.ended(c)
	if got != nil || err == nil || !strings.Contains(err.Error(), "the brief is refused") {
		t.Errorf("the result is %q, %v", got, err)
	}
}

func TestABriefThatIsNotTaken(t *testing.T) {
	secret := fakeToken()
	outside := filepath.Join(realDir(t), "outside")
	write(t, outside, `{"title":"somebody else's"}`)
	for name, tt := range map[string]struct {
		leave func(*talking)
		why   string
		// read says whether the checker may see it.
		read bool
	}{
		"refused by the checker": {func(k *talking) { k.leave(`refuse me`) }, "the brief is refused", true},
		"half a file":            {func(k *talking) { write(k.T, k.out, `refuse me, I am half`) }, "the brief is refused", true},
		"a link instead of a file": {func(k *talking) {
			if err := os.Symlink(outside, k.out); err != nil {
				k.Fatal(err)
			}
		}, "not a plain file", false},
		"a file with another name": {func(k *talking) {
			if err := os.Link(outside, k.out); err != nil {
				k.Fatal(err)
			}
		}, "not a plain file", false},
		"a secret":   {func(k *talking) { k.leave(`{"title":"` + secret + `"}`) }, "secret", false},
		"over 1 MiB": {func(k *talking) { k.leave(strings.Repeat("a", 1<<20+1)) }, "not a plain file", false},
		"not text":   {func(k *talking) { k.leave("\xff\xfe") }, "not text", false},
	} {
		t.Run(name, func(t *testing.T) {
			k := newTalking(t)
			c := k.start()
			tt.leave(k)
			n := k.notice(c)
			if !strings.Contains(n, tt.why) || strings.Contains(n, secret) || strings.Contains(n, "somebody else's") {
				t.Errorf("the notice is %q", n)
			}
			if got := k.refused(); !strings.Contains(got, n) {
				t.Errorf("the agent is told %q, the person %q", got, n)
			}
			// Said once for the same content.
			k.goesOn(c)
			if !tt.read && len(k.judged) != 0 {
				t.Errorf("the checker saw it: %q", k.judged)
			}
			// The corrected one is taken.
			if err := os.Remove(k.out); err != nil {
				t.Fatal(err)
			}
			k.leave(`{"title":"mended"}`)
			if got, err := k.ended(c); err != nil || string(got) != `{"title":"mended"}` {
				t.Errorf("the result is %q, %v", got, err)
			}
		})
	}
}

// An agent that puts something else where the refusal is written neither blocks Reel nor has it
// write elsewhere.
func TestTheRefusalIsWrittenOverNothing(t *testing.T) {
	k := newTalking(t)
	c := k.start()
	outside := filepath.Join(realDir(t), "outside")
	write(t, outside, "kept")
	if err := os.Symlink(outside, filepath.Join(k.state, "refused.md")); err != nil {
		t.Fatal(err)
	}
	k.leave(`refuse me`)
	k.notice(c)
	if b, _ := os.ReadFile(outside); string(b) != "kept" || k.refused() == "" {
		t.Errorf("outside holds %q", b)
	}
	if err := errors.Join(os.Remove(filepath.Join(k.state, "refused.md")), syscall.Mkfifo(filepath.Join(k.state, "refused.md"), 0o600)); err != nil {
		t.Fatal(err)
	}
	k.leave(`refuse me again`)
	k.notice(c)
}

func TestAnAgentThatEndsByItself(t *testing.T) {
	for name, tt := range map[string]struct {
		left, want string
		refused    bool
	}{
		"with a brief":   {`{"title":"t"}`, `{"title":"t"}`, false},
		"with none":      {"", "", false},
		"with a bad one": {`refuse me`, "", true},
	} {
		t.Run(name, func(t *testing.T) {
			k := newTalking(t)
			// Too long for a look: only the reading after the stop can find it.
			k.runtime.look = time.Hour
			c := k.start()
			if tt.left != "" {
				k.leave(tt.left)
			}
			k.box.exit()
			got, err := k.ended(c)
			if string(got) != tt.want || (err != nil) != tt.refused {
				t.Errorf("the result is %q, %v", got, err)
			}
			// Descendants may still run: every one is stopped before the reading.
			if k.box.stops == 0 || !gone(k.state) {
				t.Errorf("stops %d, the state is gone: %v", k.box.stops, gone(k.state))
			}
		})
	}
}

func TestClosingATalk(t *testing.T) {
	k := newTalking(t)
	c := k.start()
	if err := c.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got, err := k.ended(c); got != nil || err != nil {
		t.Errorf("the result is %q, %v", got, err)
	}
	if k.box.stops != 1 || !gone(k.state) {
		t.Errorf("stops %d, the state is gone: %v", k.box.stops, gone(k.state))
	}
}

// A stop that is not proven keeps the state directory, and no result is read beside a process
// that may still write.
func TestAnUnprovenStopKeepsTheState(t *testing.T) {
	for name, end := range map[string]func(*talking){
		"closed":  func(*talking) {},
		"a brief": func(k *talking) { k.leave(`{"title":"t"}`) },
	} {
		t.Run(name, func(t *testing.T) {
			k := newTalking(t)
			k.box.stopErr = errors.New("one is left")
			c := k.start()
			end(k)
			if name == "a brief" {
				if got, err := k.ended(c); got != nil || err == nil {
					t.Errorf("the result is %q, %v", got, err)
				}
			}
			for range 2 {
				if err := c.Close(context.Background()); !errors.Is(err, workspace.ErrAlive) {
					t.Errorf("Close: %v", err)
				}
			}
			if gone(k.state) {
				t.Error("the state directory is gone")
			}
		})
	}
}

// A state directory that stays is told, or nobody would know of it before the next start.
func TestAStateThatStaysIsTold(t *testing.T) {
	k := newTalking(t)
	c := k.start()
	parent := filepath.Dir(k.state)
	if err := os.Chmod(parent, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(parent, 0o700) })
	for range 2 {
		if err := c.Close(context.Background()); err == nil || errors.Is(err, workspace.ErrAlive) {
			t.Errorf("Close: %v", err)
		}
	}
}

func TestATalkThatCannotStart(t *testing.T) {
	for name, tt := range map[string]func(*talking){
		// A stage takes it: it needs 45 minutes. A conversation may last hours.
		"a token that would expire in it": func(k *talking) { k.store.saved = time.Now().Add(2*time.Hour - tokenLife) },
		"another runtime":                 func(k *talking) { k.talk.Executor.Runtime = "codex" },
		"a tree that is no repository":    func(k *talking) { k.talk.Tree = k.TempDir() },
		"a name that is no name":          func(k *talking) { k.talk.Attempt = "../x" },
		// It would stand in a file, and the agent would send it on.
		"a key in the opening": func(k *talking) { k.talk.Files[0].Content = []byte("the key is AKIAABCDEFGHIJKLMNOP") },
		"a key in a second file": func(k *talking) {
			k.talk.Files = append(k.talk.Files, executors.File{Name: "log.md", Content: []byte("AKIAABCDEFGHIJKLMNOP")})
		},
		"a key in the patch":        func(k *talking) { k.talk.Patch = patchOf(k.T, k.talk.Tree, "leak", "key AKIAABCDEFGHIJKLMNOP\n") },
		"a key in bytes of a patch": func(k *talking) { k.talk.Patch = patchOf(k.T, k.talk.Tree, "leak", "\x00 AKIAABCDEFGHIJKLMNOP \x00") },
		"a patch that does not apply": func(k *talking) {
			k.talk.Patch = []byte("diff --git a/note.txt b/note.txt\n--- a/note.txt\n+++ b/note.txt\n@@ -1 +1 @@\n-never there\n+new\n")
		},
		"a patch that leaves the tree": func(k *talking) {
			k.talk.Patch = []byte("diff --git a/../out b/../out\nnew file mode 100644\n--- /dev/null\n+++ b/../out\n@@ -0,0 +1 @@\n+x\n")
		},
		"a file in a folder":    func(k *talking) { k.talk.Files[0].Name = "a/b" },
		"a file above":          func(k *talking) { k.talk.Files[0].Name = ".." },
		"two files of one name": func(k *talking) { k.talk.Files = append(k.talk.Files, k.talk.Files[0]) },
		"a result in a folder":  func(k *talking) { k.talk.Result = "../brief.json" },
	} {
		t.Run(name, func(t *testing.T) {
			k := newTalking(t)
			tt(k)
			c, err := k.runtime.Talk(context.Background(), k.talk)
			if err == nil {
				_ = c.Close(context.Background())
				t.Fatal("it started")
			}
			if len(k.box.limits) != 0 || !gone(k.state) {
				t.Error("something was left")
			}
		})
	}
}

func TestLeftNamesTheConversations(t *testing.T) {
	k := newTalking(t)
	if names, err := k.runtime.Left(context.Background()); err != nil || len(names) != 0 {
		t.Errorf("of no data: %q, %v", names, err)
	}
	// The last is what a look at a tree left, for the first.
	for _, name := range []string{"dialog-B", "dialog-A", "attempt-1", "other-dialog-C", "dialog-A.tree", "dialog-C.tree"} {
		write(t, filepath.Join(k.runtime.Data, "state", name, "x"), "")
	}
	names, err := k.runtime.Left(context.Background())
	if err != nil || !slices.Equal(names, []string{"dialog-A", "dialog-B", "dialog-C"}) {
		t.Errorf("%q, %v", names, err)
	}
	if err := k.runtime.Discard(context.Background(), "dialog-A"); err != nil {
		t.Fatal(err)
	}
	if names, _ := k.runtime.Left(context.Background()); !slices.Equal(names, []string{"dialog-B", "dialog-C"}) {
		t.Errorf("after a discard: %q", names)
	}
}

// patchOf is the patch that writes a file into a tree, which it leaves as it was.
func patchOf(t *testing.T, tree, name, content string) []byte {
	t.Helper()
	other := filepath.Join(realDir(t), "other")
	git(t, tree, "clone", "--quiet", "--no-hardlinks", tree, other)
	write(t, filepath.Join(other, name), content)
	git(t, other, "add", "-A")
	// A binary patch ends in an empty line, which the helper trims away with the rest.
	return []byte(git(t, other, "diff", "--cached", "--binary", "--full-index") + "\n\n")
}

func TestAPatchIsAppliedBeforeTheAgentStarts(t *testing.T) {
	k := newTalking(t)
	head := git(t, k.talk.Tree, "rev-parse", "HEAD")
	k.talk.Patch = patchOf(t, k.talk.Tree, "new.bin", "\x00\x01")
	k.start()
	if b, _ := os.ReadFile(filepath.Join(k.talk.Tree, "new.bin")); string(b) != "\x00\x01" {
		t.Errorf("the copy holds %q", b)
	}
	if got := git(t, k.talk.Tree, "rev-parse", "HEAD"); got != head || git(t, k.talk.Tree, "diff", "--cached", "--name-only") != "" {
		t.Error("the patch touched .git")
	}
}

// A conversation that only answers has no result file, and nothing the agent writes ends it.
func TestATalkThatOnlyAnswers(t *testing.T) {
	k := newTalking(t)
	k.talk.Result = ""
	c := k.start()
	said, err := os.ReadFile(filepath.Join(k.state, "instruction.md"))
	if err != nil || strings.Contains(string(said), "Result file:") || !strings.Contains(string(said), "no result file") {
		t.Errorf("the instruction is %q, %v", said, err)
	}
	k.leave(`{"title":"t"}`)
	k.goesOn(c)
	k.box.exit()
	if got, err := k.ended(c); got != nil || err != nil || len(k.judged) != 0 {
		t.Errorf("the result is %q, %v", got, err)
	}
}

// valueOf is what follows a flag of a command, "" when the flag is not there.
func valueOf(c workspace.Command, flag string) string {
	if i := slices.Index(c.Args, flag); i >= 0 && i+1 < len(c.Args) {
		return c.Args[i+1]
	}
	return ""
}

// session is where the CLI of a test keeps the session of an id.
func (k *talking) session(id string) string {
	return filepath.Join(k.state, "claude", "projects", regexp.MustCompile(`[^A-Za-z0-9]`).ReplaceAllString(k.talk.Tree, "-"), id+".jsonl")
}

func (k *talking) closed(c executors.Conversation) ([]byte, error) {
	k.Helper()
	if err := c.Close(context.Background()); err != nil {
		k.Fatal(err)
	}
	return c.Memory()
}

var sessionID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// keeping starts a conversation that keeps its session and gives the id the CLI was started with.
func keeping(t *testing.T, memory []byte) (*talking, executors.Conversation, string) {
	t.Helper()
	k := newTalking(t)
	k.talk.Keep, k.talk.Memory = true, memory
	c := k.start()
	command := k.box.starts()[0]
	id := valueOf(command, "--session-id") + valueOf(command, "--resume")
	if !sessionID.MatchString(id) {
		t.Fatalf("the session is %q: %q", id, command.Args)
	}
	for _, pair := range command.Env {
		if strings.HasPrefix(pair, "CLAUDE_CODE_SKIP_PROMPT_HISTORY=") {
			t.Errorf("the CLI keeps no history: %s", pair)
		}
	}
	return k, c, id
}

func TestATalkHandsBackItsSession(t *testing.T) {
	k, c, id := keeping(t, nil)
	write(t, k.session(id), "{\"said\":\"a word\"}\n")
	memory, err := k.closed(c)
	if err != nil || string(memory) != "reel-session "+id+"\n{\"said\":\"a word\"}\n" || !gone(k.state) {
		t.Errorf("the memory is %q, %v", memory, err)
	}

	// Gone on with: the same id, and the file where the CLI of the new tree looks for it.
	again, c, resumed := keeping(t, memory)
	command := again.box.starts()[0]
	if resumed != id || valueOf(command, "--resume") != id || valueOf(command, "--session-id") != "" {
		t.Errorf("the arguments: %q", command.Args)
	}
	if b, err := os.ReadFile(again.session(id)); string(b) != "{\"said\":\"a word\"}\n" {
		t.Errorf("the session is laid as %q, %v", b, err)
	}
	// The CLI never wrote, so it is as it was.
	if got, err := again.closed(c); err != nil || !bytes.Equal(got, memory) {
		t.Errorf("the memory is %q, %v", got, err)
	}

	// Nothing said.
	k, c, _ = keeping(t, nil)
	if got, err := k.closed(c); got != nil || err != nil {
		t.Errorf("the memory of nothing is %q, %v", got, err)
	}
}

func TestASessionThatIsNotKept(t *testing.T) {
	outside := filepath.Join(realDir(t), "outside")
	write(t, outside, "somebody else's\n")
	for name, tt := range map[string]struct {
		leave func(k *talking, id string)
		why   string
	}{
		"it holds a key": {func(k *talking, id string) { write(k.T, k.session(id), `{"said":"`+fakeToken()+`"}`) }, "secret"},
		"a link": {func(k *talking, id string) {
			if err := errors.Join(os.MkdirAll(filepath.Dir(k.session(id)), 0o700), os.Symlink(outside, k.session(id))); err != nil {
				k.Fatal(err)
			}
		}, "not a plain file"},
		"too long": {func(k *talking, id string) {
			write(k.T, k.session(id), "x")
			if err := os.Truncate(k.session(id), 33<<20); err != nil {
				k.Fatal(err)
			}
		}, "not a plain file"},
		// The folder is a link: nothing is read through it.
		"a linked folder": {func(k *talking, id string) {
			other := filepath.Join(k.T.TempDir(), "other")
			write(k.T, filepath.Join(other, id+".jsonl"), "somebody else's\n")
			folder := filepath.Dir(k.session(id))
			if err := errors.Join(os.MkdirAll(filepath.Dir(folder), 0o700), os.Symlink(other, folder)); err != nil {
				k.Fatal(err)
			}
		}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			k, c, id := keeping(t, nil)
			tt.leave(k, id)
			memory, err := k.closed(c)
			if memory != nil || (err == nil) != (tt.why == "") || err != nil && (!strings.Contains(err.Error(), tt.why) || strings.Contains(err.Error(), "sk-ant")) {
				t.Errorf("the memory is %q, %v", memory, err)
			}
		})
	}
	t.Run("not asked for", func(t *testing.T) {
		k := newTalking(t)
		c := k.start()
		write(t, k.session("0b6f7f3e-1111-4222-8333-444455556666"), "a word\n")
		if got, err := k.closed(c); got != nil || err != nil {
			t.Errorf("the memory is %q, %v", got, err)
		}
		if !slices.Contains(k.box.starts()[0].Env, "CLAUDE_CODE_SKIP_PROMPT_HISTORY=1") {
			t.Error("the CLI keeps a history")
		}
	})
	t.Run("a stop that is not proven", func(t *testing.T) {
		k, c, id := keeping(t, nil)
		write(t, k.session(id), "a word\n")
		k.box.stopErr = errors.New("one is left")
		if err := c.Close(context.Background()); !errors.Is(err, workspace.ErrAlive) {
			t.Errorf("Close: %v", err)
		}
		if got, err := c.Memory(); got != nil || err == nil {
			t.Errorf("the memory is %q, %v", got, err)
		}
	})
}

func TestAMemoryThatIsNoneStartsAnew(t *testing.T) {
	for name, memory := range map[string]string{
		"no head":        "{\"said\":1}\n",
		"a path for id":  "reel-session ../../../x\nline\n",
		"an id and more": "reel-session 0b6f7f3e-1111-4222-8333-444455556666/x\nline\n",
		"empty":          "",
		"a key":          "reel-session 0b6f7f3e-1111-4222-8333-444455556666\nAKIAABCDEFGHIJKLMNOP\n",
	} {
		t.Run(name, func(t *testing.T) {
			k, c, _ := keeping(t, []byte(memory))
			if valueOf(k.box.starts()[0], "--session-id") == "" {
				t.Errorf("it goes on: %q", k.box.starts()[0].Args)
			}
			if n := k.notice(c); !strings.Contains(n, "starts anew") {
				t.Errorf("the notice is %q", n)
			}
		})
	}
}

// The short view is told the CLI by its environment and its settings. Without it the CLI is started
// as it always was, and the second start has the view of the first.
func TestTheViewOfATalk(t *testing.T) {
	for name, tt := range map[string]struct {
		short            bool
		has, lacks, view string
	}{
		"detailed": {false, "CLAUDE_CODE_DISABLE_ALTERNATE_SCREEN=1", "CLAUDE_CODE_NO_FLICKER", ""},
		"short":    {true, "CLAUDE_CODE_NO_FLICKER=1", "CLAUDE_CODE_DISABLE_ALTERNATE_SCREEN", "focus"},
	} {
		t.Run(name, func(t *testing.T) {
			k := newTalking(t)
			k.talk.Short, k.talk.Keep, k.talk.Memory = tt.short, true, []byte("reel-session 0b6f7f3e-1111-4222-8333-444455556666\nold\n")
			c := k.start()
			k.box.mu.Lock()
			k.box.code = 1
			k.box.end()
			k.box.mu.Unlock()
			if n := k.notice(c); n != startsAnew {
				t.Fatalf("the notice is %q", n)
			}
			starts := k.box.starts()
			if len(starts) != 2 {
				t.Fatalf("started %d times", len(starts))
			}
			for i, command := range starts {
				if !slices.Contains(command.Env, tt.has) || slices.ContainsFunc(command.Env, func(e string) bool { return strings.HasPrefix(e, tt.lacks+"=") }) {
					t.Errorf("start %d: the environment is %q", i+1, command.Env)
				}
				var settings map[string]any
				if err := json.Unmarshal([]byte(valueOf(command, "--settings")), &settings); err != nil {
					t.Fatal(err)
				}
				view, has := settings["viewMode"]
				if has != tt.short || has && view != tt.view {
					t.Errorf("start %d: the settings are %s", i+1, valueOf(command, "--settings"))
				}
			}
		})
	}
}

// A CLI that ends without having taken the session is started anew, on a terminal that goes on for
// the page.
func TestASessionTheCLICannotGoOnWith(t *testing.T) {
	const id = "0b6f7f3e-1111-4222-8333-444455556666"
	memory := []byte("reel-session " + id + "\nold\n")
	ends := func(k *talking, code int) {
		k.box.mu.Lock()
		defer k.box.mu.Unlock()
		k.box.code = code
		k.box.end()
	}
	says := func(k *talking, word string) {
		k.box.mu.Lock()
		defer k.box.mu.Unlock()
		_, _ = k.box.slave.WriteString(word + "\n")
	}

	k, c, _ := keeping(t, memory)
	lines := bufio.NewReader(c)
	heard := make(chan string, 4)
	go func() {
		defer close(heard)
		for {
			line, err := lines.ReadString('\n')
			if line != "" {
				heard <- strings.TrimSpace(line)
			}
			if err != nil {
				return
			}
		}
	}()
	says(k, "first")
	if got := <-heard; got != "first" {
		t.Errorf("read %q", got)
	}
	ends(k, 1)
	if n := k.notice(c); !strings.Contains(n, "starts anew") {
		t.Errorf("the notice is %q", n)
	}
	starts := k.box.starts()
	if len(starts) != 2 || valueOf(starts[1], "--resume") != "" || valueOf(starts[1], "--session-id") == id || valueOf(starts[1], "--session-id") == "" {
		t.Fatalf("started %d times: %q", len(starts), starts[len(starts)-1].Args)
	}
	says(k, "second")
	if got := <-heard; got != "second" {
		t.Errorf("read %q", got)
	}
	if err := c.Resize(120, 40); err != nil {
		t.Error(err)
	}
	// The new one is not started a third time.
	ends(k, 1)
	k.ended(c)
	if len(k.box.starts()) != 2 {
		t.Error("started again")
	}

	for name, tt := range map[string]struct {
		code int
		took bool
	}{"ended well": {0, false}, "ended badly after it took the session": {1, true}} {
		t.Run(name, func(t *testing.T) {
			k, c, _ := keeping(t, memory)
			if tt.took {
				// The first message of this conversation stands in it.
				write(t, k.session(id), "old\n"+filepath.Join(k.state, "instruction.md")+"\n")
			}
			ends(k, tt.code)
			k.ended(c)
			if len(k.box.starts()) != 1 {
				t.Error("started again")
			}
		})
	}
}

// The CLI started anew finds in its state directory what Reel lays out, and nothing else.
func TestACLIStartedAnewReadsNothingACommandLeft(t *testing.T) {
	k := newTalking(t)
	k.talk.Keep, k.talk.Memory = true, []byte("reel-session 0b6f7f3e-1111-4222-8333-444455556666\nold\n")
	k.talk.Reel = &executors.ReelTools{Socket: filepath.Join(realDir(t), "socket"), Program: k.runtime.Program}
	c := k.start()
	// laid are the files of the state directory but for the session.
	laid := func() map[string]string {
		all := map[string]string{}
		err := filepath.WalkDir(k.state, func(path string, d fs.DirEntry, err error) error {
			name := strings.TrimPrefix(path, k.state+"/")
			if err != nil || !d.Type().IsRegular() || name == sessionFile || strings.HasPrefix(name, sessionsDir+"/") {
				return err
			}
			content, err := os.ReadFile(path)
			all[name] = string(content)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return all
	}
	want := laid()
	for name := range want {
		write(t, filepath.Join(k.state, name), "planted")
	}
	for _, name := range []string{"claude/settings.json", "claude/.credentials.json", "claude/.env", "config/git/config", "tmp/planted"} {
		write(t, filepath.Join(k.state, name), "planted")
	}
	k.box.mu.Lock()
	k.box.code = 1
	k.box.end()
	k.box.mu.Unlock()
	if n := k.notice(c); n != startsAnew {
		t.Fatalf("the notice is %q", n)
	}
	if got := laid(); !reflect.DeepEqual(got, want) {
		t.Errorf("the second start finds %q, want %q", got, want)
	}
}

func TestTheCostOfATalk(t *testing.T) {
	outside := filepath.Join(realDir(t), "outside")
	write(t, outside, `{"cost":{"total_cost_usd":9}}`)
	for name, tt := range map[string]struct {
		status string
		usd    float64
		known  bool
	}{
		"given":          {`{"model":{},"cost":{"total_cost_usd":0.042,"total_lines_added":0}}`, 0.042, true},
		"none written":   {"", 0, false},
		"no cost":        {`{"cost":{}}`, 0, false},
		"nothing yet":    {`{"cost":{"total_cost_usd":0}}`, 0, false},
		"less than none": {`{"cost":{"total_cost_usd":-1}}`, 0, false},
		"a word":         {`{"cost":{"total_cost_usd":"1"}}`, 0, false},
		"over any":       {`{"cost":{"total_cost_usd":1e999}}`, 0, false},
		"half a file":    {`{"cost":{"total_`, 0, false},
		"a link":         {"link", 0, false},
	} {
		t.Run(name, func(t *testing.T) {
			k := newTalking(t)
			c := k.start()
			status := filepath.Join(k.state, "status.json")
			switch tt.status {
			case "":
			case "link":
				if err := os.Symlink(outside, status); err != nil {
					t.Fatal(err)
				}
			default:
				write(t, status, tt.status)
			}
			if err := c.Close(context.Background()); err != nil {
				t.Fatal(err)
			}
			if usd, known := c.Cost(); usd != tt.usd || known != tt.known {
				t.Errorf("the cost is %v, known %v", usd, known)
			}
		})
	}
}

// What a killed daemon left is read before it is removed.
func TestALostTalkIsRemembered(t *testing.T) {
	const id = "0b6f7f3e-1111-4222-8333-444455556666"
	lost := func(t *testing.T, content string) (*talking, string) {
		k := newTalking(t)
		data, err := filepath.EvalSymlinks(k.runtime.Data)
		if err != nil {
			t.Fatal(err)
		}
		state := filepath.Join(data, "state", "dialog-LOST")
		write(t, filepath.Join(state, "session"), id+"\n")
		write(t, filepath.Join(state, "claude", "projects", "-a-tree", id+".jsonl"), content)
		return k, state
	}
	ctx := context.Background()
	k, state := lost(t, "a word\n")
	got, err := k.runtime.Remember(ctx, "dialog-LOST")
	if err != nil || string(got) != "reel-session "+id+"\na word\n" {
		t.Errorf("the memory is %q, %v", got, err)
	}
	if k.box.stops == 0 || gone(state) {
		t.Errorf("stops %d, the state is gone: %v", k.box.stops, gone(state))
	}
	if got, err := k.runtime.Remember(ctx, "dialog-NEVER"); got != nil || err != nil {
		t.Errorf("of nothing: %q, %v", got, err)
	}
	if _, err := k.runtime.Remember(ctx, "../x"); err == nil {
		t.Error("a name that is no name was taken")
	}
	k.box.stopErr = errors.New("one is left")
	if got, err := k.runtime.Remember(ctx, "dialog-LOST"); got != nil || !errors.Is(err, workspace.ErrAlive) {
		t.Errorf("beside a process: %q, %v", got, err)
	}
	k, _ = lost(t, "AKIAABCDEFGHIJKLMNOP\n")
	if got, err := k.runtime.Remember(ctx, "dialog-LOST"); got != nil || err == nil || !strings.Contains(err.Error(), "secret") {
		t.Errorf("with a key: %q, %v", got, err)
	}
	k, state = lost(t, "a word\n")
	write(t, filepath.Join(state, "session"), "../../x\n")
	if got, err := k.runtime.Remember(ctx, "dialog-LOST"); got != nil || err == nil {
		t.Errorf("with an id that is none: %q, %v", got, err)
	}
}

// A conversation about a project gets Reel's tools as one MCP server over its own socket, and no
// tool that writes files.
func TestAConversationGetsReelsToolsAndNoneThatWrite(t *testing.T) {
	k := newTalking(t)
	program := filepath.Join(t.TempDir(), "reel")
	if err := os.WriteFile(program, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	resolved, err := filepath.EvalSymlinks(program)
	if err != nil {
		t.Fatal(err)
	}
	socket := "/private/tmp/reel-test/c/one.sock"
	k.talk.ReadOnly, k.talk.Reel = true, &executors.ReelTools{Socket: socket, Program: program}
	k.start()
	command := k.box.starts()[0]
	if got := valueOf(command, "--tools"); got != "Bash,Read,Glob,Grep" {
		t.Errorf("tools = %q", got)
	}
	if !slices.Contains(command.Args, "--strict-mcp-config") || !slices.Contains(command.Args, "--disable-slash-commands") {
		t.Errorf("args = %v", command.Args)
	}
	config := valueOf(command, "--mcp-config")
	if config != filepath.Join(k.state, "mcp.json") {
		t.Fatalf("--mcp-config %q", config)
	}
	// It takes several values: a flag stands after it, never the first line.
	if at := slices.Index(command.Args, "--mcp-config"); !strings.HasPrefix(command.Args[at+2], "--") {
		t.Errorf("after the config comes %q", command.Args[at+2])
	}
	var written struct {
		Servers map[string]struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"mcpServers"`
	}
	content, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(content, &written); err != nil {
		t.Fatal(err)
	}
	server := written.Servers["reel"]
	if len(written.Servers) != 1 || server.Command != resolved || !slices.Equal(server.Args, []string{"mcp", "--socket", socket}) {
		t.Errorf("mcp.json = %s", content)
	}
	limits := k.box.limits[0]
	if !slices.Equal(limits.Sockets, []string{socket}) || !slices.Contains(limits.Read, resolved) {
		t.Errorf("sockets %v, read %v", limits.Sockets, limits.Read)
	}
}

// Without them a conversation has every tool and no MCP server, as before.
func TestAConversationWithoutReelsTools(t *testing.T) {
	k := newTalking(t)
	k.start()
	command := k.box.starts()[0]
	if got := valueOf(command, "--tools"); got != tools || slices.Contains(command.Args, "--mcp-config") || len(k.box.limits[0].Sockets) != 0 {
		t.Errorf("tools %q, args %v", got, command.Args)
	}
}

// The commands the CLI is given for its hooks say whose turn it is, and nothing else does.
func TestTheHooksSayWhoseTurnItIs(t *testing.T) {
	k := newTalking(t)
	c := k.start()
	var settings struct {
		Hooks map[string][]struct {
			Matcher string
			Hooks   []struct{ Type, Command string }
		}
	}
	if err := json.Unmarshal([]byte(valueOf(k.box.starts()[0], "--settings")), &settings); err != nil || len(settings.Hooks) != 3 {
		t.Fatalf("%v %+v", err, settings)
	}
	fire := func(event string) {
		t.Helper()
		hook := settings.Hooks[event][0].Hooks[0]
		if out, err := exec.Command("/bin/sh", "-c", hook.Command).CombinedOutput(); hook.Type != "command" || err != nil || len(out) != 0 {
			t.Fatalf("%s: %v %s", event, err, out)
		}
	}
	if c.Waits() {
		t.Error("it waits before it said anything")
	}
	for _, step := range []struct {
		event string
		waits bool
	}{{"Stop", true}, {"UserPromptSubmit", false}, {"Notification", true}} {
		if fire(step.event); c.Waits() != step.waits {
			t.Errorf("after %s it waits: %v", step.event, c.Waits())
		}
	}
	if settings.Hooks["Notification"][0].Matcher != "idle_prompt" {
		t.Errorf("any notification says that it waits: %+v", settings.Hooks["Notification"])
	}
	if err := c.Close(context.Background()); err != nil || c.Waits() {
		t.Errorf("an ended one waits: %v", err)
	}
}

// A conversation is known by what the person first said: not by the line Reel starts the CLI with, nor
// by what they said later, and with no key in it.
func TestTheTopicIsWhatThePersonFirstSaid(t *testing.T) {
	k := newTalking(t)
	c := k.start()
	var settings struct {
		Hooks map[string][]struct{ Hooks []struct{ Command string } }
	}
	if err := json.Unmarshal([]byte(valueOf(k.box.starts()[0], "--settings")), &settings); err != nil {
		t.Fatal(err)
	}
	fire := func(event, prompt string) {
		t.Helper()
		said, _ := json.Marshal(map[string]string{"prompt": prompt})
		hook := exec.Command("/bin/sh", "-c", settings.Hooks[event][0].Hooks[0].Command)
		hook.Stdin = bytes.NewReader(said)
		if out, err := hook.CombinedOutput(); err != nil || len(out) != 0 {
			t.Fatalf("%s: %v %s", event, err, out)
		}
	}
	key := "ghp_" + strings.Repeat("a1B2", 9)
	fire("UserPromptSubmit", "Reel started this conversation.")
	if c.Topic() != "" {
		t.Errorf("Reel's own line: %q", c.Topic())
	}
	fire("Stop", "")
	fire("UserPromptSubmit", "Поиск  медленный,\nключ "+key+" "+strings.Repeat("очень ", 3000))
	fire("Stop", "")
	fire("UserPromptSubmit", "Later words")
	got := c.Topic()
	if !strings.HasPrefix(got, "Поиск медленный, ключ [redacted] очень") || !strings.HasSuffix(got, "…") || utf8.RuneCountInString(got) > 80 {
		t.Errorf("%q", got)
	}
	if err := c.Close(context.Background()); err != nil || c.Topic() != "" {
		t.Errorf("after the end: %q, %v", c.Topic(), err)
	}
}

// What a conversation has cost so far is read without waiting for its end.
func TestSpentDoesNotWait(t *testing.T) {
	k := newTalking(t)
	c := k.start()
	if usd, known := spentWithin(t, c); known || usd != 0 {
		t.Errorf("before the CLI said anything: %v %v", usd, known)
	}
	write(t, filepath.Join(k.state, "status.json"), `{"cost":{"total_cost_usd":0.042}}`)
	if usd, known := spentWithin(t, c); !known || usd != 0.042 {
		t.Errorf("while it goes on: %v %v", usd, known)
	}
	if err := c.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if usd, known := spentWithin(t, c); !known || usd != 0.042 {
		t.Errorf("after its end: %v %v", usd, known)
	}
}

func spentWithin(t *testing.T, c executors.Conversation) (float64, bool) {
	t.Helper()
	type answer struct {
		usd   float64
		known bool
	}
	got := make(chan answer, 1)
	go func() {
		usd, known := c.Spent()
		got <- answer{usd, known}
	}()
	select {
	case a := <-got:
		return a.usd, a.known
	case <-time.After(5 * time.Second):
		t.Fatal("Spent waits for the end")
		return 0, false
	}
}

// ownerSample is what the CLI tells its status line, with the figures of the line a person asked for.
const ownerSample = `{"session_id":"53711eb2-9f0a-4c21-8d0e-5a1b2c3d4e5f","cwd":"/copy/tree","model":{"id":"claude-opus-5-5","display_name":"Opus 5.5"},` +
	`"workspace":{"current_dir":"/copy/tree","project_dir":"/copy/tree"},"effort":{"level":"medium"},` +
	`"cost":{"total_cost_usd":0.4213,"total_duration_ms":1200},"context_window":{"total_input_tokens":210000,"total_output_tokens":4,` +
	`"context_window_size":1000000,"used_percentage":null,"current_usage":{"input_tokens":1}}}`

// statusLine is the command a conversation gives the CLI for its status line, run as the CLI would.
type statusLine struct {
	*talking
	command string
}

// statusLineOf starts a conversation about a project on a branch. A project that begins with ~
// lies in the home of the person.
func statusLineOf(t *testing.T, project, branch string) statusLine {
	t.Helper()
	k := newTalking(t)
	k.runtime.home = realDir(t)
	if rest, ok := strings.CutPrefix(project, "~"); ok {
		project = k.runtime.home + rest
	}
	k.talk.Project, k.talk.Branch = project, branch
	k.start()
	args := k.box.command.Args
	var settings struct {
		StatusLine struct{ Command string } `json:"statusLine"`
	}
	if i := slices.Index(args, "--settings"); i < 0 || json.Unmarshal([]byte(args[i+1]), &settings) != nil || settings.StatusLine.Command == "" {
		t.Fatalf("no status line: %q", args)
	}
	return statusLine{k, settings.StatusLine.Command}
}

var colour = regexp.MustCompile("\x1b\\[[0-9;]*m")

// run gives the command what the CLI would under each shell there is, and returns what it printed,
// the same under each. Columns "" is a CLI that does not say how wide its window is.
func (l statusLine) run(columns, input string) string {
	l.Helper()
	var first string
	for _, shell := range []string{"/bin/sh", "/bin/dash"} {
		if gone(shell) {
			continue
		}
		cmd := exec.Command(shell, "-c", l.command)
		cmd.Dir = l.state
		cmd.Env = []string{"PATH=/usr/bin:/bin"}
		if columns != "" {
			cmd.Env = append(cmd.Env, "COLUMNS="+columns)
		}
		cmd.Stdin = strings.NewReader(input)
		var out, said bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &said
		if err := cmd.Run(); err != nil || said.Len() != 0 {
			l.Fatalf("%s: %v: %s", shell, err, said.String())
		}
		if kept, err := os.ReadFile(filepath.Join(l.state, "status.json")); err != nil || string(kept) != input {
			l.Fatalf("%s kept %q, %v", shell, kept, err)
		}
		if !gone(filepath.Join(l.state, "status.json.new")) {
			l.Errorf("%s left the file it wrote", shell)
		}
		if first == "" {
			first = out.String()
		} else if out.String() != first {
			l.Errorf("%s prints %q, /bin/sh %q", shell, out.String(), first)
		}
	}
	return first
}

// plain is what a person reads: the lines without their colours.
func (l statusLine) plain(columns, input string) string {
	l.Helper()
	return colour.ReplaceAllString(l.run(columns, input), "")
}

func (l statusLine) shows(columns, input string, lines ...string) {
	l.Helper()
	want := ""
	for _, line := range lines {
		want += line + "\n"
	}
	if got := l.plain(columns, input); got != want {
		l.Errorf("at %q columns it shows\n%q, want\n%q", columns, got, want)
	}
}

func TestTheStatusLineSaysWhereTheConversationStands(t *testing.T) {
	l := statusLineOf(t, "~/Projects/app", "main")
	l.shows("", ownerSample,
		"~/Projects/app | Context: [██░░░░░░░░] 210k/1.0M (21%) | ID: 53711eb2",
		"Opus 5.5 | Thinking: medium | Cost: $0.42 | ⎇ main")
	coloured := l.run("120", ownerSample)
	for _, want := range []string{
		"\x1b[96m~/Projects/app\x1b[0m", "\x1b[2mContext:\x1b[0m", "\x1b[92m[██░░░░░░░░]\x1b[0m", "\x1b[92m(21%)\x1b[0m", "\x1b[2mID:\x1b[0m", "\x1b[2m|\x1b[0m",
		"\x1b[38;5;212mOpus 5.5\x1b[0m", "\x1b[2mThinking:\x1b[0m \x1b[94mmedium\x1b[0m", "\x1b[2mCost:\x1b[0m \x1b[97m$0.42\x1b[0m", "\x1b[92m⎇ main\x1b[0m",
	} {
		if !strings.Contains(coloured, want) {
			t.Errorf("no %q in %q", want, coloured)
		}
	}

	for _, c := range []struct {
		used, size   int
		colour, said string
	}{
		{0, 200000, "92", "[░░░░░░░░░░] 0/200k (0%)"},
		{999, 200000, "92", "[░░░░░░░░░░] 999/200k (0%)"},
		{15500, 200000, "92", "[░░░░░░░░░░] 16k/200k (8%)"},
		{690000, 1000000, "92", "[██████░░░░] 690k/1.0M (69%)"},
		{700000, 1000000, "93", "[███████░░░] 700k/1.0M (70%)"},
		{890000, 1000000, "93", "[████████░░] 890k/1.0M (89%)"},
		{900000, 1000000, "91", "[█████████░] 900k/1.0M (90%)"},
		{999499, 999500, "91", "[██████████] 999k/1.0M (100%)"},
		{240000, 200000, "91", "[██████████] 240k/200k (120%)"},
	} {
		got := l.run("", fmt.Sprintf(`{"context_window":{"total_input_tokens":%d,"context_window_size":%d}}`, c.used, c.size))
		bar, _, _ := strings.Cut(c.said, " ")
		if want := "\x1b[" + c.colour + "m" + bar + "\x1b[0m"; !strings.Contains(got, want) || !strings.Contains(colour.ReplaceAllString(got, ""), c.said) {
			t.Errorf("%d of %d shows %q, want %q in the colour %s", c.used, c.size, got, c.said, c.colour)
		}
	}
}

// What the CLI does not say is not shown, and no figure is taken from another field of its name.
func TestTheStatusLineTakesEachFigureFromItsOwnField(t *testing.T) {
	l := statusLineOf(t, "~/app", "main")
	for _, input := range []string{
		"", "{}", "not json at all", `{"model":null,"effort":{"level":null},"cost":{"total_cost_usd":null},"context_window":{"total_input_tokens":null,"context_window_size":200000}}`,
		`{"context_window":{"total_input_tokens":5,"context_window_size":0}}`, `{"context_window":{"total_input_tokens":5}}`,
		`{"cost":{"total_cost_usd":-1},"model":{"display_name":7},"session_id":null}`, `{"cost":{"total_cost_usd":"9"}}`,
		`{"context_window":{"used_percentage":50},"rate_limits":{"five_hour":{"used_percentage":77}}}`,
		`{"cost":[{"total_cost_usd":9}],"a":{"cost":{"total_cost_usd":9}},"total_cost_usd":9,"session_name":"unterminated \"cost\":{\"total_cost_usd\":9}`,
	} {
		l.shows("", input, "~/app", "⎇ main")
	}
	l.shows("", `{"cost":{"total_cost_usd":0}}`, "~/app", "Cost: $0.00 | ⎇ main")
	l.shows("", `{"session_name":"x \"cost\":{\"total_cost_usd\":9} {[","rate_limits":{"five_hour":{"used_percentage":99}},`+
		`"other":{"cost":{"total_cost_usd":5},"model":{"display_name":"Fake"}},"list":[{"model":{"display_name":"Fake"}},"}"],`+
		`"context_window":{"used_percentage":null,"total_input_tokens":100000,"context_window_size":200000},`+
		`"cost":{"total_cost_usd":1.5},"model":{"display_name":"Real"},"effort":{"level":"high"}}`,
		"~/app | Context: [█████░░░░░] 100k/200k (50%)", "Real | Thinking: high | Cost: $1.50 | ⎇ main")

	nothing := statusLineOf(t, "", "")
	nothing.shows("", "{}")
	nothing.shows("", `{"session_id":"53711eb2-1","model":{"display_name":"Opus 5.5"}}`, "ID: 53711eb2", "Opus 5.5")
}

// A name from the project, or from the CLI, is text on the screen and nothing else.
func TestTheStatusLineDrivesNoTerminal(t *testing.T) {
	const hostile = "a\x1b[31m\n\r\t\x07'\"%s\\033\u009b2J\u202e\u2028\xff\xc3$(touch x)`touch y`"
	const shown = `a[31m'"%s\0332J$(touch x)` + "`touch y`"
	l := statusLineOf(t, "~/"+hostile, hostile)
	input := `{"model":{"display_name":"M\u001b]0;t\u0007odel\n\u009b\\\"é and a name that goes on far past what a model is called, on and on"},` +
		`"effort":{"level":"\u001b[2J"},"session_id":"\u001b\u001b12345678901"}`
	got := l.plain("", input)
	if want := "~/" + shown + " | ID: 12345678\nM]0;todel and a name that goes on far pa | Thinking: [2J | ⎇ " + shown + "\n"; got != want {
		t.Errorf("shown is\n%q, want\n%q", got, want)
	}
	for _, r := range got {
		if r != '\n' && (unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp)) {
			t.Errorf("%U reaches the terminal", r)
		}
	}
	if !utf8.ValidString(got) {
		t.Errorf("not text: %q", got)
	}
	for _, file := range []string{"x", "y"} {
		if !gone(filepath.Join(l.state, file)) {
			t.Errorf("a name ran: %s is there", file)
		}
	}

	// Bytes of these letters are those a shell may keep for itself.
	statusLineOf(t, "~/Проекты/стуф", "ветка-стуф").shows("", "{}", "~/Проекты/стуф", "⎇ ветка-стуф")
	// A folder whose name only begins as the home does is not in it.
	beside := statusLineOf(t, "/elsewhere/app", "")
	beside.shows("", "{}", "/elsewhere/app")
}

func TestTheStatusLineFitsANarrowWindow(t *testing.T) {
	l := statusLineOf(t, "~/Projects/app", "main")
	const second = "Opus 5.5 | Thinking: medium | Cost: $0.42 | ⎇ main"
	// Four columns are the CLI's own margin.
	l.shows("73", ownerSample, "~/Projects/app | Context: [██░░░░░░░░] 210k/1.0M (21%) | ID: 53711eb2", second)
	l.shows("60", ownerSample, "~/Projects/app | Context: [██░░░░░░░░] 210k/1.0M (21%)", second)
	l.shows("52", ownerSample, "…/app | Context: [██░░░░░░░░] 210k/1.0M (21%)", "Opus 5.5 | Cost: $0.42 | ⎇ main")
	l.shows("40", ownerSample, "…/app | Context: 210k/1.0M (21%)", "Opus 5.5 | Cost: $0.42 | ⎇ main")
	// The end of what still does not fit the CLI cuts.
	l.shows("10", ownerSample, "…/app | Context: 210k/1.0M (21%)", "Opus 5.5 | Cost: $0.42 | ⎇ main")
	for columns, input := range map[string]string{"0": ownerSample, "wide": ownerSample} {
		l.shows(columns, input, "~/Projects/app | Context: [██░░░░░░░░] 210k/1.0M (21%) | ID: 53711eb2", second)
	}

	// Each of these letters takes two columns, and a mark above one none: 48 letters that fill 51.
	wide := statusLineOf(t, "~/漢字e\u0301漢字", "")
	wide.shows("55", ownerSample, "~/漢字e\u0301漢字 | Context: [██░░░░░░░░] 210k/1.0M (21%)", "Opus 5.5 | Thinking: medium | Cost: $0.42")
	wide.shows("54", ownerSample, "~/漢字e\u0301漢字 | Context: 210k/1.0M (21%)", "Opus 5.5 | Thinking: medium | Cost: $0.42")
}

// The cost is kept where the line cannot be drawn, and the command still succeeds.
func TestTheCostIsKeptWhereNoLineCanBeDrawn(t *testing.T) {
	l := statusLineOf(t, "~/app", "main")
	bin := realDir(t)
	for _, program := range []string{"cat", "mv"} {
		if err := os.Symlink("/bin/"+program, filepath.Join(bin, program)); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("/bin/sh", "-c", l.command)
	cmd.Env, cmd.Stdin = []string{"PATH=" + bin}, strings.NewReader(ownerSample)
	out, err := cmd.CombinedOutput()
	if kept, readErr := os.ReadFile(filepath.Join(l.state, "status.json")); err != nil || len(out) != 0 || string(kept) != ownerSample {
		t.Errorf("%v, printed %q, kept %q %v", err, out, kept, readErr)
	}
}
