package main

import (
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/fapost-reel/reel/domain/executors"
)

// chatty is an agent that can also be talked with: what each conversation is given comes out of
// talks.
type chatty struct {
	executors.Runtime
	talks chan executors.Talk
}

func (c chatty) Talk(_ context.Context, t executors.Talk) (executors.Conversation, error) {
	c.talks <- t
	output, agent := io.Pipe()
	return &quiet{output: output, agent: agent, done: make(chan struct{})}, nil
}
func (chatty) Left(context.Context) ([]string, error)                        { return nil, nil }
func (chatty) Discard(context.Context, string) error                         { return nil }
func (chatty) Remember(context.Context, string) ([]byte, error)              { return nil, nil }
func (chatty) Unfinished(context.Context, executors.Request) ([]byte, error) { return nil, nil }

// quiet is a conversation that says nothing and ends when it is closed.
type quiet struct {
	output *io.PipeReader
	agent  *io.PipeWriter
	done   chan struct{}
}

func (q *quiet) Read(p []byte) (int, error)   { return q.output.Read(p) }
func (q *quiet) Write(p []byte) (int, error)  { return len(p), nil }
func (q *quiet) Resize(int, int) error        { return nil }
func (q *quiet) Notices() <-chan string       { return nil }
func (q *quiet) Done() <-chan struct{}        { return q.done }
func (q *quiet) Result() ([]byte, error)      { return nil, nil }
func (q *quiet) Cost() (float64, bool)        { return 0, false }
func (q *quiet) Spent() (float64, bool)       { return 0, false }
func (q *quiet) Waits() bool                  { return false }
func (q *quiet) Topic() string                { return "" }
func (q *quiet) Memory() ([]byte, error)      { return nil, nil }
func (q *quiet) Paste([]byte) (string, error) { return "", nil }
func (q *quiet) Close(context.Context) error  { return q.agent.Close() }

