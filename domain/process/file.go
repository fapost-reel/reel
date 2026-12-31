package process

import (
	"errors"

	"github.com/fapost-reel/reel/domain/executors"
)

// ErrInvalid reports a process no run may start on. The message names the file and the field.
var ErrInvalid = errors.New("invalid process")

// Where the two layers of the process are, as errors name them.
const (
	DefaultPath     = "Reel's default process.yaml"
	ProjectPath     = ".reel/process.yaml"
	InstructionsDir = ".reel/instructions"
)

// File is one decoded process file, a layer of the process. A nil field is absent from the file,
// which is not the same as a zero in it.
type File struct {
	Schema *int `yaml:"schema"`
	// Autopilot is kept only to say where its one field went.
	Autopilot *struct {
		Parallel *int `yaml:"parallel"`
	} `yaml:"autopilot"`
	Executor    *ExecutorFile        `yaml:"executor"`
	MaxAttempts *int                 `yaml:"max_attempts"`
	Stages      map[string]StageFile `yaml:"stages"`
	Routes      map[string][]string  `yaml:"routes"`
	// Board is the team's board. It is no part of the process and is read apart, so that a fault in it
	// stops no run.
	Board any `yaml:"board"`
	// Channel is the channel of the team, read apart as the board is.
	Channel any `yaml:"channel"`
}

// StageFile is what a file says about one stage.
type StageFile struct {
	Inputs      []string      `yaml:"inputs"`
	Output      *string       `yaml:"output"`
	Executor    *ExecutorFile `yaml:"executor"`
	MaxAttempts *int          `yaml:"max_attempts"`
	ActsOutside *bool         `yaml:"acts_outside"`
	// Signal makes the stage an external one, which has no other field.
	Signal *string `yaml:"signal"`
}

// ExecutorFile names an executor. It is overridden whole, so all three parts are required.
type ExecutorFile struct {
	Runtime  string `yaml:"runtime"`
	Provider string `yaml:"provider"`
	Model    string `yaml:"model"`
}

func (e ExecutorFile) executor() executors.Executor {
	return executors.Executor{Runtime: e.Runtime, Provider: e.Provider, Model: e.Model}
}

// Process is what a project's runs follow at one commit.
type Process struct {
	// Routes are the routes in full, Depths the same classes at the other depths.
	Routes Routes
	Depths map[Depth]Routes
	// Unclassed is the route of a run whose task has no class yet. It is in no class of Routes.
	Unclassed Route
	// Release is the route of a run that prepares a release: Reel's own names and words over the
	// project's stages. Where those do not make it, it is empty and ReleaseWhy says why.
	Release    Route
	ReleaseWhy string
	// ReleaseAgain is the shorter route of a release whose notes are written again.
	ReleaseAgain Route
	// Instructions are the assembled texts of the stages, each under its version.
	Instructions map[string][]byte
	// ProjectExecutors are the stages whose executor the project's own file named. A person is told of
	// it, and it is part of no route.
	ProjectExecutors map[string]bool
}
