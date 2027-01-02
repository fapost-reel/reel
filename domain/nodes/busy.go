package nodes

import (
	"fmt"
	"strings"
)

// BusyKind is what keeps a run out of the person's checkout.
type BusyKind string

const (
	// BusyRun is a run that works there, BusyHeld one that waits for a person and keeps its files there,
	// BusySession a session of Jig.
	BusyRun     BusyKind = "run"
	BusyHeld    BusyKind = "held"
	BusySession BusyKind = "session"
	// BusyChanges are changes in no commit, BusyLeft such changes where the last run there left some.
	BusyChanges BusyKind = "changes"
	BusyLeft    BusyKind = "left"
	// BusyAhead are commits that are not in the default branch.
	BusyAhead BusyKind = "ahead"
)

// CheckoutBusy is the refusal of a run in the person's checkout for what stands there, which Reel never
// clears away for a start. It is ErrRefused.
type CheckoutBusy struct {
	Kind BusyKind
	// Task is what works there or left the changes, Run its run in Reel, "" for none that holds it.
	Task, Run string
	// Files are the changed ones.
	Files []string
	// Copy says that a run in a copy would not be refused for the task, as far as Jig's files tell.
	Copy bool
	// Hint is what the person may not know of the files, "" for nothing.
	Hint string
	// Err is what was found, nil where the kind says all.
	Err error
}

// busyNamed is how many of the changed files are named.
const busyNamed = 2

// Why says what stands in the checkout.
func (b *CheckoutBusy) Why() string {
	files := strings.Join(b.Files[:min(len(b.Files), busyNamed)], ", ")
	if more := len(b.Files) - busyNamed; more > 0 {
		files += fmt.Sprintf(" and %d more", more)
	}
	switch b.Kind {
	case BusyRun:
		return "the run of " + b.Task + " works in your checkout"
	case BusyHeld:
		return "the run of " + b.Task + " holds your checkout until you finish or cancel it"
	case BusySession:
		return "a session of Jig works in your checkout on " + b.Task
	case BusyLeft:
		return "your checkout has changes that are not committed: " + files + ". The run of " + b.Task + " left changes here when it ended"
	case BusyAhead:
		return "your checkout has commits that are not on main, so it cannot be brought up to date"
	}
	return "your checkout has changes that are not committed: " + files
}

// todo is how the checkout becomes free.
func (b *CheckoutBusy) todo() string {
	switch b.Kind {
	case BusyRun, BusyHeld:
		return "finish or cancel it, then run again"
	case BusySession:
		return "wait until it has finished, or finish that work, then run again"
	case BusyAhead:
		return "push them, or start from main"
	}
	return "commit or stash the changes, then run again"
}

func (b *CheckoutBusy) Error() string {
	return ErrRefused.Error() + ": " + b.Why() + ": " + b.todo() + b.Hint
}

func (b *CheckoutBusy) Unwrap() []error {
	if b.Err == nil {
		return []error{ErrRefused}
	}
	return []error{ErrRefused, b.Err}
}

// ByRun reports whether a run of Reel holds the checkout.
func (b *CheckoutBusy) ByRun() bool { return b.Kind == BusyRun || b.Kind == BusyHeld }
