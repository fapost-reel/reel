package claudecode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/tracker"
)

type issueRun struct {
	*fixtureRun
	ask tracker.Request
	// server is the program the tracker's command names.
	server string
}

// issueRecording is a stream of the real CLI reading an issue of a test server.
func issueRecording(t testing.TB, name string) []byte {
	t.Helper()
	return recording(t, filepath.Join("issue", name))
}

// newIssue is a runtime with a home of its own, and a request for SRD-1.
func newIssue(t *testing.T, stream []byte) *issueRun {
	t.Helper()
	f := newRun(t, stream, artifacts.Specification)
	f.runtime.home = realDir(t)
	server := filepath.Join(filepath.Dir(f.runtime.Program), "tracker-server")
	stub(t, server, "#!/bin/sh\n")
	return &issueRun{f, tracker.Request{
		Config: tracker.Config{
			Command: []string{"tracker-server", "--read-only"}, Tools: []string{"get_issue"},
			Hosts: []string{"tracker.example.com"}, Instruction: "Read it with get_issue.",
		},
		Number:   "SRD-1",
		Executor: executors.Executor{Runtime: "claude-code", Provider: "subscription", Model: "haiku"},
	}, server}
}

// What a test writes into a home stays out of the person's, and its tests run beside each other.
func TestAReadingOfATestHasAHomeOfItsOwn(t *testing.T) {
	t.Parallel()
	f := newIssue(t, nil)
	person, err := homeDir()
	if err != nil {
		t.Fatal(err)
	}
	if _, home, err := f.runtime.locate(); err != nil || home == person {
		t.Errorf("the home of the test is %q, %v; the process has %q", home, err, person)
	}
}

func (f *issueRun) read(t *testing.T, ctx context.Context) tracker.Reading {
	t.Helper()
	reading, err := f.runtime.ReadIssue(ctx, f.ask)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range reading.Usage {
		if err := m.Validate(); err != nil {
			t.Error(err)
		}
	}
	return reading
}

// left are the names under state.
func (f *issueRun) left(t *testing.T) (names []string) {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(f.runtime.Data, "state"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// files is all the text kept under the data directory.
func (f *issueRun) files(t *testing.T) (all string) {
	t.Helper()
	_ = filepath.WalkDir(f.runtime.Data, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			data, _ := os.ReadFile(path)
			all += path + "\n" + string(data)
		}
		return nil
	})
	return all
}

func TestReadIssueGivesTheIssue(t *testing.T) {
	t.Parallel()
	f := newIssue(t, issueRecording(t, "success"))
	reading := f.read(t, context.Background())
	// The server gives no address of the page, and the scripted model made one up.
	if reading.Outcome != tracker.Found || reading.Issue.Title != "Export breaks" || reading.Issue.Text != "The export stops." || !slices.Equal(reading.Issue.Reworded, []string{"link (not word for word)"}) {
		t.Fatalf("%+v", reading)
	}
	// The recording asks for a tool the file does not name, and was refused.
	if !reading.Denied || len(reading.Usage) != 6 {
		t.Errorf("denied %v, usage %v", reading.Denied, reading.Usage)
	}
	if left := f.left(t); len(left) != 0 {
		t.Errorf("left %v", left)
	}
	if id := f.sandbox.limits[0].Attempt; !strings.HasPrefix(id, "issue-") || !slices.Contains(f.sandbox.stopped, id) {
		t.Errorf("%s is not among the stopped %v", id, f.sandbox.stopped)
	}
	// Nothing of the stream is kept.
	if kept := f.files(t); kept != "" {
		t.Errorf("kept %s", kept)
	}
}