// AC-01: in a conversation inside Reel tasks are filed, the queue is reordered and a run started,
// through a socket of the conversation's own that is gone with it.
func TestAConversationLeadsAProjectThroughItsSocket(t *testing.T) {
	data := sandbox(t)
	repo := newRepository(t)
	agent := chatty{newAgent(t, repo), make(chan executors.Talk, 1)}
	machines(t, data, func(string) *machine {
		return &machine{
			runtimes: map[string]executors.Runtime{"claude-code": agent}, sandbox: openSandbox{}, trees: plainTrees{t},
			forge: &fakeForge{address: repo.bare}, poll: 20 * time.Millisecond, queuePoll: 20 * time.Millisecond,
		}
	})
	// What a killed daemon left is swept at the start.
	stale := filepath.Join(data, "c", "stale.sock")
	must(t, os.MkdirAll(filepath.Dir(stale), 0o700))
	must(t, os.WriteFile(stale, nil, 0o600))
	start(t, data, "--no-open")
	v := visit(t, data)
	at, onSettings := strings.CutSuffix(v.add(repo.path).url, "/settings")
	if !onSettings {
		t.Fatalf("the project leads to %s", at)
	}

	var talk executors.Talk
	var conn *websocket.Conn
	for deadline := time.Now().Add(patience); talk.Reel == nil; {
		res, err := v.client.Do(v.request(at, at+"/conversations/talk", `{"continue":""}`))
		must(t, err)
		var ticket struct{ ID, Talk, Error string }
		must(t, json.NewDecoder(res.Body).Decode(&ticket))
		_ = res.Body.Close()
		if ticket.ID == "" {
			t.Fatalf("no ticket: %s", ticket.Error)
		}
		ctx, cancel := context.WithTimeout(context.Background(), patience)
		conn, _, err = websocket.Dial(ctx, v.origin+"/terminals/"+ticket.ID, &websocket.DialOptions{
			HTTPClient: v.client, HTTPHeader: http.Header{"Origin": {v.origin}},
		})
		cancel()
		must(t, err)
		frame, _ := next(t, conn)
		if frame == `{"type":"started"}` {
			talk = <-agent.talks
			break
		}
		if !strings.Contains(frame, "still starting") || time.Now().After(deadline) {
			t.Fatalf("no conversation: %s", frame)
		}
		time.Sleep(50 * time.Millisecond)
	}
	defer func() { _ = conn.CloseNow() }()
	if _, err := os.Lstat(stale); !os.IsNotExist(err) {
		t.Errorf("a stale socket stays: %v", err)
	}
	// The person is shown where the project stands, beside the terminal.
	if talk.Project != repo.path || talk.Branch != "main" {
		t.Errorf("told the project %q and the branch %q, want %q on main", talk.Project, talk.Branch, repo.path)
	}
	socket := talk.Reel.Socket
	info, err := os.Lstat(socket)
	if err != nil || info.Mode()&fs.ModeSocket == 0 || info.Mode().Perm() != 0o600 || len(socket) >= len(syscall.RawSockaddrUnix{}.Path) {
		t.Fatalf("the socket %q: %v %v", socket, err, info)
	}
	if dir, err := os.Stat(filepath.Dir(socket)); err != nil || dir.Mode().Perm() != 0o700 {
		t.Errorf("its folder: %v %v", err, dir)
	}
	if program, err := os.Executable(); err != nil || talk.Reel.Program != program {
		t.Errorf("program %q", talk.Reel.Program)
	}

	// The folder the client stands in says nothing: the socket knows its project.
	t.Chdir(t.TempDir())
	flags := []string{"--socket", socket}
	session(t, flags, [2]string{"file_tasks", `{"tasks":[{"id":"first","title":"Change the word","goal":"The word is another."},{"id":"then","title":"Change it back","goal":"It was better."}]}`})
	var queue struct {
		Revision int64
		Next     string
	}
	must(t, json.Unmarshal([]byte(session(t, flags, [2]string{"queue", `{}`})[0]), &queue))
	moved := session(t, flags, [2]string{"change_queue", `{"op":"move","task":"then","place":"top","priority":0,"revision":` + strconv.FormatInt(queue.Revision, 10) + `}`}, [2]string{"queue", `{}`})
	if !strings.Contains(moved[1], `"next":"then"`) {
		t.Errorf("not moved: %s", moved[1])
	}
	said := session(t, flags, [2]string{"start_task", `{"task":"next"}`}, [2]string{"runs", `{}`})
	var started struct{ Run string }
	if err := json.Unmarshal([]byte(said[0]), &started); err != nil || started.Run == "" || !strings.Contains(said[1], started.Run) {
		t.Errorf("%v %s %s", err, said[0], said[1])
	}

	// The page goes and the conversation, with its socket, goes on; ending it takes the socket away.
	_ = conn.CloseNow()
	time.Sleep(200 * time.Millisecond)
	if _, err := os.Lstat(socket); err != nil {
		t.Errorf("the conversation ended with its page: %v", err)
	}
	res, err := v.client.Do(v.request(at, at+"/conversations/"+talk.Attempt+"/end", `{}`))
	must(t, err)
	var ended struct{ Error string }
	must(t, json.NewDecoder(res.Body).Decode(&ended))
	_ = res.Body.Close()
	if ended.Error != "" {
		t.Fatalf("not ended: %s", ended.Error)
	}
	for deadline := time.Now().Add(patience); ; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Lstat(socket); os.IsNotExist(err) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the socket outlived the conversation")
		}
	}
}

