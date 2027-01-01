// Package process holds the routes a task can take: which stages, what each reads and writes, and
// the instructions of the stages. It builds them from a process file and its overrides; an adapter
// decodes the YAML.
package process

import (
	"errors"
	"fmt"
	"slices"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/external"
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

// Classify is the stage that judges the class of a task with none.
const Classify = "classify"

// Ship is the stage that sends a run's work away. Reel carries it out itself, with no model and no
// instruction, and a stage has the runtime executors.Reel if and only if it has this name.
const Ship = "ship"

// ReReview is the stage that reads a repair. No route lists it: Reel adds it to every route that
// writes a change.
const ReReview = "re-review"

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
	// stage is never retried without a look at what came of it.
	ActsOutside bool
	// Checks has Reel run the project's checks before the agent of such a stage, one that writes a
	// verification. A run begun before Reel ran them has it false.
	Checks bool
	// Evidence has such a stage asked for evidence that the work is ready: the tests of what can break,
	// and the records of the stages before it. A run begun before Reel asked it has it false.
	Evidence bool
	// Stacks has the checks of such a stage run every module of Reel's and the layers of extends. A run
	// begun before Reel did has it false.
	Stacks bool
	// Inert has the checks of such a stage pass a change that no check reads with one line, and tell
	// what will run before it does. A run begun before Reel did has it false.
	Inert bool
	// Access has the commands of such a stage's checks reach what the project's access lets them, and
	// a check the sandbox refused left to CI. A run begun before Reel did has it false.
	Access bool
	// Place has the checks of such a stage run where the project lives, in the container a person
	// allowed. A run begun before Reel ran checks in containers has it false.
	Place bool
	// Covers has the checks of such a stage hand a covered check to the profile that covers it, warn
	// of requires and narrow a shell library by its functions. A run begun before Reel did has it false.
	Covers bool
	// Proves has the checks of such a stage prove the risk tests of node, php and shell. A run begun
	// before Reel did has it false.
	Proves bool
	// Carries has the checks of such a stage carry a green result over an edit of documents. A run
	// begun before Reel did has it false.
	Carries bool
	// Compares has the checks of such a stage test a red package of go again without the change, and take one that was
	// red there for the same reason for blocked. A run begun before Reel did has it false.
	Compares bool
	// Grounds holds a verification of such a stage to say what its result rests on, and lets it say "unproven". A run
	// begun before Reel did has it false.
	Grounds bool
	// Named holds a row `unproven` or `ci` of such a stage to what the documents of the task named. A run begun
	// before Reel did has it false.
	Named bool
	// Hooks has the project's scripts guard such a stage, one that writes a verification, the
	// knowledge or a pull request. A run begun before Reel ran them has it false.
	Hooks bool
	// Settles has Reel judge the knowledge the stage wrote and fill in its own fields, before it is
	// published. A run begun before Reel did has it false.
	Settles bool
	// Knowledge has such a stage refuse work whose change binds a document that no stage was given. A
	// run begun before has it false.
	Knowledge bool
}

// Gate is the gate at which the project's scripts guard the stage, one of settings.Gates, or "".
func (s Stage) Gate() string {
	if !s.Hooks {
		return ""
	}
	switch s.Output {
	case artifacts.Verification:
		return "ready"
	case artifacts.Knowledge:
		return "consolidate"
	case artifacts.PullRequest:
		return "ship"
	}
	return ""
}

// Route is the ordered stages of a class. A run keeps a copy of it, so a later change of the
// process does not reach a run that has started.
type Route struct {
	Class Class
	// Depth is "" for a route taken in full.
	Depth   Depth
	Version string
	Stages  []Stage
	// ReReview is the zero stage in a route without one, such as that of a run begun before there
	// were any repairs.
	ReReview Stage
	// External are the stages that happen outside Reel after Ship. No reader of Stages meets them.
	External []external.Stage
	// NoKnowledge marks Reel's own route that writes the notes of a release again: it writes no
	// knowledge and ship asks for none. No file of a project sets it.
	NoKnowledge bool `json:",omitempty"`
}

