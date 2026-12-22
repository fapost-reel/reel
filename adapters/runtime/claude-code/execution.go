package claudecode

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/workspace"
)

type attempt struct {
	runtime *Runtime
	request executors.Request
	program string
	home    string
	limits  workspace.Limits
	// root is the state directory, opened before the node ran: what it did to the path since
	// does not move it.
	root   *os.Root
	stream *transcript

	// events is never waited on: what does not fit while nobody reads is dropped.
	events    chan executors.Event
	cancelled chan struct{}
	once      sync.Once
	done      chan struct{}
	// Both are written before done is closed.
	result  executors.Result
	stopErr error
}

func (a *attempt) emit(kind, message string) {
	select {
	case a.events <- executors.Event{Type: kind, Message: message, At: a.runtime.now()}:
	default:
	}
}

// Start validates the attempt itself, so that nothing starts unchecked.
//
// Its error is an *Error. Of kind unknown it wraps workspace.ErrAlive: a process of the attempt
// may still run and the state directory is kept. Every other kind means that nothing runs:
// cancelled when ctx ended (it wraps ctx's error), validation when git cannot take the tree,
// which an earlier attempt may have left so, and configuration or authentication (there is no token
// to run on) otherwise.
func (r *Runtime) Start(ctx context.Context, req executors.Request) (executors.Execution, error) {
	program, home, err := r.check(ctx, req)
	if err != nil {
		return nil, ended(ctx, err)
	}
	a := &attempt{
		runtime: r, request: req, program: program, home: home,
		events: make(chan executors.Event, 1024), cancelled: make(chan struct{}), done: make(chan struct{}),
	}
	state, err := a.prepare()
	if err != nil {
		return nil, ended(ctx, misconfigured("%w", err))
	}
	err = a.launch(ctx, state)
	if err == nil {
		return a, nil
	}
	if stopErr := a.stop(); stopErr != nil {
		_ = a.root.Close()
		return nil, refused(executors.Unknown, "%w: %w, after the start failed: %w", workspace.ErrAlive, stopErr, err)
	}
	a.clean()
	var refusal *Error
	if errors.As(err, &refusal) {
		return nil, ended(ctx, refusal)
	}
	if errors.Is(err, errTree) {
		return nil, ended(ctx, refused(executors.Validation, "%w", err))
	}
	return nil, ended(ctx, misconfigured("%w", err))
}

// prepare makes the state directory of the attempt. One that exists belongs to an attempt that
// ran already.
func (a *attempt) prepare() (state string, err error) {
	data := a.runtime.Data
	for _, dir := range []string{"state", "streams"} {
		if err := os.MkdirAll(filepath.Join(data, dir), 0o700); err != nil {
			return "", err
		}
	}
	// The sandbox knows real paths only.
	if data, err = filepath.EvalSymlinks(data); err != nil {
		return "", err
	}
	tree, err := filepath.EvalSymlinks(a.request.Tree)
	if err != nil {
		return "", err
	}
	state = filepath.Join(data, "state", a.request.Attempt)
	if err := os.Mkdir(state, 0o700); err != nil {
		return "", err
	}
	if a.root, err = os.OpenRoot(state); err != nil {
		return "", err
	}
	a.limits = a.runtime.limits(a.request.Attempt, a.program, a.home, tree, state)
	return state, nil
}

// clean removes the state directory; no process of the node is left.
func (a *attempt) clean() {
	_ = a.root.Close()
	if err := removeState(a.limits.State); err != nil {
		a.emit("state", short("the state directory stayed: "+err.Error()))
	}
}

// removeState removes a state directory whose processes are gone. A node, or a tool such as Go's
// module cache, may leave directories nobody can empty and files flagged as unchangeable. Links are
// passed over: both calls would follow them.
func removeState(state string) error {
	_ = filepath.WalkDir(state, func(path string, d fs.DirEntry, _ error) error {
		if d != nil && d.Type()&fs.ModeSymlink == 0 {
			clearFlags(path)
			// A directory is met before it is read, so one that could not be read is read after this.
			if d.IsDir() {
				_ = os.Chmod(path, 0o700)
			}
		}
		return nil
	})
	return os.RemoveAll(state)
}

