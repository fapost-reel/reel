package nodes

import (
	"context"
	"errors"
	"fmt"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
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

// Knowledge is what a stage of a run is told about the project, as of the run's base commit.
func (e *Engine) Knowledge(ctx context.Context, run string) ([]byte, error) {
	var r Run
	var p Project
	if err := e.Store.Read(ctx, func(tx Tx) (err error) {
		if r, err = tx.Run(run); err != nil {
			return err
		}
		p, err = tx.Project(r.Project)
		return err
	}); err != nil {
		return nil, err
	}
	files, err := e.Source.Knowledge(ctx, p.Path, r.BaseCommit)
	if err != nil {
		return nil, err
	}
	return knowledge.Build(files), nil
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
