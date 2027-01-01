package claudecode

import (
	"cmp"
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
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/verify"
	"github.com/fapost-reel/reel/domain/workspace"
)

type attempt struct {
	runtime *Runtime
	request executors.Request
	program string
	home    string
	limits  workspace.Limits
	// tools are the folders of the chosen tools of the home folder, and bins where their programs are
	// found, which layOut sets.
	tools []workspace.HomeFolder
	bins  []string
	// root is the state directory, opened before the node ran: what it did to the path since
	// does not move it.
	root   *os.Root
	stream *transcript
	// alternates are folders of objects git reads beside the tree's own, set for a put-back.
	alternates []string

	// events is never waited on: what does not fit while nobody reads is dropped.
	events    chan executors.Event
	cancelled chan struct{}
	once      sync.Once
	done      chan struct{}
	// report is what the checks said, nil for an attempt without them.
	report *verify.Report
	// ran are how the checks and scripts of the attempt ended, for its result.
	ran []journal.CheckEnd
	// Both are written before done is closed.
	result  executors.Result
	stopErr error
	// mu keeps an event off a channel that is closed, which over says.
	mu   sync.Mutex
	over bool
	// lost counts the events that did not fit, under mu.
	lost int
	// told are the refusals of the sandbox that were told.
	told sync.Map
}

// refusals is what the sandbox tells of a name it kept from a command: each sentence of it is told
// once in an attempt.
func (a *attempt) refusals(tell func(why string)) func(host, why string) {
	return func(_, why string) {
		if _, told := a.told.LoadOrStore(why, true); !told {
			tell(why)
		}
	}
}

