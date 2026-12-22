package claudecode

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
)

// The recording proves what reaches the model only while it was made with the adapter's flags.
func TestCommandIsTheRecordedOne(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("testdata/adapter.meta.json")
	if err != nil {
		t.Fatal(err)
	}
	var meta struct {
		Command []string        `json:"command"`
		Hooks   map[string]bool `json:"hook_fired"`
		Request struct {
			Canaries map[string]bool `json:"canaries"`
		} `json:"request"`
	}
	if err := json.Unmarshal(data, &meta); err != nil {
		t.Fatal(err)
	}
	// The prompt is no argument: the recorded run got it on stdin, as the adapter gives it.
	recorded := meta.Command[slices.Index(meta.Command, "claude")+1:]
	ours := arguments("haiku", "/tmp/other")
	// The recording had no sandbox around it, so its CLI may only accept edits.
	ours[slices.Index(ours, "--permission-mode")+1] = "acceptEdits"
	if !slices.Equal(recorded, ours) {
		t.Errorf("recorded %q\nthe adapter runs %q", recorded, ours)
	}
	if len(meta.Request.Canaries) != 4 || len(meta.Hooks) != 2 {
		t.Fatalf("canaries %v, hooks %v", meta.Request.Canaries, meta.Hooks)
	}
	for channel, reached := range meta.Request.Canaries {
		if reached {
			t.Errorf("%s reached the model", channel)
		}
	}
	for level, fired := range meta.Hooks {
		if fired {
			t.Errorf("the %s hook fired", level)
		}
	}
}

func TestWhatANodeGets(t *testing.T) {
	t.Parallel()
	f := newRun(t, recording(t, "success"), artifacts.Specification)
	f.runtime.Read = []string{"/opt/tools"}
	execution := f.start(t)
	result(t, execution)

	before, node := f.sandbox.limits[0], f.sandbox.limits[len(f.sandbox.limits)-1]
	for _, limits := range f.sandbox.limits {
		if limits.Hosts != nil {
			node = limits
		}
	}
	state := filepath.Join(f.runtime.Data, "state", "attempt-1")
	if before.Hosts != nil || !slices.Equal(node.Hosts, []string{"api.anthropic.com"}) {
		t.Errorf("git reaches %v, the node %v", before.Hosts, node.Hosts)
	}
	if node.Attempt != "attempt-1" || node.Tree != f.request.Tree || node.State != state {
		t.Errorf("limits %+v", node)
	}
	for _, path := range []string{filepath.Dir(f.runtime.Program), "/opt/tools", filepath.Join(os.Getenv("HOME"), "Library", "Keychains")} {
		if !slices.Contains(node.Read, path) {
			t.Errorf("%s is not readable: %v", path, node.Read)
		}
	}
	if !slices.Equal(node.Hidden, []string{".ai/config.local.yaml"}) || !slices.Equal(node.Frozen, []string{".ai/workspace", ".reel"}) {
		t.Errorf("hidden %v, frozen %v", node.Hidden, node.Frozen)
	}
	names := map[string]bool{}
	for _, pair := range f.sandbox.runEnv {
		name, _, _ := strings.Cut(pair, "=")
		if names[name] {
			t.Errorf("git gets %s twice", name)
		}
		names[name] = true
	}
	env := map[string]string{}
	for _, pair := range f.sandbox.command.Env {
		name, value, _ := strings.Cut(pair, "=")
		if _, twice := env[name]; twice {
			t.Errorf("%s is set twice", name)
		}
		env[name] = value
	}
	for _, name := range []string{"TMPDIR", "CLAUDE_CODE_TMPDIR", "XDG_CONFIG_HOME", "GOCACHE"} {
		if !strings.HasPrefix(env[name], state+string(filepath.Separator)) {
			t.Errorf("%s = %q", name, env[name])
		}
	}
	if len(env) != 16 || env["GIT_CONFIG_GLOBAL"] != os.DevNull || env["TERM"] != "dumb" {
		t.Errorf("the environment %v", env)
	}
	if len(f.sandbox.inputs) != 1 {
		t.Errorf("inputs %v", f.sandbox.inputs)
	}
	if _, err := os.Stat(state); !os.IsNotExist(err) {
		t.Errorf("the state directory stayed: %v", err)
	}
}

