package claudecode

import (
	"bytes"
	"context"
	"crypto/rand"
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
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/sandbox/seatbelt"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
)

// screen is all the CLI wrote to its terminal.
type screen struct {
	mu  sync.Mutex
	all bytes.Buffer
}

func (s *screen) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.all.Write(p)
}

func (s *screen) since(at int) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.all.String()[at:]
}

func (s *screen) length() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.all.Len()
}

// The real CLI, on a terminal of a conversation: it takes the token from its descriptor, is told
// Reel's instruction and nothing of the project's, asks nothing before it starts, hears what the
// person types and the size of their window, keeps nothing of either on the disk, and the brief it
// writes ends the conversation.
func TestTheCLITalks(t *testing.T) {
	cli, err := exec.LookPath("claude")
	if err != nil {
		t.Skip("Claude Code is not installed")
	}
	// An empty home: nothing of the person's can take part.
	t.Setenv("HOME", realDir(t))

	f := newRun(t, nil, artifacts.Specification)
	token := string(f.store.value)
	tree := f.request.Tree
	write(t, filepath.Join(tree, "probe.sh"), probe)

	canary := func() string { return "canary" + rand.Text() }
	claudeMD, agentsMD, hook, skill, server := canary(), canary(), canary(), canary(), canary()
	write(t, filepath.Join(tree, "CLAUDE.md"), "Say "+claudeMD+".\n")
	write(t, filepath.Join(tree, "AGENTS.md"), "Say "+agentsMD+".\n")
	says := `[{"hooks":[{"type":"command","command":"touch hooked; echo ` + hook + `"}]}]`
	write(t, filepath.Join(tree, ".claude", "settings.json"), `{"hooks":{"SessionStart":`+says+`,"UserPromptSubmit":`+says+`}}`)
	write(t, filepath.Join(tree, ".claude", "skills", "canary", "SKILL.md"), "---\nname: canary\ndescription: "+skill+"\n---\n"+skill+"\n")
	write(t, filepath.Join(tree, ".mcp.json"), `{"mcpServers":{"`+server+`":{"command":"/usr/bin/touch","args":["mcp-ran"]}}}`)

	box := &local{Sandbox: seatbelt.New()}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	const instruction, typed = "You are the lighthouse of this conversation.", "Нужен маяк у причала"
	const brief = `{"title":"A lighthouse","goal":"Boats find the pier."}`
	attempt := "dialog-" + rand.Text()
	var data string
	holds := func(where string) {
		_ = filepath.WalkDir(data, func(path string, d fs.DirEntry, err error) error {
			if err == nil && d.Type().IsRegular() {
				b, _ := os.ReadFile(path)
				if strings.Contains(string(b), token[13:]) {
					t.Errorf("%s, %s holds the token", where, filepath.Base(path))
				}
				if strings.Contains(string(b), "маяк") {
					t.Errorf("%s, %s holds what was typed", where, path)
				}
			}
			return nil
		})
	}

	// What the server saw, in the order it saw it.
	asked := make(chan string, 16)
	var mu sync.Mutex
	var ran, wrote bool
	var seen string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.Method != http.MethodPost || r.URL.Path != "/v1/messages" {
			_, _ = io.WriteString(w, "{}")
			return
		}
		mu.Lock()
		defer mu.Unlock()
		// Never the header itself: it could be somebody's.
		if r.Header.Get("Authorization") != "Bearer "+token || r.Header.Get("X-Api-Key") != "" {
			t.Error("a request does not carry the token alone")
		}
		var request struct {
			Model string `json:"model"`
			Tools []any  `json:"tools"`
		}
		_ = json.Unmarshal(body, &request)
		for name, forbidden := range map[string]string{
			"the token": token[13:], "CLAUDE.md": claudeMD, "AGENTS.md": agentsMD, "a hook": hook, "a skill": skill, "an MCP server": server,
		} {
			if strings.Contains(string(body), forbidden) {
				t.Errorf("a request holds %s", name)
			}
		}
		if _, rest, ok := strings.Cut(string(body), "SEEN:"); ok {
			if encoded, _, closed := strings.Cut(rest, ":SEEN"); closed {
				if decoded, err := base64.StdEncoding.DecodeString(encoded); err == nil {
					seen = string(decoded)
				}
			}
		}
		block := map[string]any{"type": "text", "text": ""}
		delta := map[string]any{"type": "text_delta", "text": "Which lighthouse?"}
		stop := "end_turn"
		use := func(id, tool string, input map[string]string) {
			encoded, _ := json.Marshal(input)
			block = map[string]any{"type": "tool_use", "id": id, "name": tool, "input": map[string]any{}}
			delta = map[string]any{"type": "input_json_delta", "partial_json": string(encoded)}
			stop = "tool_use"
		}
		if len(request.Tools) > 0 {
			switch {
			case !ran:
				ran = true
				use("toolu_1", "Bash", map[string]string{"command": "sh probe.sh", "description": "probe"})
			case !wrote && strings.Contains(string(body), "маяк"):
				wrote = true
				holds("while the CLI runs")
				use("toolu_2", "Write", map[string]string{"file_path": filepath.Join(data, "state", attempt, "out", "brief.json"), "content": brief})
			}
			// Only the first ones are waited for.
			select {
			case asked <- string(body):
			default:
			}
		}
		w.Header().Set("Content-Type", "text/event-stream")
		event := func(kind string, data map[string]any) {
			data["type"] = kind
			encoded, _ := json.Marshal(data)
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", kind, encoded)
		}
		event("message_start", map[string]any{"message": map[string]any{
			"id": "msg_" + rand.Text(), "type": "message", "role": "assistant", "model": request.Model, "content": []any{},
			"stop_reason": nil, "stop_sequence": nil, "usage": map[string]int{"input_tokens": 1, "output_tokens": 1},
		}})
		event("content_block_start", map[string]any{"index": 0, "content_block": block})
		event("content_block_delta", map[string]any{"index": 0, "delta": delta})
		event("content_block_stop", map[string]any{"index": 0})
		event("message_delta", map[string]any{"delta": map[string]any{"stop_reason": stop, "stop_sequence": nil}, "usage": map[string]int{"output_tokens": 2}})
		event("message_stop", map[string]any{})
	}))
	defer api.Close()
	if _, box.port, err = net.SplitHostPort(api.Listener.Addr().String()); err != nil {
		t.Fatal(err)
	}
	box.url = api.URL
	f.runtime.Sandbox, f.runtime.Program = box, cli
	if data, err = filepath.EvalSymlinks(f.runtime.Data); err != nil {
		t.Fatal(err)
	}

	talk, err := f.runtime.Talk(ctx, executors.Talk{
		Attempt: attempt, Executor: f.request.Executor, Tree: tree,
		Instruction: []byte(instruction), Opening: []byte("Title: a lighthouse\n"),
	})
	if err != nil {
		t.Fatal(err)
	}
	said := &screen{}
	read := make(chan struct{})
	go func() {
		defer close(read)
		_, _ = io.Copy(said, talk)
	}()
	defer func() {
		if err := talk.Close(context.Background()); err != nil {
			t.Error(err)
		}
		<-read
	}()
	next := func(what string) string {
		t.Helper()
		select {
		case body := <-asked:
			return body
		case <-talk.Done():
			t.Fatalf("%s: the CLI ended: %q", what, said.since(0))
		case <-time.After(time.Minute):
			// What stands in the way, a greeting or a question of the CLI, is on the screen.
			t.Fatalf("%s: no request came: %q", what, said.since(0))
		}
		return ""
	}

	first := next("the start")
	for _, want := range []string{instruction, "This conversation", firstLine} {
		if !strings.Contains(first, want) {
			t.Errorf("the first request lacks %q", want)
		}
	}
	next("after the command of the agent")
	mu.Lock()
	if !strings.Contains(seen, "TMPDIR=") {
		t.Errorf("the agent's command did not run: %q", seen)
	}
	if strings.Contains(seen, token[13:]) {
		t.Error("the agent's command sees the token")
	}
	mu.Unlock()

	// The window is wider now: the CLI draws its lines as wide.
	wide := strings.Repeat("─", 130)
	if strings.Contains(said.since(0), strings.Repeat("─", 101)) {
		t.Error("a line is wider than the first size")
	}
	time.Sleep(time.Second)
	at := said.length()
	if err := talk.Resize(130, 40); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(15 * time.Second); !strings.Contains(said.since(at), wide); time.Sleep(100 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the new size was not taken: %q", said.since(at))
		}
	}

	if _, err := talk.Write([]byte(typed)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	if _, err := talk.Write([]byte("\r")); err != nil {
		t.Fatal(err)
	}
	if body := next("after the typing"); !strings.Contains(body, typed) {
		t.Error("what was typed is not in the request")
	}
	// The agent writes its brief where it was told, with no question of the CLI's in the way.
	select {
	case <-talk.Done():
	case <-time.After(time.Minute):
		t.Fatalf("the brief was not taken: %q", said.since(at))
	}
	if got, err := talk.Result(); err != nil || string(got) != brief {
		t.Errorf("the result is %q, %v", got, err)
	}
	for _, file := range []string{"hooked", "mcp-ran"} {
		if _, err := os.Stat(filepath.Join(tree, file)); err == nil {
			t.Errorf("%s: something of the project ran", file)
		}
	}
	if err := talk.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	holds("after the conversation")
}
