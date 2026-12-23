package nodes

import "context"

// Two limits say how many autopilot runs run at a time: the project's and the machine's. A manual
// run is counted by neither.

// places is who runs now and how many may.
type places struct {
	// running and limit are by project.
	running, limit map[string]int
	total, machine int
}

func placesOf(tx Tx) (places, error) {
	at := places{running: map[string]int{}, limit: map[string]int{}}
	machine, err := tx.Machine()
	if err != nil {
		return at, err
	}
	at.machine = machine.Parallel
	projects, err := tx.Projects()
	if err != nil {
		return at, err
	}
	for _, p := range projects {
		at.limit[p.ID] = p.Parallel
	}
	runs, err := tx.Runs(RunFilter{Status: RunRunning})
	for _, r := range runs {
		if r.Mode.Autopilot() {
			at.running[r.Project]++
			at.total++
		}
	}
	return at, err
}

// has reports whether another autopilot run of the project may run.
func (at places) has(project string) bool {
	return HasSlot(at.running[project], at.limit[project]) && HasSlot(at.total, at.machine)
}

// takeSlot is called in the transaction that makes a run run, so two cannot take the last slot.
func (c *change) takeSlot(project string) error {
	at, err := placesOf(c)
	if err == nil && !at.has(project) {
		err = ErrNoSlot
	}
	return err
}

// roomForNew reports whether the autopilot may start a new task of the project. A free place of the
// machine goes first to the runs that were answered and have room in their own project.
func roomForNew(tx Tx, project string) (bool, error) {
	at, err := placesOf(tx)
	if err != nil || !at.has(project) {
		return false, err
	}
	ready, err := tx.Runs(RunFilter{Status: RunReady})
	if err != nil {
		return false, err
	}
	waiting := map[string]int{}
	spoken := 0
	for _, r := range ready {
		if waiting[r.Project]++; at.running[r.Project]+waiting[r.Project] <= at.limit[r.Project] {
			spoken++
		}
	}
	return at.machine-at.total > spoken, nil
}

// Room reports whether the autopilot has a place for a new task of the project now.
func (e *Engine) Room(ctx context.Context, project string) (room bool, err error) {
	err = e.Store.Read(ctx, func(tx Tx) error {
		room, err = roomForNew(tx, project)
		return err
	})
	return room, err
}
