package claudecode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/creack/pty"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/workspace"
)

// The files of a conversation in its state directory. What the result holds, the instruction says.
const (
	openingFile = "in/1-opening.md"
	briefFile   = "out/brief.json"
	refusedFile = "in/brief-refused.md"
	// configDir is the CLI's own directory for this conversation alone.
	configDir = "claude"
)

const (
	// resultLook is how often Reel looks for the result while the agent works.
	resultLook = 500 * time.Millisecond
	// The size of the terminal until the page says its own.
	startCols, startRows = 100, 30
	// firstLine starts the conversation: the CLI would wait for the person otherwise.
	firstLine = "Read the opening text, then let us talk about the task."
)

type conversation struct {
	attempt *attempt
	check   func(context.Context, []byte) error
	master  *os.File
	notices chan string
	closing chan struct{}
	closeIt sync.Once
	done    chan struct{}
	// Written before done is closed.
	result, seen, judged []byte
	// stateErr is why the state directory stayed.
	err, stopErr, stateErr error
	said                   string
	// mu keeps a change of the size off a terminal that is closed.
	mu     sync.Mutex
	closed bool
}

// Talk starts the CLI in a terminal for a person to talk with, bound as the CLI of a stage is: the
// same limits, the token on its descriptor and no instruction of the project or the person.
func (r *Runtime) Talk(ctx context.Context, t executors.Talk) (executors.Conversation, error) {
	program, home, err := r.ready(ctx, t.Attempt, t.Executor, t.Tree, executors.ConversationLimit)
	if err != nil {
		return nil, ended(ctx, err)
	}
	a := &attempt{
		runtime: r, request: executors.Request{Attempt: t.Attempt, Executor: t.Executor, Tree: t.Tree},
		program: program, home: home,
		events: make(chan executors.Event, 1), cancelled: make(chan struct{}), done: make(chan struct{}),
	}
	// The opening becomes a file the agent reads.
	if kinds := artifacts.FindSecrets(t.Opening); len(kinds) > 0 {
		return nil, misconfigured("the opening text holds a secret: %s", strings.Join(kinds, ", "))
	}
	state, err := a.prepare()
	if err != nil {
		return nil, ended(ctx, misconfigured("%w", err))
	}
	c := &conversation{
		attempt: a, check: t.Check, notices: make(chan string, 8), closing: make(chan struct{}), done: make(chan struct{}),
	}
	process, err := c.launch(ctx, state, t)
	if err != nil {
		if c.master != nil {
			_ = c.master.Close()
		}
		return nil, a.abandon(ctx, err)
	}
	go c.follow(process)
	return c, nil
}

// launch lays out the state directory and starts the CLI on a terminal of its own.
func (c *conversation) launch(ctx context.Context, state string, t executors.Talk) (workspace.Process, error) {
	a := c.attempt
	if err := a.layOut(); err != nil {
		return nil, err
	}
	// The CLI would greet a new directory and ask whether the tree is to be trusted.
	config, err := json.Marshal(map[string]any{
		"hasCompletedOnboarding": true, "theme": "dark",
		"projects": map[string]any{a.limits.Tree: map[string]any{"hasTrustDialogAccepted": true}},
	})
	if err != nil {
		return nil, err
	}
	err = errors.Join(
		a.root.Mkdir(configDir, 0o700),
		a.root.WriteFile(configDir+"/.claude.json", config, 0o600),
		a.root.WriteFile(openingFile, t.Opening, 0o600),
		a.root.WriteFile("prompt.md", talkPrompt(t.Instruction, state), 0o600),
	)
	if err != nil {
		return nil, err
	}
	master, slave, err := pty.Open()
	if err != nil {
		return nil, err
	}
	// Only the CLI's processes may hold the other end, so that the reading ends with them.
	defer slave.Close()
	c.master = master
	if err := c.Resize(startCols, startRows); err != nil {
		return nil, err
	}
	token, err := a.runtime.tokenFile(ctx)
	if err != nil {
		return nil, err
	}
	defer token.Close()
	return a.runtime.Sandbox.Start(ctx, a.limits, workspace.Command{
		Path: a.program, Args: talkArguments(t.Executor.Model, state), Env: talkEnv(a.program, a.home, state),
		Extra: []*os.File{token}, Stdin: slave, Stdout: slave, Stderr: slave, Terminal: true,
	})
}

// talkArguments end with the first line. --tools takes several values, so another flag stands
// between it and the line. There is no --add-dir, which a stage has for its output: the CLI in a
// terminal asks the person whether they trust such a directory, and with its permission checks off
// it writes there without.
func talkArguments(model, state string) []string {
	return append(confined(model),
		// The CLI's warning about the mode would stand before the first line.
		"--settings", `{"skipDangerousModePermissionPrompt":true}`,
		"--tools", tools,
		"--append-system-prompt-file", filepath.Join(state, "prompt.md"), firstLine)
}

// talkEnv is a node's, for a terminal. The CLI keeps no history of what was said, reads no
// instruction file or memory, and leaves the screen and the title of the page's terminal alone.
func talkEnv(program, home, state string) []string {
	return override(append(nodeEnv(program, home, state), tokenVariable+"=3"),
		"TERM=xterm-256color", "CLAUDE_CONFIG_DIR="+filepath.Join(state, configDir),
		"CLAUDE_CODE_SKIP_PROMPT_HISTORY=1", "CLAUDE_CODE_DISABLE_CLAUDE_MDS=1", "CLAUDE_CODE_DISABLE_AUTO_MEMORY=1",
		"CLAUDE_CODE_DISABLE_ALTERNATE_SCREEN=1", "CLAUDE_CODE_DISABLE_TERMINAL_TITLE=1")
}