// Routes are the routes of a project by class.
type Routes map[Class]Route

// Stage returns the stage of that name and its place in the route, or -1. The reader of a repair
// stands behind the last review, or else behind the last change.
func (r Route) Stage(name string) (Stage, int) {
	for i, s := range r.Stages {
		if s.Name == name {
			return s, i
		}
	}
	if name != ReReview || !r.HasReReview() {
		return Stage{}, -1
	}
	at := r.last(artifacts.Review)
	if at < 0 {
		at = r.last(artifacts.Change)
	}
	return r.ReReview, at
}

// last is the place of the last stage that writes the kind, or -1.
func (r Route) last(kind artifacts.Kind) int {
	for i, s := range slices.Backward(r.Stages) {
		if s.Output == kind {
			return i
		}
	}
	return -1
}

// madeByChange are the kinds there are once the first change is written. A repair may be read right
// then, so its reader is promised no more.
func (r Route) madeByChange() []artifacts.Kind {
	made := []artifacts.Kind{artifacts.Brief}
	for _, s := range r.Stages {
		made = append(made, s.Output)
		if s.Output == artifacts.Change {
			break
		}
	}
	return made
}

// Gated reports whether a design of this route waits for a person's yes before anything is
// changed: a route of T3 or T4 with a design before its first change.
func (r Route) Gated() bool {
	if r.Class != T3 && r.Class != T4 {
		return false
	}
	for _, s := range r.Stages {
		switch s.Output {
		case artifacts.Design:
			return true
		case artifacts.Change:
			return false
		}
	}
	return false
}

// Startable refuses a route of T3 or T4 that would write a change nobody said yes to: one that
// lacks a document of its gate before its first change, or with a change written by a stage that
// does not read the design. It is no part of Validate, for a project keeps its other classes and
// the runs it has started.
func (r Route) Startable() error {
	if r.Class != T3 && r.Class != T4 {
		return nil
	}
	for _, s := range r.Stages {
		if s.Output != artifacts.Change {
			continue
		}
		if missing := r.unwritten(); missing != "" {
			return fmt.Errorf("process: the route of %s writes a change and has no %s before it: a person says yes to the %s first", r.Class, missing, r.gateTexts())
		}
		if !slices.Contains(s.Inputs, artifacts.Design) {
			return fmt.Errorf("process: in the route of %s the stage %s does not read the design that a person said yes to", r.Class, s.Name)
		}
	}
	return nil
}

// gated are the documents a person says yes to before anything of the class is changed.
func (r Route) gated() []artifacts.Kind {
	if r.Class == T4 {
		return []artifacts.Kind{artifacts.Specification, artifacts.Alternatives, artifacts.Design}
	}
	return []artifacts.Kind{artifacts.Design}
}

// gateTexts names them.
func (r Route) gateTexts() string {
	if r.Class == T4 {
		return "specification, the alternatives and a design"
	}
	return "design"
}

// unwritten is the first of them that no stage writes before the first change, or "".
func (r Route) unwritten() artifacts.Kind {
	first := slices.IndexFunc(r.Stages, func(s Stage) bool { return s.Output == artifacts.Change })
	for _, kind := range r.gated() {
		if !slices.ContainsFunc(r.Stages[:max(first, 0)], func(s Stage) bool { return s.Output == kind }) {
			return kind
		}
	}
	return ""
}

// Writes reports whether a stage of the route writes the kind.
func (r Route) Writes(kind artifacts.Kind) bool {
	return slices.ContainsFunc(r.Stages, func(s Stage) bool { return s.Output == kind })
}

