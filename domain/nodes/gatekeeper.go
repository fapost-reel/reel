package nodes

import "fmt"

// Every write of a run's row goes through the two methods here, so that no way into running can pass
// the gate by. A row that becomes running from something else is asked about; a run that was running
// may go on and be replaced, so that what a stage ended with is never lost because the gate is shut.

// InsertRun writes a new run. One that runs passes where it replaces a run that was running.
func (c *change) InsertRun(r Run) error {
	if r.Status == RunRunning && !c.ran[r.Previous] {
		if err := c.passes(r.Project); err != nil {
			return err
		}
	}
	if r.Status == RunReady {
		if err := trusted(c, r.Project, ""); err != nil {
			return err
		}
	}
	return c.Tx.InsertRun(r)
}

// UpdateRun writes what changed of a run.
func (c *change) UpdateRun(r Run) error {
	before, err := c.Tx.Run(r.ID)
	if err != nil {
		return err
	}
	if before.Status == RunRunning {
		if c.ran == nil {
			c.ran = map[string]bool{}
		}
		c.ran[r.ID] = true
	}
	if r.Status == RunRunning && !c.ran[r.ID] {
		if err := c.passes(r.Project); err != nil {
			return err
		}
	}
	// A run that stands ready would begin by itself at the next yes.
	if r.Status == RunReady && before.Status != RunReady {
		if err := trusted(c, r.Project, ""); err != nil {
			return err
		}
	}
	return c.Tx.UpdateRun(r)
}

// passes asks the gate whether a run may begin to run. A change that was made without one may not
// set a run going.
func (c *change) passes(project string) error {
	if c.way == nil {
		return fmt.Errorf("%w: this change sets no run going", ErrRefused)
	}
	if err := c.way.may(WorkRun); err != nil {
		return err
	}
	return trusted(c, project, "")
}
