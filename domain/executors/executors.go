// Package executors is the contract between Reel and what runs an attempt
// (adr-20261221-an-executor-is-runtime-provider-and-model).
//
// A runtime may send any number of events and may not know a cost. It must end with exactly one
// result, name what actually ran, stop the whole process tree on cancel and report as unavailable
// what it does not know. It publishes no artifact, changes no status and never judges success by
// an exit code, which the result does not even carry.
package executors

import (
	"context"
	"errors"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/workspace"
)

// Executor is what runs a node.
type Executor struct{ Runtime, Provider, Model string }

// Reel is the runtime of the stages Reel carries out itself, without a model or an instruction.
const Reel = "reel"

// ErrorKind is why an attempt failed. The list is the ADR's.
type ErrorKind string

const (
	Configuration   ErrorKind = "configuration"
	Authentication  ErrorKind = "authentication"
	ProviderLimit   ErrorKind = "provider_limit"
	Network         ErrorKind = "network"
	Timeout         ErrorKind = "timeout"
	Crash           ErrorKind = "crash"
	Permission      ErrorKind = "permission"
	MalformedOutput ErrorKind = "malformed_output"
	MissingArtifact ErrorKind = "missing_artifact"
	Validation      ErrorKind = "validation"
	Cancelled       ErrorKind = "cancelled"
	Unknown         ErrorKind = "unknown"
)

// Capabilities is what a runtime can report and do.
type Capabilities struct{ Usage, Cost, Cancel bool }

// Input is one artifact handed to a stage.
type Input struct {
	Kind    artifacts.Kind
	Content []byte
}

// Request is everything a runtime is told about an attempt.
type Request struct {
	// Attempt is the id the attempt's processes, files and stream are kept under.
	Attempt  string
	Executor Executor
	Stage    string
	// Instruction is the text the agent is told, InstructionVersion its digest.
	InstructionVersion string
	Instruction        []byte
	// Language is what the agent is told of languages after the instruction: those the person chose and
	// how the repository names its work, nil for nothing. It is of the moment, so it is no part of the
	// pinned instruction.
	Language []byte
	// Knowledge is what the stage is told about the project.
	Knowledge []byte
	Inputs    []Input
	// Output is what the stage writes; it may write questions instead.
	Output artifacts.Kind
	// Tree is where the attempt works, BaseCommit is what its change is counted from.
	Tree, BaseCommit string
	// Run is whose attempt it is. Only a stage of Reel's own looks at it; no agent is told.
	Run RunInfo
	// Checks has the runtime run the project's checks before the agent, and write their verdict
	// itself; nil leaves them to the agent.
	Checks *Checks
	// Hooks has the runtime run the project's scripts of the stage's gate, nil where there are none.
	Hooks *Hooks
	// Tools are the versions in the person's home folder that they let the project's runs read, by name.
	// The runtime opens them where it runs an agent, a check or a script, and refuses the attempt when
	// one is not there.
	Tools []workspace.HomeTool
}

// Hooks are the project's scripts at one gate, as the team's file at the run's base commit has them.
type Hooks struct {
	// Gate is "ready", "consolidate" or "ship", Paths its scripts and All those of every gate.
	Gate       string
	Paths, All []string
	// Limit bounds each script, 0 for none. Shown is how it is written, Note says that what was
	// written is not read.
	Limit       time.Duration
	Shown, Note string
	// Waived are the reasons a person set aside a script of the gate with, by its path.
	Waived map[string]string
	// Documents are the task's documents under Jig's names, for a script to read.
	Documents map[string][]byte
}

