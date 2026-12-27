package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	claudecode "github.com/fapost-reel/reel/adapters/runtime/claude-code"
	"github.com/fapost-reel/reel/adapters/sandbox/seatbelt"
	"github.com/fapost-reel/reel/adapters/store/sqlite"
	"github.com/fapost-reel/reel/adapters/trees/apfs"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/workspace"
)

// talks stands for the CLI in a terminal: it leaves a process that has left its session and its
// parent, says its id, and writes a brief when the person types "brief".
const talks = `#!/bin/sh
while [ $# -gt 1 ]; do
	[ "$1" = --append-system-prompt-file ] && prompt=$2
	shift
done
# The instruction of this conversation lies beside the system prompt.
result=$(sed -n 's/^Result file: //p' "$(dirname "$prompt")/instruction.md")
/usr/bin/perl -e 'use POSIX; exit if fork; POSIX::setsid(); exit if fork;
	open(F, ">", "talk.tmp"); print F $$; close F; rename "talk.tmp", "talk.pid"; sleep 120'
while [ ! -f talk.pid ]; do sleep 0.05; done
echo "detached $(cat talk.pid) ."
while read line; do
	case "$line" in
	brief) printf '{"title":"A filter","goal":"Runs are found."}' > "$result.tmp" && mv "$result.tmp" "$result" ;;
	agree) printf '{"agreement":"Keep it short."}' > "$result.tmp" && mv "$result.tmp" "$result" ;;
	esac
done
sleep 120
`

// slowCopy makes a tree only when the start is given up, as a copy that takes long would, and then
// with that start's context or with one of its own, for a copy that was finished all the same.
type slowCopy struct {
	workspace.Trees
	making   chan struct{}
	finished bool
}

func (s slowCopy) Create(ctx context.Context, run, repo, project, commit string, carry []string) (workspace.Tree, error) {
	close(s.making)
	select {
	case <-ctx.Done():
	case <-time.After(patience):
	}
	if s.finished {
		ctx = context.WithoutCancel(ctx)
	}
	return s.Trees.Create(ctx, run, repo, project, commit, carry)
}

// dialogs is a daemon with the real sandbox and real copies, and a person on its page.
type dialogs struct {
	t    *testing.T
	data string
	repo repository
	box  *seatbelt.Sandbox
	// wrap changes the trees the daemon is given.
	wrap func(workspace.Trees) workspace.Trees

	server *server
	v      *visitor
	// at is the project's address.
	at string
}

func newDialogs(t *testing.T) *dialogs {
	t.Helper()
	return newDialogsRunning(t, talks)
}

// newDialogsRunning is newDialogs with a script of its own in the place of the CLI.
func newDialogsRunning(t *testing.T, script string) *dialogs {
	t.Helper()
	d := &dialogs{t: t, data: sandbox(t), repo: newRepository(t), box: seatbelt.New()}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	program := filepath.Join(dir, "claude")
	if err := os.WriteFile(program, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	token := "sk-" + "ant-" + "oat01-" + (rand.Text() + rand.Text() + rand.Text() + rand.Text())[:95]
	machines(t, d.data, func(data string) *machine {
		data, err := filepath.EvalSymlinks(data)
		if err != nil {
			t.Error(err)
		}
		var trees workspace.Trees = apfs.New(filepath.Join(data, "trees"), d.box)
		if d.wrap != nil {
			trees = d.wrap(trees)
		}
		return &machine{
			runtimes: map[string]executors.Runtime{"claude-code": &claudecode.Runtime{
				Sandbox: d.box, Secrets: saved{[]byte(token)}, Data: data, Program: program,
			}},
			sandbox: d.box, trees: trees, forge: &fakeForge{address: d.repo.bare}, poll: 20 * time.Millisecond,
		}
	})
	return d
}

func (d *dialogs) serve() {
	d.t.Helper()
	d.server = start(d.t, d.data, "--no-open")
	d.v = visit(d.t, d.data)
	d.at = addProject(d.t, d.v, d.repo, "change-word")
}

// left are the trees and state directories of dialogs.
func (d *dialogs) left() (out []string) {
	for _, dir := range []string{"trees", "state"} {
		entries, _ := os.ReadDir(filepath.Join(d.data, dir))
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), executors.ConversationPrefix) {
				out = append(out, dir+"/"+e.Name())
			}
		}
	}
	return out
}

