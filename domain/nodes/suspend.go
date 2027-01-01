package nodes

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
)

// A suspension of an autopilot without stops passes by itself: after a pause that doubles, Reel tries
// what failed again, one thing at a time, and lifts the suspension once it works. The project stays
// suspended meanwhile. Any other suspension waits for a person.

// failuresToSuspend is how many failed autopilot runs in a row stop the autopilot.
const failuresToSuspend = 3

// GitFilesChanged begins the reason of the one suspension only a person lifts: also once they have looked.
const GitFilesChanged = "Files that git runs or Reel reads changed while checks ran in the container"

const (
	// triedEvent is a try of a suspended project: its reason is the run that was repeated, or else what
	// became of the look.
	triedEvent = "autopilot.tried"
	// resumedEvent is written when a suspension is lifted, by a person or by Reel.
	resumedEvent = "autopilot.resumed"
	// nothingSent begins the failure of a stage that acts outside and may be repeated all the same.
	nothingSent = "nothing was sent: "
	firstTry    = 30 * time.Minute
	longestTry  = 4 * time.Hour
)

// suspendsAt reports whether a failure of this kind would hit every next task the same way.
func suspendsAt(kind executors.ErrorKind) bool {
	return kind == executors.Configuration || kind == executors.Authentication
}

// runFailed counts a failed autopilot run.
func (p *Project) runFailed() {
	p.Failures++
	if p.Failures >= failuresToSuspend && p.Suspended == "" {
		p.Suspended = fmt.Sprintf("%d runs failed in a row", p.Failures)
	}
}

// byItself reports a suspension that Reel may lift without a person.
func byItself(p Project) bool {
	return p.Autopilot == Free && p.Suspended != "" && p.Tampered == "" && !strings.HasPrefix(p.Suspended, GitFilesChanged)
}

// suspension is the newest suspension of a project and the tries since.
func suspension(tx Tx, project string) (since journal.Event, tries []journal.Event, err error) {
	all, err := tx.ProjectEvents(project, []string{suspendedEvent, triedEvent})
	for _, e := range all {
		if e.Type == suspendedEvent {
			since, tries = e, nil
		} else {
			tries = append(tries, e)
		}
	}
	return since, tries, err
}

// NextTry is when Reel tries a suspended project again by itself: false when it does not.
func NextTry(tx Tx, p Project) (at time.Time, ok bool, err error) {
	if !byItself(p) {
		return at, false, nil
	}
	since, tries, err := suspension(tx, p.ID)
	if err != nil || since.Seq == 0 {
		return at, false, err
	}
	last := since
	if len(tries) > 0 {
		last = tries[len(tries)-1]
	}
	// A run that failed since is a newer sign that the cause holds.
	failed, err := tx.RunEvents(EventFilter{Every: true, After: last.Seq, Types: []string{failureCounted}})
	if err != nil {
		return at, false, err
	}
	for _, e := range failed {
		if e.Project == p.ID {
			last = e
		}
	}
	return last.OccurredAt.Round(0).Add(min(firstTry<<min(len(tries), 3), longestTry)), true, nil
}

// TryDue reports whether a try of a suspended project may be made now: its time has come and no run of
// its autopilot is running.
func TryDue(tx Tx, p Project, now time.Time) (bool, error) {
	at, ok, err := NextTry(tx, p)
	if err != nil || !ok || at.After(now) {
		return false, err
	}
	n, err := running(tx, p.ID)
	return n == 0, err
}

// resumed writes that Reel lifted a suspension.
func (c *change) resumed(project string) error {
	defer func(by journal.Actor) { c.by = by }(c.by)
	c.by = journal.Autopilot
	return c.event(journal.Scope{Project: project}, resumedEvent, "")
}

// tryStart is the start of a new task as the try of a suspended project. After failed runs it stays
// suspended until one completes, so that one task alone is tried.
func (c *change) tryStart(p Project, task string) error {
	if p.Failures >= failuresToSuspend {
		return c.event(journal.Scope{Project: p.ID}, triedEvent, "task "+task)
	}
	p.Suspended = ""
	if err := c.UpdateProject(p); err != nil {
		return err
	}
	return c.resumed(p.ID)
}

