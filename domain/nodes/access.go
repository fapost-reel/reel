package nodes

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
)

// checksLeft is what the last verification of a run left to CI, one name to a line, "" once a later
// one left nothing.
const checksLeft = "checks.left"

// checksNamed are the criteria the last verification of a run left to checks of the pull request, as
// JSON, "" once a later one has none.
const checksNamed = "checks.named"

// NamedOf are the criteria of a run that only checks of its pull request prove.
func NamedOf(tx Tx, run string) (out []artifacts.CIRow, err error) {
	said, err := tx.RunEvents(EventFilter{Run: run, Types: []string{checksNamed}, Limit: 1})
	if err != nil || len(said) == 0 || said[0].Reason == "" {
		return nil, err
	}
	if err := json.Unmarshal([]byte(said[0].Reason), &out); err != nil {
		return nil, fmt.Errorf("the checks that run %s waits for cannot be read: %w", run, err)
	}
	return out, nil
}

// keepNamed writes down the criteria a verification left to checks of the pull request, and that it left
// none where one before it did.
func (c *change) keepNamed(r *Run, rows []artifacts.CIRow) error {
	before, err := NamedOf(c, r.ID)
	if err != nil || len(rows) == 0 && len(before) == 0 {
		return err
	}
	said := ""
	if len(rows) > 0 {
		encoded, err := json.Marshal(rows)
		if err != nil {
			return err
		}
		said = string(encoded)
	}
	return c.event(runScope(r), checksNamed, said)
}

// SetCheckAccess moves what the checks of a project reach on this machine. Only a person does, and an
// attempt under way goes on with what it began with.
func (e *Engine) SetCheckAccess(ctx context.Context, project string, access Access) error {
	if access != Closed && access != Open {
		return fmt.Errorf("%w: the access of the checks is closed or open, not %q", ErrRefused, access)
	}
	return e.write(ctx, journal.Person, func(c *change) error {
		p, err := c.Project(project)
		if err != nil || p.Access == access {
			return err
		}
		p.Access = access
		if err := c.UpdateProject(p); err != nil {
			return err
		}
		return c.event(journal.Scope{Project: p.ID}, "project.check_access", string(access))
	})
}

// LeftOf are the names of what the last verification of a run left to CI.
func LeftOf(tx Tx, run string) ([]string, error) {
	said, err := tx.RunEvents(EventFilter{Run: run, Types: []string{checksLeft}, Limit: 1})
	if err != nil || len(said) == 0 || said[0].Reason == "" {
		return nil, err
	}
	return strings.Split(said[0].Reason, "\n"), nil
}

// keepLeft writes down what a verification left to CI, and that it left nothing where one before it
// did.
func (c *change) keepLeft(r *Run, names []string) error {
	before, err := LeftOf(c, r.ID)
	if err != nil || len(names) == 0 && len(before) == 0 {
		return err
	}
	return c.event(runScope(r), checksLeft, strings.Join(names, "\n"))
}