// nothing waits until no tree, state or process of the dialog is left.
func (d *dialogs) nothing(name string, pid int) {
	d.t.Helper()
	for deadline := time.Now().Add(patience); ; time.Sleep(20 * time.Millisecond) {
		left := d.left()
		alive, err := d.box.Alive(context.Background(), name)
		if len(left) == 0 && !alive && err == nil && (pid == 0 || gone(pid)) {
			return
		}
		if time.Now().After(deadline) {
			d.t.Fatalf("left: %q, a process: %v %v, %d is gone: %v", left, alive, err, pid, pid == 0 || gone(pid))
		}
	}
}

// ask opens the socket of a new terminal.
func (d *dialogs) ask() *websocket.Conn {
	d.t.Helper()
	res, err := d.v.client.Do(d.v.request(d.at, d.at+"/tasks/dialog", `{"title":"","id":"","goal":""}`))
	if err != nil {
		d.t.Fatal(err)
	}
	var ticket struct{ ID, Error string }
	err = json.NewDecoder(res.Body).Decode(&ticket)
	_ = res.Body.Close()
	if err != nil || ticket.ID == "" {
		d.t.Fatalf("no ticket: %d %v %s", res.StatusCode, err, ticket.Error)
	}
	return d.dial(ticket.ID)
}

// dial opens the socket of a ticket.
func (d *dialogs) dial(id string) *websocket.Conn {
	d.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), patience)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, d.v.origin+"/terminals/"+id, &websocket.DialOptions{
		HTTPClient: d.v.client, HTTPHeader: http.Header{"Origin": {d.v.origin}},
	})
	if err != nil {
		d.t.Fatal(err)
	}
	conn.SetReadLimit(1 << 20)
	d.t.Cleanup(func() { _ = conn.CloseNow() })
	return conn
}

