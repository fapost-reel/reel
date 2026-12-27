// Package mcp moves the cards of a team's board through the project's own server, a program that speaks the
// Model Context Protocol over its standard input and output. It is a client of two calls: no agent and no
// model takes part.
package mcp

import (
	"bufio"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/workspace"
)

const (
	// revision is the protocol's that Reel asks for. revisions are those whose two calls it speaks.
	revision = "2025-11-25"
	// prefix begins the id of a conversation, which names its folder under state: what an earlier Reel
	// left is found by it.
	prefix = "board-"
	// longest is how long a message of the server may be.
	longest = 4 << 20
	// answerTime is how long the server may take for one answer.
	answerTime = 60 * time.Second
	stopTime   = 30 * time.Second
	writeTime  = 10 * time.Second
)

var revisions = []string{"2024-11-05", "2025-03-26", "2025-06-18", revision}

// What a person is told. None of it is the server's.
var (
	errAnswer = errors.New("the board's server answered with something that is not one JSON value")
	errLong   = errors.New("the board's server gave an answer over 4 MB")
	errEnded  = errors.New("the board's server ended before it answered")
	errSilent = errors.New("the board's server did not answer in time")
	errFault  = errors.New("the board's server answered with an error")
)

// Board opens a project's server in the sandbox. Data is Reel's data directory and Home the person's.
type Board struct {
	Sandbox    workspace.Sandbox
	Data, Home string

	// callTime is answerTime, but for a test.
	callTime time.Duration
}

var _ external.Board = (*Board)(nil)

// Sweep stops what conversations of an earlier Reel left, and removes the folder of each that is proved to
// have ended.
func (b *Board) Sweep(ctx context.Context) error {
	entries, err := os.ReadDir(filepath.Join(b.Data, "state"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var left []error
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), prefix) {
			left = append(left, b.end(ctx, e.Name()))
		}
	}
	return errors.Join(left...)
}

// end stops every process of a conversation and removes its folder. An error says that one may still run:
// a folder that only stays on the disk is in nobody's way, and the next Sweep takes it.
func (b *Board) end(ctx context.Context, id string) error {
	ctx, cancel := context.WithTimeout(ctx, stopTime)
	defer cancel()
	if err := b.Sandbox.Stop(ctx, id); err != nil {
		return fmt.Errorf("%w: %s: %w", workspace.ErrAlive, id, err)
	}
	dir := filepath.Join(b.Data, "state", id)
	// A program may leave a folder nobody can empty.
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, _ error) error {
		if d != nil && d.IsDir() {
			_ = os.Chmod(path, 0o700)
		}
		return nil
	})
	_ = os.RemoveAll(dir)
	return nil
}

// Open starts the server and greets it.
func (b *Board) Open(ctx context.Context, what external.Setup, closed []string) (external.Cards, error) {
	if err := b.Sandbox.Check(ctx); err != nil {
		return nil, fmt.Errorf("the sandbox does not work here: %w", err)
	}
	path := filepath.Join(b.Home, ".local", "bin") + ":/opt/homebrew/bin:/opt/homebrew/sbin:/usr/bin:/bin:/usr/sbin:/sbin"
	program, err := what.Server.Program(b.Home, path)
	if err != nil {
		return nil, err
	}
	data, err := filepath.EvalSymlinks(b.Data)
	if err != nil {
		return nil, err
	}
	places, err := what.Server.Places(b.Home, data, program, closed)
	if err != nil {
		return nil, err
	}
	c := &conversation{board: b, what: what, id: prefix + rand.Text(), said: make(chan message), over: make(chan struct{})}
	if err := c.start(ctx, data, path, program, places); err != nil {
		return nil, errors.Join(err, c.Close(context.WithoutCancel(ctx)))
	}
	return c, nil
}

// conversation is one run of the server.
type conversation struct {
	board *Board
	what  external.Setup
	id    string
	// to and from are Reel's ends of what the server reads and writes.
	to, from *os.File
	// said gives the server's messages, and is closed after the last with why in fault. over is closed by
	// Close.
	said  chan message
	fault error
	over  chan struct{}
	// asked numbers the last request.
	asked int
}

type message struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Result json.RawMessage `json:"result"`
	Error  *refusal        `json:"error"`
}

