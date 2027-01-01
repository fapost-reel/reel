package nodes

import (
	"slices"
	"time"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
)

// A limit of the subscription and a network that is down say nothing of a task. Without stops such an
// attempt is not one of the node's: the run goes on waiting, and its next attempt is made once it can.

// postponed is the event whose reason is when that next attempt is made, in UTC.
const postponed = "run.postponed"

const (
	// answeredForgiven is how many attempts a node is forgiven in which the provider had answered: work
	// that is cut again and again would burn tokens for ever.
	answeredForgiven = 5
	firstWait        = 30 * time.Second
	longestWait      = 30 * time.Minute
	// A reset named further ahead than a week and a day is no limit of the subscription.
	farthestReset = 8 * 24 * time.Hour
)

// outOfReach reports a failure of the provider or of the way to it.
func outOfReach(a Attempt) bool {
	return a.Status == AttemptFailed && (a.Failure.Kind == executors.ProviderLimit || a.Failure.Kind == executors.Network)
}

// spent is how many of its attempts a node has used. The first one that Reel itself may have broken off is
// forgiven: it says nothing of the task. That holds whatever the run's mode is now, or a change of mode
// would leave a forgiven node that nobody may claim; other modes count every attempt where they judge.
func spent(list []Attempt) (n int) {
	answered, broken := 0, false
	for _, a := range list {
		if !broken && (a.Status == AttemptCancelled || a.Status == AttemptUnknown) {
			broken = true
			continue
		}
		if outOfReach(a) {
			if a.Model != "" {
				answered++
			}
			if a.Model == "" || answered <= answeredForgiven {
				continue
			}
		}
		n++
	}
	return n
}

// postpone writes when a run whose last attempt met the provider or the network goes on: at the reset
// the provider named, or else after a pause that doubles with each such failure in a row. It reports
// false where the failure is one as any other.
func (c *change) postpone(r *Run, n *Node) (bool, error) {
	if stage, _ := r.Route.Stage(n.Stage); r.Mode != AutopilotFree || stage.ActsOutside {
		return false, nil
	}
	list, err := c.Attempts(n.ID)
	if err != nil || len(list) == 0 || !outOfReach(list[len(list)-1]) || spent(list) >= n.MaxAttempts {
		return false, err
	}
	wait := firstWait
	for i := len(list) - 2; i >= 0 && outOfReach(list[i]) && wait < longestWait; i-- {
		wait *= 2
	}
	until := c.now.Add(min(wait, longestWait))
	if c.resets.After(c.now) && c.resets.Sub(c.now) < farthestReset {
		until = c.resets
	}
	// Written to the second, and never one early.
	until = until.Add(time.Second - 1).Truncate(time.Second)
	return true, c.event(attemptScope(r, n, &list[len(list)-1]), postponed, until.UTC().Format(time.RFC3339))
}

// PostponedOf is until when a running run waits for the provider or the network, and why: zero when
// it does not, and once a person said to try now. The time may have passed.
func PostponedOf(tx Tx, r Run) (until time.Time, why executors.ErrorKind, err error) {
	if r.Status != RunRunning {
		return until, why, nil
	}
	events, err := tx.RunEvents(EventFilter{Run: r.ID, Types: []string{postponed}, Limit: 1})
	if err != nil || len(events) == 0 {
		return until, why, err
	}
	made, err := tx.Nodes(r.ID)
	if err != nil || len(made) == 0 {
		return until, why, err
	}
	list, err := tx.Attempts(made[len(made)-1].ID)
	if err != nil || len(list) == 0 || list[len(list)-1].ID != events[0].Attempt {
		return until, why, err
	}
	resumed, err := tx.ProjectEvents(r.Project, []string{resumedEvent})
	if err != nil || slices.ContainsFunc(resumed, func(e journal.Event) bool { return e.Actor == journal.Person && e.Seq > events[0].Seq }) {
		return until, why, err
	}
	if until, err = time.Parse(time.RFC3339, events[0].Reason); err != nil {
		// A record that cannot be read holds nothing.
		return time.Time{}, why, nil
	}
	return until, list[len(list)-1].Failure.Kind, nil
}

// Postponed is the first time a running run of the project goes on that waits for the provider or the
// network, and why it waits: zero when none does.
func Postponed(tx Tx, project string) (first time.Time, why executors.ErrorKind, err error) {
	runs, err := tx.Runs(RunFilter{Project: project, Status: RunRunning})
	for _, r := range runs {
		until, kind, err := PostponedOf(tx, r)
		if err != nil {
			return first, why, err
		}
		if !until.IsZero() && (first.IsZero() || until.Before(first)) {
			first, why = until, kind
		}
	}
	return first, why, err
}
