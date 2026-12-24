package claudecode

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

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
	return talkProcess{s.ended}, nil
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

type talkProcess struct{ ended chan struct{} }

func (p talkProcess) Interrupt() error { return nil }
func (p talkProcess) Wait() error      { <-p.ended; return nil }
func (p talkProcess) Code() int        { return 0 }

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
		Instruction: []byte("# A conversation\n"), Opening: []byte("Title: a filter\n"),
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
	b, err := os.ReadFile(filepath.Join(k.state, "in", "brief-refused.md"))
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
	for flag, want := range map[string]string{
		"--model": "haiku", "--setting-sources": "", "--permission-mode": "bypassPermissions",
		"--tools":    "Bash,Read,Edit,Write,Glob,Grep",
		"--settings": `{"skipDangerousModePermissionPrompt":true}`, "--append-system-prompt-file": prompt,
	} {
		if got := value(flag); got != want {
			t.Errorf("%s is %q, want %q", flag, got, want)
		}
	}
	// --tools takes several values: a flag stands between it and the first line. A directory added
	// with --add-dir has the CLI ask the person whether they trust it.
	if n := len(c.Args); !slices.Contains(c.Args, "--strict-mcp-config") || !slices.Contains(c.Args, "--disable-slash-commands") ||
		slices.Contains(c.Args, "-p") || slices.Contains(c.Args, "--add-dir") || c.Args[n-3] != "--append-system-prompt-file" || strings.HasPrefix(c.Args[n-1], "-") {
		t.Errorf("the arguments: %q", c.Args)
	}

	said, err := os.ReadFile(prompt)
	if err != nil {
		t.Fatal(err)
	}
	opening := filepath.Join(k.state, "in", "1-opening.md")
	for _, want := range []string{"# A conversation\n", opening, "Result file: " + k.out, filepath.Join(k.state, "in", "brief-refused.md")} {
		if !strings.Contains(string(said), want) {
			t.Errorf("the prompt lacks %q:\n%s", want, said)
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
	if err := os.Symlink(outside, filepath.Join(k.state, "in", "brief-refused.md")); err != nil {
		t.Fatal(err)
	}
	k.leave(`refuse me`)
	k.notice(c)
	if b, _ := os.ReadFile(outside); string(b) != "kept" || k.refused() == "" {
		t.Errorf("outside holds %q", b)
	}
	if err := errors.Join(os.Remove(filepath.Join(k.state, "in", "brief-refused.md")), syscall.Mkfifo(filepath.Join(k.state, "in", "brief-refused.md"), 0o600)); err != nil {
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
		"a key in the opening": func(k *talking) { k.talk.Opening = []byte("the key is AKIAABCDEFGHIJKLMNOP") },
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
	for _, name := range []string{"dialog-B", "dialog-A", "attempt-1", "other-dialog-C"} {
		write(t, filepath.Join(k.runtime.Data, "state", name, "x"), "")
	}
	names, err := k.runtime.Left(context.Background())
	if err != nil || !slices.Equal(names, []string{"dialog-A", "dialog-B"}) {
		t.Errorf("%q, %v", names, err)
	}
	if err := k.runtime.Discard(context.Background(), "dialog-A"); err != nil {
		t.Fatal(err)
	}
	if names, _ := k.runtime.Left(context.Background()); !slices.Equal(names, []string{"dialog-B"}) {
		t.Errorf("after a discard: %q", names)
	}
}
