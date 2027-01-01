package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/adapters/delivery/tools"
	"github.com/fapost-reel/reel/adapters/project/git"
	"github.com/fapost-reel/reel/adapters/sandbox/seatbelt"
	"github.com/fapost-reel/reel/adapters/store/files"
	"github.com/fapost-reel/reel/adapters/store/sqlite"
	jig "github.com/fapost-reel/reel/adapters/tasks/jig"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process/processtest"
	"github.com/fapost-reel/reel/domain/workspace"
)

// The tool server inside the sandbox of a conversation reaches the tools over the conversation's
// socket, with nothing of the data folder but its own program.
func TestTheToolServerRunsInsideTheSandbox(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	data := filepath.Join(shortDir(t), "data")
	must(t, os.MkdirAll(data, 0o700))
	data, err := filepath.EvalSymlinks(data)
	must(t, err)
	store, err := sqlite.Open(ctx, data)
	must(t, err)
	t.Cleanup(func() { _ = store.Close() })
	engine := &nodes.Engine{Version: "reel-test", Store: store, Content: files.New(data),
		Tasks: jig.Tasks{Now: time.Now}, Source: processtest.New(), Now: time.Now}
	repo := newRepository(t)
	project, err := engine.AddProject(ctx, repo.path)
	must(t, err)
	handler := &tools.Handler{Acts: acts.New(engine, nil, ""), CommonDir: git.CommonDir}
	path, shut, err := newSockets(data, handler).Open(project, "dialog-inside")
	must(t, err)
	t.Cleanup(func() { _ = shut() })

	bin, err := filepath.EvalSymlinks(t.TempDir())
	must(t, err)
	program := filepath.Join(bin, "reel")
	if out, err := exec.Command("go", "build", "-o", program, ".").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if err := engine.SetTrust(ctx, project.ID, "", true); err != nil {
		t.Fatal(err)
	}
	// The build takes its time from a busy Mac; the runs in the sandbox get a budget of their own.
	ctx, cancel = context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	tree, err := filepath.EvalSymlinks(t.TempDir())
	must(t, err)
	state, err := filepath.EvalSymlinks(t.TempDir())
	must(t, err)
	input := filepath.Join(state, "in.jsonl")
	must(t, os.WriteFile(input, []byte(`{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-06-18","clientInfo":{"name":"claude-code"}}}
{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"projects","arguments":{}}}
`), 0o600))
	run := func(args ...string) string {
		t.Helper()
		in, err := os.Open(input)
		must(t, err)
		defer in.Close()
		out, err := seatbelt.New().Run(ctx, workspace.Limits{Attempt: "dialog-inside", Tree: tree, State: state, Read: []string{program}, Sockets: []string{path}},
			workspace.Command{Path: program, Args: args, Env: []string{"HOME=" + state, "TMPDIR=" + state}, Stdin: in})
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return string(out)
	}
	if out := run("mcp", "--socket", path); !strings.Contains(out, project.ID) || strings.Contains(out, `"isError":true`) {
		t.Errorf("the tool answered %s", out)
	}
	// The daemon's own socket is not to be had from there.
	if out := run("mcp", "--data", data); !strings.Contains(out, `"isError":true`) {
		t.Errorf("the data folder gave %s", out)
	}
}