// The view the page asks for reaches the agent of every kind of conversation: a dialog about a new
// task, a conversation about the project, one about a step of a run and the reading of a folder.
func TestTheViewThePageAsksForReachesTheAgent(t *testing.T) {
	t.Parallel()
	data := sandbox(t)
	repo := newRepository(t)
	agent := chatty{newAgent(t, repo), make(chan executors.Talk, 1)}
	machines(t, data, func(string) *machine {
		return &machine{
			runtimes: map[string]executors.Runtime{"claude-code": agent}, sandbox: openSandbox{}, trees: plainTrees{t},
			forge: &fakeForge{address: repo.bare}, poll: 20 * time.Millisecond, queuePoll: 20 * time.Millisecond,
		}
	})
	// A folder without Jig, which an agent can read.
	folder, err := filepath.EvalSymlinks(t.TempDir())
	must(t, err)
	put(t, filepath.Join(folder, "money.js"), "cents\n")
	gitOut(t, folder, nil, "init", "-q", "-b", "main")
	gitOut(t, folder, nil, "config", "user.name", "Ada")
	gitOut(t, folder, nil, "config", "user.email", "ada@example.invalid")
	commitIn(t, folder, "first")

	start(t, data, "--no-open")
	v := visit(t, data)
	at := addProject(t, v, repo, "change-word")
	runAt := v.post(at, at+"/runs", map[string]any{"task": "change-word"}).url
	var step struct{ ID string }
	for deadline := time.Now().Add(patience); step.ID == ""; time.Sleep(50 * time.Millisecond) {
		must(t, json.Unmarshal(v.look(runAt, "node").Props["node"], &step))
		if time.Now().After(deadline) {
			t.Fatal("the run has no step")
		}
	}

	// talked asks for a terminal as the page does, and gives what the agent was started with.
	talked := func(page, path string, body map[string]any) executors.Talk {
		t.Helper()
		sent, err := json.Marshal(body)
		must(t, err)
		for deadline := time.Now().Add(patience); ; time.Sleep(50 * time.Millisecond) {
			res, err := v.client.Do(v.request(page, path, string(sent)))
			must(t, err)
			var ticket struct{ ID, Talk, Error string }
			must(t, json.NewDecoder(res.Body).Decode(&ticket))
			_ = res.Body.Close()
			frame := ticket.Error
			if ticket.ID != "" {
				ctx, cancel := context.WithTimeout(context.Background(), patience)
				conn, _, err := websocket.Dial(ctx, v.origin+"/terminals/"+ticket.ID, &websocket.DialOptions{
					HTTPClient: v.client, HTTPHeader: http.Header{"Origin": {v.origin}},
				})
				cancel()
				must(t, err)
				if frame, _ = next(t, conn); frame == `{"type":"started"}` {
					talk := <-agent.talks
					_ = conn.CloseNow()
					return talk
				}
				_ = conn.CloseNow()
			}
			// What an earlier daemon or conversation left is being dealt with.
			if time.Now().After(deadline) {
				t.Fatalf("%s: no conversation: %s", path, frame)
			}
		}
	}
	// end ends a conversation that goes on without its page.
	end := func(path string, body any) {
		t.Helper()
		sent, err := json.Marshal(body)
		must(t, err)
		res, err := v.client.Do(v.request(at, path, string(sent)))
		must(t, err)
		_ = res.Body.Close()
	}

	for _, short := range []bool{true, false} {
		asks := func(body map[string]any) map[string]any {
			// A page that says nothing of the view asks for the detailed one.
			if short {
				body["short"] = true
			}
			return body
		}
		dialog := talked(at, at+"/tasks/dialog", asks(map[string]any{"title": "", "id": "", "goal": ""}))
		project := talked(at, at+"/conversations/talk", asks(map[string]any{"continue": ""}))
		end(at+"/conversations/"+project.Attempt+"/end", map[string]any{})
		about := talked(runAt, runAt+"/talk", asks(map[string]any{"node": step.ID}))
		end(runAt+"/talk/end", map[string]any{"talk": about.Attempt})
		v.trust(`{"path":` + strconv.Quote(folder) + `,"yes":true}`)
		reading := talked("/connect?path="+url.QueryEscape(folder), "/connect/read", asks(map[string]any{"path": folder}))
		for kind, talk := range map[string]executors.Talk{"a new task": dialog, "the project": project, "a step": about, "a folder": reading} {
			if talk.Short != short {
				t.Errorf("a conversation about %s: short is %v, the page asked for %v", kind, talk.Short, short)
			}
		}
	}
}
