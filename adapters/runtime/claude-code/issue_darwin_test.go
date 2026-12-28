package claudecode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	_ "unsafe" // for go:linkname

	"golang.org/x/sys/unix"

	"github.com/fapost-reel/reel/adapters/sandbox/seatbelt"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/tracker"
	"github.com/fapost-reel/reel/domain/workspace"
)

// sandboxProxy is the head of the adapter's proxy: its own profile does not let a node reach a
// server of a test, so the test starts the proxy itself, the way the sandbox does.
type sandboxProxy struct{ listener net.Listener }

//go:linkname startSeatbeltProxy github.com/fapost-reel/reel/adapters/sandbox/seatbelt.startProxy
func startSeatbeltProxy(hosts []string, dial func(network, address string) (net.Conn, error)) (*sandboxProxy, error)

// proxied is the real sandbox, but for the start of the CLI: the same profile and the same proxy,
// with one more port to reach, that of the provider of the test.
type proxied struct {
	*seatbelt.Sandbox
	url string

	mu      sync.Mutex
	proxies []*sandboxProxy
	// leave makes Stop do nothing and say so, as when Reel dies in the middle.
	leave bool
}

func (s *proxied) Start(_ context.Context, l workspace.Limits, c workspace.Command) (workspace.Process, error) {
	text, params, err := seatbeltProfile(l)
	if err != nil {
		return nil, err
	}
	_, port, err := net.SplitHostPort(strings.TrimPrefix(s.url, "http://"))
	if err != nil {
		return nil, err
	}
	allow := func(port string) { text += `(allow network-outbound (remote ip "localhost:` + port + `"))` + "\n" }
	allow(port)
	env := append(append([]string{}, c.Env...), "ANTHROPIC_BASE_URL="+s.url, "CLAUDE_CODE_MAX_RETRIES=0", "NO_PROXY=127.0.0.1,localhost")
	if hosts := slices.Concat(l.Own, l.Hosts); len(hosts) > 0 {
		// No name is dialled: an answer of 502 is one the list let through.
		way, err := startSeatbeltProxy(hosts, func(string, string) (net.Conn, error) { return nil, errors.New("no network in a test") })
		if err != nil {
			return nil, err
		}
		s.mu.Lock()
		s.proxies = append(s.proxies, way)
		s.mu.Unlock()
		address := way.listener.Addr().String()
		_, out, _ := net.SplitHostPort(address)
		allow(out)
		env = append(env, "HTTPS_PROXY=http://"+address, "https_proxy=http://"+address)
	}
	cmd := exec.Command("/usr/bin/sandbox-exec", append(append(params, "-p", text, c.Path), c.Args...)...)
	cmd.Dir, cmd.Env, cmd.ExtraFiles = l.Tree, env, c.Extra
	// A nil *os.File in the interface is not a nil interface.
	if c.Stdin != nil {
		cmd.Stdin = c.Stdin
	}
	if c.Stdout != nil {
		cmd.Stdout = c.Stdout
	}
	if c.Stderr != nil {
		cmd.Stderr = c.Stderr
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p := &started{cmd: cmd, done: make(chan struct{})}
	go func() { _ = cmd.Wait(); close(p.done) }()
	return p, nil
}

func (s *proxied) Stop(ctx context.Context, attempt string) error {
	s.mu.Lock()
	leave, proxies := s.leave, s.proxies
	if !leave {
		s.proxies = nil
	}
	s.mu.Unlock()
	if leave {
		return errors.New("left running by the test")
	}
	for _, p := range proxies {
		_ = p.listener.Close()
	}
	return s.Sandbox.Stop(ctx, attempt)
}

// call is one tool the scripted model asks for.
type call struct {
	name  string
	input any
}

// provider is the model of the test: it asks for the calls of the script, one a turn, and ends.
type provider struct {
	*httptest.Server
	// script is followed by the turns that are offered tools.
	script []call
	// counted is what the provider says a text takes, when it is asked.
	counted int

	mu       sync.Mutex
	requests []string
	offered  []string
	turns    int
}

func newProvider(t *testing.T, script ...call) *provider {
	t.Helper()
	p := &provider{script: script}
	p.Server = httptest.NewServer(http.HandlerFunc(p.serve))
	t.Cleanup(p.Close)
	return p
}

func (p *provider) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	p.mu.Lock()
	defer p.mu.Unlock()
	switch {
	case r.URL.Path == "/v1/messages/count_tokens":
		p.requests = append(p.requests, "count_tokens "+string(body))
		_, _ = fmt.Fprintf(w, `{"input_tokens":%d}`, p.counted)
		return
	case r.Method != http.MethodPost || r.URL.Path != "/v1/messages":
		_, _ = io.WriteString(w, "{}")
		return
	}
	p.requests = append(p.requests, string(body))
	var asked struct {
		Model string `json:"model"`
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
	}
	_ = json.Unmarshal(body, &asked)
	for _, tool := range asked.Tools {
		if !slices.Contains(p.offered, tool.Name) {
			p.offered = append(p.offered, tool.Name)
		}
	}
	block := map[string]any{"type": "text", "text": ""}
	delta := map[string]any{"type": "text_delta", "text": "done"}
	stop := "end_turn"
	if len(asked.Tools) > 0 && p.turns < len(p.script) {
		next := p.script[p.turns]
		p.turns++
		input, _ := json.Marshal(next.input)
		block = map[string]any{"type": "tool_use", "id": fmt.Sprint("toolu_", p.turns), "name": next.name, "input": map[string]any{}}
		delta = map[string]any{"type": "input_json_delta", "partial_json": string(input)}
		stop = "tool_use"
	}
	w.Header().Set("Content-Type", "text/event-stream")
	event := func(kind string, data map[string]any) {
		data["type"] = kind
		encoded, _ := json.Marshal(data)
		_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", kind, encoded)
	}
	event("message_start", map[string]any{"message": map[string]any{
		"id": fmt.Sprint("msg_", len(p.requests)), "type": "message", "role": "assistant", "model": asked.Model, "content": []any{},
		"stop_reason": nil, "stop_sequence": nil, "usage": map[string]int{"input_tokens": 5, "output_tokens": 1},
	}})
	event("content_block_start", map[string]any{"index": 0, "content_block": block})
	event("content_block_delta", map[string]any{"index": 0, "delta": delta})
	event("content_block_stop", map[string]any{"index": 0})
	event("message_delta", map[string]any{"delta": map[string]any{"stop_reason": stop, "stop_sequence": nil}, "usage": map[string]int{"output_tokens": 9}})
	event("message_stop", map[string]any{})
}