// refused are the runs of a project without stops that wait since its newest suspension because access
// was refused, and may be repeated by Reel: a stage that acts outside only where nothing was sent.
func (c *change) refused(project string) (out []Run, err error) {
	since, _, err := suspension(c, project)
	if err != nil {
		return nil, err
	}
	waiting, err := c.Runs(RunFilter{Project: project, Status: RunWaiting})
	if err != nil {
		return nil, err
	}
	for _, r := range waiting {
		if r.Mode != AutopilotFree || r.Need != NeedAccess {
			continue
		}
		waited, err := c.RunEvents(EventFilter{Run: r.ID, Types: []string{"run." + string(RunWaiting)}, Limit: 1})
		if err != nil {
			return nil, err
		}
		n, err := c.lastNode(r.ID)
		if err != nil {
			return nil, err
		}
		list, err := c.Attempts(n.ID)
		if err != nil {
			return nil, err
		}
		stage, _ := r.Route.Stage(n.Stage)
		// A run whose repeat would be refused is left for a person: the refusal would take the whole try with
		// it, and in worked the result that just succeeded.
		if _, cancelling, err := c.cancelRequest(r.ID); err != nil || cancelling {
			if err != nil {
				return nil, err
			}
			continue
		}
		if r.Route.Gated() && stage.Output == artifacts.Change {
			if yes, err := c.approved(&r); err != nil || !yes {
				if err != nil {
					return nil, err
				}
				continue
			}
		}
		unsent := slices.ContainsFunc(list[max(len(list)-1, 0):], func(a Attempt) bool {
			return strings.HasPrefix(strings.TrimPrefix(a.Failure.Message, "ship: "), nothingSent)
		})
		if len(waited) > 0 && waited[0].Seq > since.Seq && (!stage.ActsOutside || unsent) {
			out = append(out, r)
		}
	}
	return out, nil
}

// tryAgain repeats the stage of a run that was refused access, as the try of its project.
func (e *Engine) tryAgain(c *change, run string) error {
	r, n, err := c.waiting(run, NeedAccess)
	if err != nil {
		return err
	}
	// The event stands at the moment of the repeat, by which its messages are known.
	if err := c.event(journal.Scope{Project: r.Project}, triedEvent, r.ID); err != nil {
		return err
	}
	return e.repeat(c, &r, &n)
}

// TryAccess makes the try of a suspended project with a run that waits because access was refused:
// the runs in turn, one at a time. It reports whether there are such runs, so that no new task is
// taken beside them.
func (e *Engine) TryAccess(ctx context.Context, project string) (there bool, err error) {
	err = e.write(ctx, journal.Autopilot, func(c *change) error {
		p, err := c.Project(project)
		if err != nil || !byItself(p) {
			return err
		}
		runs, err := c.refused(project)
		if err != nil || len(runs) == 0 {
			return err
		}
		there = true
		due, err := TryDue(c, p, c.now)
		if err != nil || !due {
			return err
		}
		ready, err := c.Runs(RunFilter{Project: project, Status: RunReady})
		if err != nil || e.GoesFirst(p, ready) {
			return err
		}
		_, tries, err := suspension(c, project)
		if err != nil {
			return err
		}
		return e.tryAgain(c, runs[len(tries)%len(runs)].ID)
	})
	return there, err
}

// worked lifts the suspension of a project whose newest try repeated this run, now that an attempt of
// it completed, and repeats the others that were refused.
func (e *Engine) worked(c *change, r *Run) error {
	p, err := c.Project(r.Project)
	if err != nil || !byItself(p) || p.Failures >= failuresToSuspend {
		return err
	}
	_, tries, err := suspension(c, p.ID)
	if err != nil || len(tries) == 0 || tries[len(tries)-1].Reason != r.ID {
		return err
	}
	others, err := c.refused(p.ID)
	if err != nil {
		return err
	}
	defer func(by journal.Actor) { c.by = by }(c.by)
	c.by = journal.Autopilot
	p.Suspended = ""
	if err := c.UpdateProject(p); err != nil {
		return err
	}
	if err := c.resumed(p.ID); err != nil {
		return err
	}
	for _, other := range others {
		if err := e.tryAgain(c, other.ID); err != nil {
			return err
		}
	}
	return nil
}

// lastTry is the newest try that repeated a run since a person last resumed its project, zero for none.
func lastTry(tx Tx, project, run string) (last journal.Event, err error) {
	all, err := tx.ProjectEvents(project, []string{triedEvent, resumedEvent})
	for _, e := range all {
		switch {
		case e.Type == triedEvent && e.Reason == run:
			last = e
		case e.Type == resumedEvent && e.Actor == journal.Person:
			last = journal.Event{}
		}
	}
	return last, err
}

// toldBefore reports a suspension for the same reason as the one before it, within a day and with no
// person's resume between: it was told then.
func toldBefore(tx Tx, e journal.Event) (bool, error) {
	all, err := tx.ProjectEvents(e.Project, []string{suspendedEvent, resumedEvent})
	var before journal.Event
	for _, x := range all {
		switch {
		case x.Seq >= e.Seq:
		case x.Type == suspendedEvent:
			before = x
		case x.Actor == journal.Person:
			before = journal.Event{}
		}
	}
	return before.Reason == e.Reason && e.OccurredAt.Sub(before.OccurredAt) < 24*time.Hour, err
}