// Checks is what the team's file says of the checks, at the run's base commit.
type Checks struct {
	// Profiles are Jig's profiles, generic first; FullRun is verify.full_run, "local" or "ci".
	Profiles []string
	FullRun  string
	// Stacks is the stage's mark: every module of Reel's and the layers of extends run.
	Stacks bool
	// Inert is the stage's mark: the plan of the checks is told, and a change no check reads passes.
	Inert bool
	// Access is what the project lets the checks reach beside their tree, "closed" or "open", as it
	// stood when the attempt began; "" for a run begun before a project said so. ToCI says that
	// somebody waits for CI before the work is merged.
	Access string
	ToCI   bool
	// Seen are the names of the checks seen on the pull requests of the project, which a criterion left
	// to CI may name.
	Seen []string
	// Covers is the stage's mark: covers and requires count, and a shell library narrows by function.
	Covers bool
	// Proves is the stage's mark: the tests of node, php and shell are proven too.
	Proves bool
	// Carries is the stage's mark: a green result is recorded and carried over an edit of documents.
	Carries bool
	// Compares is the stage's mark: a red package of go is tested again without the change.
	Compares bool
	// Evidence is what the verification is asked to prove of the tests, nil for nothing.
	Evidence *artifacts.Evidence
	// Place is where the checks run, as the project is set; the zero value is the sandbox of this
	// Mac, as for a run begun before Reel ran checks in containers.
	Place Place
}

// Place is where the checks of an attempt run.
type Place struct {
	// Kind is "" for the sandbox of this Mac and "container" for the project's container.
	Kind string
	// Digest is of the container a person allowed, "" while none was.
	Digest string
	// Why says why no checks can run there, where the lead knows it and the runtime cannot.
	Why string
}

// RunInfo is what a stage of Reel's own knows of the run.
type RunInfo struct {
	ID, Task string
	// Branch is what the run's work is sent under, "" for a run that started before Reel chose one.
	Branch string
	// Issue is the tracker's issue the work is sent with, "" when the run has none.
	Issue string
	// Repository is the project's main checkout, Account the login it is sent as.
	Repository, Account string
	StartedAt           time.Time
	// Given is when the tree stood ready, before the first run in it: a run may take over the tree of another.
	Given time.Time
	// Reach is where the run ends, never reach.Ask. Shown is the digest of the preview the person said
	// yes to, "" when nothing had to be shown: a stage that sends refuses to send anything else.
	Reach reach.Level
	Shown string
	// Notes are what a person who reads the sent work should know of the run's route.
	Notes []string
	// Deferred and Dismissed are the findings of review that were left, one line each.
	Deferred, Dismissed []string
	// Waived are the refusals of the project's scripts a person set aside, one line each.
	Waived []string
	// Wording is the title and text a person wrote for the pull request, nil for Reel's own.
	Wording *Wording
	// Release says that the work is a release's notes: it is sent only while the default branch holds
	// nothing after the base commit, and it says that they go that far.
	Release bool
}

// How long the title and the text of a pull request may be, in characters.
const (
	TitleLimit = 200
	TextLimit  = 60_000
)

// Wording is a person's title and text of a pull request. Over is the digest of Reel's own text they
// were written over: they stand for no other.
type Wording struct {
	Title string `json:"title"`
	Text  string `json:"text"`
	Over  string `json:"over"`
}

// Event is something a runtime saw while it worked. It is not the CLI's raw stream.
type Event struct {
	Type, Message string
	At            time.Time
}

// Status is how an attempt ended, as far as the runtime knows.
type Status string

const (
	Completed    Status = "completed"
	Failed       Status = "failed"
	Stopped      Status = "cancelled"
	Undetermined Status = "unknown"
)

// Failure says why an attempt did not complete.
type Failure struct {
	Kind    ErrorKind
	Message string
}

// Result is the one end of an attempt.
type Result struct {
	Status  Status
	Failure Failure
	// ResetsAt is when the provider said its limit is lifted, zero when it did not.
	ResetsAt time.Time
	// Model and RuntimeVersion are what actually ran, TreeHash is the tree it ran on.
	Model, RuntimeVersion, TreeHash string
	// Kind and Artifact are what the stage wrote: its output, or questions.
	Kind     artifacts.Kind
	Artifact []byte
	Usage    []journal.Measurement
	// CheckResults are how each check the attempt ran ended, the scripts of a gate included but for those
	// of ship's, whatever came of the attempt after them. None when it ran none, or was broken off before they ended.
	CheckResults []journal.CheckEnd
	// Checked says that the runtime was asked to run the checks of a profile that has some. Whoever
	// asked sets it, and no runtime does.
	Checked bool
	// Framed says that Reel was asked for checks, so the artifact of a verification begins with what Reel wrote.
	// Whoever asked sets it, and no runtime does.
	Framed bool
	// Returned says that a sending of unknown outcome came back by itself, so no git of it goes on. Of other processes it says nothing.
	// Whoever asked sets it, and no runtime does.
	Returned bool
	// Lost counts the events of the attempt that nobody recorded, nil when nobody counted them.
	Lost *int
}

