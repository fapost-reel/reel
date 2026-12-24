package process

import (
	"slices"

	"github.com/fapost-reel/reel/domain/artifacts"
)

// Depth is how much of the route of a class a task takes, under Jig's names. Empty reads as Full.
type Depth string

const (
	Full   Depth = "full"
	Lean   Depth = "lean"
	Hotfix Depth = "hotfix"
)

// DepthFor is the depth of a task of a class: its own, or else its person's. As in Jig, a word that
// is no depth counts for nothing. A hotfix is a task's alone, never a setting, and its route stops
// at T2.
func DepthFor(task, person Depth, class Class) Depth {
	d := task
	if d != Full && d != Lean && d != Hotfix {
		if d = person; d == Hotfix {
			d = Full
		}
	}
	switch {
	case d == Lean:
		return Lean
	case d == Hotfix && class != T3 && class != T4:
		return Hotfix
	}
	return Full
}

// Route is the route of a class at a depth: the one place a route is chosen. A run without a
// class has the route that finds one, which keeps the depth for the run that follows.
func (p Process) Route(class Class, depth Depth) (Route, bool) {
	depth = DepthFor(depth, "", class)
	r, ok := p.Routes[class]
	if class == "" {
		r, ok = p.Unclassed, len(p.Unclassed.Stages) > 0
	}
	if !ok || depth == Full {
		return r, ok
	}
	if trimmed, has := p.Depths[depth][class]; has {
		r = trimmed
	}
	r.Depth = depth
	return r, true
}

// trimmed is Jig's table of what a depth leaves out: only T2 loses stages, told by what they write
// so that a project's own names count too.
func trimmed(class Class, depth Depth, stages []Stage) []Stage {
	if class != T2 {
		return slices.Clone(stages)
	}
	gone := []artifacts.Kind{artifacts.Plan, artifacts.PlanCheck}
	if depth == Hotfix {
		gone = append(gone, artifacts.Review)
	}
	if depth == Full {
		gone = nil
	}
	return slices.DeleteFunc(slices.Clone(stages), func(s Stage) bool { return slices.Contains(gone, s.Output) })
}

// readable leaves out of each stage the inputs no stage of this route writes, when a known route
// has a writer before a stage of that name. A writer that stands later here stays an error, and so
// does an input nobody writes.
func readable(stages []Stage, known []Route) []Stage {
	writes := func(list []Stage, kind artifacts.Kind) bool {
		return slices.ContainsFunc(list, func(s Stage) bool { return s.Output == kind })
	}
	for i, s := range stages {
		stages[i].Inputs = slices.DeleteFunc(slices.Clone(s.Inputs), func(in artifacts.Kind) bool {
			// A change written ahead of the design is no fault of the whole file: no run starts
			// along such a route, see Startable.
			if in == artifacts.Design && s.Output == artifacts.Change && !writes(stages[:i], in) && writes(stages[i:], in) {
				return true
			}
			if in == artifacts.Brief || writes(stages, in) {
				return false
			}
			for _, other := range known {
				if _, at := other.Stage(s.Name); at > 0 && writes(other.Stages[:at], in) {
					return true
				}
			}
			return false
		})
	}
	return stages
}

// ofT4 is what the stages that T4 shares with other classes read there besides their own inputs. It
// stands apart from the default file so that no route of another class changes with it.
var ofT4 = map[string][]artifacts.Kind{
	"design":           {artifacts.Specification, artifacts.Alternatives},
	"plan-check":       {artifacts.Alternatives},
	"review-behaviour": {artifacts.Design},
	"review-standards": {artifacts.Design},
}

// widened gives the stages of a T4 route those of ofT4 that a stage before them writes. The inputs a
// project wrote for a stage are the project's: own says which these are.
func widened(stages []Stage, own func(string) bool) []Stage {
	var made []artifacts.Kind
	for i, s := range stages {
		for _, in := range ofT4[s.Name] {
			if !own(s.Name) && slices.Contains(made, in) && !slices.Contains(stages[i].Inputs, in) {
				stages[i].Inputs = append(slices.Clone(stages[i].Inputs), in)
			}
		}
		made = append(made, s.Output)
	}
	return stages
}

// words are what a class and a depth add at the end of the instruction of a stage, or "". The
// specification of T4 is read by a person at its gate, and the form that says so stands here so
// that no text of a project takes it out.
func words(class Class, depth Depth, s Stage) string {
	if class == T4 && s.Output == artifacts.Specification {
		return normalise(defaultText("forms/shown.md"))
	}
	switch {
	case s.Name == Ship:
		return ""
	case depth == Lean && class == T1 && s.Output == artifacts.Specification:
	case depth == Hotfix:
	default:
		return ""
	}
	return normalise(defaultText("depths/" + string(depth) + ".md"))
}