func TestWhatAReadingGets(t *testing.T) {
	t.Parallel()
	f := newIssue(t, issueRecording(t, "success"))
	f.ask.Config.Command = []string{"tracker-server", "--read-only", "a b"}
	f.ask.Config.Tools = []string{"get_issue", "get_issue_comments"}
	f.ask.Config.Hosts = []string{"tracker.example.com", "api.anthropic.com"}
	home, _ := f.runtime.homeDir()
	write(t, filepath.Join(home, ".config", "tracker", "login"), "x")
	f.ask.Config.Reads = []string{"~/.config/tracker"}
	var config, prompt []byte
	var modes []fs.FileMode
	var inTree []os.DirEntry
	f.sandbox.act = func(tree, state string) {
		for _, name := range []string{"mcp.json", "prompt.md"} {
			info, err := os.Stat(filepath.Join(state, name))
			if err != nil {
				t.Error(err)
				return
			}
			modes = append(modes, info.Mode().Perm())
		}
		config, _ = os.ReadFile(filepath.Join(state, "mcp.json"))
		prompt, _ = os.ReadFile(filepath.Join(state, "prompt.md"))
		inTree, _ = os.ReadDir(tree)
	}
	f.read(t, context.Background())

	limits, command := f.sandbox.limits[0], f.sandbox.command
	dir := filepath.Join(f.runtime.Data, "state", limits.Attempt)
	if limits.Tree != filepath.Join(dir, "tree") || limits.State != filepath.Join(dir, "state") || len(inTree) != 0 {
		t.Errorf("tree %s with %v, state %s", limits.Tree, inTree, limits.State)
	}
	// The provider's host is the CLI's alone, and the tracker's server has what the settings name.
	if want := []string{"api.anthropic.com", "tracker.example.com"}; !slices.Equal(limits.Own, want[:1]) || !slices.Equal(limits.Hosts, want) {
		t.Errorf("hosts %v, the CLI's own %v", limits.Hosts, limits.Own)
	}
	if want := []string{filepath.Dir(f.runtime.Program), f.server, filepath.Join(home, ".config", "tracker")}; !slices.Equal(limits.Read, want) {
		t.Errorf("readable %v, want %v", limits.Read, want)
	}
	if limits.Hidden != nil || limits.Frozen != nil {
		t.Errorf("hidden %v, frozen %v", limits.Hidden, limits.Frozen)
	}
	want := []string{
		"-p", "--output-format", "stream-json", "--verbose", "--no-session-persistence", "--model", "haiku",
		"--setting-sources", "", "--strict-mcp-config", "--mcp-config", filepath.Join(limits.State, "mcp.json"), "--disable-slash-commands",
		"--permission-mode", "dontAsk", "--tools", "", "--allowedTools", "mcp__tracker__get_issue,mcp__tracker__get_issue_comments",
		"--json-schema", tracker.Schema,
	}
	if command.Path != f.runtime.Program || !slices.Equal(command.Args, want) {
		t.Errorf("%s %q", command.Path, command.Args)
	}
	env := append(nodeEnv(f.runtime.Program, home, limits.State), "MCP_TIMEOUT=30000", "CLAUDE_CODE_MCP_ALLOWLIST_ENV=1",
		"CLAUDE_CODE_DISABLE_ARTIFACT=1", "CLAUDE_CODE_OAUTH_TOKEN_FILE_DESCRIPTOR=3")
	if !slices.Equal(command.Env, env) || command.Stderr != nil || f.sandbox.handed != string(f.store.value) {
		t.Errorf("environment %q, stderr %v", command.Env, command.Stderr)
	}
	if !slices.Equal(modes, []fs.FileMode{0o600, 0o600}) || !bytes.Equal(prompt, tracker.Prompt(f.ask)) || !bytes.Equal(f.sandbox.prompt, prompt) {
		t.Errorf("modes %v, prompt %q", modes, f.sandbox.prompt)
	}
	var setting map[string]map[string]map[string]any
	if err := json.Unmarshal(config, &setting); err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(setting)
	expected, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{"tracker": map[string]any{
		"type": "stdio", "command": f.server, "args": []string{"--read-only", "a b"}, "timeout": 60000, "alwaysLoad": true,
		"env": map[string]string{"HTTPS_PROXY": "${HTTPS_PROXY}", "https_proxy": "${HTTPS_PROXY}", "NODE_USE_ENV_PROXY": "1", "TMPDIR": filepath.Join(limits.State, "tmp")},
	}}})
	if !bytes.Equal(got, expected) {
		t.Errorf("mcp.json %s\nwant %s", got, expected)
	}
}