// askUntilCopying opens a terminal whose start has reached the making of the copy. Before the
// daemon has dealt with what an earlier one left, it refuses, and is asked again.
func (d *dialogs) askUntilCopying(making <-chan struct{}) *websocket.Conn {
	d.t.Helper()
	for deadline := time.Now().Add(patience); ; {
		conn := d.ask()
		said := make(chan []byte, 1)
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			_, data, err := conn.Read(ctx)
			if err == nil {
				said <- data
			}
		}()
		select {
		case <-making:
			// Ending the reading closes the socket, which is what the test does next.
			d.t.Cleanup(cancel)
			return conn
		case frame := <-said:
			cancel()
			if !strings.Contains(string(frame), "still starting") || time.Now().After(deadline) {
				d.t.Fatalf("no copy was begun: %s", frame)
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
}

var detached = regexp.MustCompile(`detached (\d+) \.`)

// open is a running dialog: its socket, its name and the process that left it.
func (d *dialogs) open() (*websocket.Conn, string, int) {
	d.t.Helper()
	// The daemon refuses until what an earlier one left is dealt with.
	var conn *websocket.Conn
	for deadline := time.Now().Add(patience); ; time.Sleep(50 * time.Millisecond) {
		conn = d.ask()
		frame, _ := next(d.t, conn)
		if frame == `{"type":"started"}` {
			break
		}
		if !strings.Contains(frame, "still starting") || time.Now().After(deadline) {
			d.t.Fatalf("no dialog: %s", frame)
		}
	}
	var shown strings.Builder
	for !detached.MatchString(shown.String()) {
		frame, binary := next(d.t, conn)
		if !binary {
			d.t.Fatalf("the agent left no process: %q then %s", shown.String(), frame)
		}
		shown.WriteString(frame)
	}
	pid, err := strconv.Atoi(detached.FindStringSubmatch(shown.String())[1])
	if err != nil {
		d.t.Fatal(err)
	}
	left := d.left()
	if len(left) != 2 {
		d.t.Fatalf("control: a tree and a state are expected: %q", left)
	}
	name := filepath.Base(left[0])
	// Whatever the test meets, nothing of it stays on the machine.
	d.t.Cleanup(func() {
		if err := d.box.Stop(context.Background(), name); err != nil {
			d.t.Error(err)
		}
	})
	if alive, err := d.box.Alive(context.Background(), name); err != nil || !alive || gone(pid) {
		d.t.Fatalf("control: the process of the running dialog is not seen: %v %v", alive, err)
	}
	return conn, name, pid
}

// AC-05: after the page is closed no process of the dialog is left, a detached one included, and
// neither is its copy of the project.
func TestAClosedDialogLeavesNothing(t *testing.T) {
	t.Parallel()
	d := newDialogs(t)
	d.serve()
	conn, name, pid := d.open()
	_ = conn.CloseNow()
	d.nothing(name, pid)
}

// A conversation about the project goes on without its page, in the sandbox, and the daemon's stop
// leaves no process, copy or state of it and says so in the journal.
func TestADetachedConversationLeavesNothing(t *testing.T) {
	t.Parallel()
	d := newDialogs(t)
	d.serve()
	var conn *websocket.Conn
	// The daemon refuses until what an earlier one left is dealt with.
	for deadline := time.Now().Add(patience); ; time.Sleep(50 * time.Millisecond) {
		res, err := d.v.client.Do(d.v.request(d.at, d.at+"/conversations/talk", `{"continue":""}`))
		must(t, err)
		var ticket struct{ ID, Error string }
		must(t, json.NewDecoder(res.Body).Decode(&ticket))
		_ = res.Body.Close()
		if ticket.ID == "" {
			t.Fatalf("no ticket: %s", ticket.Error)
		}
		conn = d.dial(ticket.ID)
		frame, _ := next(t, conn)
		if frame == `{"type":"started"}` {
			break
		}
		if !strings.Contains(frame, "still starting") || time.Now().After(deadline) {
			t.Fatalf("no conversation: %s", frame)
		}
	}
	var shown strings.Builder
	for !detached.MatchString(shown.String()) {
		frame, binary := next(t, conn)
		if !binary {
			t.Fatalf("the agent left no process: %q then %s", shown.String(), frame)
		}
		shown.WriteString(frame)
	}
	pid, err := strconv.Atoi(detached.FindStringSubmatch(shown.String())[1])
	must(t, err)
	left := d.left()
	if len(left) != 2 {
		t.Fatalf("control: a tree and a state are expected: %q", left)
	}
	name := filepath.Base(left[0])
	t.Cleanup(func() {
		if err := d.box.Stop(context.Background(), name); err != nil {
			t.Error(err)
		}
	})
	_ = conn.CloseNow()
	// Longer than a socket takes to be seen gone.
	time.Sleep(time.Second)
	if alive, err := d.box.Alive(context.Background(), name); err != nil || !alive || gone(pid) || len(d.left()) != 2 {
		t.Fatalf("the agent did not go on without its page: %v %v %q", alive, err, d.left())
	}
	d.server.stop()
	// At once: the daemon does not end before the cleaning does.
	if left := d.left(); len(left) != 0 || !gone(pid) {
		t.Errorf("left: %q, the process is gone: %v", left, gone(pid))
	}
	d.nothing(name, pid)
	// The journal is read from the records of the daemon that is gone.
	store, err := sqlite.Open(context.Background(), d.data)
	must(t, err)
	defer func() { _ = store.Close() }()
	var ends []string
	must(t, store.Read(context.Background(), func(tx nodes.Tx) error {
		events, err := tx.ProjectEvents(d.at[strings.LastIndex(d.at, "/")+1:], []string{nodes.ConversationEndedEvent})
		for _, e := range events {
			how, _, _ := strings.Cut(e.Reason, lead.NotKept)
			ends = append(ends, e.Attempt+": "+how)
		}
		return err
	}))
	if len(ends) != 1 || ends[0] != name+": "+lead.EndStopped {
		t.Errorf("the journal says %q", ends)
	}
}

// AC-02: what the agent writes reaches the page as the brief, and nothing is created by it.
func TestADialogEndsWithItsBrief(t *testing.T) {
	t.Parallel()
	d := newDialogs(t)
	d.serve()
	conn, name, pid := d.open()
	tasks := filepath.Join(d.repo.path, ".ai", "workspace", "tasks")
	before, err := os.ReadDir(tasks)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), patience)
	defer cancel()
	if err := conn.Write(ctx, websocket.MessageBinary, []byte("brief\r")); err != nil {
		t.Fatal(err)
	}
	var said []string
	for {
		frame, binary := next(t, conn)
		if frame == "" {
			break
		}
		if !binary {
			said = append(said, frame)
		}
	}
	want := []string{`{"type":"result","result":{"title":"A filter","goal":"Runs are found."}}`, `{"type":"ended","why":""}`}
	if strings.Join(said, "\n") != strings.Join(want, "\n") {
		t.Errorf("the page was told %q", said)
	}
	d.nothing(name, pid)
	if after, err := os.ReadDir(tasks); err != nil || len(after) != len(before) {
		t.Errorf("a task was created: %v %v", after, err)
	}
	var runs []any
	if err := json.Unmarshal(d.v.get(d.at).Props["runs"], &runs); err != nil || len(runs) != 0 {
		t.Errorf("a run was created: %v %v", runs, err)
	}
}