func (c *conversation) start(ctx context.Context, data, path, program string, places []string) error {
	dir := filepath.Join(data, "state", c.id)
	tree, state := filepath.Join(dir, "tree"), filepath.Join(dir, "state")
	tmp := filepath.Join(state, "tmp")
	for _, one := range []string{tree, tmp} {
		if err := os.MkdirAll(one, 0o700); err != nil {
			return err
		}
	}
	stdin, to, err := os.Pipe()
	if err != nil {
		return err
	}
	defer stdin.Close()
	c.to = to
	from, stdout, err := os.Pipe()
	if err != nil {
		return err
	}
	defer stdout.Close()
	c.from = from
	// Its stderr goes nowhere: it may hold what the server was told.
	if _, err := c.board.Sandbox.Start(ctx, workspace.Limits{
		Attempt: c.id, Tree: tree, State: state, Hosts: slices.Clone(c.what.Server.Hosts), Read: append([]string{program}, places...),
	}, workspace.Command{
		Path: program, Args: slices.Clone(c.what.Server.Command[1:]), Stdin: stdin, Stdout: stdout,
		Env: []string{"HOME=" + c.board.Home, "PATH=" + path, "LANG=en_US.UTF-8", "TMPDIR=" + tmp, "NODE_USE_ENV_PROXY=1"},
	}); err != nil {
		return fmt.Errorf("the board's server cannot be started: %w", err)
	}
	go c.listen()

	result, err := c.ask(ctx, "initialize", map[string]any{
		"protocolVersion": revision, "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "reel", "version": "1"},
	})
	if err != nil {
		return err
	}
	var greeting struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	if json.Unmarshal(result, &greeting) != nil || !slices.Contains(revisions, greeting.ProtocolVersion) {
		return fmt.Errorf("the board's server speaks a revision of MCP that Reel does not: Reel speaks those up to %s", revision)
	}
	return c.send(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"})
}

// listen reads the server's messages until its output ends or makes no sense.
func (c *conversation) listen() {
	defer close(c.said)
	lines := bufio.NewReaderSize(c.from, 64<<10)
	for {
		var line []byte
		for {
			part, err := lines.ReadSlice('\n')
			line = append(line, part...)
			if len(line) > longest {
				c.fault = errLong
				return
			}
			if err == nil {
				break
			}
			if !errors.Is(err, bufio.ErrBufferFull) {
				// Half a message is none, whatever it says.
				if c.fault = errEnded; !errors.Is(err, io.EOF) {
					c.fault = fmt.Errorf("the board's server cannot be read: %w", err)
				}
				return
			}
		}
		var m message
		if json.Unmarshal(line, &m) != nil {
			c.fault = errAnswer
			return
		}
		select {
		case c.said <- m:
		case <-c.over:
			return
		}
	}
}

func (c *conversation) send(v any) error {
	line, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_ = c.to.SetWriteDeadline(time.Now().Add(writeTime))
	if _, err := c.to.Write(append(line, '\n')); err != nil {
		return errEnded
	}
	return nil
}

// ask makes one request and waits for its answer. What the server asks meanwhile it is told Reel cannot do,
// but for whether Reel is there.
func (c *conversation) ask(ctx context.Context, method string, params any) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, cmp.Or(c.board.callTime, answerTime))
	defer cancel()
	c.asked++
	id := strconv.Itoa(c.asked)
	if err := c.send(map[string]any{"jsonrpc": "2.0", "id": c.asked, "method": method, "params": params}); err != nil {
		return nil, err
	}
	for {
		select {
		case <-ctx.Done():
			return nil, errSilent
		case m, more := <-c.said:
			switch {
			case !more:
				return nil, c.fault
			case m.Method != "" && len(m.ID) == 0:
			case m.Method == "ping":
				if err := c.send(reply{Version: "2.0", ID: m.ID, Result: &struct{}{}}); err != nil {
					return nil, err
				}
			case m.Method != "":
				if err := c.send(reply{Version: "2.0", ID: m.ID, Error: &refusal{Code: -32601, Message: "Method not found"}}); err != nil {
					return nil, err
				}
			// An answer to a request that was given up.
			case string(m.ID) != id:
			case m.Error != nil:
				return nil, errFault
			default:
				return m.Result, nil
			}
		}
	}
}

type reply struct {
	Version string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  *struct{}       `json:"result,omitempty"`
	Error   *refusal        `json:"error,omitempty"`
}

type refusal struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// call calls one tool. The values it gives are those an answer may be read as: what the server says is
// structured, then its one text.
func (c *conversation) call(ctx context.Context, tool string, arguments map[string]any) (values []any, err error) {
	raw, err := c.ask(ctx, "tools/call", map[string]any{"name": tool, "arguments": arguments})
	if err != nil {
		return nil, err
	}
	var result struct {
		Content    []struct{ Type, Text string }
		Structured any  `json:"structuredContent"`
		IsError    bool `json:"isError"`
	}
	if json.Unmarshal(raw, &result) != nil {
		return nil, errAnswer
	}
	if result.IsError {
		return nil, errFault
	}
	if result.Structured != nil {
		values = append(values, result.Structured)
	}
	var text any
	if len(result.Content) == 1 && result.Content[0].Type == "text" && json.Unmarshal([]byte(result.Content[0].Text), &text) == nil {
		values = append(values, text)
	}
	return values, nil
}

func (c *conversation) Column(ctx context.Context, issue string) (column string, err error) {
	values, err := c.call(ctx, c.what.Read.Tool, c.what.ReadArguments(issue))
	if err != nil {
		return "", err
	}
	err = errAnswer
	for _, v := range values {
		if column, err = c.what.Place.In(v); err == nil {
			return column, nil
		}
	}
	return "", err
}

func (c *conversation) Move(ctx context.Context, issue, column string) error {
	_, err := c.call(ctx, c.what.Move.Tool, c.what.MoveArguments(issue, column))
	return err
}

// Close ends the server. Its processes are stopped first, so that the reading of its output ends.
func (c *conversation) Close(ctx context.Context) error {
	select {
	case <-c.over:
	default:
		close(c.over)
	}
	err := c.board.end(ctx, c.id)
	for _, f := range []*os.File{c.to, c.from} {
		if f != nil {
			_ = f.Close()
		}
	}
	return err
}