// trackerServerBuilt is the MCP server of the tests, compiled once.
var trackerServerBuilt = sync.OnceValues(func() (string, error) {
	program := filepath.Join(builtDir, "trackerserver")
	if out, err := exec.Command("go", "build", "-o", program, "./testdata/trackerserver").CombinedOutput(); err != nil {
		return "", fmt.Errorf("%w: %s", err, out)
	}
	return program, nil
})

// buildTrackerServer gives the server in a directory of its own, so that its processes can be told
// from all others by its path. It is a clone, which no other process holds open for writing.
func buildTrackerServer(t *testing.T) string {
	t.Helper()
	built, err := trackerServerBuilt()
	if err != nil {
		t.Fatal(err)
	}
	program := realDir(t) + "/trackerserver"
	if err := unix.Clonefile(built, program, 0); err != nil {
		t.Fatal(err)
	}
	return program
}

// box is a runtime on the real CLI, the real profile and a provider of the test, with a home of its
// own: nothing of the person's takes part.
type box struct {
	*issueRun
	sandbox  *proxied
	provider *provider
	login    string
}

// answer is what the scripted model gives in the end, for the issue the test server has.
var answer = call{"StructuredOutput", map[string]any{
	"status": "found", "number": "SRD-1", "title": "Export breaks", "link": "https://tracker.example.com/issue/SRD-1",
	"text": "The export stops.", "comments": []any{}, "changed_at": "", "attachments": 0,
}}

var read = call{"mcp__tracker__get_issue", map[string]string{"id": "SRD-1"}}

func newBox(t *testing.T, script []call, args ...string) *box {
	t.Helper()
	cli, err := exec.LookPath("claude")
	if err != nil {
		t.Skip("Claude Code is not installed")
	}
	server := buildTrackerServer(t)
	f := newIssue(t, nil)
	home, _ := f.runtime.homeDir()
	login := filepath.Join(home, ".tracker", "login")
	write(t, login, "a login of the test")
	f.server = server
	f.ask.Config.Command = append([]string{server}, args...)
	f.ask.Config.Reads = []string{"~/.tracker/login"}
	p := newProvider(t, script...)
	s := &proxied{Sandbox: seatbelt.New(), url: p.URL}
	f.runtime.Sandbox, f.runtime.Program, f.runtime.issueLimit = s, cli, 90*time.Second
	t.Cleanup(func() {
		s.leave = false
		_ = f.runtime.SweepIssues(context.Background())
		if left := serverProcesses(server); left != "" {
			t.Errorf("processes of the server stay: %s", left)
			_ = exec.Command("/usr/bin/pkill", "-KILL", "-f", server).Run()
		}
	})
	return &box{f, s, p, login}
}

