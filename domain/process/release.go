package process

import (
	"fmt"

	"github.com/fapost-reel/reel/domain/artifacts"
)

// releaseStages are the stages of the run of a release with what each has to write: a question of
// the number comes of the analysis, two readers follow the notes, and they are verified.
var releaseStages = []struct {
	name   string
	output artifacts.Kind
}{
	{"analyze", artifacts.Specification},
	{"implement", artifacts.Change},
	{"review-behaviour", artifacts.Review},
	{"review-standards", artifacts.Review},
	{"verify", artifacts.Verification},
	{"consolidate", artifacts.Knowledge},
	{Ship, artifacts.PullRequest},
}

// release builds the route of a release from Reel's own names over the described stages, with the
// words of a release after each text but that of ship. A project's routes and depths have no part
// in it, and a stage it made unfit leaves no route, with why.
func (p *Process) release(l *layered, texts map[string][]byte, versions map[string]string, known []Route) error {
	route := Route{Class: T2}
	for _, want := range releaseStages {
		described, ok := l.stages[want.name]
		if !ok || described.Signal != nil {
			p.ReleaseWhy = fmt.Sprintf("the stage %s is not described", want.name)
			return nil
		}
		stage, err := l.stage(want.name, described)
		if err != nil {
			return err
		}
		if stage.Output != want.output {
			p.ReleaseWhy = fmt.Sprintf("the stage %s has to write a %s, and writes a %s", want.name, want.output, stage.Output)
			return nil
		}
		stage.InstructionVersion = versions[want.name]
		route.Stages = append(route.Stages, stage)
	}
	route.Stages = readable(route.Stages, known)
	if err := l.addReReview(&route, versions[ReReview]); err != nil {
		return err
	}
	added := normalise(defaultText("depths/release.md"))
	stages := []*Stage{&route.ReReview}
	for i := range route.Stages {
		stages = append(stages, &route.Stages[i])
	}
	for _, s := range stages {
		if s.Name != "" && s.Name != Ship {
			text := []byte(string(texts[s.Name]) + "\n" + added)
			s.InstructionVersion = artifacts.Digest(text)
			p.Instructions[s.InstructionVersion] = text
		}
	}
	route.Version = version(route)
	if err := route.Validate(); err != nil {
		p.ReleaseWhy = err.Error()
		return nil
	}
	p.Release = route
	return nil
}
