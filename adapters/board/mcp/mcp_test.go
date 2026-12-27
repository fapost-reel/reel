//go:build darwin

package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/sandbox/seatbelt"
	"github.com/fapost-reel/reel/domain/external"
)

// The server of these tests is this very program, started by the adapter in the real sandbox.
func TestMain(m *testing.M) {
	if len(os.Args) > 2 && os.Args[1] == "board-server" {
		serve(os.Args[2], os.Args[3:])
		return
	}
	os.Exit(m.Run())
}

// words are what a server says that nobody may repeat.
const words = "the-words-of-the-server"

// serve speaks the protocol as the mode says. Its card begins in Open.
func serve(mode string, args []string) {
	column, seen := "Open", []json.RawMessage{}
	say := func(v any) {
		line, _ := json.Marshal(v)
		fmt.Println(string(line))
	}
	if mode == "banner" {
		fmt.Println("Listening. " + words)
	}
	if mode == "silent" {
		time.Sleep(time.Hour)
	}
	_, _ = fmt.Fprintln(os.Stderr, words)
	lines := bufio.NewScanner(os.Stdin)
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		var asked struct {
			ID     json.RawMessage
			Method string
			Params json.RawMessage
		}
		_ = json.Unmarshal(lines.Bytes(), &asked)
		answer := func(result any) { say(map[string]any{"jsonrpc": "2.0", "id": asked.ID, "result": result}) }
		text := func(texts ...string) {
			var blocks []any
			for _, one := range texts {
				blocks = append(blocks, map[string]any{"type": "text", "text": one})
			}
			answer(map[string]any{"content": blocks})
		}
		switch asked.Method {
		case "initialize":
			seen = append(seen, append(json.RawMessage{}, lines.Bytes()...))
			revision := "2025-11-25"
			if mode == "older" {
				revision = "2025-06-18"
			} else if mode == "newer" {
				revision = "2026-07-28"
			}
			answer(map[string]any{"protocolVersion": revision, "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]any{"name": "test", "version": "1"}})
			continue
		case "notifications/initialized":
			seen = append(seen, append(json.RawMessage{}, lines.Bytes()...))
			continue
		case "tools/call":
		default:
			continue
		}
		seen = append(seen, append(json.RawMessage{}, lines.Bytes()...))
		var call struct {
			Name      string
			Arguments map[string]any
		}
		_ = json.Unmarshal(asked.Params, &call)
		if mode == "chatty" {
			say(map[string]any{"jsonrpc": "2.0", "method": "notifications/progress", "params": map[string]any{"progress": 1}})
			say(map[string]any{"jsonrpc": "2.0", "id": 9999, "result": map[string]any{"content": []any{map[string]any{"type": "text", "text": `{"state":"Another"}`}}}})
			say(map[string]any{"jsonrpc": "2.0", "id": "p-1", "method": "ping"})
			lines.Scan()
			if strings.TrimSpace(lines.Text()) != `{"jsonrpc":"2.0","id":"p-1","result":{}}` {
				os.Exit(3)
			}
			say(map[string]any{"jsonrpc": "2.0", "id": "s-1", "method": "sampling/createMessage", "params": map[string]any{}})
			lines.Scan()
			if !strings.Contains(lines.Text(), `"id":"s-1"`) || !strings.Contains(lines.Text(), `-32601`) {
				os.Exit(4)
			}
		}
		if call.Name == "set_issue" {
			switch mode {
			case "refuses":
				answer(map[string]any{"isError": true, "content": []any{map[string]any{"type": "text", "text": words}}})
				continue
			case "errors":
				say(map[string]any{"jsonrpc": "2.0", "id": asked.ID, "error": map[string]any{"code": -32602, "message": words}})
				continue
			case "dies":
				// All of an answer but the end of its line.
				fmt.Printf(`{"jsonrpc":"2.0","id":%s,"result":{"content":[{"type":"text","text":"%s"}]}}`, asked.ID, words)
				os.Exit(1)
			case "hangs":
				continue
			}
			column, _ = call.Arguments["state"].(string)
		}
		whole, _ := json.Marshal(seen)
		body, _ := json.Marshal(map[string]any{"fields": []any{map[string]any{"name": "Type", "value": "Bug"}, map[string]any{"name": "State", "value": map[string]any{"name": column}}},
			"seen": string(whole), "state": column, "count": 7})
		switch mode {
		case "structured":
			answer(map[string]any{"structuredContent": json.RawMessage(body), "content": []any{map[string]any{"type": "text", "text": words}}})
		case "wrapped":
			answer(map[string]any{"structuredContent": map[string]any{"result": string(body)}, "content": []any{map[string]any{"type": "text", "text": string(body)}}})
		case "two":
			text(string(body), string(body))
		case "prose":
			text(words)
		case "huge":
			text(`{"state":"` + strings.Repeat("x", 5<<20) + `"}`)
		case "reads":
			content, err := os.ReadFile(args[0])
			if err != nil {
				content = []byte("denied")
			}
			body, _ := json.Marshal(map[string]any{"state": strings.TrimSpace(string(content))})
			text(string(body))
		case "child":
			child := exec.Command("/bin/sleep", args[0])
			child.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
			if err := child.Start(); err != nil {
				os.Exit(5)
			}
			text(string(body))
		default:
			text(string(body))
		}
	}
}

type table struct {
	*testing.T
	ctx        context.Context
	data, home string
	board      *Board
}

func newTable(t *testing.T) *table {
	t.Helper()
	real := func() string {
		dir, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		return dir
	}
	b := &table{T: t, ctx: context.Background(), data: real(), home: real()}
	b.board = &Board{Sandbox: seatbelt.New(), Data: b.data, Home: b.home}
	return b
}

func (b *table) setup(place, mode string, args ...string) external.Setup {
	b.Helper()
	program, err := os.Executable()
	if err != nil {
		b.Fatal(err)
	}
	d := external.DeclaredBoard{
		Server:  external.BoardServer{Command: append([]string{program, "board-server", mode}, args...)},
		Columns: []string{"Open", "Doing"}, Policy: external.Forward, Moves: external.BoardMoves{Started: "Doing"},
	}
	d.Read.Tool, d.Read.Arguments, d.Read.Column = "get_issue", map[string]any{"id": "{issue}", "limit": 5}, place
	d.Move.Tool, d.Move.Arguments = "set_issue", map[string]any{"id": "{issue}", "state": "{column}", "deep": []any{map[string]any{"note": "to {column}"}}}
	s, err := external.BuildBoard(d, nil)
	if err != nil {
		b.Fatal(err)
	}
	return s
}

func (b *table) open(s external.Setup) external.Cards {
	b.Helper()
	cards, err := b.board.Open(b.ctx, s, nil)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() {
		if err := cards.Close(context.Background()); err != nil {
			b.Error(err)
		}
	})
	return cards
}

