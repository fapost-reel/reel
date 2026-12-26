package nodes

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/workspace"
)

// homeTools is a person's change of what a project's runs read of the home folder: the manager and the
// version, or "off".
const homeTools = "project.home_tools"

// SetHomeTool lets the runs of a project read one version of a manager's in the person's home folder, in
// place of another one of it, or with "" none. Only a person does: an agent is refused, whatever way it
// came. Whether the version is there is asked before this (lead.Leader) and again by each attempt; one
// under way goes on with what it began with.
func (e *Engine) SetHomeTool(ctx context.Context, project, manager, version string) error {
	if byAgent(ctx) {
		return fmt.Errorf("%w: only a person allows a tool of the home folder", ErrRefused)
	}
	tool := workspace.HomeTool{Manager: manager, Version: version}
	// A choice taken back names no version.
	_, err := workspace.HomeManagerOf(manager)
	if version != "" {
		_, err = tool.Of()
	}
	if err != nil {
		return fmt.Errorf("%w: %w", ErrRefused, err)
	}
	return e.write(ctx, journal.Person, func(c *change) error {
		p, err := c.Project(project)
		if err != nil {
			return err
		}
		kept, err := workspace.HomeTools(p.HomeTools)
		if err != nil {
			// What cannot be read allows nothing, so nothing of it is worth keeping.
			kept = nil
		}
		kept = slices.DeleteFunc(kept, func(t workspace.HomeTool) bool { return t.Manager == manager })
		said := manager + " off"
		if version != "" {
			kept, said = append(kept, tool), manager+" "+version
		}
		var words []string
		for _, t := range kept {
			words = append(words, t.String())
		}
		slices.Sort(words)
		record := strings.Join(words, " ")
		if p.HomeTools == record {
			return nil
		}
		p.HomeTools = record
		if err := c.UpdateProject(p); err != nil {
			return err
		}
		return c.event(journal.Scope{Project: p.ID}, homeTools, said)
	})
}
