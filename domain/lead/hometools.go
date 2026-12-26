package lead

// A person lets the runs of a project read single versions of tools in their home folder
// (adr-20261226-a-person-lets-runs-read-one-tool-of-the-home-folder).

import (
	"context"
	"fmt"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/workspace"
)

// HomeManager is a manager as a person chooses from it.
type HomeManager struct {
	workspace.HomeManager
	// Versions are those that can be chosen, Chosen the one that is, "" for none. It may be gone.
	Versions []string
	Chosen   string
	// Problem is why there is nothing to choose from although the manager is there.
	Problem string
}

// FoundHomeTools are all managers Reel knows, with what lies in the home folder now.
func (l *Leader) FoundHomeTools(ctx context.Context, project string) ([]HomeManager, error) {
	p, err := l.project(ctx, project)
	if err != nil {
		return nil, err
	}
	if l.HomeTools == nil {
		return nil, fmt.Errorf("%w: this Reel opens no tool of the home folder", nodes.ErrRefused)
	}
	chosen, err := workspace.HomeTools(p.HomeTools)
	if err != nil {
		return nil, fmt.Errorf("%w: what was chosen cannot be read: %w", nodes.ErrRefused, err)
	}
	var out []HomeManager
	for _, m := range workspace.HomeManagers() {
		found := HomeManager{HomeManager: m}
		for _, t := range chosen {
			if t.Manager == m.Name {
				found.Chosen = t.Version
			}
		}
		if found.Versions, err = l.HomeTools.Versions(m.Name); err != nil {
			found.Problem = err.Error()
		}
		out = append(out, found)
	}
	return out, nil
}

// ChooseHomeTool is a person's choice of a version that lies there, or with "" of none.
func (l *Leader) ChooseHomeTool(ctx context.Context, project, manager, version string) error {
	if version != "" {
		if l.HomeTools == nil {
			return fmt.Errorf("%w: this Reel opens no tool of the home folder", nodes.ErrRefused)
		}
		if _, err := l.HomeTools.Open(workspace.HomeTool{Manager: manager, Version: version}); err != nil {
			return fmt.Errorf("%w: %s of %s cannot be used: %w", nodes.ErrRefused, version, manager, err)
		}
	}
	return l.Engine.SetHomeTool(ctx, project, manager, version)
}

// homeTools are the tools the runs of the project are let to read. An error that wraps nodes.ErrRefused
// says which of them is not there, before a run costs anything.
func (l *Leader) homeTools(p nodes.Project) ([]workspace.HomeTool, error) {
	tools, err := workspace.HomeTools(p.HomeTools)
	if err != nil {
		return nil, fmt.Errorf("%w: what was chosen of the home folder cannot be read: %w: choose again %s", nodes.ErrRefused, err, inSettings)
	}
	for _, t := range tools {
		if l.HomeTools == nil {
			return nil, fmt.Errorf("%w: this Reel opens no tool of the home folder, and %s is chosen", nodes.ErrRefused, t)
		}
		if _, err := l.HomeTools.Open(t); err != nil {
			return nil, fmt.Errorf("%w: the version %s of %s, which this project's runs may read, cannot be used: %w: choose another %s",
				nodes.ErrRefused, t.Version, t.Manager, err, inSettings)
		}
	}
	return tools, nil
}
