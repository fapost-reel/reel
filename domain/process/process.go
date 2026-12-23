// Package process holds the routes a task can take: which stages, what each reads and writes, and
// the instructions of the stages. It builds them from a process file and its overrides; an adapter
// decodes the YAML.
package process

import (
	"fmt"
	"slices"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
)

// Class is the risk class of a task, T0 to T4. A higher class compares greater.
type Class string

const (
	T0 Class = "T0"
	T1 Class = "T1"
	T2 Class = "T2"
	T3 Class = "T3"
	T4 Class = "T4"
)

// Valid reports whether c is one of the five classes.
func (c Class) Valid() bool { return slices.Contains([]Class{T0, T1, T2, T3, T4}, c) }

// Ship is the stage that sends a run's work away. Reel carries it out itself, with no model and no
// instruction, and a stage has the runtime executors.Reel if and only if it has this name.
const Ship = "ship"

// Stage is one step of a route.
type Stage struct {
	Name string
	// Inputs are the kinds of artifacts the stage is given, and nothing else reaches it.
	Inputs             []artifacts.Kind
	Output             artifacts.Kind
	MaxAttempts        int
	Executor           executors.Executor
	InstructionVersion string
	// ActsOutside marks a stage that changes something beyond its tree, such as a push. Such a
	// stage is never retried by itself.
	ActsOutside bool
}

// Route is the ordered stages of a class. A run keeps a copy of it, so a later change of the
// process does not reach a run that has started.
type Route struct {
	Class Class
	// Depth is "" for a route taken in full.
	Depth   Depth
	Version string
	Stages  []Stage
}

// Routes are the routes of a project by class.
type Routes map[Class]Route

// Stage returns the stage of that name and its place in the route, or -1.
func (r Route) Stage(name string) (Stage, int) {
	for i, s := range r.Stages {
		if s.Name == name {
			return s, i
		}
	}
	return Stage{}, -1
}

// Validate refuses a route a run could not follow to its end.
func (r Route) Validate() error {
	// A run may have no class yet; an unknown one is a mistake.
	if r.Class != "" && !r.Class.Valid() || r.Version == "" || len(r.Stages) == 0 {
		return fmt.Errorf("process: a route needs a class, a version and stages, got class %q", r.Class)
	}
	// A run hands the brief to its first stage whatever the stage says it reads.
	if !slices.Contains(r.Stages[0].Inputs, artifacts.Brief) {
		return fmt.Errorf("process: the first stage %s has to read the brief", r.Stages[0].Name)
	}
	made := []artifacts.Kind{artifacts.Brief}
	for i, s := range r.Stages {
		if _, first := r.Stage(s.Name); s.Name == "" || first != i {
			return fmt.Errorf("process: the stage name %q is empty or repeated", s.Name)
		}
		if (s.Name == Ship) != (s.Executor.Runtime == executors.Reel) {
			return fmt.Errorf("process: the stage %s: the runtime %q is the stage %s's and no other's", s.Name, executors.Reel, Ship)
		}
		// Its address becomes a link, which no agent may choose.
		if s.Output == artifacts.PullRequest && s.Name != Ship {
			return fmt.Errorf("process: the stage %s cannot write a %s: only %s opens one", s.Name, s.Output, Ship)
		}
		// What is sent cannot be taken back, so nothing follows it that could fail the run.
		if s.Name == Ship && i != len(r.Stages)-1 {
			return fmt.Errorf("process: the stage %s has to be last", Ship)
		}
		if s.MaxAttempts < 1 {
			return fmt.Errorf("process: the stage %s allows no attempt", s.Name)
		}
		// The brief is the person's: a stage that wrote one would not be read by the next.
		if slices.Contains([]artifacts.Kind{"", artifacts.Brief, artifacts.Questions, artifacts.Answers}, s.Output) {
			return fmt.Errorf("process: the stage %s cannot have the output %q", s.Name, s.Output)
		}
		for _, in := range s.Inputs {
			if !slices.Contains(made, in) {
				return fmt.Errorf("process: the stage %s reads a %s that no earlier stage writes", s.Name, in)
			}
		}
		made = append(made, s.Output)
	}
	return r.sendsWhatWasVerified()
}

// sendsWhatWasVerified refuses a route whose last stage sends work and could not send it, or would
// send a change that nothing verified.
func (r Route) sendsWhatWasVerified() error {
	ship, at := r.Stage(Ship)
	if at < 0 {
		return nil
	}
	for _, kind := range []artifacts.Kind{artifacts.Brief, artifacts.Change, artifacts.Verification, artifacts.Knowledge} {
		if !slices.Contains(ship.Inputs, kind) {
			return fmt.Errorf("process: the stage %s has to read a %s", Ship, kind)
		}
	}
	for _, s := range slices.Backward(r.Stages) {
		switch s.Output {
		case artifacts.Verification:
			return nil
		case artifacts.Change:
			return fmt.Errorf("process: the stage %s changes the work after its verification, and %s would send that", s.Name, Ship)
		}
	}
	return nil
}
