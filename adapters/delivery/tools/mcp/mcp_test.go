package mcp_test

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/tools/mcp"
)

type answer struct {
	ID     any `json:"id"`
	Result struct {
		ProtocolVersion string         `json:"protocolVersion"`
		Instructions    string         `json:"instructions"`
		Capabilities    map[string]any `json:"capabilities"`
		ServerInfo      struct{ Name string }
		Tools           []struct {
			Name        string          `json:"name"`
			InputSchema json.RawMessage `json:"inputSchema"`
		} `json:"tools"`
		Content []struct{ Type, Text string } `json:"content"`
		IsError bool                          `json:"isError"`
	} `json:"result"`
	Error *struct{ Code int } `json:"error"`
}

type call struct{ client, name, args string }

// serve gives the server the lines and returns what it answered and which tools it was asked for.
func serve(t *testing.T, input string) (out []answer, called []call) {
	t.Helper()
	s := &mcp.Server{Name: "reel", Version: "1", Instructions: "Use the tools.",
		Tools: []mcp.Tool{{Name: "queue", Description: "the queue", InputSchema: json.RawMessage(`{"type":"object"}`)}},
		Call: func(_ context.Context, client, name string, args json.RawMessage) (string, bool) {
			called = append(called, call{client, name, string(args)})
			return "empty", false
		}}
	read, write := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := s.Serve(context.Background(), strings.NewReader(input), write)
		write.Close()
		done <- err
	}()
	lines := bufio.NewScanner(read)
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		var a answer
		if err := json.Unmarshal(lines.Bytes(), &a); err != nil {
			t.Fatalf("%q: %v", lines.Text(), err)
		}
		out = append(out, a)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	return out, called
}

// The recorded handshake of each client gets through to a call, the probe of Claude Code first.
func TestTheRecordedClientsGetThrough(t *testing.T) {
	for file, want := range map[string]struct {
		client, version string
		answers         int
	}{
		"claude-code.jsonl": {"claude-code", "2025-11-25", 4},
		"codex.jsonl":       {"codex-mcp-client", "2025-06-18", 3},
	} {
		recorded, err := os.ReadFile("testdata/" + file)
		if err != nil {
			t.Fatal(err)
		}
		// The first line is where the client started the server.
		_, lines, _ := strings.Cut(string(recorded), "\n")
		out, called := serve(t, lines)
		if len(out) != want.answers {
			t.Fatalf("%s: %d answers %+v", file, len(out), out)
		}
		if file == "claude-code.jsonl" {
			if out[0].Error == nil || out[0].Error.Code != -32601 || out[0].ID != "server-discover-probe-1" {
				t.Errorf("%s: the probe: %+v", file, out[0])
			}
			out = out[1:]
		}
		init, list, called0 := out[0].Result, out[1].Result, out[2].Result
		if init.ProtocolVersion != want.version || init.Instructions != "Use the tools." || init.ServerInfo.Name != "reel" || init.Capabilities["tools"] == nil {
			t.Errorf("%s: initialize %+v", file, init)
		}
		if len(list.Tools) != 1 || list.Tools[0].Name != "queue" || string(list.Tools[0].InputSchema) != `{"type":"object"}` {
			t.Errorf("%s: list %+v", file, list.Tools)
		}
		if len(called0.Content) != 1 || called0.Content[0].Text != "empty" || called0.IsError || len(called) != 1 || called[0] != (call{want.client, "queue", "{}"}) {
			t.Errorf("%s: call %+v %+v", file, called0, called)
		}
	}
}

func TestWhatTheServerDoesNotKnow(t *testing.T) {
	big := strings.Repeat("x", 200<<10)
	out, called := serve(t, strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2099-01-01","clientInfo":{"name":"other"}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":3,"method":"resources/list"}`,
		`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"merge"}}`,
		`not json`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"queue","arguments":{"goal":"` + big + `"}}}`,
	}, "\n")+"\n")
	if len(out) != 6 {
		t.Fatalf("%d answers %+v", len(out), out)
	}
	if out[0].Result.ProtocolVersion != "2025-11-25" || out[1].Error != nil || out[2].Error.Code != -32601 ||
		out[3].Error.Code != -32602 || out[4].Error.Code != -32700 || out[5].Error != nil {
		t.Errorf("%+v", out)
	}
	if len(called) != 1 || len(called[0].args) < len(big) {
		t.Errorf("a long line: %d calls", len(called))
	}
}
