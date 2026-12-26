// Package claudecode runs attempts with the Claude Code CLI inside a sandbox. Everything that
// comes back from it is untrusted data.
package claudecode

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/secrets"
	"github.com/fapost-reel/reel/domain/workspace"
)

// Runtime runs attempts with Claude Code on the person's subscription, with a token saved for
// nodes and never the person's own login. The CLI's own permission checks are off, so the sandbox
// is the only boundary and nothing runs without it.
type Runtime struct {
	Sandbox workspace.Sandbox
	// Containers runs the checks of a project that lives in a container, nil where none is run.
	// Its Stop has to be part of Sandbox's, so that whatever stops an attempt stops both.
	Containers workspace.Containers
	// Tampered is told the files that git runs or Reel reads which changed while checks ran in a
	// container, before the attempt ends; repository is the project's folder.
	Tampered func(ctx context.Context, repository string, files []string) error
	// Secrets hold the token the CLI runs on.
	Secrets secrets.Store
	// Data is Reel's directory: an attempt's state and stream are kept under it, and the records of
	// green runs.
	Data string
	// Program is the CLI's name or path; "claude" when empty.
	Program string
	// Read are places a node may read besides those the CLI itself needs. One that is not there is
	// left out of the attempt.
	Read []string
	// HomeTools opens the tools of the person's home folder that a request names, nil where none is.
	HomeTools workspace.HomeShelf
	// OwnPorts gives the ports of this machine that Reel listens on, none while they are not all
	// known. An open project's checks run closed until then.
	OwnPorts func() []int
	// Timeout bounds an attempt, 45 minutes when zero.
	Timeout time.Duration
	// Hosts are what a node reaches, api.anthropic.com when empty.
	Hosts []string
	// Now is the clock of events and of the token's age.
	Now func() time.Time

	// slots hold the one attempt whose open checks run, under "", and the one whose checks run in a
	// container, under its id.
	// guarding are the attempts of this process whose guarded files are written down.
	guarding sync.Map
	slotsMu  sync.Mutex
	slots    map[string]chan struct{}

	// reading is the one reading of an issue that goes.
	reading readings
	// asking keeps one question for the version of a program at a time.
	asking sync.Mutex

	// Set only by tests.
	// home stands for the person's home.
	home string
	// build stands for the running Reel in the key of a green run.
	build     string
	grace     time.Duration
	streamCap int
	// atLeast is the least time git has to take a result, a minute when zero.
	atLeast time.Duration
	// checksLimit bounds the checks of an attempt, checksTime when zero.
	checksLimit time.Duration
	// issueLimit bounds the reading of an issue, issueTime when zero.
	issueLimit time.Duration
	// programLimit bounds the question for the version of a program, programTime when zero.
	programLimit time.Duration
	// look is how often a conversation is looked at for its result, resultLook when zero.
	look time.Duration
}

var (
	_ executors.Runtime  = (*Runtime)(nil)
	_ executors.Salvager = (*Runtime)(nil)
	_ executors.Gates    = (*Runtime)(nil)
	_ executors.Talker   = (*Runtime)(nil)
)

// Capabilities says what an attempt reports and that it can be stopped.
func (*Runtime) Capabilities(context.Context) (executors.Capabilities, error) {
	return executors.Capabilities{Usage: true, Cost: true, Cancel: true}, nil
}

// Error is why an attempt was not started. It unwraps to what caused it.
type Error struct {
	Failure executors.Failure
	cause   error
}

func (e *Error) Error() string { return "claudecode: " + e.Failure.Message }

// Fault is why, for executors.FailureOf.
func (e *Error) Fault() executors.Failure { return e.Failure }

// Unwrap keeps errors.Is at work on the cause.
func (e *Error) Unwrap() error { return e.cause }

func refused(kind executors.ErrorKind, format string, args ...any) error {
	cause := fmt.Errorf(format, args...)
	return &Error{executors.Failure{Kind: kind, Message: short(cause.Error())}, cause}
}

func misconfigured(format string, args ...any) error {
	return refused(executors.Configuration, format, args...)
}

func unauthenticated(format string, args ...any) error {
	return refused(executors.Authentication, format, args...)
}

// ended tells a refusal that only came of the caller giving up: that says nothing about how
// Reel is set up.
func ended(ctx context.Context, err error) error {
	if err != nil && ctx.Err() != nil {
		return refused(executors.Cancelled, "the start was cancelled: %w", ctx.Err())
	}
	return err
}

