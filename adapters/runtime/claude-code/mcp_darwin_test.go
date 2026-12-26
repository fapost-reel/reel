package claudecode

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/executors"
)

// The real CLI, as a conversation about a project runs it: it starts Reel's tool server with no
// question, calls a tool of it from inside the sandbox over the conversation's socket, and is offered
// no tool that writes files.
func TestTheCLIUsesReelsTools(t *testing.T) {
	t.Parallel()
	l := newLive(t)
	dir, err := os.MkdirTemp("/tmp", "reel")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		t.Fatal(err)
	}
	program := filepath.Join(dir, "reel")
	if out, err := exec.Command("go", "build", "-o", program, "github.com/fapost-reel/reel/cmd/reel").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	socket := filepath.Join(dir, "c.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"text": "the-answer-of-reel " + r.URL.Path, "error": false})
	})}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })

	attempt := "dialog-TOOLS"
	l.answers(l.reads(attempt, toolUse{"mcp__reel__projects", map[string]string{}}))
	talk := l.talk(executors.Talk{
		Attempt: attempt, Executor: l.run.request.Executor, Tree: l.run.request.Tree, Instruction: []byte("# A conversation\n"),
		ReadOnly: true, Reel: &executors.ReelTools{Socket: socket, Program: program},
	})
	first := talk.next("the start")
	for _, name := range []string{`"name":"Edit"`, `"name":"Write"`} {
		if strings.Contains(first.body, name) {
			t.Errorf("offered %s", name)
		}
	}
	talk.next("after the instruction")
	if body := talk.next("after the tool"); !strings.Contains(body.messages, "the-answer-of-reel /tool/projects") {
		t.Errorf("the tool was not answered: %.3000s", body.messages)
	}
}
