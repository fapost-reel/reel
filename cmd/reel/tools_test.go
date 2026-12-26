package main

import (
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/executors"
)

// ask runs one `reel mcp` session in the working folder, with the given calls of tools, and gives
// what each answered.
func ask(t *testing.T, data string, calls ...[2]string) (out []string) {
	t.Helper()
	return session(t, []string{"--data", data}, calls...)
}

// session is one `reel mcp` with the given flags.
func session(t *testing.T, flags []string, calls ...[2]string) (out []string) {
	t.Helper()
	old := stdin
	t.Cleanup(func() { stdin = old })
	lines := []string{`{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-06-18","clientInfo":{"name":"codex-mcp-client"}}}`}
	for i, c := range calls {
		lines = append(lines, `{"jsonrpc":"2.0","id":`+string(rune('1'+i))+`,"method":"tools/call","params":{"name":"`+c[0]+`","arguments":`+c[1]+`}}`)
	}
	stdin = io.Reader(strings.NewReader(strings.Join(lines, "\n") + "\n"))
	code, stdout, stderr := reel(append([]string{"mcp"}, flags...)...)
	if code != 0 {
		t.Fatalf("%d %q", code, stderr)
	}
	for _, line := range strings.Split(strings.TrimSpace(stdout), "\n")[1:] {
		var answer struct {
			Result struct {
				Content []struct{ Text string }
				IsError bool `json:"isError"`
			}
		}
		if err := json.Unmarshal([]byte(line), &answer); err != nil || len(answer.Result.Content) != 1 || answer.Result.IsError {
			t.Fatalf("%v %s", err, line)
		}
		out = append(out, answer.Result.Content[0].Text)
	}
	return out
}

// The daemon as it is wired: a session in the project's folder files tasks and starts the advised
// one, and is told where its page is.
func TestASessionLeadsAProjectThroughTheDaemon(t *testing.T) {
	data := sandbox(t)
	repo := newRepository(t)
	agent := newAgent(t, repo)
	machines(t, data, func(string) *machine {
		return &machine{
			runtimes: map[string]executors.Runtime{"claude-code": agent}, sandbox: openSandbox{}, trees: plainTrees{t},
			forge: &fakeForge{address: repo.bare}, poll: 20 * time.Millisecond, queuePoll: 20 * time.Millisecond,
		}
	})
	start(t, data, "--no-open")
	v := visit(t, data)
	v.post("/", "/projects", map[string]string{"path": repo.path})
	t.Chdir(repo.path)

	said := ask(t, data,
		[2]string{"file_tasks", `{"tasks":[{"id":"first","title":"Change the word","goal":"The word is another.","priority":1},{"id":"then","title":"Change it back","goal":"It was better.","after":[{"task":"first","reason":"it changes the same word"}]}]}`},
		[2]string{"queue", `{}`},
		[2]string{"specs", `{}`},
		[2]string{"start_task", `{"task":"next"}`},
		[2]string{"runs", `{}`})
	if !strings.Contains(said[1], `"next":"first"`) || !strings.Contains(said[1], "it changes the same word") || !strings.Contains(said[2], `"specs"`) {
		t.Errorf("%s\n%s", said[1], said[2])
	}
	var started struct{ Task, Run, Page string }
	if err := json.Unmarshal([]byte(said[3]), &started); err != nil || started.Task != "first" || started.Run == "" || !strings.HasPrefix(started.Page, "http://reel.localhost:") {
		t.Fatalf("%v %s", err, said[3])
	}
	if !strings.Contains(said[4], started.Run) || !strings.Contains(said[4], `"stage":"`) {
		t.Errorf("%s", said[4])
	}
	if seen := ask(t, data, [2]string{"run", `{"run":"` + started.Run + `"}`}); !strings.Contains(seen[0], `"stages"`) {
		t.Errorf("%s", seen[0])
	}
}
