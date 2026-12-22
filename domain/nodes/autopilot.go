package nodes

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

// HasSlot reports whether another autopilot run may run.
func HasSlot(running, limit int) bool {
	return running < limit
}