// serverProcesses are those of the test's own server, told by its path.
func serverProcesses(server string) string {
	out, _ := exec.Command("/usr/bin/pgrep", "-f", server).Output()
	return strings.TrimSpace(string(out))
}

// results are the texts of the tool results the model was given, by the id of the call.
func (p *provider) results(t *testing.T) map[string]string {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	all := map[string]string{}
	for _, request := range p.requests {
		var asked struct {
			Messages []struct{ Content json.RawMessage }
		}
		_ = json.Unmarshal([]byte(request), &asked)
		for _, m := range asked.Messages {
			var blocks []struct {
				Type    string
				ID      string `json:"tool_use_id"`
				Content json.RawMessage
			}
			_ = json.Unmarshal(m.Content, &blocks)
			for _, b := range blocks {
				if b.Type == "tool_result" {
					given, _ := texts(b.Content)
					all[b.ID] = strings.Join(given, "\n")
				}
			}
		}
	}
	return all
}

func TestTheRealCLIReadsAnIssue(t *testing.T) {
	t.Parallel()
	script := []call{
		{"mcp__tracker__delete_issue", map[string]string{"id": "SRD-1"}},
		{"Bash", map[string]string{"command": "id"}},
		{"ListMcpResourcesTool", map[string]string{}},
		read,
		{"mcp__tracker__get_issue_comments", map[string]string{"id": "SRD-1"}},
		answer,
	}
	b := newBox(t, script)
	b.ask.Config.Tools = []string{"get_issue", "get_issue_comments"}
	b.ask.Config.Hosts = []string{"tracker.invalid"}
	b.ask.Config.Command = append(b.ask.Config.Command, "-reads", b.login, "-hosts", "tracker.invalid,other.invalid")
	token := string(b.store.value)

	reading := b.read(t, context.Background())
	// The server gives no address of the page, and the scripted model made one up.
	if reading.Outcome != tracker.Found || reading.Issue.Title != "Export breaks" || !reading.Denied || !slices.Equal(reading.Issue.Reworded, []string{"link (not word for word)"}) {
		t.Fatalf("%+v", reading)
	}
	if usage := reading.Usage[0]; usage.Value == nil || *usage.Value == 0 {
		t.Errorf("no tokens: %+v", reading.Usage)
	}
	for _, name := range b.provider.offered {
		// The placeholder is the CLI's own and takes no call.
		if name != "StructuredOutput" && name != "DeferredToolPlaceholder" && !strings.HasPrefix(name, "mcp__tracker__") {
			t.Errorf("the model is offered %s", name)
		}
	}
	results := b.provider.results(t)
	for _, id := range []string{"toolu_1", "toolu_2", "toolu_3"} {
		if !strings.Contains(results[id], "denied") && !strings.Contains(results[id], "No such tool") {
			t.Errorf("%s: %q", id, results[id])
		}
	}
	var seen struct {
		Calls, Env, Handed []string
		Home, Read, Write  string
		Proxy              map[string]string
	}
	if err := json.Unmarshal([]byte(results["toolu_5"]), &seen); err != nil {
		t.Fatalf("%v: %q", err, results["toolu_5"])
	}
	if !slices.Equal(seen.Calls, []string{"get_issue", "get_issue_comments"}) {
		t.Errorf("the server was called %v", seen.Calls)
	}
	all := strings.Join(append(seen.Env, seen.Handed...), "\n")
	if strings.Contains(all, token[13:]) || strings.Contains(all, "OAUTH") || strings.Contains(all, "ANTHROPIC") {
		t.Errorf("the server is given the CLI's own: %s", all)
	}
	if !strings.Contains(all, "HTTPS_PROXY=http://127.0.0.1:") || !strings.Contains(all, "NODE_USE_ENV_PROXY=1") {
		t.Errorf("the server's environment: %v", seen.Env)
	}
	if !strings.Contains(seen.Home, "not permitted") {
		t.Errorf("the home directory: %s", seen.Home)
	}
	if seen.Read != "a login of the test <nil>" || !strings.Contains(seen.Write, "not permitted") {
		t.Errorf("the login: read %q, write %q", seen.Read, seen.Write)
	}
	if !strings.Contains(seen.Proxy["tracker.invalid"], "502") || !strings.Contains(seen.Proxy["other.invalid"], "403") {
		t.Errorf("the proxy: %v", seen.Proxy)
	}
	// The child in a session of its own went with the rest.
	if left := serverProcesses(b.server); left != "" {
		t.Errorf("left: %s", left)
	}
	if left := b.left(t); len(left) != 0 {
		t.Errorf("left %v", left)
	}
}

