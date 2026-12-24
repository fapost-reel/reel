package claudecode

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/tracker"
	"github.com/fapost-reel/reel/domain/workspace"
)

var _ tracker.Reader = (*Runtime)(nil)

const (
	// issueTime is under the five minutes after which the browser drops its request.
	issueTime = 4 * time.Minute
	// issuePrefix begins the attempt id of a reading, which names its directory under state: what
	// an earlier Reel left is found by it.
	issuePrefix   = "issue-"
	trackerServer = "tracker"
)

// readings lets one reading of an issue go at a time.
type readings struct {
	mu     sync.Mutex
	closed bool
	// cancel and done are of the one that goes, and nil when none does.
	cancel context.CancelFunc
	done   chan struct{}
}

// take gives the caller the one place, with a context CloseIssues ends.
func (g *readings) take(ctx context.Context) (context.Context, func(), error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.done != nil {
		return nil, nil, tracker.ErrBusy
	}
	ctx, cancel := context.WithCancel(ctx)
	if g.closed {
		cancel()
	}
	done := make(chan struct{})
	g.cancel, g.done = cancel, done
	return ctx, func() {
		cancel()
		g.mu.Lock()
		defer g.mu.Unlock()
		g.cancel, g.done = nil, nil
		close(done)
	}, nil
}

// CloseIssues is for the daemon's stop: it ends the reading that goes, waits for its end, and lets
// no further one start.
func (r *Runtime) CloseIssues() {
	r.reading.mu.Lock()
	r.reading.closed = true
	cancel, done := r.reading.cancel, r.reading.done
	r.reading.mu.Unlock()
	if done != nil {
		cancel()
		<-done
	}
}

// SweepIssues stops and removes what earlier readings left. It returns tracker.ErrBusy while one
// goes.
func (r *Runtime) SweepIssues(ctx context.Context) error {
	ctx, release, err := r.reading.take(ctx)
	if err != nil {
		return err
	}
	defer release()
	return r.sweep(ctx)
}

// sweep removes the directory of every reading whose processes are proved gone.
func (r *Runtime) sweep(ctx context.Context) error {
	if r.Sandbox == nil || !filepath.IsAbs(r.Data) {
		return nil
	}
	entries, err := os.ReadDir(filepath.Join(r.Data, "state"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	// Nobody can tell what is left.
	if err != nil {
		return fmt.Errorf("%w: %w", workspace.ErrAlive, err)
	}
	var left []error
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), issuePrefix) {
			continue
		}
		if err := r.stop(ctx, e.Name()); err != nil {
			left = append(left, fmt.Errorf("%w: %s: %w", workspace.ErrAlive, e.Name(), err))
			continue
		}
		left = append(left, removeState(filepath.Join(r.Data, "state", e.Name())))
	}
	return errors.Join(left...)
}

// ReadIssue runs one short step of Claude Code that has no tool but the named ones of the tracker's
// server. Its only error is tracker.ErrBusy: every other end is in the Reading, which holds nothing
// the server or the CLI said but the issue.
func (r *Runtime) ReadIssue(ctx context.Context, req tracker.Request) (reading tracker.Reading, err error) {
	ctx, release, err := r.reading.take(ctx)
	if err != nil {
		return tracker.Reading{}, err
	}
	defer release()
	// Every reading says what it spent, and one the CLI said nothing of spent what nobody knows.
	defer func() {
		if reading.Usage == nil {
			reading.Usage = usage(nil)
		}
	}()
	// The daemon stops, or the caller left already.
	if ctx.Err() != nil {
		return tracker.Reading{Outcome: tracker.Stopped}, nil
	}
	limit, cancel := context.WithTimeout(context.Background(), cmp.Or(r.issueLimit, issueTime))
	defer cancel()

	// A leftover is stopped whether or not the caller still waits.
	// A directory that only stays on disk is in nobody's way.
	if err := r.sweep(context.WithoutCancel(ctx)); errors.Is(err, workspace.ErrAlive) {
		return refusal(ctx, refused(executors.Unknown, "what an earlier reading left may still run: %w", err)), nil
	}
	program, home, err := r.checkIssue(ctx, req)
	if err != nil {
		return refusal(ctx, err), nil
	}
	return r.readIssue(ctx, limit, req, program, home), nil
}

