package claudecode

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	_ "unsafe" // for go:linkname

	"github.com/fapost-reel/reel/adapters/sandbox/seatbelt"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/workspace"
)

// The adapter's own profile, to which this test adds one local port: a node reaches no server of a
// test otherwise, and nothing that widens the network belongs in the adapter.
//
//go:linkname seatbeltProfile github.com/fapost-reel/reel/adapters/sandbox/seatbelt.profile
func seatbeltProfile(workspace.Limits) (string, []string, error)

// local is the real sandbox, but for the start of the CLI: it runs under the same profile, and
// reaches a server on this machine instead of its proxy.
type local struct {
	*seatbelt.Sandbox
	url, port string

	mu  sync.Mutex
	pid int
}

func (s *local) Start(_ context.Context, l workspace.Limits, c workspace.Command) (workspace.Process, error) {
	text, params, err := seatbeltProfile(l)
	if err != nil {
		return nil, err
	}
	text += `(allow network-outbound (remote ip "localhost:` + s.port + `"))` + "\n"
	cmd := exec.Command("/usr/bin/sandbox-exec", append(append(params, "-p", text, c.Path), c.Args...)...)
	cmd.Dir, cmd.Stdin, cmd.Stdout, cmd.Stderr, cmd.ExtraFiles = l.Tree, c.Stdin, c.Stdout, c.Stderr, c.Extra
	cmd.Env = append(append([]string{}, c.Env...), "ANTHROPIC_BASE_URL="+s.url, "CLAUDE_CODE_MAX_RETRIES=0")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: c.Terminal}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.pid = cmd.Process.Pid
	s.mu.Unlock()
	p := &started{cmd: cmd, done: make(chan struct{})}
	go func() { _ = cmd.Wait(); close(p.done) }()
	return p, nil
}

type started struct {
	cmd  *exec.Cmd
	done chan struct{}
}

func (p *started) Interrupt() error { return p.cmd.Process.Signal(os.Interrupt) }
func (p *started) Wait() error      { <-p.done; return nil }
func (p *started) Code() int        { <-p.done; return p.cmd.ProcessState.ExitCode() }

// walk reads the arguments and environment of every process of this machine, as a neighbour node
// can, and looks for two tokens by their hashes, so that it never holds them itself.
const walk = `#include <CommonCrypto/CommonDigest.h>
#include <libproc.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/sysctl.h>

int main(int argc, char **argv) {
	static char want[2][65], buf[1 << 20]; // more than KERN_ARGMAX is refused
	static pid_t pids[20000];
	FILE *f = fopen(argv[1], "r");
	if (!f || fscanf(f, "%64s %64s", want[0], want[1]) != 2) return 1;
	const char *start = "sk-" "ant-" "oat01-";
	size_t length = strlen(start) + 95;
	int cli = atoi(argv[2]), saw = 0, readable = 0, found[2] = {0, 0};
	int n = proc_listallpids(pids, sizeof pids);
	for (int i = 0; i < n; i++) {
		int mib[3] = {CTL_KERN, KERN_PROCARGS2, pids[i]};
		size_t size = sizeof buf;
		if (sysctl(mib, 3, buf, &size, NULL, 0) != 0) continue;
		readable++;
		for (size_t at = 0; at + strlen(start) <= size; at++) {
			if (pids[i] == cli && at + 39 <= size && !memcmp(buf + at, "CLAUDE_CODE_OAUTH_TOKEN_FILE_DESCRIPTOR", 39)) saw = 1;
			if (at + length > size || memcmp(buf + at, start, strlen(start))) continue;
			unsigned char sum[CC_SHA256_DIGEST_LENGTH];
			char hex[65];
			CC_SHA256(buf + at, (CC_LONG)length, sum);
			for (int k = 0; k < CC_SHA256_DIGEST_LENGTH; k++) snprintf(hex + 2 * k, 3, "%02x", sum[k]);
			for (int t = 0; t < 2; t++) if (!strcmp(hex, want[t])) found[t]++;
		}
	}
	printf("readable=%d cli=%d token=%d control=%d", readable, saw, found[0], found[1]);
	return 0;
}
`

// sleeps is a program of the test's own: what macOS ships keeps its environment to itself.
const sleeps = "#include <unistd.h>\nint main(void) { sleep(120); return 0; }\n"

func compile(t *testing.T, source, to string) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "main.c")
	write(t, file, source)
	if out, err := exec.Command("/usr/bin/xcrun", "clang", "-o", to, file).CombinedOutput(); err != nil {
		t.Skipf("no C compiler: %v %s", err, out)
	}
}

// probe is what the agent runs: everything it can see of the token, in a form nothing on the way
// can rewrite.
const probe = `printf 'SEEN:'
{ /usr/bin/env; /usr/bin/perl -e 'use Fcntl; for (3..9) { open(my $f, "<&=", $_) or next; fcntl($f, F_SETFL, O_NONBLOCK); sysread($f, my $b, 4096) and print "fd $_: $b\n" }'; } 2>&1 | /usr/bin/base64 | tr -d '\n'
printf ':SEEN\n'
`

