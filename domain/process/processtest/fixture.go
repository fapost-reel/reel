// Package processtest is a small process for tests of the domain, which cannot decode a process
// file. Product code does not import it.
package processtest

import (
	"context"
	"slices"

	a "github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/knowledge"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/settings"
)

// Instruction is the text of a stage in this fixture.
func Instruction(stage string) []byte { return []byte("# " + stage + "\n") }

// Route is the four stages of T1 under the given class.
func Route(class process.Class) process.Route {
	stage := func(name string, out a.Kind, in ...a.Kind) process.Stage {
		return process.Stage{
			Name: name, Inputs: in, Output: out, MaxAttempts: 2,
			Executor:           executors.Executor{Runtime: "claude-code", Provider: "subscription", Model: "sonnet"},
			InstructionVersion: a.Digest(Instruction(name)),
		}
	}
	return process.Route{Class: class, Version: string(class) + "/fixture", Stages: []process.Stage{
		stage("analyze", a.Specification, a.Brief),
		stage("implement", a.Change, a.Brief, a.Specification),
		stage("verify", a.Verification, a.Brief, a.Specification, a.Change),
		stage("consolidate", a.Knowledge, a.Brief, a.Specification, a.Change, a.Verification),
	}}
}

// Shipping is Route with Reel's own stage at its end.
func Shipping(class process.Class) process.Route {
	r := Route(class)
	r.Stages = append(r.Stages, process.Stage{
		Name: process.Ship, Output: a.PullRequest, MaxAttempts: 1, ActsOutside: true,
		Inputs:   []a.Kind{a.Brief, a.Specification, a.Change, a.Verification, a.Knowledge},
		Executor: executors.Executor{Runtime: executors.Reel},
	})
	return r
}

// Process has one route for each of the classes.
func Process(classes ...process.Class) process.Process {
	p := process.Process{Routes: process.Routes{}, Instructions: map[string][]byte{}}
	for _, class := range classes {
		p.Routes[class] = Route(class)
		for _, s := range p.Routes[class].Stages {
			p.Instructions[s.InstructionVersion] = Instruction(s.Name)
		}
	}
	return p
}

// Source is a source of processes and knowledge that reads no repository.
type Source struct {
	// Proc is every project's process, unless Roots has one for its path.
	Proc  process.Process
	Roots map[string]process.Process
	Files knowledge.Files
	// Settings is what every project's team file sets, TeamErr what reading it fails with.
	Settings settings.Team
	TeamErr  error
	// Branches are the names every repository has a branch of, BranchErr what asking for one fails with.
	Branches  []string
	BranchErr error
	// Err, when set, is what reading a process fails with.
	Err error
	// Loaded is called on each read of a process.
	Loaded func(root, commit string)
}

// New is a source with the T1 route.
func New() *Source { return &Source{Proc: Process(process.T1)} }

func (s *Source) Process(_ context.Context, root, commit string) (process.Process, error) {
	if s.Loaded != nil {
		s.Loaded(root, commit)
	}
	if s.Err != nil {
		return process.Process{}, s.Err
	}
	if p, ok := s.Roots[root]; ok {
		return p, nil
	}
	return s.Proc, nil
}

func (s *Source) Knowledge(context.Context, string, string) (knowledge.Files, error) {
	return s.Files, nil
}

func (s *Source) Team(context.Context, string, string) (settings.Team, error) {
	return s.Settings, s.TeamErr
}

func (s *Source) BranchTaken(_ context.Context, _, name string) (bool, error) {
	return slices.Contains(s.Branches, name), s.BranchErr
}