// refusal is the reading that did not get to run.
func refusal(ctx context.Context, err error) tracker.Reading {
	if ctx.Err() != nil {
		return tracker.Reading{Outcome: tracker.Stopped}
	}
	return tracker.Reading{Outcome: tracker.Refused, Failure: executors.FailureOf(err)}
}

// checkIssue is check without what is about a tree.
func (r *Runtime) checkIssue(ctx context.Context, req tracker.Request) (program, home string, err error) {
	switch {
	case r.Sandbox == nil || !filepath.IsAbs(r.Data):
		return "", "", misconfigured("the runtime has no sandbox or no data directory")
	case r.Secrets == nil:
		return "", "", misconfigured("the runtime has no store of secrets")
	case req.Executor.Runtime != "claude-code" || req.Executor.Provider != "subscription":
		return "", "", misconfigured("%s on %s cannot read a tracker: give the classify stage claude-code on a subscription", req.Executor.Runtime, req.Executor.Provider)
	case !plainModel.MatchString(req.Executor.Model):
		return "", "", misconfigured("the executor names no model")
	case len(req.Config.Command) == 0 || len(req.Config.Tools) == 0:
		return "", "", misconfigured("the tracker's file names no command or no tool")
	}
	if program, home, err = r.locate(); err != nil {
		return "", "", err
	}
	if err := r.Sandbox.Check(ctx); err != nil {
		return "", "", misconfigured("the sandbox does not work here: %w", err)
	}
	return program, home, r.checkToken(ctx, cmp.Or(r.issueLimit, issueTime))
}

// serverProgram is the real path of the server's program. A bare name is found where a node's tools
// are, not on the daemon's PATH, which is whatever launchd gave it.
func serverProgram(name, cli, home string) (string, error) {
	var places []string
	switch rest, own := strings.CutPrefix(name, "~/"); {
	case own:
		places = []string{filepath.Join(home, rest)}
	case filepath.IsAbs(name):
		places = []string{name}
	default:
		for _, dir := range filepath.SplitList(searchPath(cli)) {
			places = append(places, filepath.Join(dir, name))
		}
	}
	for _, path := range places {
		path, err := filepath.EvalSymlinks(path)
		if err != nil {
			continue
		}
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && info.Mode()&0o111 != 0 {
			return path, nil
		}
	}
	return "", errors.New("the server's program is not found")
}

// readIssue makes the directory of the reading, runs it, and removes the directory once nothing of
// it runs. limit ends when the reading's time has.
func (r *Runtime) readIssue(ctx, limit context.Context, req tracker.Request, program, home string) (reading tracker.Reading) {
	server, err := serverProgram(req.Config.Command[0], program, home)
	if err != nil {
		return tracker.Reading{Outcome: tracker.NoServer}
	}
	id := issuePrefix + rand.Text()
	dir := filepath.Join(r.Data, "state", id)
	if err := errors.Join(os.MkdirAll(filepath.Dir(dir), 0o700), os.Mkdir(dir, 0o700)); err != nil {
		return refusal(ctx, misconfigured("the directory of the reading cannot be made: %w", err))
	}
	defer func() {
		if err := r.stop(context.WithoutCancel(ctx), id); err != nil {
			// What may still run may still write there, so the directory stays, and no issue is given.
			reading = tracker.Reading{Outcome: tracker.Refused, Usage: reading.Usage, Failure: executors.Failure{
				Kind: executors.Unknown, Message: short("not every process of the reading is proved stopped: " + err.Error()),
			}}
			return
		}
		// What stays of it the next reading removes.
		_ = removeState(dir)
	}()

	limits, config, err := r.layOutIssue(dir, id, req.Config, server, program, home, req.Closed)
	if err != nil {
		return refusal(ctx, misconfigured("%w", err))
	}
	return r.runIssue(ctx, limit, req, limits, config, program, home)
}