// HasReReview reports whether a repair made on this route is read again.
func (r Route) HasReReview() bool { return r.ReReview.Name != "" }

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
		if _, first := r.Stage(s.Name); s.Name == "" || first != i || s.Name == ReReview && r.HasReReview() {
			return fmt.Errorf("process: the stage name %q is empty or repeated", s.Name)
		}
		if err := s.runs(); err != nil {
			return err
		}
		// Its address becomes a link, which no agent may choose.
		if s.Output == artifacts.PullRequest && s.Name != Ship {
			return fmt.Errorf("process: the stage %s cannot write a %s: only %s opens one", s.Name, s.Output, Ship)
		}
		// What is sent cannot be taken back, so nothing follows it that could fail the run.
		if s.Name == Ship && i != len(r.Stages)-1 {
			return fmt.Errorf("process: the stage %s has to be last", Ship)
		}
		// Its run has a class already, and nothing would follow the answer.
		if s.Output == artifacts.Classification && r.Class != "" {
			return fmt.Errorf("process: the stage %s writes a %s, which only a run with no class does", s.Name, s.Output)
		}
		// The brief is the person's, the findings and a refusal are Reel's: a stage that wrote one would
		// not be read by the next.
		if slices.Contains([]artifacts.Kind{"", artifacts.Brief, artifacts.Questions, artifacts.Answers, artifacts.Findings, artifacts.Refusal, artifacts.Conflict}, s.Output) {
			return fmt.Errorf("process: the stage %s cannot have the output %q", s.Name, s.Output)
		}
		if err := s.reads(made); err != nil {
			return err
		}
		made = append(made, s.Output)
	}
	if s := r.ReReview; r.HasReReview() {
		if s.Name != ReReview || s.Output != artifacts.Review {
			return fmt.Errorf("process: the stage %s writes a %s, got the stage %q with the output %q", ReReview, artifacts.Review, s.Name, s.Output)
		}
		if !slices.Contains(s.Inputs, artifacts.Change) {
			return fmt.Errorf("process: the stage %s has to read a %s", ReReview, artifacts.Change)
		}
		if err := errors.Join(s.runs(), s.reads(r.madeByChange())); err != nil {
			return err
		}
	}
	if err := r.endsOutside(); err != nil {
		return err
	}
	return r.sendsWhatWasVerified()
}

// endsOutside refuses external stages that would never begin, or that the journal could not tell
// apart: its events name a stage by its name alone.
func (r Route) endsOutside() error {
	if _, at := r.Stage(Ship); at < 0 && len(r.External) > 0 {
		return fmt.Errorf("process: the stage %s waits for what %s opens, and the route has no %s", r.External[0].Name, Ship, Ship)
	}
	for i, s := range r.External {
		_, inside := r.Stage(s.Name)
		first := slices.IndexFunc(r.External, func(other external.Stage) bool { return other.Name == s.Name })
		if s.Name == "" || inside >= 0 || first != i {
			return fmt.Errorf("process: the stage name %q is empty or repeated", s.Name)
		}
		if !s.Signal.Known() {
			return fmt.Errorf("process: the stage %s waits for %q, which is no signal", s.Name, s.Signal)
		}
	}
	return nil
}

// runs refuses a stage that nothing could run.
func (s Stage) runs() error {
	if (s.Name == Ship) != (s.Executor.Runtime == executors.Reel) {
		return fmt.Errorf("process: the stage %s: the runtime %q is the stage %s's and no other's", s.Name, executors.Reel, Ship)
	}
	if s.MaxAttempts < 1 {
		return fmt.Errorf("process: the stage %s allows no attempt", s.Name)
	}
	return nil
}

// reads refuses a stage with an input that is not among those made.
func (s Stage) reads(made []artifacts.Kind) error {
	for _, in := range s.Inputs {
		if !slices.Contains(made, in) {
			return fmt.Errorf("process: the stage %s reads a %s that no earlier stage writes", s.Name, in)
		}
	}
	return nil
}

// sendsWhatWasVerified refuses a route whose last stage sends work and could not send it, or would
// send a change that nothing verified.
func (r Route) sendsWhatWasVerified() error {
	ship, at := r.Stage(Ship)
	if at < 0 {
		return nil
	}
	for _, kind := range []artifacts.Kind{artifacts.Brief, artifacts.Change, artifacts.Verification, artifacts.Knowledge} {
		if kind == artifacts.Knowledge && r.NoKnowledge {
			continue
		}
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
