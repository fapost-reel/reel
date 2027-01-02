package nodes

import (
	"context"
	"fmt"
	"strings"
	"time"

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
	// triedEvent is a try of a suspended project: its reason is the run that was repeated or, with lookedFor,
	// looked at, or else what became of the look at the queue.
	triedEvent = "autopilot.tried"
	// resumedEvent is written when a suspension is lifted, by a person or by Reel.
	resumedEvent = "autopilot.resumed"
	firstTry     = 30 * time.Minute
	longestTry   = 4 * time.Hour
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

// suspension is what the records say of a project that is suspended.
type suspension struct {
	// began is the event of it, tries those of the tries since.
	began journal.Event
	tries []journal.Event
	// refused are the autopilot's runs that wait since then because access was refused. While there is one
	// no new task is taken: it would only be refused too. may are those Reel may repeat by itself, and
	// outside says that one of the others stands at a stage that acts outside, which no try of another run
	// answers.
	refused, may []Run
	outside      bool
	// sends are the refused runs at a stage that acts outside, which nothing repeats without a look, and
	// looks is how often each run at ship was looked at.
	sends map[string]bool
	looks map[string]int
}

// A try of a run at ship begins with a look at what is out there, which is written as this and the run.
const lookedFor = "look "

func suspensionOf(tx Tx, project string) (s suspension, err error) {
	all, err := tx.ProjectEvents(project, []string{suspendedEvent, triedEvent})
	if err != nil {
		return s, err
	}
	for _, e := range all {
		switch n := len(s.tries); {
		case e.Type == suspendedEvent:
			s.began, s.tries, s.looks, s.sends = e, nil, map[string]int{}, map[string]bool{}
		// The sending that follows a look is the same try.
		case n > 0 && s.tries[n-1].Reason == lookedFor+e.Reason:
			s.tries[n-1] = e
		default:
			if run, looked := strings.CutPrefix(e.Reason, lookedFor); looked && s.looks != nil {
				s.looks[run]++
			}
			s.tries = append(s.tries, e)
		}
	}
	waiting, err := tx.Runs(RunFilter{Project: project, Status: RunWaiting})
	if err != nil {
		return s, err
	}
	for _, r := range waiting {
		if !r.Mode.Autopilot() || r.Need != NeedAccess {
			continue
		}
		waited, err := tx.RunEvents(EventFilter{Run: r.ID, Types: []string{"run." + string(RunWaiting)}, After: s.began.Seq, Limit: 1})
		if err != nil {
			return s, err
		}
		if len(waited) == 0 {
			continue
		}
		made, err := tx.Nodes(r.ID)
		if err != nil {
			return s, err
		}
		stage, _ := r.Route.Stage(made[len(made)-1].Stage)
		_, cancelling, err := CancelAsked(tx, r.ID)
		if err != nil {
			return s, err
		}
		_, paused, err := PauseOf(tx, r)
		if err != nil {
			return s, err
		}
		s.refused, s.outside = append(s.refused, r), s.outside || stage.ActsOutside
		if stage.ActsOutside && s.sends != nil {
			s.sends[r.ID] = true
		}
		_, unsent, err := unsentOf(tx, r)
		if err != nil {
			return s, err
		}
		if r.Mode == AutopilotFree && !cancelling && !paused && (!stage.ActsOutside || unsent && s.looks[r.ID] < sendingLooks) {
			s.may = append(s.may, r)
		}
	}
	return s, nil
}

// NextTry is when Reel tries a suspended project again by itself: false when it does not, as where every
// run that was refused access is a person's to repeat.
func NextTry(tx Tx, p Project) (at time.Time, ok bool, err error) {
	if !byItself(p) {
		return at, false, nil
	}
	s, err := suspensionOf(tx, p.ID)
	if err != nil || s.began.Seq == 0 || len(s.refused) > 0 && len(s.may) == 0 {
		return at, false, err
	}
	last := append([]journal.Event{s.began}, s.tries...)[len(s.tries)]
	// A run that failed since is a newer sign that the cause holds.
	failed, err := tx.RunEvents(EventFilter{Every: true, After: last.Seq, Types: []string{failureCounted}})
	for _, e := range failed {
		if e.Project == p.ID {
			last = e
		}
	}
	return last.OccurredAt.Round(0).Add(min(firstTry<<min(len(s.tries), 3), longestTry)), err == nil, err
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

// liftSuspension ends a suspension by itself.
func (c *change) liftSuspension(p Project) error {
	defer func(by journal.Actor) { c.by = by }(c.by)
	c.by, p.Suspended = journal.Autopilot, ""
	if err := c.UpdateProject(p); err != nil {
		return err
	}
	return c.event(journal.Scope{Project: p.ID}, resumedEvent, "")
}

// tryStart is the start of a new task as the try of a suspended project. After failed runs it stays
// suspended until one completes, so that one task alone is tried.
func (c *change) tryStart(p Project, task string) error {
	if p.Failures >= failuresToSuspend {
		return c.event(journal.Scope{Project: p.ID}, triedEvent, "task "+task)
	}
	return c.liftSuspension(p)
}

// tryAgain repeats the stage of a run that was refused access, as the try of its project.
func (e *Engine) tryAgain(c *change, run string) error {
	defer func(by journal.Actor) { c.by = by }(c.by)
	c.by = journal.Autopilot
	r, n, err := c.waiting(run, NeedAccess)
	if err != nil {
		return err
	}
	// The event stands at the moment of the repeat, by which its messages are known.
	if err := c.event(journal.Scope{Project: r.Project}, triedEvent, r.ID); err != nil {
		return err
	}
	return e.repeat(c, &r, &n, "access was refused, and after a pause Reel tries again by itself")
}

// sendingLooks is how often one run at ship is looked at while its project is suspended.
const sendingLooks = 10

// TryAccess makes the try of a suspended project with a run that waits because access was refused: the
// runs in turn, one at a time. It reports whether there are such runs, repeatable or not, so that no new
// task is taken beside them. A run at ship is not repeated here: look names it, for the leader to look
// at what is out there and then Resend it.
func (e *Engine) TryAccess(ctx context.Context, project string) (there bool, look string, err error) {
	err = e.write(ctx, journal.Autopilot, func(c *change) error {
		p, err := c.Project(project)
		if err != nil || !byItself(p) {
			return err
		}
		s, err := suspensionOf(c, project)
		there = len(s.refused) > 0
		if err != nil || len(s.may) == 0 {
			return err
		}
		ready, err := c.Runs(RunFilter{Project: project, Status: RunReady})
		if err != nil || e.GoesFirst(p, ready) {
			return err
		}
		if due, err := TryDue(c, p, c.now); err != nil || !due {
			return err
		}
		next := s.may[len(s.tries)%len(s.may)]
		if s.sends[next.ID] {
			look = next.ID
			return c.event(journal.Scope{Project: project}, triedEvent, lookedFor+next.ID)
		}
		return e.tryAgain(c, next.ID)
	})
	return there, look, err
}

// worked lifts the suspension of a project whose newest try repeated this run, now that an attempt of
// it completed, and repeats the others that were refused. Failed runs that suspended it are answered by
// a run that completes alone, and a refusal at a stage that acts outside by a person or by a sending of
// its own that completes.
func (e *Engine) worked(c *change, r *Run) error {
	p, err := c.Project(r.Project)
	if err != nil || !byItself(p) {
		return err
	}
	s, err := suspensionOf(c, p.ID)
	if err != nil || len(s.tries) == 0 || s.tries[len(s.tries)-1].Reason != r.ID {
		return err
	}
	if p.Failures < failuresToSuspend && !s.outside {
		if err := c.liftSuspension(p); err != nil {
			return err
		}
	}
	for _, other := range s.may {
		// A run at ship is looked at first.
		if s.sends[other.ID] {
			continue
		}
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
