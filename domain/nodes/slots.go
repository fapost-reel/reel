package nodes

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

// MachineRoom is how many new tasks the machine has a place for now. A free place goes first to the
// runs that were answered and have room in their own project. A pull request that waits to be merged
// takes nothing from the machine.
func MachineRoom(tx Tx) (int, error) {
	at, err := placesOf(tx)
	if err != nil {
		return 0, err
	}
	ready, err := tx.Runs(RunFilter{Status: RunReady})
	if err != nil {
		return 0, err
	}
	waiting := map[string]int{}
	spoken := 0
	for _, r := range ready {
		if waiting[r.Project]++; at.running[r.Project]+waiting[r.Project] <= at.limit[r.Project] {
			spoken++
		}
	}
	return max(at.machine-at.total-spoken, 0), nil
}

// ProjectRoom reports whether the project has a place for a new task: one that neither a running run
// takes nor a pull request that waits to be merged (PlacesTaken).
func ProjectRoom(tx Tx, project string) (bool, error) {
	p, err := tx.Project(project)
	if err != nil {
		return false, err
	}
	taken, err := PlacesTaken(tx, project)
	return err == nil && HasSlot(taken, p.Parallel), err
}

// roomForNew reports whether the autopilot may start a new task of the project.
func roomForNew(tx Tx, project string) (bool, error) {
	machine, err := MachineRoom(tx)
	if err != nil || machine == 0 {
		return false, err
	}
	return ProjectRoom(tx, project)
}