// slowRead is a limit of a reading that has to run out, but not before the CLI, which starts beside
// others on a busy Mac, has called the server.
const slowRead = 25 * time.Second

// waitUntil fails the test when the thing does not come about.
func waitUntil(t *testing.T, what string, done func() bool) {
	t.Helper()
	for end := time.Now().Add(patience); !done(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("no " + what)
		}
	}
}

// Its case "limit" waits until slowRead has run out.
func TestNothingOfARealReadingStays(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"cancel", "limit"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := newBox(t, []call{read, answer}, "-mode", "slow")
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			want := tracker.Stopped
			if name == "limit" {
				b.runtime.issueLimit, want = slowRead, tracker.TimedOut
			}
			out := make(chan tracker.Reading, 1)
			go func() {
				reading, _ := b.runtime.ReadIssue(ctx, b.ask)
				out <- reading
			}()
			waitUntil(t, "call of the server and its child", func() bool {
				b.provider.mu.Lock()
				defer b.provider.mu.Unlock()
				return b.provider.turns == 1 && len(strings.Fields(serverProcesses(b.server))) == 2
			})
			if name == "cancel" {
				cancel()
			}
			if reading := <-out; reading.Outcome != want {
				t.Errorf("%+v", reading)
			}
			if left := serverProcesses(b.server); left != "" || len(b.left(t)) != 0 {
				t.Errorf("left %s %v", left, b.left(t))
			}
		})
	}
}

// A Reel that died left its reading running: the next one finds it by the name of its directory.
// It waits until slowRead has run out, which ends the first reading.
func TestSweepStopsWhatACrashLeft(t *testing.T) {
	t.Parallel()
	b := newBox(t, []call{read, answer}, "-mode", "slow")
	b.sandbox.leave, b.runtime.issueLimit = true, slowRead
	if reading := b.read(t, context.Background()); reading.Outcome != tracker.Refused || reading.Failure.Kind != executors.Unknown {
		t.Fatalf("%+v", reading)
	}
	if len(strings.Fields(serverProcesses(b.server))) != 2 || len(b.left(t)) != 1 {
		t.Fatalf("nothing is left: %q %v", serverProcesses(b.server), b.left(t))
	}
	next := &Runtime{Sandbox: seatbelt.New(), Data: b.runtime.Data}
	if err := next.SweepIssues(context.Background()); err != nil {
		t.Fatal(err)
	}
	if left := serverProcesses(b.server); left != "" || len(b.left(t)) != 0 {
		t.Errorf("left %s %v", left, b.left(t))
	}
}

func TestARealServerThatFails(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		args []string
		want tracker.Outcome
	}{
		"exits": {[]string{"-mode", "exit"}, tracker.NoServer},
		// The CLI gives a server 30 seconds to answer.
		"hangs":            {[]string{"-mode", "hang"}, tracker.NoServer},
		"answers too long": {[]string{"-mode", "long", "-size", "120000"}, tracker.TooLong},
		// A picture beside the text makes the CLI cut the text instead.
		"answers too long with a picture": {[]string{"-mode", "image", "-size", "120000"}, tracker.TooLong},
		"answers an error":                {[]string{"-mode", "error"}, tracker.Malformed},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := newBox(t, []call{read, answer}, c.args...)
			if reading := b.read(t, context.Background()); reading.Outcome != c.want {
				t.Errorf("%+v", reading)
			}
			if left := serverProcesses(b.server); left != "" {
				t.Errorf("left %s", left)
			}
		})
	}
}

// Another tracker is another file alone: other names of tools and another shape of answer.
func TestARealServerOfAnotherShape(t *testing.T) {
	t.Parallel()
	script := []call{{"mcp__tracker__fetch_ticket", map[string]string{"id": "OPS-7"}}, {"StructuredOutput", map[string]any{
		"status": "found", "number": "OPS-7", "title": "Login is slow", "link": "", "text": "It takes a minute.",
		"comments": []any{map[string]any{"author": "a", "at": "", "text": "Since Monday.", "restricted": "unknown"}}, "changed_at": "", "attachments": 0,
	}}}
	b := newBox(t, script, "-tools", "fetch_ticket", "-issue", "OPS-7 Login is slow\n\nIt takes a minute.\n\n> a: Since Monday.")
	b.ask.Config.Tools, b.ask.Number = []string{"fetch_ticket"}, "OPS-7"
	reading := b.read(t, context.Background())
	if reading.Outcome != tracker.Found || reading.Issue.Title != "Login is slow" || len(reading.Issue.Comments) != 1 || len(reading.Issue.Reworded) != 0 {
		t.Errorf("%+v", reading)
	}
}