// Unused is the usage of an attempt whose agent never started: there is nothing that could have been
// spent, which is not the same as a number nobody knows.
func Unused() []journal.Measurement {
	none := func(metric, unit string) journal.Measurement {
		return journal.Measurement{Metric: metric, Unit: unit, Source: "reel", Availability: journal.NotApplicable, MethodVersion: "1"}
	}
	return []journal.Measurement{
		none("tokens.input", "token"), none("tokens.output", "token"), none("tokens.cache_read", "token"),
		none("tokens.cache_write", "token"), none("cost", "usd"), none("time", "s"),
	}
}

// Runtime runs attempts with one agent CLI or a script.
type Runtime interface {
	Capabilities(context.Context) (Capabilities, error)
	Validate(context.Context, Request) error
	Start(context.Context, Request) (Execution, error)
}

// Execution is one started attempt.
type Execution interface {
	// Observe is closed when there is nothing more to see.
	Observe() <-chan Event
	Cancel(context.Context) error
	Result(context.Context) (Result, error)
}

// Gates is what the runtime of a stage without an agent asks to run the project's scripts.
type Gates interface {
	// Gate runs the scripts of the request's gate over its tree, in the sandbox, and returns when
	// every process of it is gone. ctx ends it at a cancel. Completed with no kind lets the gate go,
	// completed with a refusal says that it did not; emit is told what a person may want to see.
	Gate(ctx context.Context, req Request, emit func(kind, message string)) Result
	// Discard removes what a lost attempt left outside its tree.
	Discard(ctx context.Context, attempt string) error
}

// Salvager is what a runtime with trees offers a recovery. Nothing of the attempt runs any more.
type Salvager interface {
	// TreeHash names the tree of a request as it stands, the way an attempt names it before it
	// starts (the event "tree"). Git runs in the node's sandbox.
	TreeHash(context.Context, Request) (string, error)
	// Unfinished gives the patch from the base commit to a tree as it stands, as Talker does. It writes
	// nothing of the tree, and fails rather than give a patch with a known secret.
	Unfinished(context.Context, Request) ([]byte, error)
	// PutBack puts the tree back to the one TreeHash named, or leaves it as it was and says why: it
	// writes no file when it cannot keep what was ignored before, when a file that no record holds
	// stands in the way of one it would write, when the record does not hold byte for byte a file it
	// would change or remove, or when it cannot read what the files held. It finishes what it began
	// though ctx ends. It writes only in the tree and never in its .git, so only a tree Reel made is
	// given to it.
	PutBack(ctx context.Context, req Request, hash string) error
	// Discard removes what a lost attempt left outside its tree. One that left nothing is no error.
	Discard(ctx context.Context, attempt string) error
}

// Listing is a tree as it stands.
type Listing struct {
	// Tree is its hash, the one TreeHash gives.
	Tree string
	// Files are those that differ from the base commit, by their path: the mode and the hash of each
	// as it stands, zeros for one that was removed.
	Files map[string]string
}

// Lister is what a runtime with trees offers a look at a run that is paused. Nothing of the run works
// in the tree meanwhile.
type Lister interface {
	// TreeFiles lists the tree of a request, whose Attempt names whatever it keeps and runs. Git runs
	// in the node's sandbox, ignored files are left out and nothing is left behind.
	TreeFiles(context.Context, Request) (Listing, error)
}

// FailureOf says why an attempt was not started: an error that knows (it has a method Fault) is
// believed, any other says nothing about what may still run.
func FailureOf(err error) Failure {
	var known interface{ Fault() Failure }
	if errors.As(err, &known) {
		return known.Fault()
	}
	return Failure{Kind: Unknown, Message: err.Error()}
}