var (
	plainID    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
	plainModel = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._\[\]-]*$`)
	commitHash = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)

	// An input's kind becomes part of a file name, and the output's the name of the result.
	inputKinds  = []artifacts.Kind{artifacts.Brief, artifacts.Specification, artifacts.Change, artifacts.Verification, artifacts.Knowledge, artifacts.Plan, artifacts.PlanCheck, artifacts.Review, artifacts.Questions, artifacts.Answers, artifacts.Findings, artifacts.Classification, artifacts.Discovery, artifacts.Design, artifacts.Refusal, artifacts.Alternatives}
	outputKinds = []artifacts.Kind{artifacts.Specification, artifacts.Change, artifacts.Verification, artifacts.Knowledge, artifacts.Plan, artifacts.PlanCheck, artifacts.Review, artifacts.Classification, artifacts.Discovery, artifacts.Design, artifacts.Alternatives}
)

// Validate refuses an attempt that could not run to its end. Its error is an *Error.
func (r *Runtime) Validate(ctx context.Context, req executors.Request) error {
	_, _, err := r.check(ctx, req)
	return ended(ctx, err)
}

// check is Validate, returning the program that would run and the person's home.
func (r *Runtime) check(ctx context.Context, req executors.Request) (program, home string, err error) {
	switch {
	case !slices.Contains(outputKinds, req.Output):
		return "", "", misconfigured("no stage writes a %q", req.Output)
	case slices.ContainsFunc(req.Inputs, func(in executors.Input) bool { return !slices.Contains(inputKinds, in.Kind) }):
		return "", "", misconfigured("an input is of no known kind")
	case len(req.Instruction) == 0 || artifacts.Digest(req.Instruction) != req.InstructionVersion:
		return "", "", misconfigured("the instruction is not the text of the request's instruction version")
	case !commitHash.MatchString(req.BaseCommit):
		return "", "", misconfigured("the base commit is not a full hash")
	}
	if _, err := r.open(req.Tools); err != nil {
		return "", "", misconfigured("%w", err)
	}
	return r.ready(ctx, req.Attempt, req.Executor, req.Tree, r.timeout())
}

// open checks the tools a person allowed as they lie now. One that cannot be opened ends the attempt
// rather than being left out: a check would find another version, or none.
func (r *Runtime) open(tools []workspace.HomeTool) (folders []workspace.HomeFolder, err error) {
	for _, tool := range tools {
		if r.HomeTools == nil {
			return nil, fmt.Errorf("this Reel opens no tool of the home folder, and %s is allowed", tool)
		}
		folder, err := r.HomeTools.Open(tool)
		if err != nil {
			return nil, fmt.Errorf("the version %s of %s that is allowed for this project cannot be used: %w: choose another in Settings",
				tool.Version, tool.Manager, err)
		}
		folders = append(folders, folder)
	}
	return folders, nil
}

// ready is what every start asks of this computer: an executor this runtime runs, a tree, the
// program, a working sandbox and a token that lives as long as need.
func (r *Runtime) ready(ctx context.Context, attempt string, executor executors.Executor, tree string, need time.Duration) (program, home string, err error) {
	switch {
	case slices.ContainsFunc(r.Read, func(path string) bool { return !filepath.IsAbs(path) }):
		return "", "", misconfigured("a readable place is not an absolute path")
	case r.Sandbox == nil || !filepath.IsAbs(r.Data):
		return "", "", misconfigured("the runtime has no sandbox or no data directory")
	case r.Secrets == nil:
		return "", "", misconfigured("the runtime has no store of secrets")
	case !plainID.MatchString(attempt):
		return "", "", misconfigured("the attempt has no plain id")
	case executor.Runtime != "claude-code" || executor.Provider != "subscription":
		return "", "", misconfigured("this runtime runs claude-code on a subscription, not %s on %s", executor.Runtime, executor.Provider)
	case !plainModel.MatchString(executor.Model):
		return "", "", misconfigured("the executor names no model")
	case !filepath.IsAbs(tree):
		return "", "", misconfigured("the tree is not an absolute path")
	}
	if info, err := os.Stat(filepath.Join(tree, ".git")); err != nil || !info.IsDir() {
		return "", "", misconfigured("the tree is no repository with its own .git directory")
	}
	if program, home, err = r.locate(); err != nil {
		return "", "", err
	}
	if err := r.Sandbox.Check(ctx); err != nil {
		return "", "", misconfigured("the sandbox does not work here: %w", err)
	}
	return program, home, r.checkToken(ctx, need)
}

// locate finds the person's home and the program that would run.
func (r *Runtime) locate() (program, home string, err error) {
	if home, err = r.homeDir(); err != nil || !filepath.IsAbs(home) {
		return "", "", misconfigured("the home directory is not known")
	}
	name := r.Program
	if name == "" {
		name = "claude"
	}
	if program, err = exec.LookPath(name); err == nil {
		program, err = filepath.EvalSymlinks(program)
	}
	if err == nil {
		program, err = filepath.Abs(program)
	}
	if err != nil {
		// The home is known all the same, for a question that needs no CLI.
		return "", home, misconfigured("the program %s is not found", name)
	}
	return program, home, nil
}

// homeDir is the home of the person the runtime works for.
func (r *Runtime) homeDir() (string, error) {
	if r.home != "" {
		return r.home, nil
	}
	return homeDir()
}

func (r *Runtime) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

func (r *Runtime) timeout() time.Duration {
	if r.Timeout > 0 {
		return r.Timeout
	}
	return 45 * time.Minute
}

const (
	lineLimit   = 16 << 20
	resultLimit = 1 << 20
	patchLimit  = 10 << 20
	streamLimit = 100 << 20
	cutLine     = `{"type":"reel","note":"the stream was cut at the size limit"}` + "\n"
	longLine    = `{"type":"reel","note":"a line over the size limit was left out"}` + "\n"
)
