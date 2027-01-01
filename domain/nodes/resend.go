package nodes

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
)

// Without stops a sending that did not get through is made again, once whoever leads the run has seen
// that nothing of it stands in the way. Here is when it may be asked at all.

// attemptReturned says that the sending of an attempt of unknown outcome came back by itself, so no git
// of it goes on. attemptGone does not say that: it is written on the sandbox's word too.
const attemptReturned = "attempt.returned"

// resentAtMost is how often Reel repeats the sending of one run by itself since a person's last word.
const resentAtMost = 3

// What the looks at a sending came to: a branch of its name was there, and Reel leaves the sending to the person.
const (
	sendingSeen = "sending.seen"
	sendingLeft = "sending.left"
)

// SawBranch says whether the branch of a run was ever there, whatever it held, and keeps that a look sees
// it now. A push whose end nobody knew records nothing, and neither does the repeat that finds its branch.
func (e *Engine) SawBranch(ctx context.Context, run string, now bool) (before bool, err error) {
	err = e.write(ctx, journal.Reel, func(c *change) error {
		said, err := c.RunEvents(EventFilter{Run: run, Types: []string{"executor.pushed", "executor.branched", sendingSeen}, Limit: 1})
		if before = len(said) > 0; err != nil || before || !now {
			return err
		}
		r, err := c.Run(run)
		if err != nil {
			return err
		}
		return c.event(runScope(&r), sendingSeen, "")
	})
	return before, err
}

// LeaveUnsent ends the looks at the stop of a sending: from here it waits for the person, who is told.
func (e *Engine) LeaveUnsent(ctx context.Context, u Unsent) error {
	return e.write(ctx, journal.Reel, func(c *change) error {
		r, err := c.Run(u.Run)
		if err != nil || r.Status != RunWaiting {
			return err
		}
		last, err := c.RunEvents(EventFilter{Run: u.Run, Types: []string{"run." + string(RunWaiting), sendingLeft}, Limit: 1})
		if err != nil || len(last) == 0 || last[0].Seq != u.Stop {
			return err
		}
		return c.event(runScope(&r), sendingLeft, "")
	})
}

// Unsent is a stop of a run whose sending Reel may repeat by itself, if what is out there lets it. Stop is
// the number of the event by which the run began to wait.
type Unsent struct {
	Run  string
	Stop int64
}

// Unsent gives them with the times they began, and those the person took back from Reel, but for the runs
// refused access, which go with the suspension of their project.
func (e *Engine) Unsent(ctx context.Context) (mine map[Unsent]time.Time, back []Unsent, err error) {
	mine = map[Unsent]time.Time{}
	err = e.Store.Read(ctx, func(tx Tx) error {
		runs, err := tx.Runs(RunFilter{Status: RunWaiting})
		for _, r := range runs {
			_, ok, theirs, e := sendingOf(tx, r)
			stop, e2 := stoppedAt(tx, r.ID)
			if err = errors.Join(err, e, e2); !ok || r.Need == NeedAccess {
				continue
			}
			if u := (Unsent{r.ID, stop.Seq}); theirs {
				back = append(back, u)
			} else {
				mine[u] = stop.OccurredAt
			}
		}
		return err
	})
	return mine, back, err
}

func stoppedAt(tx Tx, run string) (e journal.Event, err error) {
	list, err := tx.RunEvents(EventFilter{Run: run, Types: []string{"run." + string(RunWaiting)}, Limit: 1})
	if len(list) > 0 {
		e = list[0]
	}
	return e, err
}

// Resend repeats the sending of a run that still waits at the stop and for the need it was looked at.
// Everything else is asked again in the write that repeats it.
func (e *Engine) Resend(ctx context.Context, run string, stop int64, need Need) error {
	return e.write(ctx, journal.Autopilot, func(c *change) error {
		r, err := c.Run(run)
		if err != nil {
			return err
		}
		n, ok, err := unsentOf(c, r)
		if err != nil {
			return err
		}
		at, err := stoppedAt(c, run)
		if err != nil {
			return err
		}
		held, err := e.talkHolds(c, run)
		if err != nil {
			return err
		}
		if !ok || held || at.Seq != stop || r.Need != need {
			return fmt.Errorf("%w: the sending is not Reel's to repeat any more", ErrRefused)
		}
		// The try of the suspended project, by which a sending that completes lifts the suspension.
		if r.Need == NeedAccess {
			if err := c.event(journal.Scope{Project: r.Project}, triedEvent, r.ID); err != nil {
				return err
			}
		}
		return e.repeat(c, &r, &n, "what was sent did not get through, so Reel sends it again by itself")
	})
}

