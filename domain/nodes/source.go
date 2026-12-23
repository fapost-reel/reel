package nodes

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/knowledge"
	"github.com/fapost-reel/reel/domain/process"
)

// Instruction is the text a node's agent is told: the one its run pinned, whatever Reel and the
// project say by now.
func (e *Engine) Instruction(ctx context.Context, node string) ([]byte, error) {
	var n Node
	if err := e.Store.Read(ctx, func(tx Tx) (err error) {
		n, err = tx.Node(node)
		return err
	}); err != nil {
		return nil, err
	}
	if !artifacts.IsDigest(n.InstructionVersion) {
		return nil, fmt.Errorf("%w: the node has no instruction, its version is %q", ErrNotFound, n.InstructionVersion)
	}
	return e.Content.Get(ctx, n.InstructionVersion)
}

// Told is what a stage of a run is told about the project, and what the choice of it went by.
type Told struct {
	Text           []byte
	Stage          string
	Files, Domains []string
	Given          []knowledge.Given
}

// Knowledge is what a stage of a run is told about the project: the documents of the run's base
// commit that Jig would have it read, for the files its inputs speak of and the domains its task
// names now. Knowledge that cannot be chosen from is knowledge.ErrInvalid.
func (e *Engine) Knowledge(ctx context.Context, run, stage string, inputs []executors.Input) (Told, error) {
	told := Told{Stage: stage}
	var r Run
	var p Project
	if err := e.Store.Read(ctx, func(tx Tx) (err error) {
		if r, err = tx.Run(run); err != nil {
			return err
		}
		p, err = tx.Project(r.Project)
		return err
	}); err != nil {
		return told, err
	}
	base, err := e.Source.Knowledge(ctx, p.Path, r.BaseCommit)
	if err != nil {
		return told, err
	}
	// The files of a task whose folder is gone name no domain.
	task, err := e.Tasks.Read(p.Path, r.Task)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return told, err
	}
	told.Domains = task.Domains
	s, _ := r.Route.Stage(stage)
	told.Files = touched(base.Tree, s.Output, inputs)
	chosen, err := knowledge.Resolve(base, knowledge.Selectors{Stage: stage, Files: told.Files, Domains: told.Domains})
	if err != nil {
		return told, err
	}
	told.Text, told.Given = knowledge.Request(base, chosen)
	return told, nil
}

// touched are the files a stage is about: those of the change it is given. Without one, and for a
// stage that writes the change, also those its brief and specification name.
func touched(tree map[string]knowledge.File, output artifacts.Kind, inputs []executors.Input) []string {
	var files []string
	changed := false
	for _, in := range inputs {
		if in.Kind != artifacts.Change {
			continue
		}
		if c, err := artifacts.ParseChange(in.Content); err == nil {
			changed = true
			files = append(files, artifacts.ChangedPaths(c.Patch)...)
		}
	}
	if !changed || output == artifacts.Change {
		for _, in := range inputs {
			if in.Kind == artifacts.Brief || in.Kind == artifacts.Specification {
				files = append(files, knowledge.Named(tree, string(in.Content))...)
			}
		}
	}
	slices.Sort(files)
	return slices.Compact(files)
}

// Gave records what an attempt was given: what the choice went by, then one line for each document
// handed to it whole, with its hash and the reason.
func (e *Engine) Gave(ctx context.Context, attempt string, told Told) error {
	// A name with a line break would read as a line of the record.
	written := func(name string) string {
		if strings.ContainsFunc(name, unicode.IsControl) {
			return strconv.Quote(name)
		}
		return name
	}
	list := func(items []string) string {
		names := make([]string, len(items))
		for i, item := range items {
			names[i] = written(item)
		}
		return cmp.Or(strings.Join(names, ", "), "none")
	}
	said := []string{fmt.Sprintf("stage: %s; files: %s; domains: %s", told.Stage, list(told.Files), list(told.Domains))}
	for _, g := range told.Given {
		said = append(said, g.Object+"\t"+written(g.Path)+"\t"+written(g.Reason))
	}
	return e.write(ctx, journal.Reel, func(c *change) error {
		a, err := c.Attempt(attempt)
		if err != nil {
			return err
		}
		n, err := c.Node(a.Node)
		if err != nil {
			return err
		}
		r, err := c.Run(n.Run)
		if err != nil {
			return err
		}
		return c.event(attemptScope(&r, &n, &a), "knowledge.given", strings.Join(said, "\n"))
	})
}

// Process is a project's process at a commit.
func (e *Engine) Process(ctx context.Context, project, commit string) (process.Process, error) {
	p, err := e.project(ctx, project)
	if err != nil {
		return process.Process{}, err
	}
	return e.Source.Process(ctx, p.Path, commit)
}

// keepInstructions keeps the text of every stage of a route under its version, before the
// transaction that names it.
func (e *Engine) keepInstructions(ctx context.Context, p process.Process, route process.Route) error {
	for _, s := range route.Stages {
		// Reel's own stage tells nobody anything.
		if s.Executor.Runtime == executors.Reel {
			continue
		}
		text, ok := p.Instructions[s.InstructionVersion]
		if !ok || artifacts.Digest(text) != s.InstructionVersion {
			return fmt.Errorf("%w: the stage %s has no instruction of the version %q", process.ErrInvalid, s.Name, s.InstructionVersion)
		}
		kept, err := e.Content.Put(ctx, text)
		if err != nil {
			return err
		}
		// A node names its text by the version, so the text has to be found under it.
		if kept != s.InstructionVersion {
			return fmt.Errorf("%w: the instruction of the stage %s was kept under another name, %q", ErrRefused, s.Name, kept)
		}
	}
	return nil
}

// higher is the route of a raised class, loaded before the transaction that may follow it: the
// source runs git, and a write transaction locks the database of every project. Neither field is
// set when the process has no route for the class.
type higher struct {
	route process.Route
	found bool
	// err is why the process could not be read.
	err error
}

// loadHigher reads the route of a raised class from the commit the run started from. A process
// that cannot be read is in the result and not an error, so that what the caller records is not
// lost with it.
func (e *Engine) loadHigher(ctx context.Context, root, commit string, class process.Class) (higher, error) {
	p, err := e.Source.Process(ctx, root, commit)
	if err != nil {
		return higher{err: err}, nil
	}
	route, ok := p.Routes[class]
	if !ok {
		return higher{}, nil
	}
	if err := route.Validate(); err != nil {
		return higher{err: err}, nil
	}
	switch err := e.keepInstructions(ctx, p, route); {
	case errors.Is(err, process.ErrInvalid):
		return higher{err: err}, nil
	case err != nil:
		return higher{}, err
	}
	return higher{route: route, found: true}, nil
}