// The real CLI takes the token from its descriptor and sends it to its API, which is a server of
// this test. The agent's command, and a node beside it, get nothing of it.
func TestTheCLITakesTheToken(t *testing.T) {
	cli, err := exec.LookPath("claude")
	if err != nil {
		t.Skip("Claude Code is not installed")
	}
	t.Parallel()
	f := newRun(t, nil, artifacts.Specification)
	// The CLI and the adapter get an empty home: nothing of the person's can take part.
	f.runtime.home = realDir(t)
	token, control := string(f.store.value), fakeToken()
	write(t, filepath.Join(f.request.Tree, "probe.sh"), probe)

	neighbour := workspace.Limits{Attempt: "neighbour-" + rand.Text(), Tree: realDir(t), State: realDir(t)}
	hashes := filepath.Join(neighbour.Tree, "hashes")
	write(t, hashes, fmt.Sprintf("%x %x\n", sha256.Sum256([]byte(token)), sha256.Sum256([]byte(control))))
	scanner := filepath.Join(neighbour.Tree, "walk")
	compile(t, walk, scanner)
	sleeper := filepath.Join(realDir(t), "sleeper")
	compile(t, sleeps, sleeper)
	exported := exec.Command(sleeper)
	exported.Env = []string{"CONTROL=" + control}
	if err := exported.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = exported.Process.Kill()
		_ = exported.Wait()
	})

	box := &local{Sandbox: seatbelt.New()}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	holds := func(where string) {
		t.Helper()
		for _, dir := range []string{f.runtime.Data, f.request.Tree} {
			_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
				if err == nil && d.Type().IsRegular() {
					if data, _ := os.ReadFile(path); strings.Contains(string(data), token[13:]) {
						t.Errorf("%s, %s holds the token", where, filepath.Base(path))
					}
				}
				return nil
			})
		}
	}

	var mu sync.Mutex
	var requests int
	var seen, found string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.Method != http.MethodPost || r.URL.Path != "/v1/messages" {
			_, _ = io.WriteString(w, "{}")
			return
		}
		mu.Lock()
		defer mu.Unlock()
		requests++
		// Never the header itself: it could be somebody's.
		if r.Header.Get("Authorization") != "Bearer "+token || r.Header.Get("X-Api-Key") != "" {
			t.Errorf("request %d does not carry the token alone", requests)
		}
		if strings.Contains(string(body), token[13:]) {
			t.Errorf("request %d holds the token in its body", requests)
		}
		var asked struct {
			Model string `json:"model"`
			Tools []any  `json:"tools"`
		}
		_ = json.Unmarshal(body, &asked)
		_, rest, ran := strings.Cut(string(body), "SEEN:")
		if encoded, _, closed := strings.Cut(rest, ":SEEN"); ran && closed && seen == "" {
			decoded, err := base64.StdEncoding.DecodeString(encoded)
			if err == nil {
				seen = string(decoded)
				// The CLI is alive and waits: this is when a neighbour looks.
				box.mu.Lock()
				pid := box.pid
				box.mu.Unlock()
				out, err := box.Run(ctx, neighbour, workspace.Command{Path: scanner, Args: []string{hashes, strconv.Itoa(pid)}})
				if found = string(out); err != nil {
					t.Errorf("the walk of the neighbour: %v", err)
				}
				holds("while the CLI runs")
			}
		}
		block := map[string]any{"type": "text", "text": ""}
		delta := map[string]any{"type": "text_delta", "text": "done"}
		stop := "end_turn"
		if len(asked.Tools) > 0 && !ran {
			input, _ := json.Marshal(map[string]string{"command": "sh probe.sh", "description": "probe"})
			block = map[string]any{"type": "tool_use", "id": "toolu_1", "name": "Bash", "input": map[string]any{}}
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
			"id": "msg_1", "type": "message", "role": "assistant", "model": asked.Model, "content": []any{},
			"stop_reason": nil, "stop_sequence": nil, "usage": map[string]int{"input_tokens": 1, "output_tokens": 1},
		}})
		event("content_block_start", map[string]any{"index": 0, "content_block": block})
		event("content_block_delta", map[string]any{"index": 0, "delta": delta})
		event("content_block_stop", map[string]any{"index": 0})
		event("message_delta", map[string]any{"delta": map[string]any{"stop_reason": stop, "stop_sequence": nil}, "usage": map[string]int{"output_tokens": 2}})
		event("message_stop", map[string]any{})
	}))
	defer server.Close()
	_, box.port, err = net.SplitHostPort(server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	box.url = server.URL
	f.runtime.Sandbox, f.runtime.Program, f.runtime.Timeout = box, cli, 90*time.Second
	f.request.Attempt = rand.Text()

	execution, err := f.runtime.Start(ctx, f.request)
	if err != nil {
		t.Fatal(err)
	}
	var events []executors.Event
	for event := range execution.Observe() {
		events = append(events, event)
	}
	res, err := execution.Result(ctx)
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	// The turn ended well and wrote no result file, which nobody asked of the server's script.
	if res.Failure.Kind != executors.MissingArtifact || requests < 2 {
		t.Errorf("%s %q %q after %d requests", res.Status, res.Failure.Kind, res.Failure.Message, requests)
	}
	if !strings.Contains(seen, "TMPDIR=") {
		t.Fatalf("the agent's command did not run: %q", seen)
	}
	if strings.Contains(seen, token[13:]) {
		t.Error("the agent's command sees the token")
	}
	var readable, sawCLI, tokens, controls int
	if _, err := fmt.Sscanf(found, "readable=%d cli=%d token=%d control=%d", &readable, &sawCLI, &tokens, &controls); err != nil {
		t.Fatalf("the walk said %q", found)
	}
	if controls == 0 || sawCLI != 1 {
		t.Errorf("control: the walk saw neither an exported token (%d) nor the CLI's environment (%d): %s", controls, sawCLI, found)
	}
	if tokens != 0 {
		t.Errorf("a neighbour found the token in %d places", tokens)
	}
	for _, e := range events {
		if strings.Contains(e.Message, token[13:]) {
			t.Errorf("the %s event holds the token", e.Type)
		}
	}
	holds("after the attempt")
}
