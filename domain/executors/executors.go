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
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
)

// Executor is what runs a node.
type Executor struct{ Runtime, Provider, Model string }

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
	// Knowledge is what the stage is told about the project.
	Knowledge []byte
	Inputs    []Input
	// Output is what the stage writes; it may write questions instead.
	Output artifacts.Kind
	// Tree is where the attempt works, BaseCommit is what its change is counted from.
	Tree, BaseCommit string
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
	// Model and RuntimeVersion are what actually ran, TreeHash is the tree it ran on.
	Model, RuntimeVersion, TreeHash string
	// Kind and Artifact are what the stage wrote: its output, or questions.
	Kind     artifacts.Kind
	Artifact []byte
	Usage    []journal.Measurement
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