// The stage's instruction and the project's knowledge reach the agent as they are; between them
// Reel says only what they cannot know.
func TestPrompt(t *testing.T) {
	t.Parallel()
	knowledge := []byte("## Rules\n\n  100% as %s written {x}\n")
	for name, output := range map[string]artifacts.Kind{"a specification": artifacts.Specification, "a change": artifacts.Change} {
		f := newRun(t, recording(t, "success"), output)
		f.request.Stage, f.request.Knowledge = "implement", knowledge
		f.request.Inputs = append(f.request.Inputs, executors.Input{Kind: artifacts.Specification, Content: []byte("# Spec\n")})
		result(t, f.start(t))
		state := filepath.Join(f.runtime.Data, "state", "attempt-1")
		request := "\n## This request\n\nStage: implement\n\nInput artifacts:\n" +
			"- brief: " + filepath.Join(state, "in", "1-brief.md") + "\n" +
			"- specification: " + filepath.Join(state, "in", "2-specification.md") + "\n\n" +
			"Result file: " + filepath.Join(state, "out", string(output)+".md") + "\n" +
			"Questions file: " + filepath.Join(state, "out", "questions.json") + "\n"
		if output == artifacts.Change {
			request += "Reel adds the patch to the result file: describe the change there and include no diff.\n"
		}
		want := string(instruction) + request + "\n<project-knowledge>\n" + string(knowledge) + "</project-knowledge>\n"
		if got := string(f.sandbox.prompt); got != want {
			t.Errorf("%s: the prompt is\n%q\nwant\n%q", name, got, want)
		}
	}
	// With nothing known there is no empty block.
	f := newRun(t, recording(t, "success"), artifacts.Specification)
	result(t, f.start(t))
	if strings.Contains(string(f.sandbox.prompt), "project-knowledge") {
		t.Errorf("an empty block:\n%s", f.sandbox.prompt)
	}
}

// auth status reads settings from where it stands, so it stands in a directory nobody wrote.
func TestLoginRunsInAnEmptyDirectory(t *testing.T) {
	t.Parallel()
	data := filepath.Join(realDir(t), "Reel")
	program := filepath.Join(realDir(t), "claude")
	script := "#!/bin/sh\nin=false\ncase \"$(pwd -P)\" in '" + data + "'/*) [ -z \"$(ls -A)\" ] && in=true ;; esac\n" +
		"echo \"{\\\"loggedIn\\\":$in,\\\"loginExpiresAt\\\":1893553445}\"\n"
	stub(t, program, script)
	r := &Runtime{Data: data, Now: func() time.Time { return time.Date(2029, 1, 1, 0, 0, 0, 0, time.UTC) }}
	if err := r.checkLogin(context.Background(), program, realDir(t)); err != nil {
		t.Error(err)
	}
	if left, err := os.ReadDir(data); err != nil || len(left) != 0 {
		t.Errorf("left in the data directory: %v %v", left, err)
	}
}

