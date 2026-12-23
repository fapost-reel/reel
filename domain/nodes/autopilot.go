package nodes

import (
	"slices"

	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
)

// Action is what happens at a point where a run needs a decision.
type Action string

const (
	Wait            Action = "wait"
	TakeRecommended Action = "take_recommended"
	StartNewRun     Action = "new_run"
	Fail            Action = "fail"
	Retry           Action = "retry"
)

// Situation is what a decision depends on. The facts about a lost process come from whoever can
// check them; left false, they mean nobody did.
type Situation struct {
	Need Need
	// ProcessStopped, CleanTree and OwnTreeOnly are the conditions of repeating an attempt of
	// unknown outcome. OwnTreeOnly is false for a stage that acts outside: what it did cannot be
	// taken back, so it is never repeated or given up without a person. RetriedBefore says the node
	// had such a repeat already.
	ProcessStopped, CleanTree, OwnTreeOnly bool
	RetriedBefore, AttemptsLeft            bool
	// Interrupted says that the last attempt was stopped with the daemon, not by a fault of its own.
	Interrupted bool
}

// Decide is the one place that says whether a run waits for a person or goes on.
func Decide(mode Mode, s Situation) Action {
	if mode != AutopilotFree {
		return Wait
	}
	switch s.Need {
	case NeedSend:
		return Wait // a yes to acting in the person's name is the person's alone
	case NeedAnswer:
		return TakeRecommended
	case NeedClass:
		return StartNewRun
	case NeedCircling, NeedVerification:
		return Fail
	case NeedAttempts:
		if s.OwnTreeOnly && !s.Interrupted {
			return Fail
		}
	case NeedUnknown:
		if s.ProcessStopped && s.CleanTree && s.OwnTreeOnly && !s.RetriedBefore && s.AttemptsLeft {
			return Retry
		}
	}
	return Wait
}

// MayTake reports whether the autopilot may start a task by itself, given the runs it has had
// and whether a person gave it back after the last one.
func MayTake(runs []Run, returned bool) bool {
	// Any run at all: a failed or cancelled task must not come back by itself, a completed one is
	// done, and a superseded one has its successor. Only a person gives a task back.
	return len(runs) == 0 || returned
}

// PlacesTaken are the places of a project's autopilot that a new task cannot have: its running runs,
// and its finished ones whose pull request still waits to be merged, so that the next task starts
// with their work. A run that is ready has its base already and waits for running ones alone.
func PlacesTaken(tx Tx, project string) (int, error) {
	taken, err := running(tx, project)
	if err != nil {
		return 0, err
	}
	done, err := tx.Runs(RunFilter{Project: project, Status: RunCompleted, Reach: reach.Merge, Unsettled: true})
	if err != nil {
		return 0, err
	}
	for _, r := range done {
		// A route without ship sends nothing, so nothing of it is ever merged.
		if _, at := r.Route.Stage(process.Ship); at < 0 || !r.Mode.Autopilot() {
			continue
		}
		made, err := tx.Nodes(r.ID)
		if err != nil {
			return 0, err
		}
		if slices.ContainsFunc(made, func(n Node) bool { return n.Stage == process.Ship && n.Output != "" }) {
			taken++
		}
	}
	return taken, nil
}

// running is how many autopilot runs of a project run.
func running(tx Tx, project string) (n int, err error) {
	runs, err := tx.Runs(RunFilter{Project: project, Status: RunRunning})
	for _, r := range runs {
		if r.Mode.Autopilot() {
			n++
		}
	}
	return n, err
}

// HasSlot reports whether another autopilot run may run.
func HasSlot(running, limit int) bool {
	return running < limit
}
