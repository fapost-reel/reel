package lead

import (
	"context"
	"fmt"

	"github.com/fapost-reel/reel/domain/jigformat"
)

// Specs are a project's specifications as its default branch holds them.
type Specs struct {
	Commit string
	// Stale says that the forge did not answer and Why says why: this is the branch as last seen.
	Stale bool
	Why   string
	Files []jigformat.SpecFiles
}

// ReadSpecs reads the specifications of a project's default branch.
func (l *Leader) ReadSpecs(ctx context.Context, project string) (Specs, error) {
	var out Specs
	forge, cancel := context.WithTimeout(ctx, forgeWithin)
	defer cancel()
	c, stale, why, err := l.lastMain(ctx, forge, project)
	if err != nil {
		return out, err
	}
	out.Commit, out.Stale, out.Why = c.base, stale, why
	out.Files, err = l.Engine.Source.Specs(ctx, c.project.Path, c.base)
	return out, err
}

// lastMain is the default branch for a person to read: as the forge has it now, or, when forge ends
// without an answer, as the checkout knows it, which is then stale for the reason why.
func (l *Leader) lastMain(ctx, forge context.Context, project string) (c changing, stale bool, why string, err error) {
	c, err = l.teamBase(forge, project)
	if err == nil || c.project.Path == "" {
		return c, false, "", err
	}
	why = err.Error()
	// What was under way when the time ran out says less than that.
	if forge.Err() != nil {
		why = "the default branch was not fetched within a minute"
	}
	// The default branch as the checkout knows it, never whatever happens to be checked out.
	if _, c.base, err = l.Publisher.LocalDefault(ctx, c.project.Path); err != nil {
		return c, true, why, fmt.Errorf("the default branch cannot be had: %w", err)
	}
	return c, true, why, nil
}
