package journal

import (
	"fmt"
	"math"
	"slices"
	"time"
)

// CheckEnd is how one check of an attempt ended. Seconds is the time its commands took, nil when
// there is none to give: missing data is never zero. Source and MethodVersion say how that time is
// taken, as those of a Measurement do, and stand beside a missing one too.
type CheckEnd struct {
	// Check is "" for a line that names none, as of a green run that was carried.
	Profile, Check, State, Reason string
	Seconds                       *float64
	Source                        string
	Availability                  Availability
	MethodVersion                 string
}

// CheckResult is a check's end in the journal.
type CheckResult struct {
	Seq int64
	Scope
	CheckEnd
	OccurredAt, RecordedAt time.Time
}

// checkStates are the states of a result line. waived is of a project's script that a person set aside.
var checkStates = []string{"pass", "fail", "blocked", "incomplete", "skip", "left", "waived"}

// Validate refuses what cannot be read: an unnamed profile, a state no line has, or a time that
// does not say how it is taken or disagrees with its availability.
func (c CheckEnd) Validate() error {
	if c.Profile == "" || !slices.Contains(checkStates, c.State) {
		return fmt.Errorf("journal: the check %q of %q needs a profile and a known state, not %q", c.Check, c.Profile, c.State)
	}
	if c.Source == "" || c.MethodVersion == "" {
		return fmt.Errorf("journal: the time of %s: %s needs a source and a method version", c.Profile, c.Check)
	}
	switch c.Availability {
	case Measured, Estimated:
		if c.Seconds == nil || !(*c.Seconds >= 0) || math.IsInf(*c.Seconds, 0) {
			return fmt.Errorf("journal: the time of %s: %s is %s and has no number", c.Profile, c.Check, c.Availability)
		}
	case Unavailable, NotApplicable:
		if c.Seconds != nil {
			return fmt.Errorf("journal: the time of %s: %s is %s and has a value", c.Profile, c.Check, c.Availability)
		}
	default:
		return fmt.Errorf("journal: the time of %s: %s has the unknown availability %q", c.Profile, c.Check, c.Availability)
	}
	return nil
}
