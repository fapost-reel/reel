package nodes

import (
	"github.com/fapost-reel/reel/domain/artifacts"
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
	GoOn            Action = "go_on"   // the run goes on as if nothing had stopped it
	Repair          Action = "repair"  // the change goes back to be repaired
	Approve         Action = "approve" // Reel says yes to the design at the gate
)

// Situation is what a decision depends on. The facts about a lost process come from whoever can
// check them; left false, they mean nobody did.
type Situation struct {
	Need Need
	// ProcessStopped, CleanTree and OwnTreeOnly are the conditions of repeating an attempt of
	// unknown outcome. CleanTree says that the tree is as the attempt found it. OwnTreeOnly is false
	// for a stage that acts outside: what it did cannot be taken back, so it is never repeated
	// without a look at what is out there, or given up without a person.
	ProcessStopped, CleanTree, OwnTreeOnly bool
	AttemptsLeft                           bool
	// Interrupted says that the last attempt was stopped with the daemon, not by a fault of its own.
	Interrupted bool
	// Reader says that the stage checks a plan: its work may be done without.
	Reader bool
	// Ungrounded says that an attempt was refused for a result of a verification that nothing bears out.
	Ungrounded bool
	// Of a class that is asked for. Lower is one below the run's, Unfounded a lower one with no reason
	// or from the report of a change, Raised a run whose class was raised before, BelowGate a T3 or a
	// T4 asked to go under T3, Declined one a person said no to in this run.
	Lower, Unfounded, Raised, BelowGate, Declined bool
	// RepairsLeft says that Reel may still send back itself a change with a P0 or a P1, or one whose
	// verification can be repaired.
	RepairsLeft bool
	// First says that the run has no class yet, Given that a person wrote one into the task's file
	// while it was judged.
	First, Given bool
	// Repairable says that a verification that did not pass is one Reel ran the checks for, on a route
	// whose repairs are read again.
	Repairable bool
}

// Decide is the one place that says whether a run waits for a person or goes on.
func Decide(mode Mode, s Situation) Action {
	// A first class raises and lowers nothing: the autopilot goes on with it in either of its modes,
	// and a person's own word needs no other.
	if s.Need == NeedClass && s.First {
		if mode.Autopilot() || s.Given {
			return StartNewRun
		}
		return Wait
	}
	// A pause, a stop and a conversation are a person's, whatever the mode.
	if s.Need == NeedPaused || s.Need == NeedStopped || s.Need == NeedDiscussed {
		return Wait
	}
	// What needs nobody, in any mode.
	switch {
	case s.Need == NeedClass && (s.Declined || s.Lower && (s.Unfounded || s.Raised)):
		return GoOn
	case s.Need == NeedAttempts && s.Reader && !s.Interrupted:
		return GoOn
	case (s.Need == NeedReview || s.Need == NeedHooks || s.Need == NeedVerification && s.Repairable) && s.RepairsLeft:
		return Repair
	case s.Need == NeedHooks || s.Need == NeedVerification && s.Repairable:
		return Wait // as with a review: a closed run could not be sent back
	case s.Need == NeedAttempts && s.Ungrounded:
		return Wait // no fault of the change was shown, and a closed run could not go on
	}
	if mode != AutopilotFree {
		return Wait
	}
	switch s.Need {
	case NeedReview:
		return Wait // the repairs are spent, and a closed run could not be sent back
	case NeedSend:
		return Wait // a yes to acting in the person's name is the person's alone
	case NeedGate:
		return Approve
	case NeedAnswer:
		return TakeRecommended
	case NeedClass:
		if s.BelowGate {
			return GoOn
		}
		return StartNewRun
	case NeedCircling, NeedVerification:
		return Fail
	case NeedAttempts:
		if s.OwnTreeOnly && !s.Interrupted {
			return Fail
		}
	case NeedUnknown:
		// A tree that is not as the attempt found it holds work that closing the run would lose.
		switch {
		case !s.ProcessStopped || !s.CleanTree || !s.OwnTreeOnly:
		case s.AttemptsLeft:
			return Retry
		case s.Reader:
			return GoOn
		default:
			return Fail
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
// with their work. Without stops one about whose merge a person is asked takes none: nothing waits
// for a person there. A run that is ready has its base already and waits for running ones alone.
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
		if r.Mode == AutopilotFree {
			p, err := PullOf(tx, r.ID)
			if err != nil {
				return 0, err
			}
			// Nor does a look that Reel takes again by itself.
			if p.Waits() || p.Again {
				continue
			}
		}
		made, err := tx.Nodes(r.ID)
		if err != nil {
			return 0, err
		}
		for _, n := range made {
			if n.Stage != process.Ship || n.Output == "" {
				continue
			}
			// A refusal of the project's scripts sent nothing.
			a, err := tx.Artifact(n.Output)
			if err != nil {
				return 0, err
			}
			if a.Kind == artifacts.PullRequest {
				taken++
				break
			}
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
