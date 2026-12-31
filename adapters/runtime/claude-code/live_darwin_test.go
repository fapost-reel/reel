package claudecode

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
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

// asked is one request of the agent's own loop, as the API of a test saw it.
type asked struct {
	body, system, messages string
}

// toolUse is a tool the model of a test asks for; the zero value is a plain answer.
type toolUse struct {
	tool  string
	input map[string]string
}

// live is the real CLI in the real sandbox, against an API that is a server of the test. No request
// leaves this Mac and the person's home takes no part.
type live struct {
	*testing.T
	run         *fixtureRun
	data, token string
	ctx         context.Context
	requests    chan asked

	mu sync.Mutex
	// model answers a request of the agent; seen is what the last probe printed.
	model func(asked) toolUse
	seen  string
	// aside is what the model writes before a tool it asks for, "" for nothing.
	aside string
}

func newLive(t *testing.T) *live {
	t.Helper()
	cli, err := exec.LookPath("claude")
	if err != nil {
		t.Skip("Claude Code is not installed")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	t.Cleanup(cancel)
	f := newRun(t, nil, artifacts.Specification)
	// An empty home: nothing of the person's can take part.
	f.runtime.home = realDir(t)
	l := &live{T: t, run: f, token: string(f.store.value), ctx: ctx, requests: make(chan asked, 64)}
	api := httptest.NewServer(http.HandlerFunc(l.serve))
	t.Cleanup(api.Close)
	box := &local{Sandbox: seatbelt.New(), url: api.URL}
	if _, box.port, err = net.SplitHostPort(api.Listener.Addr().String()); err != nil {
		t.Fatal(err)
	}
	f.runtime.Sandbox, f.runtime.Program = box, cli
	if l.data, err = filepath.EvalSymlinks(f.runtime.Data); err != nil {
		t.Fatal(err)
	}
	return l
}

func (l *live) answers(model func(asked) toolUse) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.model, l.seen = model, ""
	for len(l.requests) > 0 {
		<-l.requests
	}
}

// probed is what the last probe of the agent printed.
func (l *live) probed() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.seen
}

func (l *live) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	if r.Method != http.MethodPost || r.URL.Path != "/v1/messages" {
		_, _ = io.WriteString(w, "{}")
		return
	}
	// Never the header itself: it could be somebody's.
	if r.Header.Get("Authorization") != "Bearer "+l.token || r.Header.Get("X-Api-Key") != "" {
		l.Error("a request does not carry the token alone")
	}
	if strings.Contains(string(body), l.token[13:]) {
		l.Error("a request holds the token")
	}
	var request struct {
		Model    string          `json:"model"`
		Tools    []any           `json:"tools"`
		System   json.RawMessage `json:"system"`
		Messages json.RawMessage `json:"messages"`
	}
	_ = json.Unmarshal(body, &request)
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, rest, ok := strings.Cut(string(body), "SEEN:"); ok {
		if encoded, _, closed := strings.Cut(rest, ":SEEN"); closed {
			if decoded, err := base64.StdEncoding.DecodeString(encoded); err == nil {
				l.seen = string(decoded)
			}
		}
	}
	var next toolUse
	if len(request.Tools) > 0 {
		one := asked{string(body), string(request.System), string(request.Messages)}
		if l.model != nil {
			next = l.model(one)
		}
		select {
		case l.requests <- one:
		default:
		}
	}
	block := map[string]any{"type": "text", "text": ""}
	delta := map[string]any{"type": "text_delta", "text": "Which lighthouse?"}
	stop := "end_turn"
	if next.tool != "" {
		encoded, _ := json.Marshal(next.input)
		block = map[string]any{"type": "tool_use", "id": "toolu_" + rand.Text(), "name": next.tool, "input": map[string]any{}}
		delta = map[string]any{"type": "input_json_delta", "partial_json": string(encoded)}
		stop = "tool_use"
	}
	w.Header().Set("Content-Type", "text/event-stream")
	event := func(kind string, data map[string]any) {
		data["type"] = kind
		encoded, _ := json.Marshal(data)
		_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", kind, encoded)
	}
	event("message_start", map[string]any{"message": map[string]any{
		"id": "msg_" + rand.Text(), "type": "message", "role": "assistant", "model": request.Model, "content": []any{},
		"stop_reason": nil, "stop_sequence": nil, "usage": map[string]int{"input_tokens": 1000, "output_tokens": 1},
	}})
	at := 0
	if next.tool != "" && l.aside != "" {
		event("content_block_start", map[string]any{"index": 0, "content_block": map[string]any{"type": "text", "text": ""}})
		event("content_block_delta", map[string]any{"index": 0, "delta": map[string]any{"type": "text_delta", "text": l.aside}})
		event("content_block_stop", map[string]any{"index": 0})
		at = 1
	}
	event("content_block_start", map[string]any{"index": at, "content_block": block})
	event("content_block_delta", map[string]any{"index": at, "delta": delta})
	event("content_block_stop", map[string]any{"index": at})
	event("message_delta", map[string]any{"delta": map[string]any{"stop_reason": stop, "stop_sequence": nil}, "usage": map[string]int{"output_tokens": 500}})
	event("message_stop", map[string]any{})
}