func TestNothingStartsUnchecked(t *testing.T) {
	t.Parallel()
	const hour = time.Hour
	loggedIn := func(expires time.Duration) func(context.Context, string, string) (login, error) {
		return func(context.Context, string, string) (login, error) { return login{true, time.Now().Add(expires)}, nil }
	}
	for name, c := range map[string]struct {
		change func(*fixtureRun)
		kind   executors.ErrorKind
	}{
		"not logged in": {func(f *fixtureRun) {
			f.runtime.login = func(context.Context, string, string) (login, error) { return login{}, nil }
		}, executors.Authentication},
		"expires too soon": {func(f *fixtureRun) { f.runtime.login = loggedIn(hour / 2) }, executors.Authentication},
		"no expiry": {func(f *fixtureRun) {
			f.runtime.login = func(context.Context, string, string) (login, error) { return login{loggedIn: true}, nil }
		}, executors.Authentication},
		"no program":          {func(f *fixtureRun) { f.runtime.Program = filepath.Join(f.runtime.Data, "none") }, executors.Configuration},
		"a blind sandbox":     {func(f *fixtureRun) { f.sandbox.checkErr = errors.New("blind") }, executors.Configuration},
		"no instruction":      {func(f *fixtureRun) { f.request.Instruction, f.request.InstructionVersion = nil, artifacts.Digest(nil) }, executors.Configuration},
		"another instruction": {func(f *fixtureRun) { f.request.Instruction = []byte("# Other\n") }, executors.Configuration},
		"a relative place":    {func(f *fixtureRun) { f.runtime.Read = []string{"tools"} }, executors.Configuration},
		"no sandbox":          {func(f *fixtureRun) { f.runtime.Sandbox = nil }, executors.Configuration},
		"a path as an id":     {func(f *fixtureRun) { f.request.Attempt = "../x" }, executors.Configuration},
		"another runtime":     {func(f *fixtureRun) { f.request.Executor.Runtime = "codex" }, executors.Configuration},
		"another provider":    {func(f *fixtureRun) { f.request.Executor.Provider = "openrouter" }, executors.Configuration},
		"a flag as model":     {func(f *fixtureRun) { f.request.Executor.Model = "--bare" }, executors.Configuration},
		"questions asked":     {func(f *fixtureRun) { f.request.Output = artifacts.Questions }, executors.Configuration},
		"a path as a kind":    {func(f *fixtureRun) { f.request.Inputs[0].Kind = "../x" }, executors.Configuration},
		"a relative tree":     {func(f *fixtureRun) { f.request.Tree = "tree" }, executors.Configuration},
		"a short commit":      {func(f *fixtureRun) { f.request.BaseCommit = "abc" }, executors.Configuration},
		"an unknown commit":   {func(f *fixtureRun) { f.request.BaseCommit = strings.Repeat("1", 40) }, executors.Configuration},
		"no git":              {func(f *fixtureRun) { f.sandbox.runErr = errors.New("refused") }, executors.Configuration},
		"a used id": {func(f *fixtureRun) {
			write(t, filepath.Join(f.runtime.Data, "state", "attempt-1", "out", "specification.md"), "old")
		}, executors.Configuration},
	} {
		f := newRun(t, recording(t, "success"), artifacts.Specification)
		c.change(f)
		execution, err := f.runtime.Start(context.Background(), f.request)
		var refusal *Error
		if execution != nil || !errors.As(err, &refusal) || refusal.Failure.Kind != c.kind {
			t.Errorf("%s: %v, want %s", name, err, c.kind)
		}
		if f.sandbox.proc != nil {
			t.Errorf("%s: the CLI was started", name)
		}
	}
}

func TestWhatTheCLIOpens(t *testing.T) {
	t.Parallel()
	r := &Runtime{}
	for program, own := range map[string]string{
		"/x/share/claude/versions/1.2.3": "/x/share/claude",
		"/x/bin/claude":                  "/x/bin",
		// Neither the home nor the whole disk is opened for a program that lies in it.
		"/home/a/claude":         "/home/a/claude",
		"/home/a/versions/1.2.3": "/home/a/versions/1.2.3",
		"/claude":                "/claude",
	} {
		read := r.limits("a", program, "/home/a", "/t", "/s").Read
		if want := []string{own, "/home/a/Library/Keychains"}; !slices.Equal(read, want) {
			t.Errorf("%s: %v, want %v", program, read, want)
		}
	}
}

// The answer of the real command is not recorded: it names the person.
func TestLoginStatus(t *testing.T) {
	t.Parallel()
	later := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	for name, c := range map[string]struct {
		script  string
		in      bool
		expires time.Time
		fails   bool
	}{
		"milliseconds":   {`echo '{"loggedIn":true,"email":"a@example.invalid","loginExpiresAt":1893553445000}'`, true, later, false},
		"seconds":        {`echo '{"loggedIn":true,"loginExpiresAt":1893553445}'`, true, later, false},
		"a date":         {`echo '{"loggedIn":true,"loginExpiresAt":"2030-01-02T03:04:05Z"}'`, true, later, false},
		"logged out":     {`echo '{"loggedIn":false}'; exit 1`, false, time.Time{}, false},
		"something else": {`echo 'a@example.invalid'; echo 'a@example.invalid' >&2; exit 1`, false, time.Time{}, true},
	} {
		program := filepath.Join(realDir(t), "claude")
		stub(t, program, "#!/bin/sh\n[ \"$*\" = 'auth status --json' ] || exit 2\n"+c.script+"\n")
		got, err := authStatus(context.Background(), program, realDir(t), realDir(t))
		if (err != nil) != c.fails || got.loggedIn != c.in || !got.expires.Equal(c.expires) {
			t.Errorf("%s: %+v %v", name, got, err)
		}
		if err != nil && strings.Contains(err.Error(), "@") {
			t.Errorf("%s: the answer leaked: %v", name, err)
		}
	}
	// Not started is not the same as no answer.
	if _, err := authStatus(context.Background(), filepath.Join(realDir(t), "none"), realDir(t), realDir(t)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a program that is not there: %v", err)
	}
}
