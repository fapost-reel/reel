package process

import (
	"maps"
	"slices"

	"github.com/fapost-reel/reel/domain/artifacts"
)

// unclassed builds the route of a task with no class. A project's stage of the same name that
// writes something else is the project's own, and then Reel judges with its description and text.
func (p *Process) unclassed(l *layered, base File, texts map[string][]byte) error {
	described, ok := l.stages[Classify]
	if !ok {
		return nil
	}
	text := texts[Classify]
	if described.Output == nil || artifacts.Kind(*described.Output) != artifacts.Classification {
		described = base.Stages[Classify]
		own, err := assemble(map[string]artifacts.Kind{Classify: artifacts.Classification}, nil)
		if err != nil {
			return err
		}
		text = own[Classify]
	}
	stage, err := l.stage(Classify, described)
	if err != nil {
		return err
	}
	stage.InstructionVersion = artifacts.Digest(text)
	route := Route{Stages: []Stage{stage}}
	route.Version = version(route)
	if err := route.Validate(); err != nil {
		return invalid(l.stageFrom[Classify], "stages.%s: %v", Classify, err)
	}
	p.Unclassed, p.Instructions[stage.InstructionVersion] = route, text
	return nil
}

// Ships reports whether the work of a class is sent. Without a class, whether that of any is: it is
// not known yet which the work will be.
func (p Process) Ships(class Class) bool {
	routes := []Route{p.Routes[class]}
	if class == "" {
		routes = slices.Collect(maps.Values(p.Routes))
	}
	return slices.ContainsFunc(routes, func(r Route) bool {
		_, at := r.Stage(Ship)
		return at >= 0
	})
}