// layOutIssue makes the two places of the reading and the files the CLI is given: an empty tree, and
// a state directory with the server's setting and the prompt.
func (r *Runtime) layOutIssue(dir, id string, c tracker.Config, server, program, home string, closed []string) (limits workspace.Limits, config string, err error) {
	// The sandbox knows real paths only.
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		return limits, "", err
	}
	data, err := filepath.EvalSymlinks(r.Data)
	if err != nil {
		return limits, "", err
	}
	places, err := c.Places(home, data, server, closed)
	if err != nil {
		return limits, "", err
	}
	tree, state := filepath.Join(dir, "tree"), filepath.Join(dir, "state")
	for _, path := range []string{tree, state, filepath.Join(state, "tmp")} {
		if err := os.Mkdir(path, 0o700); err != nil {
			return limits, "", err
		}
	}
	// The server gets a short list of variables and these: the way out, which the sandbox names to
	// the CLI, and a place for temporary files.
	setting, err := json.Marshal(map[string]any{"mcpServers": map[string]any{trackerServer: map[string]any{
		"type": "stdio", "command": server, "args": append([]string{}, c.Command[1:]...), "timeout": 60000, "alwaysLoad": true,
		"env": map[string]string{"HTTPS_PROXY": "${HTTPS_PROXY}", "https_proxy": "${HTTPS_PROXY}", "NODE_USE_ENV_PROXY": "1", "TMPDIR": filepath.Join(state, "tmp")},
	}}})
	if err != nil {
		return limits, "", err
	}
	config = filepath.Join(state, "mcp.json")
	if err := os.WriteFile(config, setting, 0o600); err != nil {
		return limits, "", err
	}
	hosts := slices.Concat(r.hosts(), c.Hosts)
	slices.Sort(hosts)
	return workspace.Limits{
		Attempt: id, Tree: tree, State: state, Hosts: slices.Compact(hosts),
		Read: append([]string{ownDir(program, home), server}, places...),
	}, config, nil
}

// issueArguments are the CLI's for a reading. Unlike a node's, its permission checks are on: the
// server may have tools that write, and only the CLI stands between the model and them.
func issueArguments(model, config string, tools []string) []string {
	return []string{
		"-p", "--output-format", "stream-json", "--verbose", "--no-session-persistence", "--model", model,
		"--setting-sources", "", "--strict-mcp-config", "--mcp-config", config, "--disable-slash-commands",
		"--permission-mode", "dontAsk", "--tools", "", "--allowedTools", strings.Join(tools, ","), "--json-schema", tracker.Schema,
	}
}

// runIssue starts the CLI and follows it to the first of its end, an answer of its start that
// forbids going on, the caller giving up and the time running out. It returns once every process of
// the reading is stopped, or cannot be proved so, and its stream is read.
func (r *Runtime) runIssue(ctx, limit context.Context, req tracker.Request, limits workspace.Limits, config, program, home string) tracker.Reading {
	promptFile := filepath.Join(limits.State, "prompt.md")
	if err := os.WriteFile(promptFile, tracker.Prompt(req), 0o600); err != nil {
		return refusal(ctx, misconfigured("%w", err))
	}
	stdin, err := os.Open(promptFile)
	if err != nil {
		return refusal(ctx, misconfigured("%w", err))
	}
	defer stdin.Close()
	stdout, toStdout, err := os.Pipe()
	if err != nil {
		return refusal(ctx, misconfigured("%w", err))
	}
	defer stdout.Close()
	defer toStdout.Close()
	token, err := r.tokenFile(ctx)
	if err != nil {
		return refusal(ctx, err)
	}
	defer token.Close()

	stream := newIssueStream(req.Config.Tools, req.Number)
	// Stderr goes nowhere: it may quote the server.
	process, err := r.Sandbox.Start(ctx, limits, workspace.Command{
		Path: program, Args: issueArguments(req.Executor.Model, config, stream.allowed),
		Env: append(nodeEnv(program, home, limits.State), "MCP_TIMEOUT=30000", "CLAUDE_CODE_MCP_ALLOWLIST_ENV=1",
			"CLAUDE_CODE_DISABLE_ARTIFACT=1", tokenVariable+"=3"),
		Extra: []*os.File{token}, Stdin: stdin, Stdout: toStdout,
	})
	// Only the reading's processes may hold the writing end, so that the reading of it ends with them.
	_, _ = toStdout.Close(), token.Close()
	if err != nil {
		return refusal(ctx, misconfigured("the CLI cannot be started: %w", err))
	}

	read, ended := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(read)
		stream.read(stdout)
	}()
	go func() {
		defer close(ended)
		_ = process.Wait()
	}()
	var cancelled, late bool
	select {
	case <-ended:
	case <-stream.halt:
	case <-ctx.Done():
		cancelled = true
	case <-limit.Done():
		late = true
	}
	// The caller's deferred stop proves the end and says so; this one lets the stream end.
	if r.stop(context.WithoutCancel(ctx), limits.Attempt) == nil {
		select {
		case <-read:
		case <-time.After(10 * time.Second):
		}
	}
	// Ends a reading that somebody alive still holds open.
	_ = stdout.Close()
	<-read
	return stream.outcome(req, cancelled, late)
}

