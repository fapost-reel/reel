package nodes

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
)

// Proof is what the daemon could check about an attempt it lost.
type Proof struct {
	ProcessStopped, CleanTree bool
	// Why is told to the person where the run then waits with an unknown outcome.
	Why string
}

// daemonStopped is the reason of the event of an attempt that Recover found still active. LostWhy reads it in
// old records too, so the words stay.
const daemonStopped = "the daemon stopped"

// Recover is run when the daemon starts, before anything else claims an attempt. Every attempt
// still active was lost, a scheduled one included: its process may have started before anybody
// wrote that down. probe says what is known about each; nil means nothing is. Then a raised class
// and a gate that a crash kept from the task's files are written, the review files that are behind, and
// a task that was to be marked ready.
func (e *Engine) Recover(ctx context.Context, probe func(Run, Attempt) Proof) error {
	var lost []Attempt
	runs := map[string]Run{}
	if err := e.Store.Read(ctx, func(tx Tx) (err error) {
		if lost, err = tx.ActiveAttempts(); err != nil {
			return err
		}
		for _, a := range lost {
			c := &change{Tx: tx}
			r, _, _, err := c.held(a.ID)
			if err != nil {
				return err
			}
			runs[a.ID] = r
		}
		return nil
	}); err != nil {
		return err
	}
	proofs := map[string]Proof{}
	for _, a := range lost {
		if probe != nil {
			proofs[a.ID] = probe(runs[a.ID], a)
		}
	}
	// A daemon that is stopping leaves the attempt active: what a probe could not finish the next
	// start finishes, and no repeat is spent on it.
	if err := ctx.Err(); err != nil {
		return err
	}
	err := e.write(ctx, journal.Reel, func(c *change) error {
		for _, was := range lost {
			c.by = journal.Reel
			r, n, a, err := c.held(was.ID)
			if err != nil {
				return err
			}
			if a.Status.Finished() {
				continue
			}
			a.Failure.Kind = executors.Unknown
			if err := c.moveAttempt(&r, &n, &a, AttemptUnknown, daemonStopped); err != nil {
				return err
			}
			p := proofs[a.ID]
			if p.ProcessStopped {
				if err := c.gone(&r, &n, &a); err != nil {
					return err
				}
			}
			if err := e.lost(c, &r, &n, Situation{ProcessStopped: p.ProcessStopped, CleanTree: p.CleanTree}, p.Why); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if err := e.writeClasses(ctx); err != nil {
		return err
	}
	// A gate that cannot be written holds nothing else back. Ready comes last: it asks for the receipt.
	return errors.Join(e.writeGates(ctx), e.writeReviews(ctx), e.signUnfinished(ctx))
}

// writeClasses finishes the writing of the class for every unfinished run that replaced another, or
// that waits with the class it judged, and has no event that says how it went.
func (e *Engine) writeClasses(ctx context.Context) error {
	var replaced, waiting []string
	if err := e.Store.Read(ctx, func(tx Tx) error {
		for _, status := range []RunStatus{RunRunning, RunWaiting, RunReady} {
			runs, err := tx.Runs(RunFilter{Status: status})
			if err != nil {
				return err
			}
			for _, r := range runs {
				// Notes written again replace a run of the same class: there is none to write.
				if r.Previous != "" && !r.Release {
					replaced = append(replaced, r.Previous)
				}
				if r.Class == "" && r.Status == RunWaiting && r.Need == NeedClass {
					waiting = append(waiting, r.ID)
				}
			}
		}
		return nil
	}); err != nil {
		return err
	}
	for _, run := range waiting {
		if err := e.keepClass(ctx, run); err != nil {
			return err
		}
	}
	for _, previous := range replaced {
		if err := e.writeClass(ctx, previous); err != nil {
			return err
		}
	}
	return nil
}

// WouldDo says what lost would do with an attempt, given that its process is proved stopped and its tree
// is as it found it. Nothing is written, and it waits for a finished attempt.
func (e *Engine) WouldDo(ctx context.Context, attempt string) (does Action, err error) {
	does = Wait
	err = e.Store.Read(ctx, func(tx Tx) error {
		c := &change{Tx: tx}
		r, n, a, err := c.held(attempt)
		if err != nil {
			return err
		}
		does, err = c.wouldDo(&r, &n, &a)
		return err
	})
	return does, err
}

func (c *change) wouldDo(r *Run, n *Node, a *Attempt) (Action, error) {
	if a.Status.Finished() {
		return Wait, nil
	}
	stage, _ := r.Route.Stage(n.Stage)
	s := Situation{ProcessStopped: true, CleanTree: true, Reader: stage.Output == artifacts.PlanCheck}
	_, cancelled, stopped, err := c.lostFacts(r, n, a.ID, &s)
	if err != nil || cancelled || stopped {
		return Wait, err
	}
	return Decide(r.Mode, s), nil
}

// lostFacts fills in what the records say about the repeat of a lost attempt: lost and the question
// asked before it read them here, so that they cannot disagree.
func (c *change) lostFacts(r *Run, n *Node, attempt string, s *Situation) (cancel string, cancelled, stopped bool, err error) {
	list, err := c.Attempts(n.ID)
	if err != nil {
		return "", false, false, err
	}
	stage, _ := r.Route.Stage(n.Stage)
	s.Need, s.OwnTreeOnly = NeedUnknown, !stage.ActsOutside
	// Asked before it is written, the attempt is to be counted as the lost one it will be.
	if i := slices.IndexFunc(list, func(a Attempt) bool { return a.ID == attempt }); i >= 0 {
		list[i].Status = AttemptUnknown
	}
	s.AttemptsLeft = spent(list) < n.MaxAttempts
	if cancel, cancelled, err = c.cancelRequest(r.ID); err != nil {
		return "", false, false, err
	}
	_, stopped, err = StopOf(c, r.ID, attempt)
	return cancel, cancelled, stopped, err
}

// LostWhy says, of a run that waits with an unknown outcome, that it was Reel that stopped under the stage,
// and that the stage was repeated already: "" where Reel did not lose the last attempt.
func LostWhy(tx Tx, r Run) (string, error) {
	if r.Status != RunWaiting || r.Need != NeedUnknown || r.Reason == StillRuns {
		return "", nil
	}
	made, err := tx.Nodes(r.ID)
	if err != nil || len(made) == 0 {
		return "", err
	}
	n := made[len(made)-1]
	list, err := tx.Attempts(n.ID)
	if err != nil || len(list) == 0 || list[len(list)-1].Status != AttemptUnknown {
		return "", err
	}
	last := list[len(list)-1].ID
	events, err := tx.RunEvents(EventFilter{Run: r.ID, Types: []string{"attempt." + string(AttemptUnknown)}})
	if err != nil || !slices.ContainsFunc(events, func(e journal.Event) bool { return e.Attempt == last && e.Reason == daemonStopped }) {
		return "", err
	}
	said, earlier := "Reel itself stopped while "+n.Stage+" was under way.", 0
	for _, a := range list[:len(list)-1] {
		if a.Status == AttemptUnknown {
			earlier++
		}
	}
	// Not "Reel repeated it": a person may have.
	switch {
	case earlier == 1:
		said += " The stage had already been repeated once after an attempt whose end nobody knows."
	case earlier > 1:
		said += fmt.Sprintf(" The stage had already been repeated %d times after attempts whose end nobody knows.", earlier)
	}
	return said, nil
}
