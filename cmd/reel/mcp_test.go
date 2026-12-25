package main

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// With no daemon the server answers the handshake and lists its tools, and every call says that
// Reel is not running and how to start it.
func TestTheToolsSayThatReelIsNotRunning(t *testing.T) {
	old := stdin
	t.Cleanup(func() { stdin = old })
	stdin = io.Reader(strings.NewReader(strings.Join([]string{
		`{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-06-18","clientInfo":{"name":"codex-mcp-client"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"queue","arguments":{}}}`,
	}, "\n") + "\n"))
	code, stdout, stderr := reel("mcp", "--data", filepath.Join(shortDir(t), "data"))
	if code != 0 || stderr != "" {
		t.Fatalf("%d %q", code, stderr)
	}
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	if len(lines) != 3 {
		t.Fatalf("%q", stdout)
	}
	var called struct {
		Result struct {
			Content []struct{ Text string }
			IsError bool `json:"isError"`
		}
	}
	if err := json.Unmarshal([]byte(lines[2]), &called); err != nil {
		t.Fatal(err)
	}
	if !called.Result.IsError || len(called.Result.Content) != 1 || !strings.Contains(called.Result.Content[0].Text, "Reel is not running. Start it with `reel serve`") {
		t.Errorf("%s", lines[2])
	}
	if !strings.Contains(lines[1], `"file_tasks"`) || !strings.Contains(lines[0], `"instructions"`) {
		t.Errorf("%s\n%s", lines[0], lines[1])
	}
	// It is a command of an agent's client, and the help says so.
	if _, help, _ := reel("help"); !strings.Contains(help, "reel mcp") || !strings.Contains(help, "not by hand") {
		t.Errorf("%s", help)
	}
}

// A build that may not begin yet answers its tools socket as its page does, and the agent is told to
// ask again, not that the versions differ.
func TestTheToolsSayThatReelIsStarting(t *testing.T) {
	data := filepath.Join(shortDir(t), "data")
	if err := os.MkdirAll(data, 0o700); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("unix", filepath.Join(data, "tools.sock"))
	if err != nil {
		t.Fatal(err)
	}
	served := &http.Server{Handler: starting(http.NotFoundHandler(), make(chan struct{}))}
	go func() { _ = served.Serve(l) }()
	t.Cleanup(func() { _ = served.Close() })

	old := stdin
	t.Cleanup(func() { stdin = old })
	stdin = io.Reader(strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"queue","arguments":{}}}` + "\n"))
	code, stdout, stderr := reel("mcp", "--data", data)
	if code != 0 || stderr != "" || !strings.Contains(stdout, "Reel is starting") {
		t.Errorf("%d %q %s", code, stderr, stdout)
	}
}