// issueStream reads the CLI's stream in memory alone: it holds the tracker's text, so nothing of it
// is written to disk or said in an event.
type issueStream struct {
	// tools are the named ones, allowed the names the CLI gives them.
	tools, allowed []string
	number         string
	// halt is closed once the start shows that the CLI must not go on.
	halt chan struct{}

	// The rest is written by read alone.
	started, junk, tooLong bool
	stopped                *tracker.Reading
	// calls are those of the named tools by their id: whether each asked for the issue by its number.
	calls   map[string]bool
	results []tracker.Result
	// open are the calls with no answer yet; lost says that an answer failed or was no text.
	open map[string]bool
	lost bool
	end  *issueEnding
}

type issueEnding struct {
	ending
	Answer json.RawMessage `json:"structured_output"`
}

func newIssueStream(tools []string, number string) *issueStream {
	s := &issueStream{tools: tools, number: number, halt: make(chan struct{}), calls: map[string]bool{}, open: map[string]bool{}}
	for _, tool := range tools {
		s.allowed = append(s.allowed, "mcp__"+trackerServer+"__"+tool)
	}
	return s
}

func (s *issueStream) read(from io.Reader) {
	eachLine(from, func(line []byte, long bool) {
		if long {
			s.junk = true
			return
		}
		s.understand(line)
	})
}

func (s *issueStream) understand(line []byte) {
	var event struct{ Type, Subtype string }
	if json.Unmarshal(line, &event) != nil {
		s.junk = true
		return
	}
	switch {
	case event.Type == "system" && event.Subtype == "init":
		s.init(line)
	case event.Type == "assistant" || event.Type == "user":
		s.message(line)
	case event.Type == "result":
		var end issueEnding
		if json.Unmarshal(line, &end) != nil {
			s.junk = true
			return
		}
		s.end = &end
	}
}

// init stops the CLI before it asks the model, as far as it can, when another server came in or
// the tracker's lacks what the file names.
func (s *issueStream) init(line []byte) {
	var init struct {
		Tools   []string
		Servers []struct{ Name, Status string } `json:"mcp_servers"`
	}
	if json.Unmarshal(line, &init) != nil {
		s.junk = true
		return
	}
	s.started = true
	stop := func(reading tracker.Reading) {
		if s.stopped == nil {
			s.stopped = &reading
			close(s.halt)
		}
	}
	connected := false
	for _, server := range init.Servers {
		if server.Name != trackerServer {
			stop(tracker.Reading{Outcome: tracker.Refused, Failure: executors.Failure{
				Kind: executors.Configuration, Message: "the CLI brought in another MCP server than the tracker's",
			}})
			return
		}
		connected = server.Status == "connected"
	}
	if !connected {
		stop(tracker.Reading{Outcome: tracker.NoServer})
		return
	}
	for i, name := range s.allowed {
		if !slices.Contains(init.Tools, name) {
			stop(tracker.Reading{Outcome: tracker.NoTool, Tool: s.tools[i]})
			return
		}
	}
}

