package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	claudecode "github.com/fapost-reel/reel/adapters/runtime/claude-code"
	"github.com/fapost-reel/reel/adapters/sandbox/seatbelt"
	"github.com/fapost-reel/reel/adapters/trees/apfs"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/secrets"
)

// scripted stands for the CLI of an agent. Each call leaves a process behind that has left its
// session and its parent, as a server started by a test would, and writes its id beside the code.
// Then the analysis answers, the implementation first asks a question and, once it is answered,
// works until it is stopped.
const scripted = `#!/bin/sh
prompt=$(cat)
stage=$(printf '%s\n' "$prompt" | sed -n 's/^Stage: //p' | head -1)
result=$(printf '%s\n' "$prompt" | sed -n 's/^Result file: //p')
questions=$(printf '%s\n' "$prompt" | sed -n 's/^Questions file: //p')
case "$prompt" in *"- answers: "*) stage="$stage-answered" ;; esac
printf '{"type":"system","subtype":"init","model":"scripted","claude_code_version":"test"}\n'
/usr/bin/perl -e 'use POSIX; exit if fork; POSIX::setsid(); exit if fork;
	open(F, ">", "$ARGV[0].tmp"); print F $$; close F; rename "$ARGV[0].tmp", "$ARGV[0].pid"; sleep 120' "$stage"
while [ ! -f "$stage.pid" ]; do sleep 0.05; done
case "$stage" in
analyze) printf 'Change the word.\n' > "$result" ;;
implement) printf '{"questions":[{"id":"q1","text":"Which word?","options":["after","later"],"recommended":"after","reason":"it is shorter"}]}' > "$questions" ;;
*) sleep 120 ;;
esac
printf '{"type":"result","is_error":false,"duration_ms":1}\n'
`

// saved is the store of secrets of a test: one token that has the shape of one and is none.
type saved struct{ token []byte }

func (s saved) SavedAt(context.Context, secrets.Name) (time.Time, error) {
	return time.Now().Add(-time.Hour), nil
}
func (s saved) Read(context.Context, secrets.Name) ([]byte, error) {
	return append([]byte{}, s.token...), nil
}

// gone says whether no process has the id. A pid of 0 or less would name a group.
func gone(pid int) bool { return pid > 1 && errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) }

// left is the id the stage wrote down, once it has.
func left(t *testing.T, repo repository, stage string) (pid int) {
	t.Helper()
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if b, err := os.ReadFile(filepath.Join(repo.path, stage+".pid")); err == nil {
			pid, err = strconv.Atoi(strings.TrimSpace(string(b)))
			if err != nil || pid <= 1 {
				t.Fatalf("%s wrote %q", stage, b)
			}
			return pid
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s left no process", stage)
		}
	}
}

// AC-09: after a stage, while the run waits and after a cancel no process of the run is left, one
// that detached itself included.
func TestNothingIsLeftRunning(t *testing.T) {
	t.Parallel()
	data := sandbox(t)
	repo := newRepository(t)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	program := filepath.Join(dir, "claude")
	if err := os.WriteFile(program, []byte(scripted), 0o755); err != nil {
		t.Fatal(err)
	}
	token := "sk-" + "ant-" + "oat01-" + (rand.Text() + rand.Text() + rand.Text() + rand.Text())[:95]
	box := seatbelt.New()
	machines(t, data, func(data string) *machine {
		data, err := filepath.EvalSymlinks(data)
		if err != nil {
			t.Error(err)
		}
		return &machine{
			runtimes: map[string]executors.Runtime{"claude-code": &claudecode.Runtime{
				Sandbox: box, Secrets: saved{[]byte(token)}, Data: data, Program: program,
			}},
			sandbox: box, trees: apfs.New(filepath.Join(data, "trees"), box),
			forge: &fakeForge{address: repo.bare}, poll: 20 * time.Millisecond,
		}
	})
	start(t, data, "--no-open")
	v := visit(t, data)
	at := addProject(t, v, repo, "change-word")

	runAt := v.post(at, at+"/runs", map[string]string{"task": "change-word"}).url
	var started []string
	// Whatever the test meets, nothing of it stays on the machine.
	t.Cleanup(func() {
		for _, attempt := range started {
			if err := box.Stop(context.Background(), attempt); err != nil {
				t.Error(err)
			}
		}
	})
	none := func(when string, run shownRun, pids ...int) {
		t.Helper()
		started = run.attempts()
		for _, attempt := range started {
			if alive, err := box.Alive(context.Background(), attempt); err != nil || alive {
				t.Errorf("%s: a process of the attempt %s is left: %v", when, attempt, err)
			}
		}
		for _, pid := range pids {
			if !gone(pid) {
				t.Errorf("%s: the process %d is left", when, pid)
			}
		}
	}

	page, run := v.until(runAt, "waiting", func(r shownRun) bool {
		started = r.attempts()
		return r.Status == "waiting" || r.Status == "failed"
	})
	if run.Need != "question" || len(run.attempts()) != 2 {
		t.Fatalf("the run is %s %s: %s", run.Status, run.Need, page.Props["journal"])
	}
	first, second := left(t, repo, "analyze"), left(t, repo, "implement")
	none("while the run waits", run, first, second)

	var waits struct {
		Node string
		Stop int64
	}
	if err := json.Unmarshal(page.Props["waiting"], &waits); err != nil {
		t.Fatal(err)
	}
	v.post(runAt, runAt+"/answer", map[string]any{"node": waits.Node, "stop": waits.Stop, "answers": []map[string]string{{"id": "q1", "choice": "after"}}})
	third := left(t, repo, "implement-answered")
	_, run = v.until(runAt, "at work again", func(r shownRun) bool { return len(r.attempts()) == 3 })
	started = run.attempts()
	// The control: what still works is seen as that.
	if alive, err := box.Alive(context.Background(), started[2]); err != nil || !alive || gone(third) {
		t.Fatalf("the process of the working stage is not seen: %v, %v", alive, err)
	}
	none("after the stages before", shownRun{}, first, second)
	started = run.attempts()

	// A stage a person stopped is gone while the run waits, and runs again beside nothing.
	v.post(runAt, runAt+"/stop", map[string]any{"attempt": started[2]})
	page, run = v.until(runAt, "stopped", func(r shownRun) bool { return r.Status == "waiting" })
	if run.Need != "stopped" {
		t.Fatalf("the run is %s %s: %s", run.Status, run.Need, page.Props["journal"])
	}
	none("after the stop", run, first, second, third)
	if err := os.Remove(filepath.Join(repo.path, "implement-answered.pid")); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(page.Props["waiting"], &waits); err != nil {
		t.Fatal(err)
	}
	v.post(runAt, runAt+"/repeat", map[string]any{"node": waits.Node, "stop": waits.Stop})
	fourth := left(t, repo, "implement-answered")
	_, run = v.until(runAt, "at work once more", func(r shownRun) bool { return len(r.attempts()) == 4 })
	started = run.attempts()

	v.post(runAt, runAt+"/cancel", map[string]any{})
	_, run = v.until(runAt, "cancelled", func(r shownRun) bool { return r.Status == "cancelled" })
	none("after the cancel", run, first, second, third, fourth)
}