// left are the folders of conversations that are still there.
func (b *table) left() int {
	entries, _ := os.ReadDir(filepath.Join(b.data, "state"))
	return len(entries)
}

const state = "fields[name=State].value.name"

// Only the two named calls are made, each once, with the issue and the column put into texts alone.
func TestOnlyTheNamedCallsAreMade(t *testing.T) {
	t.Parallel()
	b := newTable(t)
	cards := b.open(b.setup("seen", "plain"))
	const issue = `FP-1", "id": "FP-2`
	if err := cards.Move(b.ctx, issue, "Doing"); err != nil {
		t.Fatal(err)
	}
	said, err := cards.Column(b.ctx, issue)
	if err != nil {
		t.Fatal(err)
	}
	var seen []struct {
		Version string `json:"jsonrpc"`
		Method  string
		Params  struct {
			ProtocolVersion string
			Name            string
			Arguments       json.RawMessage
		}
	}
	if err := json.Unmarshal([]byte(said), &seen); err != nil || len(seen) != 4 {
		t.Fatalf("%s %v", said, err)
	}
	for i, want := range []string{"initialize", "notifications/initialized", "tools/call", "tools/call"} {
		if seen[i].Method != want || seen[i].Version != "2.0" {
			t.Errorf("%d: %+v", i, seen[i])
		}
	}
	if seen[0].Params.ProtocolVersion != "2025-11-25" {
		t.Errorf("%+v", seen[0])
	}
	if p := seen[2].Params; p.Name != "set_issue" || string(p.Arguments) != `{"deep":[{"note":"to Doing"}],"id":"FP-1\", \"id\": \"FP-2","state":"Doing"}` {
		t.Errorf("%s %s", p.Name, p.Arguments)
	}
	if p := seen[3].Params; p.Name != "get_issue" || string(p.Arguments) != `{"id":"FP-1\", \"id\": \"FP-2","limit":5}` {
		t.Errorf("%s %s", p.Name, p.Arguments)
	}
}

func TestACardIsReadMovedAndReadAgain(t *testing.T) {
	t.Parallel()
	for mode, place := range map[string]string{"plain": state, "structured": state, "wrapped": state, "chatty": state, "older": state} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			b := newTable(t)
			cards := b.open(b.setup(place, mode))
			before, err := cards.Column(b.ctx, "FP-1")
			if err != nil || before != "Open" {
				t.Fatalf("%q %v", before, err)
			}
			if err := cards.Move(b.ctx, "FP-1", "Doing"); err != nil {
				t.Fatal(err)
			}
			if after, err := cards.Column(b.ctx, "FP-1"); err != nil || after != "Doing" {
				t.Errorf("%q %v", after, err)
			}
		})
	}
}