func (a *attempt) launch(ctx context.Context, state string) error {
	for _, dir := range []string{"in", "out", "tmp", filepath.Dir(loginFile)} {
		if err := a.root.Mkdir(dir, 0o700); err != nil {
			return err
		}
	}
	if err := a.root.WriteFile(loginFile, loginText(a.program), 0o600); err != nil {
		return err
	}
	var inputs []string
	for i, in := range a.request.Inputs {
		name := fmt.Sprintf("in/%d-%s.md", i+1, in.Kind)
		if err := a.root.WriteFile(name, in.Content, 0o600); err != nil {
			return err
		}
		inputs = append(inputs, filepath.Join(state, name))
	}
	if err := a.root.WriteFile("prompt.md", prompt(a.request, state, inputs), 0o600); err != nil {
		return err
	}
	// The hash of the tree as it was is what a recovery compares it with.
	before, _, err := a.snapshot(ctx)
	if err != nil {
		return err
	}
	a.result.TreeHash = before
	a.emit("tree", before)

	saved, err := os.OpenFile(filepath.Join(a.runtime.Data, "streams", a.request.Attempt+".jsonl"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	a.stream = &transcript{emit: a.emit, file: saved, room: a.runtime.streamCap}
	if a.stream.room == 0 {
		a.stream.room = streamLimit
	}
	stdin, err := a.root.Open("prompt.md")
	if err != nil {
		return errors.Join(err, saved.Close())
	}
	defer stdin.Close()
	stdout, toStdout, err := os.Pipe()
	if err != nil {
		return errors.Join(err, saved.Close())
	}
	stderr, toStderr, err := os.Pipe()
	if err != nil {
		return errors.Join(err, saved.Close(), stdout.Close(), toStdout.Close())
	}
	token, err := a.runtime.tokenFile(ctx)
	if err != nil {
		return errors.Join(err, saved.Close(), stdout.Close(), toStdout.Close(), stderr.Close(), toStderr.Close())
	}
	// The variable and the file are the CLI's alone: git gets neither.
	process, err := a.runtime.Sandbox.Start(ctx, a.limits, workspace.Command{
		Path: a.program, Args: arguments(a.request.Executor.Model, filepath.Join(state, "out")),
		Env:   append(nodeEnv(a.program, a.home, state), tokenVariable+"=3"),
		Extra: []*os.File{token}, Stdin: stdin, Stdout: toStdout, Stderr: toStderr,
	})
	// Only the node's processes may hold the writing ends, so that the reading ends with them, and
	// the token.
	_, _, _ = toStdout.Close(), toStderr.Close(), token.Close()
	if err != nil {
		return errors.Join(err, saved.Close(), stdout.Close(), stderr.Close())
	}
	go a.supervise(process, stdout, stderr)
	return nil
}

// supervise follows the process to the one end of the attempt. Every process is stopped before
// anything the node wrote is read.
func (a *attempt) supervise(process workspace.Process, stdout, stderr *os.File) {
	defer close(a.done)
	defer close(a.events)

	read := make(chan struct{})
	var complaint []byte
	go func() {
		defer close(read)
		var drained sync.WaitGroup
		drained.Go(func() {
			complaint, _ = io.ReadAll(io.LimitReader(stderr, 4<<10))
			_, _ = io.Copy(io.Discard, stderr)
		})
		a.stream.read(stdout)
		drained.Wait()
	}()
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		_ = process.Wait()
	}()

	var cancelled, late bool
	until := time.Now().Add(a.runtime.timeout())
	limit := time.NewTimer(time.Until(until))
	defer limit.Stop()
	select {
	case <-ended:
	case <-a.cancelled:
		cancelled = true
	case <-limit.C:
		late = true
	}
	if cancelled || late {
		grace := a.runtime.grace
		if grace == 0 {
			grace = 5 * time.Second
		}
		_ = process.Interrupt()
		select {
		case <-ended:
		case <-time.After(grace):
		}
	}
	a.stopErr = a.stop()
	if a.stopErr == nil {
		select {
		case <-read:
		case <-time.After(10 * time.Second):
		}
	}
	// Ends a reading that somebody alive still holds open.
	_, _ = stdout.Close(), stderr.Close()
	<-read
	_ = a.stream.file.Close()

	a.result = a.outcome(cancelled, late, until, string(complaint))
	// What may still be running may still be writing there.
	if a.stopErr == nil {
		a.clean()
	}
}

func (a *attempt) stop() error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return a.runtime.Sandbox.Stop(ctx, a.request.Attempt)
}

// Observe is closed when the attempt has ended.
func (a *attempt) Observe() <-chan executors.Event { return a.events }

// Cancel returns nil when the attempt has ended and none of its processes is left. One that had
// completed already stays completed.
func (a *attempt) Cancel(ctx context.Context) error {
	a.once.Do(func() { close(a.cancelled) })
	select {
	case <-a.done:
		return a.stopErr
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Result waits for the attempt to end.
func (a *attempt) Result(ctx context.Context) (executors.Result, error) {
	select {
	case <-a.done:
		return a.result, nil
	case <-ctx.Done():
		return executors.Result{}, ctx.Err()
	}
}