func TestTheServersProgram(t *testing.T) {
	f := newIssue(t, nil)
	home, _ := f.runtime.homeDir()
	stub(t, filepath.Join(home, "serve"), "#!/bin/sh\n")
	write(t, filepath.Join(home, "plain"), "")
	link := filepath.Join(realDir(t), "link")
	if err := os.Symlink(f.server, link); err != nil {
		t.Fatal(err)
	}
	// The daemon's PATH has no part.
	other := realDir(t)
	stub(t, filepath.Join(other, "elsewhere"), "#!/bin/sh\n")
	t.Setenv("PATH", other)
	for name, want := range map[string]string{
		"~/serve": filepath.Join(home, "serve"), link: f.server, "tracker-server": f.server,
		"elsewhere": "", "~/plain": "", "~/gone": "", "~": "", other: "",
	} {
		got, err := tracker.Server{Command: []string{name}}.Program(home, searchPath(f.runtime.Program))
		if got != want || (err != nil) != (want == "") {
			t.Errorf("%s: %q %v, want %q", name, got, err, want)
		}
	}
	f.ask.Config.Command = []string{"elsewhere"}
	if reading := f.read(t, context.Background()); reading.Outcome != tracker.NoServer || len(f.sandbox.limits) != 0 {
		t.Errorf("%+v", reading)
	}
}

// What the start of the CLI shows ends it at once: the fake's CLI would run on for good.
func TestTheStartEndsTheReading(t *testing.T) {
	t.Parallel()
	const other = `{"type":"system","subtype":"init","mcp_servers":[{"name":"tracker","status":"connected"},{"name":"another","status":"connected"}],"tools":["mcp__tracker__get_issue"]}`
	for name, c := range map[string]struct {
		stream  []byte
		tools   []string
		outcome tracker.Outcome
		tool    string
	}{
		"the server failed": {issueRecording(t, "server-failed"), []string{"get_issue"}, tracker.NoServer, ""},
		"no such tool":      {issueRecording(t, "no-tool"), []string{"get_issue", "nothing"}, tracker.NoTool, "nothing"},
		"no server at all":  {lines(`{"type":"system","subtype":"init","mcp_servers":[],"tools":[]}`), []string{"get_issue"}, tracker.NoServer, ""},
		"another server":    {lines(other), []string{"get_issue"}, tracker.Refused, ""},
	} {
		f := newIssue(t, c.stream)
		// The result line of a recording is not waited for.
		f.sandbox.stream = append(bytes.SplitAfter(c.stream, []byte("\n"))[0], '\n')
		f.sandbox.hold, f.ask.Config.Tools = true, c.tools
		f.runtime.issueLimit = 20 * time.Second
		began := time.Now()
		reading := f.read(t, context.Background())
		if time.Since(began) > 10*time.Second {
			t.Errorf("%s: the CLI ran on", name)
		}
		if reading.Outcome != c.outcome || reading.Tool != c.tool || c.outcome == tracker.Refused && reading.Failure.Kind != executors.Configuration {
			t.Errorf("%s: %+v", name, reading)
		}
		if left := f.left(t); len(left) != 0 || len(reading.Usage) != 6 || reading.Usage[0].Value != nil {
			t.Errorf("%s: left %v, usage %v", name, left, reading.Usage)
		}
	}
}