// What cannot be understood is an error in Reel's own words, never a column and never a word of the server.
func TestAnAnswerThatSaysNothingIsAnError(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ mode, place, says string }{
		"no such place":  {"plain", "fields[name=State].value.title", "fields[name=State].value.title"},
		"not a text":     {"plain", "count", "no text"},
		"two texts":      {"two", state, "JSON"},
		"prose":          {"prose", state, "JSON"},
		"over the limit": {"huge", "state", "4 MB"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := newTable(t)
			got, err := b.open(b.setup(c.place, c.mode)).Column(b.ctx, "FP-1")
			if err == nil || got != "" || !strings.Contains(err.Error(), c.says) || strings.Contains(err.Error(), words) {
				t.Errorf("%q %v", got, err)
			}
		})
	}
	for mode, says := range map[string]string{"banner": "JSON", "newer": "revision"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			b := newTable(t)
			cards, err := b.board.Open(b.ctx, b.setup(state, mode), nil)
			if err == nil || cards != nil || !strings.Contains(err.Error(), says) || strings.Contains(err.Error(), words) {
				t.Errorf("%v", err)
			}
			if b.left() != 0 {
				t.Error("its folder stayed")
			}
		})
	}
}

// Whether the card went is not in the error, whatever the server answered.
func TestAMoveThatFailsIsAnErrorWithoutTheServersWords(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"refuses", "errors", "dies", "hangs"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			b := newTable(t)
			b.board.callTime = 3 * time.Second
			cards := b.open(b.setup(state, mode))
			err := cards.Move(b.ctx, "FP-1", "Doing")
			if err == nil || strings.Contains(err.Error(), words) {
				t.Errorf("%v", err)
			}
			// The conversation goes on after all but a server that is gone.
			if got, err := cards.Column(b.ctx, "FP-1"); (err == nil) != (mode != "dies") || err == nil && got != "Open" {
				t.Errorf("%q %v", got, err)
			}
		})
	}
}

func TestTheServerReadsOnlyWhatIsNamed(t *testing.T) {
	t.Parallel()
	b := newTable(t)
	login, other := filepath.Join(b.home, "board.json"), filepath.Join(b.home, "other.json")
	for path, content := range map[string]string{login: "the-login", other: "another-login"} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for path, want := range map[string]string{login: "the-login", other: "denied"} {
		s := b.setup("state", "reads", path)
		s.Server.Reads = []string{"~/board.json"}
		if got, err := b.open(s).Column(b.ctx, "FP-1"); err != nil || got != want {
			t.Errorf("%s: %q %v", path, got, err)
		}
	}
	for name, change := range map[string]func(*external.Setup, *[]string){
		"a login that is not there": func(s *external.Setup, _ *[]string) { s.Server.Reads = []string{"~/gone.json"} },
		"a closed place": func(s *external.Setup, closed *[]string) {
			s.Server.Reads, *closed = []string{"~/board.json"}, []string{b.home}
		},
		"no program": func(s *external.Setup, _ *[]string) { s.Server.Command = []string{"no-such-program-here"} },
	} {
		s, closed := b.setup(state, "plain"), []string(nil)
		change(&s, &closed)
		if cards, err := b.board.Open(b.ctx, s, closed); err == nil || cards != nil || strings.Contains(err.Error(), "the-login") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Nothing of the server outlives the conversation, a detached child neither, and what a Reel that crashed
// left is stopped before anything is read.
func TestNothingOfTheServerIsLeft(t *testing.T) {
	t.Parallel()
	b := newTable(t)
	runs := func(length string) bool { return exec.Command("/usr/bin/pgrep", "-f", "sleep "+length).Run() == nil }
	const first, second = "86123.417", "86123.418"
	cards, err := b.board.Open(b.ctx, b.setup(state, "child", first), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cards.Column(b.ctx, "FP-1"); err != nil || !runs(first) {
		t.Fatalf("no child runs: %v", err)
	}
	if err := cards.Close(b.ctx); err != nil || runs(first) || b.left() != 0 {
		t.Errorf("after the end: %v, runs %v, %d folders", err, runs(first), b.left())
	}

	lost, err := b.board.Open(b.ctx, b.setup(state, "child", second), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lost.Column(b.ctx, "FP-1"); err != nil || !runs(second) {
		t.Fatalf("no child runs: %v", err)
	}
	if err := os.Mkdir(filepath.Join(b.data, "state", "issue-another"), 0o700); err != nil {
		t.Fatal(err)
	}
	next := &Board{Sandbox: seatbelt.New(), Data: b.data, Home: b.home}
	if err := next.Sweep(b.ctx); err != nil || runs(second) || b.left() != 1 {
		t.Errorf("after the sweep: %v, runs %v, %d folders", err, runs(second), b.left())
	}
	if _, err := lost.Column(b.ctx, "FP-1"); err == nil {
		t.Error("the server still answers")
	}
	_ = lost.Close(b.ctx)
}

// Whoever waits for the board can stop waiting.
func TestASilentServerIsGivenUp(t *testing.T) {
	t.Parallel()
	b := newTable(t)
	ctx, cancel := context.WithTimeout(b.ctx, 2*time.Second)
	defer cancel()
	began := time.Now()
	if cards, err := b.board.Open(ctx, b.setup(state, "silent"), nil); err == nil || cards != nil {
		t.Error("a silent server is open")
	}
	if time.Since(began) > 20*time.Second || b.left() != 0 {
		t.Errorf("after %s, %d folders", time.Since(began), b.left())
	}
}