func (a *attempt) emit(kind, message string) {
	// The sandbox's proxy tells of a refusal from a goroutine of its own, which may come after the end.
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.over {
		return
	}
	select {
	case a.events <- executors.Event{Type: kind, Message: message, At: a.runtime.now()}:
	default:
		a.lost++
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
	if err = a.launch(ctx, state); err != nil {
		return nil, a.abandon(ctx, err)
	}
	return a, nil
}

// abandon ends an attempt that did not start and says why it did not.
func (a *attempt) abandon(ctx context.Context, err error) error {
	if stopErr := a.stop(); stopErr != nil {
		_ = a.root.Close()
		return refused(executors.Unknown, "%w: %w, after the start failed: %w", workspace.ErrAlive, stopErr, err)
	}
	a.clean()
	var refusal *Error
	if errors.As(err, &refusal) {
		return ended(ctx, refusal)
	}
	if errors.Is(err, errTree) {
		return ended(ctx, refused(executors.Validation, "%w", err))
	}
	return ended(ctx, misconfigured("%w", err))
}

// prepare makes the state directory of the attempt. One that exists belongs to an attempt that
// ran already.
func (a *attempt) prepare() (state string, err error) {
	// As they lie now, and before anything of the attempt is made.
	folders, err := a.runtime.open(a.request.Tools)
	if err != nil {
		return "", err
	}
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
	a.tools = folders
	for _, f := range folders {
		a.limits.Tools = append(a.limits.Tools, f.Read...)
	}
	return state, nil
}

// background follows the attempt to its end, which closes what is watched.
func (a *attempt) background(follow func()) {
	go func() {
		defer close(a.done)
		defer func() {
			a.mu.Lock()
			defer a.mu.Unlock()
			a.over = true
			lost := a.lost
			a.result.Lost = &lost
			close(a.events)
		}()
		follow()
		// Here alone, however the attempt ended.
		a.result.CheckResults = a.ran
	}()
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

// launch starts the CLI, or the checks that come before it.
func (a *attempt) launch(ctx context.Context, state string) error {
	if err := a.layOut(); err != nil {
		return err
	}
	// Checks may write in the state directory, so the agent is briefed after them.
	if a.request.Checks == nil {
		if err := a.brief(""); err != nil {
			return err
		}
	}
	// The hash of the tree as it was is what a recovery compares it with.
	before, git, err := a.snapshot(ctx)
	if err != nil {
		return err
	}
	if err := a.closeIgnored(git); err != nil {
		return err
	}
	a.result.TreeHash = before
	// A stage with checks may need a person after a cut; the others keep the objects of their start
	// where taking the change does not remove them. Set aside before the tree is told to anybody.
	if a.request.Checks == nil {
		if err := a.root.Rename("git/objects", startObjects); err != nil {
			return err
		}
	}
	a.emit("tree", before)

	if a.request.Checks != nil {
		a.background(a.checkThenRun)
		return nil
	}
	node, err := a.startCLI(ctx)
	if err != nil {
		return err
	}
	a.background(func() { a.supervise(node) })
	return nil
}

// layOut makes the directories of the state directory and the start file of the node's shell.
func (a *attempt) layOut() error {
	for _, dir := range []string{"in", "out", "tmp", filepath.Dir(loginFile)} {
		if err := a.root.Mkdir(dir, 0o700); err != nil {
			return err
		}
	}
	var err error
	if a.bins, err = toolPath(a.root, a.limits.State, a.tools); err != nil {
		return err
	}
	return a.root.WriteFile(loginFile, loginText(a.program, a.bins...), 0o600)
}

// programDir is the folder of a state directory where a version that is one program is found by name.
const programDir = "bin"

// toolPath are the folders of the chosen tools for the PATH of a shell whose state directory lies at dir,
// which is its real path. A version that is one program, such as a PHP of Herd's, has no folder that
// could be opened alone: a link of its name is made for it in the state directory.
func toolPath(state *os.Root, dir string, folders []workspace.HomeFolder) (bins []string, err error) {
	for _, f := range folders {
		if f.Command == "" {
			bins = append(bins, f.Bin)
			continue
		}
		if err := state.Mkdir(programDir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
		if err := state.Symlink(f.Program, programDir+"/"+f.Command); err != nil {
			return nil, err
		}
		bins = append(bins, filepath.Join(dir, programDir))
	}
	return bins, nil
}

// brief writes what the CLI is told: the input artifacts, the output of the checks when Reel ran
// them, and the prompt.
func (a *attempt) brief(checks string) error {
	var inputs []string
	for i, in := range a.request.Inputs {
		name := fmt.Sprintf("in/%d-%s.md", i+1, in.Kind)
		if err := a.root.WriteFile(name, in.Content, 0o600); err != nil {
			return err
		}
		inputs = append(inputs, filepath.Join(a.limits.State, name))
	}
	log := ""
	if checks != "" {
		name := fmt.Sprintf("in/%d-checks.md", len(inputs)+1)
		if err := a.root.WriteFile(name, []byte(checks), 0o600); err != nil {
			return err
		}
		log = filepath.Join(a.limits.State, name)
	}
	return a.root.WriteFile("prompt.md", prompt(a.request, a.limits.State, inputs, log), 0o600)
}

// cli is the started CLI and the ends of its output.
type cli struct {
	process        workspace.Process
	stdout, stderr *os.File
}

func (a *attempt) startCLI(ctx context.Context) (cli, error) {
	saved, err := os.OpenFile(filepath.Join(a.runtime.Data, "streams", a.request.Attempt+".jsonl"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return cli{}, err
	}
	a.stream = &transcript{emit: a.emit, file: saved, room: a.runtime.streamCap}
	if a.stream.room == 0 {
		a.stream.room = streamLimit
	}
	stdin, err := a.root.Open("prompt.md")
	if err != nil {
		return cli{}, errors.Join(err, saved.Close())
	}
	defer stdin.Close()
	stdout, toStdout, err := os.Pipe()
	if err != nil {
		return cli{}, errors.Join(err, saved.Close())
	}
	stderr, toStderr, err := os.Pipe()
	if err != nil {
		return cli{}, errors.Join(err, saved.Close(), stdout.Close(), toStdout.Close())
	}
	token, err := a.runtime.tokenFile(ctx)
	if err != nil {
		return cli{}, errors.Join(err, saved.Close(), stdout.Close(), toStdout.Close(), stderr.Close(), toStderr.Close())
	}
	// The variable and the file are the CLI's alone: git and the checks get neither.
	process, err := a.runtime.Sandbox.Start(ctx, a.limits, workspace.Command{
		Path: a.program, Args: arguments(a.request.Executor.Model, filepath.Join(a.limits.State, "out")),
		Env:   append(a.env(), tokenVariable+"=3"),
		Extra: []*os.File{token}, Stdin: stdin, Stdout: toStdout, Stderr: toStderr,
		Refused: a.refusals(func(why string) { a.emit("network", why) }),
	})
	// Only the node's processes may hold the writing ends, so that the reading ends with them, and
	// the token.
	_, _, _ = toStdout.Close(), toStderr.Close(), token.Close()
	if err != nil {
		return cli{}, errors.Join(err, saved.Close(), stdout.Close(), stderr.Close())
	}
	return cli{process, stdout, stderr}, nil
}

// supervise follows the process to the one end of the attempt. Every process is stopped before
// anything the node wrote is read.
func (a *attempt) supervise(node cli) {
	process, stdout, stderr := node.process, node.stdout, node.stderr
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
		a.interrupt(process, ended)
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
	if a.stopErr == nil {
		a.guard()
	}
	// What may still be running may still be writing there.
	if a.stopErr == nil {
		a.clean()
	}
}

// interrupt asks the command to end and gives it a moment before it is killed with the rest.
func (a *attempt) interrupt(process workspace.Process, ended <-chan struct{}) {
	_ = process.Interrupt()
	select {
	case <-ended:
	case <-time.After(cmp.Or(a.runtime.grace, 5*time.Second)):
	}
}

func (a *attempt) stop() error {
	return a.runtime.stop(context.Background(), a.request.Attempt)
}

func (r *Runtime) stop(ctx context.Context, attempt string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return r.Sandbox.Stop(ctx, attempt)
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