// What the tracker answered is known only when every call of a named tool gave a text: else a later
// reading could be called the same though a part of it was never seen.
func TestTheTrackersAnswersAreKnownWhole(t *testing.T) {
	t.Parallel()
	success := issueRecording(t, "success")
	call := func(id string) string {
		return `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"` + id + `","name":"mcp__tracker__get_issue","input":{"id":"inner-7"}}]}}` + "\n"
	}
	gave := func(id, content string) string {
		return `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"` + id + `",` + content + `}]}}` + "\n"
	}
	// more puts lines before the last one, which ends the reading.
	more := func(lines string) string {
		head := bytes.TrimSuffix(success, []byte("\n"))
		at := bytes.LastIndexByte(head, '\n') + 1
		f := newIssue(t, slices.Concat(head[:at], []byte(lines), head[at:], []byte("\n")))
		reading := f.read(t, context.Background())
		if reading.Outcome != tracker.Found {
			t.Fatalf("%q: %+v", lines, reading)
		}
		return reading.Issue.Answers
	}
	plain := more("")
	if plain == "" || plain != more("") {
		t.Errorf("%q", plain)
	}
	// An answer to a call that does not name the issue counts as any other.
	one, two := more(call("x")+gave("x", `"content":"[]"`)), more(call("x")+gave("x", `"content":"[{\"text\":\"No.\"}]"`))
	if one == "" || one == plain || one == two {
		t.Errorf("%q %q %q", plain, one, two)
	}
	for name, lines := range map[string]string{
		"a failed call":       call("x") + gave("x", `"is_error":true,"content":"no rights"`),
		"a call not answered": call("x"),
		"a picture":           call("x") + gave("x", `"content":[{"type":"text","text":"[]"},{"type":"image"}]`),
	} {
		if got := more(lines); got != "" {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestHowAReadingEnds(t *testing.T) {
	t.Parallel()
	success := issueRecording(t, "success")
	// The same answer with no call of the server: the agent made the issue up.
	var invented [][]byte
	for _, line := range bytes.SplitAfter(success, []byte("\n")) {
		if !bytes.Contains(line, []byte("toolu_4")) {
			invented = append(invented, line)
		}
	}
	for name, c := range map[string]struct {
		stream  []byte
		outcome tracker.Outcome
		kind    executors.ErrorKind
	}{
		"invented":        {bytes.Join(invented, nil), tracker.Malformed, ""},
		"a failed call":   {issueRecording(t, "tool-error"), tracker.Malformed, ""},
		"no answer":       {issueRecording(t, "no-answer"), tracker.Malformed, ""},
		"too long":        {issueRecording(t, "too-long"), tracker.TooLong, ""},
		"cut short":       {issueRecording(t, "truncated"), tracker.TooLong, ""},
		"the token":       {issueRecording(t, "error-401"), tracker.Refused, executors.Authentication},
		"a limit":         {lines(`{"type":"result","is_error":true,"api_error_status":429,"result":"Their words"}`), tracker.Refused, executors.ProviderLimit},
		"no connection":   {lines(`{"type":"result","is_error":true,"terminal_reason":"api_error","result":"Their words"}`), tracker.Refused, executors.Network},
		"silence":         {nil, tracker.Refused, executors.Crash},
		"not JSON":        {lines("Segmentation fault"), tracker.Malformed, ""},
		"an answer alone": {lines(`{"type":"result","structured_output":{"status":"not_found"}}`), tracker.Malformed, ""},
	} {
		f := newIssue(t, c.stream)
		reading := f.read(t, context.Background())
		if reading.Outcome != c.outcome || reading.Failure.Kind != c.kind || reading.Issue.Title != "" {
			t.Errorf("%s: %+v", name, reading)
		}
		if said := reading.Failure.Message; strings.Contains(said, "bearer") || strings.Contains(said, "Their words") || (said == "") != (c.kind == "") {
			t.Errorf("%s: the failure says %q", name, said)
		}
	}
}

func TestASecretOfTheServerGoesNowhere(t *testing.T) {
	t.Parallel()
	key := fakeToken()
	stream := bytes.ReplaceAll(issueRecording(t, "success"), []byte("The export stops."), []byte("The export stops. "+key))
	f := newIssue(t, stream)
	var kept string
	f.sandbox.last = func(string) { kept = f.files(t) }
	reading := f.read(t, context.Background())
	if reading.Outcome != tracker.Found {
		t.Fatalf("%+v", reading)
	}
	if said := fmt.Sprintf("%+v", reading) + kept + f.files(t); strings.Contains(said, key[13:]) {
		t.Error("the key is passed on")
	}
}

// reading starts one that lasts until ctx ends, and waits until its CLI runs.
func (f *issueRun) reading(t *testing.T, ctx context.Context) <-chan tracker.Reading {
	t.Helper()
	// A test that fails does not wait the four minutes.
	f.sandbox.hold, f.runtime.issueLimit = true, 20*time.Second
	out := make(chan tracker.Reading, 1)
	go func() {
		reading, err := f.runtime.ReadIssue(ctx, f.ask)
		if err != nil {
			t.Error(err)
		}
		out <- reading
	}()
	for {
		f.sandbox.mu.Lock()
		running := f.sandbox.proc != nil
		f.sandbox.mu.Unlock()
		if running {
			return out
		}
		time.Sleep(time.Millisecond)
	}
}

func TestOneReadingAtATime(t *testing.T) {
	t.Parallel()
	f := newIssue(t, nil)
	ctx, cancel := context.WithCancel(context.Background())
	first := f.reading(t, ctx)
	if _, err := f.runtime.ReadIssue(context.Background(), f.ask); !errors.Is(err, tracker.ErrBusy) {
		t.Errorf("a second: %v", err)
	}
	// The one that goes is no leftover.
	if err := f.runtime.SweepIssues(context.Background()); !errors.Is(err, tracker.ErrBusy) || len(f.left(t)) != 1 {
		t.Errorf("a sweep: %v, %v", err, f.left(t))
	}
	cancel()
	if reading := <-first; reading.Outcome != tracker.Stopped || len(f.left(t)) != 0 {
		t.Errorf("%+v, left %v", reading, f.left(t))
	}
	if err := f.runtime.SweepIssues(context.Background()); err != nil {
		t.Error(err)
	}
}

func TestAReadingHasALimit(t *testing.T) {
	t.Parallel()
	f := newIssue(t, nil)
	f.sandbox.hold, f.runtime.issueLimit = true, 50*time.Millisecond
	if reading := f.read(t, context.Background()); reading.Outcome != tracker.TimedOut || len(f.left(t)) != 0 {
		t.Errorf("%+v, left %v", reading, f.left(t))
	}
}

func TestCloseIssuesEndsTheReading(t *testing.T) {
	t.Parallel()
	f := newIssue(t, nil)
	// The stop takes a while.
	f.sandbox.last = func(string) { time.Sleep(200 * time.Millisecond) }
	first := f.reading(t, context.Background())
	f.runtime.CloseIssues()
	// It waited for the end: nothing of the reading is there any more.
	if left := f.left(t); len(left) != 0 {
		t.Errorf("left %v", left)
	}
	select {
	case reading := <-first:
		if reading.Outcome != tracker.Stopped {
			t.Errorf("%+v", reading)
		}
	case <-time.After(time.Second):
		t.Fatal("the reading goes on")
	}
	if reading := f.read(t, context.Background()); reading.Outcome != tracker.Stopped || len(f.sandbox.limits) != 1 {
		t.Errorf("after the close: %+v, %d starts", reading, len(f.sandbox.limits))
	}
}

func TestACallerWhoLeavesMidway(t *testing.T) {
	t.Parallel()
	f := newIssue(t, issueRecording(t, "success"))
	ctx, cancel := context.WithCancel(context.Background())
	f.store.onRead = cancel
	f.sandbox.startErr = context.Canceled
	if reading := f.read(t, ctx); reading.Outcome != tracker.Stopped || len(f.left(t)) != 0 {
		t.Errorf("%+v, left %v", reading, f.left(t))
	}
}

func TestAStopNobodyProved(t *testing.T) {
	t.Parallel()
	f := newIssue(t, issueRecording(t, "success"))
	f.sandbox.stopErr = errors.New("a process stays")
	reading := f.read(t, context.Background())
	if reading.Outcome != tracker.Refused || reading.Failure.Kind != executors.Unknown || reading.Issue.Title != "" {
		t.Errorf("%+v", reading)
	}
	left := f.left(t)
	if len(left) != 1 {
		t.Fatalf("left %v", left)
	}
	// While it stays, nothing new is read.
	reading = f.read(t, context.Background())
	if reading.Outcome != tracker.Refused || reading.Failure.Kind != executors.Unknown || len(f.sandbox.limits) != 1 || !slices.Equal(f.left(t), left) {
		t.Errorf("%+v, %d starts, left %v", reading, len(f.sandbox.limits), f.left(t))
	}
	if err := f.runtime.SweepIssues(context.Background()); err == nil {
		t.Error("the sweep said nothing")
	}
	f.sandbox.stopErr = nil
	if reading := f.read(t, context.Background()); reading.Outcome != tracker.Found || len(f.left(t)) != 0 {
		t.Errorf("%+v, left %v", reading, f.left(t))
	}
}

func TestSweepIssues(t *testing.T) {
	t.Parallel()
	f := newIssue(t, nil)
	for _, name := range []string{"issue-old", "attempt-1"} {
		write(t, filepath.Join(f.runtime.Data, "state", name, "state", "mcp.json"), "{}")
	}
	if err := f.runtime.SweepIssues(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.left(t), []string{"attempt-1"}) || !slices.Equal(f.sandbox.stopped, []string{"issue-old"}) {
		t.Errorf("left %v, stopped %v", f.left(t), f.sandbox.stopped)
	}
}

func TestAReadingThatIsNotStarted(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		set  func(f *issueRun)
		kind executors.ErrorKind
		says string
	}{
		"another executor": {func(f *issueRun) { f.ask.Executor.Runtime = "codex" }, executors.Configuration, "cannot read a tracker"},
		"another provider": {func(f *issueRun) { f.ask.Executor.Provider = "api" }, executors.Configuration, "cannot read a tracker"},
		"no sandbox":       {func(f *issueRun) { f.sandbox.checkErr = errors.New("no Seatbelt") }, executors.Configuration, "sandbox"},
		"no token":         {func(f *issueRun) { f.store.savedErr = errors.New("locked") }, executors.Configuration, "token"},
		"an old token":     {func(f *issueRun) { f.store.saved = time.Now().Add(-tokenLife) }, executors.Authentication, "expires"},
		"Reel's own data": {func(f *issueRun) {
			home, _ := f.runtime.homeDir()
			f.runtime.Data = filepath.Join(home, "data")
			write(t, filepath.Join(home, "data", "x"), "")
			f.ask.Config.Reads = []string{"~/data"}
		}, executors.Configuration, "reads names"},
		"the CLI does not start": {func(f *issueRun) { f.sandbox.startErr = errors.New("no such file") }, executors.Configuration, "cannot be started"},
	} {
		f := newIssue(t, issueRecording(t, "success"))
		c.set(f)
		reading := f.read(t, context.Background())
		if reading.Outcome != tracker.Refused || reading.Failure.Kind != c.kind || !strings.Contains(reading.Failure.Message, c.says) {
			t.Errorf("%s: %+v", name, reading)
		}
		if f.sandbox.proc != nil || len(f.left(t)) != 0 || len(reading.Usage) != 6 || reading.Usage[0].Value != nil {
			t.Errorf("%s: started %v, left %v", name, f.sandbox.proc != nil, f.left(t))
		}
	}
}