// talkPrompt is the instruction, then the files of this conversation.
func talkPrompt(instruction []byte, state string) []byte {
	return fmt.Appendf(nil, "%s\n\n## This conversation\n\nThe opening text: %s\nResult file: %s\n"+
		"When Reel cannot take the result, it says why in: %s\n", bytes.TrimRight(instruction, "\n"),
		filepath.Join(state, openingFile), filepath.Join(state, briefFile), filepath.Join(state, refusedFile))
}

// follow waits for the end of the conversation: the agent's own, the taking of its result or a
// Close. Every process is stopped before the state directory is removed.
func (c *conversation) follow(process workspace.Process) {
	defer close(c.done)
	exited := make(chan struct{})
	go func() {
		_ = process.Wait()
		close(exited)
	}()
	every := c.attempt.runtime.look
	if every == 0 {
		every = resultLook
	}
	look := time.NewTicker(every)
	defer look.Stop()
	for {
		select {
		case <-c.closing:
			c.end(false)
			return
		case <-exited:
			c.end(true)
			return
		case <-look.C:
			if c.taken() {
				c.end(true)
				return
			}
		}
	}
}

// taken looks at the result while the agent lives and says whether it can be taken. Only the reason
// why not leaves this reading: the result itself is read again after the stop.
func (c *conversation) taken() bool {
	content, err := c.brief()
	if err != nil {
		if err.Error() != c.said {
			c.said = err.Error()
			c.refuse(c.said)
		}
		return false
	}
	c.said = ""
	// One that changed since the last look may still be written.
	if content == nil || !bytes.Equal(content, c.seen) {
		c.seen = content
		return false
	}
	if bytes.Equal(content, c.judged) {
		return false
	}
	c.judged = content
	if err := c.judge(content); err != nil {
		c.refuse(err.Error())
		return false
	}
	return true
}

// brief is the result file as it stands, nil when there is none.
func (c *conversation) brief() ([]byte, error) {
	content, err := c.attempt.readResult(briefFile)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return content, err
}

func (c *conversation) judge(content []byte) error {
	if kinds := artifacts.FindSecrets(content); len(kinds) > 0 {
		return fmt.Errorf("the brief holds a secret: %s", strings.Join(kinds, ", "))
	}
	if c.check == nil {
		return nil
	}
	return c.check(context.Background(), content)
}

// refuse tells the person, and the agent in a file, why the result was not taken. The agent may
// have put anything in the file's place: what is there is removed, never opened.
func (c *conversation) refuse(why string) {
	// The file is there before the person is told.
	defer func() {
		select {
		case c.notices <- why:
		default:
		}
	}()
	_ = c.attempt.root.Remove(refusedFile)
	file, err := c.attempt.root.OpenFile(refusedFile, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return
	}
	_, _ = file.WriteString(why + "\n")
	_ = file.Close()
}

// end stops every process and, when read is set, takes the result nobody can write any more.
func (c *conversation) end(read bool) {
	if c.stopErr = c.attempt.stop(); c.stopErr != nil {
		_ = c.attempt.root.Close()
		if read {
			c.err = errors.New("a process of the agent may still run, so its brief was not read")
		}
		return
	}
	defer func() {
		c.attempt.clean()
		if _, err := os.Lstat(c.attempt.limits.State); !errors.Is(err, fs.ErrNotExist) {
			c.stateErr = errors.New("the state directory of a conversation could not be removed")
		}
	}()
	if !read {
		return
	}
	content, err := c.brief()
	if err == nil && content != nil {
		err = c.judge(content)
	}
	if err != nil {
		c.err = fmt.Errorf("the agent's brief could not be read: %w", err)
		return
	}
	c.result = content
}

// Read gives what the agent wrote to its terminal, and io.EOF once no process holds it.
func (c *conversation) Read(p []byte) (int, error) {
	n, err := c.master.Read(p)
	// What Linux answers where macOS answers with the end.
	if errors.Is(err, syscall.EIO) {
		err = io.EOF
	}
	return n, err
}

// Write types into the agent's terminal.
func (c *conversation) Write(p []byte) (int, error) { return c.master.Write(p) }

// Resize tells the agent the size of the page's terminal.
func (c *conversation) Resize(cols, rows int) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return os.ErrClosed
	}
	return pty.Setsize(c.master, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
}

// Notices are why a result was not taken.
func (c *conversation) Notices() <-chan string { return c.notices }

// Done is closed when the conversation has ended.
func (c *conversation) Done() <-chan struct{} { return c.done }

// Result waits for the end of the conversation.
func (c *conversation) Result() ([]byte, error) {
	<-c.done
	return c.result, c.err
}

// Close stops the agent and returns nil once none of its processes and files is left.
func (c *conversation) Close(ctx context.Context) error {
	c.closeIt.Do(func() {
		close(c.closing)
		// A process waits at its exit until what it wrote is read, and nobody may be reading.
		go func() { _, _ = io.Copy(io.Discard, c) }()
	})
	select {
	case <-c.done:
	case <-ctx.Done():
		return fmt.Errorf("claudecode: %w: %w", workspace.ErrAlive, ctx.Err())
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.closed {
		c.closed = true
		_ = c.master.Close()
	}
	if c.stopErr != nil {
		return fmt.Errorf("claudecode: %w: %w", workspace.ErrAlive, c.stopErr)
	}
	return c.stateErr
}

// Left names the conversations whose state directory is still there.
func (r *Runtime) Left(context.Context) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(r.Data, "state"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	var names []string
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), executors.ConversationPrefix) {
			names = append(names, entry.Name())
		}
	}
	return names, err
}
