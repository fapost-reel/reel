package process

import (
	a "github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
)

// T1Route is the route of a local change. Analysis and plan are one stage here, and its artifact
// is the technical specification (adr-20261222-every-task-starts-with-an-immutable-brief).
func T1Route() Route {
	stage := func(name string, out a.Kind, in ...a.Kind) Stage {
		return Stage{
			Name: name, Inputs: in, Output: out, MaxAttempts: 2,
			Executor:           executors.Executor{Runtime: "claude-code", Provider: "subscription", Model: "sonnet"},
			InstructionVersion: "none",
		}
	}
	return Route{Class: T1, Version: "t1/1", Stages: []Stage{
		stage("analyze", a.Specification, a.Brief),
		stage("implement", a.Change, a.Brief, a.Specification),
		stage("verify", a.Verification, a.Brief, a.Specification, a.Change),
		stage("consolidate", a.Knowledge, a.Brief, a.Specification, a.Change, a.Verification),
	}}
}
