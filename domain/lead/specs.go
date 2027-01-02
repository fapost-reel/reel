package lead

import (
	"context"
	"errors"
	"fmt"

	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

// Specs are a project's specifications as its default branch holds them.
type Specs struct {
	Commit string
	// Stale says that the forge did not answer and Why says why: this is the branch as last seen.
	Stale bool
	Why   string
	// NoForge says of a stale branch that origin is of no forge Reel knows.
	NoForge bool
	Files   []jigformat.SpecFiles
	// Level is how far a set of roadmap edits would go now.
	Level reach.Level
	// Unsendable says why no set of roadmap edits can be sent now, "" when one can.
	Unsendable string
	// Blocked says by specification why its roadmap is not Reel's to edit now.
	Blocked map[string]string
	// Unnamed are by specification the tasks whose Spec: line names it and no item of its roadmap
	// names them.
	Unnamed map[string][]string
	// Waiting are the sets that are under way or still hold an item of this commit.
	Waiting []nodes.FileChange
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
	out.Commit, out.Stale, out.Why, out.Level = c.base, stale, why, c.to
	out.NoForge = c.noForge
	if out.Files, err = l.Engine.Source.Specs(ctx, c.project.Path, c.base); err != nil {
		return out, err
	}
	// A stale branch is sent from by nobody, so the forge is not asked more of it.
	to, base := c.to, ""
	if stale {
		to = reach.Commit
	} else if ruled, err := l.ruledSet(forge, c); err != nil {
		out.Unsendable = err.Error()
	} else {
		base = ruled.baseBranch
	}
	// One listing serves every specification: their branches are all below "spec".
	asked := l.branchesBelow(forge, c.project, to, "spec", base)
	out.Blocked = map[string]string{}
	for _, f := range out.Files {
		if f.Roadmap == nil {
			continue
		}
		switch why, err := l.blockedAmong(forge, c.project, to, f, c.base, asked); {
		case err != nil:
			out.Blocked[f.ID] = err.Error()
		case why != "":
			out.Blocked[f.ID] = why
		}
	}
	if out.Unnamed, err = l.unnamed(c.project, out.Files); err != nil {
		return out, err
	}
	waiting, underWay, err := l.heldSets(forge, c.project, out.Files)
	if err != nil {
		return out, err
	}
	out.Waiting = waiting
	if underWay && out.Unsendable == "" {
		out.Unsendable = "the last set of roadmap edits is still under way"
	}
	return out, nil
}

// lastMain is the default branch for a person to read: as the forge has it now, or, when asking ends
// without an answer, as the checkout knows it, which is then stale for the reason why.
func (l *Leader) lastMain(ctx, asking context.Context, project string) (c changing, stale bool, why string, err error) {
	c, err = l.teamBase(asking, project)
	if err == nil || c.project.Path == "" {
		return c, false, "", err
	}
	why = err.Error()
	// What was under way when the time ran out says less than that.
	if asking.Err() != nil {
		why = "the default branch was not fetched within a minute"
	}
	c.noForge = errors.Is(err, forge.ErrNoRepository) && asking.Err() == nil
	// The default branch as the checkout knows it, never whatever happens to be checked out.
	if _, c.base, err = l.Publisher.LocalDefault(ctx, c.project.Path); err != nil {
		return c, true, why, fmt.Errorf("the default branch cannot be had: %w", err)
	}
	return c, true, why, nil
}