// unsentOf is the node of ship of a run whose sending Reel may repeat by itself.
func unsentOf(tx Tx, r Run) (Node, bool, error) {
	n, ok, theirs, err := sendingOf(tx, r)
	return n, ok && !theirs, err
}

// sendingOf is the node of ship of a run that waits there for nothing a person has to decide: in a run
// without stops, after a sending that is over for certain and failed for what may pass. theirs says that
// the word of the person by which Reel would repeat it holds no more.
func sendingOf(tx Tx, r Run) (n Node, ok, theirs bool, err error) {
	if r.Status != RunWaiting || r.Mode != AutopilotFree || r.Need != NeedAttempts && r.Need != NeedUnknown && r.Need != NeedAccess {
		return n, false, false, nil
	}
	p, err := tx.Project(r.Project)
	if err != nil {
		return n, false, false, err
	}
	// Access is refused only in a suspended project, and a suspension that is a person's to lift stops this too.
	if p.Tampered != "" || strings.HasPrefix(p.Suspended, GitFilesChanged) || p.Suspended == "" && r.Need == NeedAccess {
		return n, false, false, nil
	}
	to, show := reach.Effective(r.Reach, p.Reach)
	theirs = p.Autopilot != Free || !r.Reach.Valid() || r.Reach == reach.Ask || to != r.Reach || show || trusted(tx, r.Project, "") != nil
	if _, paused, err := PauseOf(tx, r); err != nil || paused {
		return n, false, false, err
	}
	if _, cancelled, err := CancelAsked(tx, r.ID); err != nil || cancelled {
		return n, false, false, err
	}
	runs, err := tx.Runs(RunFilter{Project: r.Project, Task: r.Task})
	if err != nil {
		return n, false, false, err
	}
	if last, err := LastCounted(tx, runs); err != nil || last.ID != r.ID {
		return n, false, false, err
	}
	made, err := tx.Nodes(r.ID)
	if err != nil || len(made) == 0 {
		return n, false, false, err
	}
	n = made[len(made)-1]
	if n.Stage != process.Ship || n.Executor.Runtime != executors.Reel {
		return n, false, false, nil
	}
	list, err := tx.Attempts(n.ID)
	if err != nil || len(list) == 0 {
		return n, false, false, err
	}
	last := list[len(list)-1]
	if _, stopped, err := StopOf(tx, r.ID, last.ID); err != nil || stopped {
		return n, false, false, err
	}
	switch r.Need {
	case NeedAttempts:
		if !slices.Contains([]executors.ErrorKind{executors.Network, executors.Timeout, executors.ProviderLimit, executors.Cancelled}, last.Failure.Kind) {
			return n, false, false, nil
		}
	case NeedUnknown:
		// A sending Reel's own death cut may still push.
		returned, err := tx.RunEvents(EventFilter{Run: r.ID, Types: []string{attemptReturned}})
		if err != nil || r.Reason == StillRuns || last.Status != AttemptUnknown ||
			!slices.ContainsFunc(returned, func(e journal.Event) bool { return e.Attempt == last.ID }) {
			return n, false, false, err
		}
	}
	events, err := tx.RunEvents(EventFilter{Run: r.ID})
	resent, left := 0, false
	for _, e := range events {
		switch {
		case e.Type == sendingLeft, e.Type == "run."+string(RunWaiting):
			left = e.Type == sendingLeft
		case e.Actor == journal.Person:
			resent = 0
		case e.Type == "decision.retry" && e.Actor == journal.Autopilot &&
			slices.ContainsFunc(made, func(n Node) bool { return n.ID == e.Node && n.Stage == process.Ship }):
			resent++
		}
	}
	return n, err == nil && !left && resent < resentAtMost, theirs, err
}

// resendingNow says that an event is of a sending Reel repeats by itself: its repeat, or the stop that
// Reel still looks at. A refused access is told as any other, with the suspension.
func resendingNow(tx Tx, r Run, e journal.Event) (bool, error) {
	switch {
	case e.Type == "decision.retry":
		n, err := tx.Node(e.Node)
		return n.Stage == process.Ship, err
	case r.Need == NeedAccess:
		return e.Type == sendingLeft, nil
	case e.Type == "run."+string(RunWaiting):
		// Where both are read at once, the later one speaks.
		left, err := tx.RunEvents(EventFilter{Run: r.ID, Types: []string{sendingLeft}, After: e.Seq, Limit: 1})
		if err != nil || len(left) > 0 {
			return true, err
		}
		_, ok, err := unsentOf(tx, r)
		return ok, err
	}
	return false, nil
}