func TestADialogClosedWhileTheCopyIsMadeLeavesNothing(t *testing.T) {
	t.Parallel()
	for name, finished := range map[string]bool{"the copy is given up": false, "the copy is finished": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := newDialogs(t)
			making := make(chan struct{})
			d.wrap = func(trees workspace.Trees) workspace.Trees { return slowCopy{trees, making, finished} }
			d.serve()
			conn := d.askUntilCopying(making)
			_ = conn.CloseNow()
			// The daemon's stop waits for the cleaning.
			d.server.stop()
			if left := d.left(); len(left) != 0 {
				t.Errorf("left: %q", left)
			}
		})
	}
}

func TestStoppingReelEndsItsDialogs(t *testing.T) {
	t.Parallel()
	d := newDialogs(t)
	d.serve()
	conn, name, pid := d.open()
	said := make(chan string, 1)
	go func() {
		var told []string
		for {
			ctx, cancel := context.WithTimeout(context.Background(), patience)
			kind, data, err := conn.Read(ctx)
			cancel()
			if err != nil {
				break
			}
			if kind == websocket.MessageText {
				told = append(told, string(data))
			}
		}
		said <- strings.Join(told, "\n")
	}()
	d.server.stop()
	if got := <-said; got != `{"type":"ended","why":"Reel stopped."}` {
		t.Errorf("the page was told %q", got)
	}
	// At once: the daemon does not end before the cleaning does.
	if left := d.left(); len(left) != 0 || !gone(pid) {
		t.Errorf("left: %q, the process is gone: %v", left, gone(pid))
	}
	d.nothing(name, pid)
}

// A daemon that died left a copy with a process in it, and a state directory with no copy: the next
// one stops and removes both.
func TestWhatADeadDaemonLeftOfADialogIsRemoved(t *testing.T) {
	t.Parallel()
	d := newDialogs(t)
	ctx := context.Background()
	if err := os.MkdirAll(d.data, 0o700); err != nil {
		t.Fatal(err)
	}
	data, err := filepath.EvalSymlinks(d.data)
	if err != nil {
		t.Fatal(err)
	}
	const name = "dialog-DEAD"
	tree, err := apfs.New(filepath.Join(data, "trees"), d.box).Create(ctx, name, d.repo.path, d.repo.path, d.repo.base, nil)
	if err != nil {
		t.Fatal(err)
	}
	state := filepath.Join(data, "state", name)
	for _, dir := range []string{state, filepath.Join(data, "state", "dialog-STATE")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		if err := d.box.Stop(ctx, name); err != nil {
			t.Error(err)
		}
	})
	_, err = d.box.Run(ctx, workspace.Limits{Attempt: name, Tree: tree.Path, State: state}, workspace.Command{
		Path: "/usr/bin/perl", Args: []string{"-e", `use POSIX; exit if fork; POSIX::setsid(); exit if fork;
			open(F, ">", "talk.tmp"); print F $$; close F; rename "talk.tmp", "talk.pid"; sleep 120`},
	})
	if err != nil {
		t.Fatal(err)
	}
	pid := left(t, repository{path: tree.Path}, "talk")
	if alive, err := d.box.Alive(ctx, name); err != nil || !alive || len(d.left()) != 3 {
		t.Fatalf("control: %v %v %q", alive, err, d.left())
	}
	d.serve()
	d.nothing(name, pid)
}

