// Package processtest is a small process for tests of the domain, which cannot decode a process
// file. Product code does not import it.
package processtest

import (
	"context"
	"slices"

	a "github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/knowledge"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/settings"
	"github.com/fapost-reel/reel/domain/tracker"
	"github.com/fapost-reel/reel/domain/verify"
)

// Instruction is the text of a stage in this fixture.
func Instruction(stage string) []byte { return []byte("# " + stage + "\n") }

// Route is the four stages of T1 under the given class.
func Route(class process.Class) process.Route {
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

// Unclassed is the route of a task with no class, shaped as Reel's own.
func Unclassed() process.Route {
	return process.Route{Version: "unclassed/fixture", Stages: []process.Stage{stage(process.Classify, a.Classification, a.Brief)}}
}

// Process has one route for each of the classes.
func Process(classes ...process.Class) process.Process {
	p := process.Process{Routes: process.Routes{}, Unclassed: Unclassed(), Instructions: map[string][]byte{}}
	p.Instructions[p.Unclassed.Stages[0].InstructionVersion] = Instruction(process.Classify)
	for _, class := range classes {
		p.Routes[class] = Route(class)
		for _, s := range p.Routes[class].Stages {
			p.Instructions[s.InstructionVersion] = Instruction(s.Name)
		}
	}
	return p
}

// Classes is a process with the routes of T0 to T3 and the other depths, shaped as Reel's own. Its
// T3 is the four stages of T1. Each route has its reader of a repair; those of Process and Route have
// none, as the route of a run begun before there were repairs.
func Classes() process.Process {
	p := Process(process.T1, process.T3)
	p.Depths = map[process.Depth]process.Routes{process.Lean: {}, process.Hotfix: {}}
	full := []string{"analyze", "plan", "plan-check", "implement", "review-behaviour", "review-standards", "verify", "consolidate"}
	for _, r := range []struct {
		class  process.Class
		depth  process.Depth
		stages []string
	}{
		{process.T0, "", []string{"implement", "verify", "consolidate"}},
		{process.T2, "", full},
		{process.T2, process.Lean, []string{"analyze", "implement", "review-behaviour", "review-standards", "verify", "consolidate"}},
		{process.T2, process.Hotfix, []string{"analyze", "implement", "verify", "consolidate"}},
		{process.T1, process.Lean, []string{"analyze", "implement", "verify", "consolidate"}},
		{process.T1, process.Hotfix, []string{"analyze", "implement", "verify", "consolidate"}},
	} {
		route := process.Route{Class: r.class, Depth: r.depth, Version: string(r.class) + "/" + string(r.depth) + "fixture"}
		made := map[a.Kind]bool{a.Brief: true}
		for _, name := range r.stages {
			shape := shapes[name]
			var in []a.Kind
			for _, kind := range shape.in {
				if made[kind] {
					in = append(in, kind)
				}
			}
			made[shape.out] = true
			route.Stages = append(route.Stages, stage(name, shape.out, in...))
			p.Instructions[a.Digest(Instruction(name))] = Instruction(name)
		}
		if r.depth == "" {
			p.Routes[r.class] = route
		} else {
			p.Depths[r.depth][r.class] = route
		}
	}
	p.Instructions[a.Digest(Instruction(process.ReReview))] = Instruction(process.ReReview)
	for class, route := range p.Routes {
		p.Routes[class] = withReReview(route)
	}
	for _, routes := range p.Depths {
		for class, route := range routes {
			routes[class] = withReReview(route)
		}
	}
	return p
}

// Gated is Classes with the T3 route shaped as Reel's own: a design that is read once and a gate
// before the change.
func Gated() process.Process {
	p := Classes()
	gatedRoute(&p, process.T3, "discover", "design", "plan-check", "implement", "architecture-review", "verify", "consolidate")
	return p
}

// Critical is Gated with a T4 route shaped as Reel's own: the specification, the alternatives and
// the design a person says yes to, then two readers of the change.
func Critical() process.Process {
	p := Gated()
	gatedRoute(&p, process.T4, "discover", "specify", "alternatives", "design", "plan-check", "implement",
		"review-behaviour", "review-standards", "verify", "consolidate")
	return p
}

func gatedRoute(p *process.Process, class process.Class, names ...string) {
	made := map[a.Kind]bool{a.Brief: true}
	route := process.Route{Class: class, Version: string(class) + "/gated-fixture"}
	for _, name := range names {
		shape := shapes[name]
		var in []a.Kind
		for _, kind := range shape.in {
			if made[kind] {
				in = append(in, kind)
			}
		}
		made[shape.out] = true
		route.Stages = append(route.Stages, stage(name, shape.out, in...))
		p.Instructions[a.Digest(Instruction(name))] = Instruction(name)
	}
	p.Routes[class] = withReReview(route)
}

// withReReview adds the reader of a repair as Build does: with those inputs the route writes.
func withReReview(r process.Route) process.Route {
	in := []a.Kind{a.Brief}
	for _, kind := range []a.Kind{a.Specification, a.Plan, a.Design, a.Change} {
		if slices.ContainsFunc(r.Stages, func(s process.Stage) bool { return s.Output == kind }) {
			in = append(in, kind)
		}
	}
	r.ReReview = stage(process.ReReview, a.Review, in...)
	for i := range r.Stages {
		r.Stages[i].Checks = r.Stages[i].Output == a.Verification
		r.Stages[i].Evidence = r.Stages[i].Checks
		r.Stages[i].Stacks = r.Stages[i].Checks
		r.Stages[i].Inert = r.Stages[i].Checks
		r.Stages[i].Access = r.Stages[i].Checks
		r.Stages[i].Covers = r.Stages[i].Checks
		r.Stages[i].Proves = r.Stages[i].Checks
		r.Stages[i].Carries = r.Stages[i].Checks
		r.Stages[i].Compares = r.Stages[i].Checks
		r.Stages[i].Grounds = r.Stages[i].Output == a.Verification
		r.Stages[i].Named = r.Stages[i].Grounds
		r.Stages[i].Knowledge = r.Stages[i].Checks
		r.Stages[i].Hooks = slices.Contains([]a.Kind{a.Verification, a.Knowledge, a.PullRequest}, r.Stages[i].Output)
		r.Stages[i].Settles = r.Stages[i].Output == a.Knowledge
	}
	return r
}

var shapes = map[string]struct {
	out a.Kind
	in  []a.Kind
}{
	"discover":            {a.Discovery, []a.Kind{a.Brief}},
	"specify":             {a.Specification, []a.Kind{a.Brief, a.Discovery}},
	"alternatives":        {a.Alternatives, []a.Kind{a.Brief, a.Discovery, a.Specification}},
	"design":              {a.Design, []a.Kind{a.Brief, a.Discovery, a.Specification, a.Alternatives}},
	"architecture-review": {a.Review, []a.Kind{a.Brief, a.Design, a.Change}},
	"analyze":             {a.Specification, []a.Kind{a.Brief}},
	"plan":                {a.Plan, []a.Kind{a.Brief, a.Specification}},
	"plan-check":          {a.PlanCheck, []a.Kind{a.Brief, a.Specification, a.Plan, a.Discovery, a.Alternatives, a.Design}},
	"implement":           {a.Change, []a.Kind{a.Brief, a.Specification, a.Plan, a.Design}},
	"review-behaviour":    {a.Review, []a.Kind{a.Brief, a.Specification, a.Plan, a.Design, a.Change}},
	"review-standards":    {a.Review, []a.Kind{a.Brief, a.Specification, a.Plan, a.Design, a.Change}},
	"verify":              {a.Verification, []a.Kind{a.Brief, a.Specification, a.Plan, a.Design, a.Change}},
	"consolidate":         {a.Knowledge, []a.Kind{a.Brief, a.Specification, a.Plan, a.Design, a.Change, a.Verification}},
}

func stage(name string, out a.Kind, in ...a.Kind) process.Stage {
	return process.Stage{
		Name: name, Inputs: in, Output: out, MaxAttempts: 2,
		Executor:           executors.Executor{Runtime: "claude-code", Provider: "subscription", Model: "sonnet"},
		InstructionVersion: a.Digest(Instruction(name)),
	}
}

// Source is a source of processes and knowledge that reads no repository.
type Source struct {
	// InContainer are the signs of a container every commit has.
	InContainer string
	// Proc is every project's process, unless Roots has one for its path.
	Proc  process.Process
	Roots map[string]process.Process
	Knows knowledge.Base
	// Settings is what every project's team file sets, TeamErr what reading it fails with.
	Settings settings.Team
	TeamErr  error
	// Branches are the names every repository has a branch of, BranchErr what asking for one fails with.
	Branches  []string
	BranchErr error
	// Tracking is every project's tracker.File, nil where there is none, TrackerErr what reading it
	// fails with.
	Tracking   *tracker.Config
	TrackerErr error
	// Untracked is what the profiles of every commit ask a tree to be given, UntrackedErr what
	// reading it fails with.
	Untracked    settings.Derived
	UntrackedErr error
	// Asks are the versions of programs every commit names, AsksErr what reading them fails with.
	Asks    []verify.Asked
	AsksErr error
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

func (s *Source) Knowledge(context.Context, string, string) (knowledge.Base, error) {
	return s.Knows, nil
}

func (s *Source) Team(context.Context, string, string) (settings.Team, error) {
	return s.Settings, s.TeamErr
}

func (s *Source) Tracker(context.Context, string, string) (tracker.Config, bool, error) {
	if s.Tracking == nil || s.TrackerErr != nil {
		return tracker.Config{}, false, s.TrackerErr
	}
	return *s.Tracking, true, nil
}

// Signs answers InContainer.
func (s *Source) Signs(context.Context, string, string) (string, error) { return s.InContainer, nil }

// Programs answers Asks, or AsksErr.
func (s *Source) Programs(context.Context, string, string, []string) ([]verify.Asked, error) {
	return s.Asks, s.AsksErr
}

func (s *Source) Derived(context.Context, string, string, []string) (settings.Derived, error) {
	return s.Untracked, s.UntrackedErr
}

func (s *Source) BranchTaken(_ context.Context, _, name string) (bool, error) {
	return slices.Contains(s.Branches, name), s.BranchErr
}

func (s *Source) BranchTips(context.Context, string, string) ([]nodes.Tip, error) {
	return nil, nil
}

func (s *Source) Contains(context.Context, string, string, string) (bool, error) { return false, nil }

func (s *Source) Specs(context.Context, string, string) ([]jigformat.SpecFiles, error) {
	return nil, nil
}