// terminal is a conversation with its terminal read as the page reads it.
type terminal struct {
	executors.Conversation
	of   *live
	said *screen
}

// talking starts a conversation and closes it when the test ends.
func (l *live) talk(t executors.Talk) *terminal {
	l.Helper()
	c, err := l.run.runtime.Talk(l.ctx, t)
	if err != nil {
		l.Fatal(err)
	}
	r := &terminal{Conversation: c, of: l, said: &screen{}}
	read := make(chan struct{})
	go func() {
		defer close(read)
		_, _ = io.Copy(r.said, c)
	}()
	l.Cleanup(func() {
		if err := c.Close(context.Background()); err != nil {
			l.Error(err)
		}
		<-read
	})
	return r
}

// next waits for a request of the agent.
func (r *terminal) next(what string) asked {
	r.of.Helper()
	select {
	case one := <-r.of.requests:
		return one
	case <-r.Done():
		r.of.Fatalf("%s: the CLI ended: %q", what, r.said.since(0))
	case <-time.After(patience):
		// What stands in the way, a greeting or a question of the CLI, is on the screen.
		r.of.Fatalf("%s: no request came: %q", what, r.said.since(0))
	}
	return asked{}
}

// say types a line as the person would.
func (r *terminal) say(line string) {
	r.of.Helper()
	time.Sleep(time.Second)
	if _, err := r.Write([]byte(line)); err != nil {
		r.of.Fatal(err)
	}
	time.Sleep(time.Second)
	if _, err := r.Write([]byte("\r")); err != nil {
		r.of.Fatal(err)
	}
}

// close ends the conversation once the CLI had time to note what it spent.
func (r *terminal) close() {
	r.of.Helper()
	time.Sleep(2 * time.Second)
	if err := r.Close(context.Background()); err != nil {
		r.of.Fatal(err)
	}
}

// instructionOf is where the instruction of a conversation lies.
func (l *live) instructionOf(attempt string) string {
	return filepath.Join(l.data, "state", attempt, "instruction.md")
}

// reads has the model read the instruction first, then make the calls given, one a request.
func (l *live) reads(attempt string, then ...toolUse) func(asked) toolUse {
	calls := append([]toolUse{{"Read", map[string]string{"file_path": l.instructionOf(attempt)}}}, then...)
	return func(asked) toolUse {
		if len(calls) == 0 {
			return toolUse{}
		}
		next := calls[0]
		calls = calls[1:]
		return next
	}
}

func bash(command string) toolUse {
	return toolUse{"Bash", map[string]string{"command": command, "description": "probe"}}
}