// AC-01, AC-02: a stage at work is talked about on the real daemon, in the sandbox, and what is
// agreed stops it and runs it again. The stage's agent here never ends.
func TestAStageAtWorkIsTalkedAboutAndRunAgain(t *testing.T) {
	t.Parallel()
	d := newDialogs(t)
	d.serve()
	runAt := d.v.post(d.at, d.at+"/runs", map[string]any{"task": "change-word"}).url
	type node struct {
		ID, Stage string
		Attempts  []struct{ Status string }
	}
	type talking struct {
		How   string
		Draft *struct{ Digest, Text string }
	}
	prop := func(name string, into any) {
		t.Helper()
		if err := json.Unmarshal(d.v.look(runAt, name).Props[name], into); err != nil {
			t.Fatal(err)
		}
	}
	// at waits until the run's last node has an attempt at work, and is not the one named.
	at := func(before string) (n node) {
		t.Helper()
		for deadline := time.Now().Add(patience); ; time.Sleep(50 * time.Millisecond) {
			prop("node", &n)
			if n.ID != before && len(n.Attempts) > 0 && n.Attempts[len(n.Attempts)-1].Status == "running" {
				return n
			}
			if time.Now().After(deadline) {
				t.Fatalf("no stage is at work: %+v", n)
			}
		}
	}
	first := at("")
	// The stage writes into the checkout before the conversation takes its files.
	left(t, d.repo, "talk")
	if err := os.WriteFile(filepath.Join(d.repo.path, "half.txt"), []byte("half done\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	res, err := d.v.client.Do(d.v.request(runAt, runAt+"/talk", `{"node":"`+first.ID+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	var ticket struct{ ID, Talk, Error string }
	err = json.NewDecoder(res.Body).Decode(&ticket)
	_ = res.Body.Close()
	if err != nil || ticket.ID == "" {
		t.Fatalf("no ticket: %d %v %s", res.StatusCode, err, ticket.Error)
	}
	conn := d.dial(ticket.ID)
	var said []string
	shown := ""
	for !detached.MatchString(shown) {
		frame, binary := next(t, conn)
		if frame == "" {
			t.Fatalf("the terminal ended: %q %q", said, shown)
		}
		if binary {
			shown += frame
		} else {
			said = append(said, frame)
		}
	}
	if all := strings.Join(said, "\n"); !strings.Contains(all, "unfinished change as it stood at") {
		t.Errorf("the page was told %q", all)
	}
	ctx, cancel := context.WithTimeout(context.Background(), patience)
	defer cancel()
	if err := conn.Write(ctx, websocket.MessageBinary, []byte("agree\r")); err != nil {
		t.Fatal(err)
	}
	for frame := "-"; frame != ""; {
		frame, _ = next(t, conn)
	}
	var talk talking
	prop("talk", &talk)
	if talk.How != "agreement" || talk.Draft == nil || talk.Draft.Text != "Keep it short." {
		t.Fatalf("%+v %+v", talk, talk.Draft)
	}
	d.v.post(runAt, runAt+"/talk/confirm", map[string]any{"draft": talk.Draft.Digest, "text": talk.Draft.Text})
	if again := at(first.ID); again.Stage != first.Stage {
		t.Errorf("%s runs instead of %s", again.Stage, first.Stage)
	}
	d.server.stop()
	if left := d.left(); len(left) != 0 {
		t.Errorf("left: %q", left)
	}
}