// message notes the calls of the named tools and takes what they gave.
func (s *issueStream) message(line []byte) {
	var said struct {
		Message struct{ Content json.RawMessage }
	}
	var blocks []struct {
		Type, ID, Name string
		UseID          string          `json:"tool_use_id"`
		Failed         bool            `json:"is_error"`
		Input          json.RawMessage `json:"input"`
		Content        json.RawMessage `json:"content"`
	}
	// A message of the CLI's own may be a plain string.
	if json.Unmarshal(line, &said) != nil || json.Unmarshal(said.Message.Content, &blocks) != nil {
		return
	}
	for _, b := range blocks {
		switch {
		case b.Type == "tool_use" && slices.Contains(s.allowed, b.Name):
			s.calls[b.ID] = tracker.Names(b.Input, s.number)
			s.open[b.ID] = true
		case b.Type == "tool_result":
			named, ours := s.calls[b.UseID]
			if !ours {
				continue
			}
			delete(s.open, b.UseID)
			given, whole := texts(b.Content)
			s.lost = s.lost || b.Failed || !whole
			for _, text := range given {
				switch {
				case tooBig(text):
					s.tooLong = true
				case !b.Failed:
					s.results = append(s.results, tracker.Result{Text: text, Named: named})
				}
			}
		}
	}
}

// texts are those of a tool result, which is a string or a list of blocks, and whether they are all of it.
func texts(content json.RawMessage) (all []string, whole bool) {
	var one string
	if json.Unmarshal(content, &one) == nil {
		return []string{one}, true
	}
	var blocks []struct{ Type, Text string }
	whole = json.Unmarshal(content, &blocks) == nil
	for _, b := range blocks {
		if b.Type == "text" {
			all = append(all, b.Text)
		} else {
			whole = false
		}
	}
	return all, whole
}

// tooBig reports a result the CLI did not give the model whole. It puts a notice in place of the
// text, naming a file the step has no tool to read, or, where a picture came with the text, cuts it
// and says so in a block after. Either counts as a success to the model.
func tooBig(text string) bool {
	return strings.HasPrefix(text, "Error: result (") && strings.Contains(text, "exceeds maximum allowed tokens") ||
		strings.HasPrefix(strings.TrimSpace(text), "[OUTPUT TRUNCATED - exceeded")
}

// failures are Reel's own words for a run the CLI or the provider failed.
var failures = map[executors.ErrorKind]string{
	executors.Authentication: "the provider refused the token of Claude Code's nodes: " + howToSaveIt,
	executors.ProviderLimit:  "the provider's limit is reached: read the issue later",
	executors.Network:        "the provider could not be reached: check the network and read the issue again",
	executors.Unknown:        "the run failed: read the issue again",
	executors.Crash:          "the CLI ended without saying how the run ended: read the issue again",
}

func (s *issueStream) outcome(req tracker.Request, cancelled, late bool) tracker.Reading {
	failed := func(kind executors.ErrorKind) tracker.Reading {
		return tracker.Reading{Outcome: tracker.Refused, Failure: executors.Failure{Kind: kind, Message: failures[kind]}}
	}
	var reading tracker.Reading
	// A turn that ended well stays ended, whatever was asked of the process afterwards.
	finished := s.end != nil && !s.end.IsError
	switch {
	case s.stopped != nil:
		reading = *s.stopped
	case cancelled && !finished:
		reading = tracker.Reading{Outcome: tracker.Stopped}
	case late && !finished:
		reading = tracker.Reading{Outcome: tracker.TimedOut}
	case s.end == nil && s.junk:
		reading = tracker.Reading{Outcome: tracker.Malformed}
	case s.end == nil:
		reading = failed(executors.Crash)
	case s.end.IsError:
		reading = failed(s.end.kind())
	case s.tooLong:
		reading = tracker.Reading{Outcome: tracker.TooLong}
	case !s.started || len(s.end.Answer) == 0:
		reading = tracker.Reading{Outcome: tracker.Malformed}
	default:
		reading = tracker.Check(s.end.Answer, req, s.results)
		if s.lost || s.junk || len(s.open) > 0 {
			reading.Issue.Answers = ""
		}
	}
	var end *ending
	if s.end != nil {
		end = &s.end.ending
		reading.Denied = len(end.Denials) > 0
	}
	reading.Usage = usage(end)
	return reading
}
