package nodes

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/reach"
)

// A pause and a stop are a person's requests, as a cancel is: they are recorded first and honoured
// where nothing is broken by it. A pause lets the stage under way finish and begins no other; a stop
// ends the one under way. Of the pause the last word stands, and it goes to the run that replaced
// this one for another class.
const (
	pauseDecision = "pause"
	resumeChoice  = "resume"
	stopDecision  = "stop"
)

// ErrPersonsPause refuses an agent the pause a person asked for.
var ErrPersonsPause = fmt.Errorf("%w: the person paused this run; only they resume it, on Reel's page", ErrRefused)

// ErrHeld says that no attempt was taken because a pause was asked for: the run waits now.
var ErrHeld = errors.New("the run was paused")

// StillRuns is why a run waits as unknown when a lost attempt could not be proved stopped.
const StillRuns = "the process of a lost attempt may still run"

// attemptGone says that the processes of an attempt of unknown outcome are proved stopped.
const attemptGone = "attempt.gone"

// PauseOf is the pause that stands for a run, asked here or of the runs it replaced.
func PauseOf(tx Tx, r Run) (asked Decision, stands bool, err error) {
	for {
		list, err := tx.Decisions(r.ID)
		if err != nil {
			return asked, false, err
		}
		for _, d := range slices.Backward(list) {
			if d.Kind == pauseDecision {
				return d, d.Choice == pauseDecision, nil
			}
		}
		// A pause of the run whose conflict this one resolves ended when the wait for its merge went on.
		resolves, err := Resolves(tx, r)
		if err != nil || r.Previous == "" || resolves {
			return asked, false, err
		}
		if r, err = tx.Run(r.Previous); err != nil {
			return asked, false, err
		}
	}
}

// StopOf is the request to stop an attempt of a run.
func StopOf(tx Tx, run, attempt string) (asked Decision, found bool, err error) {
	list, err := tx.Decisions(run)
	i := slices.IndexFunc(list, func(d Decision) bool { return d.Kind == stopDecision && d.Attempt == attempt })
	if i < 0 {
		return asked, false, err
	}
	return list[i], true, err
}

func (c *change) askPause(r *Run, n *Node, choice, why string) error {
	question := "Pause the run?"
	if choice == resumeChoice {
		question = "Go on with the run?"
	}
	return c.decide(Decision{Scope: nodeScope(r, n), Kind: pauseDecision, Question: question, Options: []string{pauseDecision, resumeChoice}, Choice: choice, Reason: oneLine(why)})
}

// holdIfAsked stops a run for the pause that stands before anything of it begins.
func (e *Engine) holdIfAsked(c *change, r *Run, n *Node) (bool, error) {
	asked, stands, err := PauseOf(c, *r)
	if err != nil || !stands {
		return false, err
	}
	_, err = e.settle(c, r, n, Situation{Need: heldAs(asked)}, pending{})
	return true, err
}

// Pause asks for a run to begin nothing more. With no attempt active it waits at once, otherwise when
// the next one would be taken; where the run waits for the person, after their answer. Asked again it does nothing. Over the pause of a conversation it is
// written all the same: the run is then the person's to resume, and no end of a talk lifts it.
func (e *Engine) Pause(ctx context.Context, run, why string) error {
	return e.write(ctx, journal.Person, func(c *change) error { return e.pause(c, run, why) })
}

func (e *Engine) pause(c *change, run, why string) error {
	r, err := c.Run(run)
	if err != nil {
		return err
	}
	if r.Status.Finished() {
		return fmt.Errorf("%w: the run is %s", ErrRefused, r.Status)
	}
	asked, stands, err := PauseOf(c, r)
	talk := stands && talkPause(asked)
	// A person's word over an agent's pause is written, or the agent could lift what they asked for.
	over := stands && asked.By == journal.Agent && c.by == journal.Person
	if err != nil || stands && !talk && !over {
		return err
	}
	// Written over a conversation's, an agent's pause would be one the agent lifts.
	if talk && c.by == journal.Agent {
		return fmt.Errorf("%w: a conversation about the run holds it already", ErrRefused)
	}
	if err := c.notCancelled(run); err != nil {
		return err
	}
	// A person sets a run aside at its question too: it pauses once that is answered. An agent has nothing
	// of it to pause, and its pause would stand in the way of the person's answer.
	if r.Status == RunWaiting && !talk && !over && c.by == journal.Agent {
		return fmt.Errorf("%w: the run waits for the person, so nothing of it runs that could be paused", ErrRefused)
	}
	n, err := c.lastNode(run)
	if err != nil {
		return err
	}
	list, err := c.Attempts(n.ID)
	if err != nil {
		return err
	}
	if err := c.askPause(&r, &n, pauseDecision, why); err != nil {
		return err
	}
	if r.Status == RunWaiting {
		// What it waits for besides stays what it asks of the person.
		if r.Need != NeedDiscussed {
			return nil
		}
		return c.wait(&r, &n, NeedPaused)
	}
	if slices.ContainsFunc(list, func(a Attempt) bool { return !a.Status.Finished() }) {
		return nil
	}
	_, err = e.holdIfAsked(c, &r, &n)
	return err
}

// Resume has a paused run go on. A run that is not paused and has no request does nothing.
func (e *Engine) Resume(ctx context.Context, run, why string) error {
	return e.resume(ctx, run, why, true)
}

// TakeBack forgets a pause that was asked for and is not honoured yet. A run that has paused in the
// meantime goes on only by Resume, whose question is another one.
func (e *Engine) TakeBack(ctx context.Context, run, why string) error {
	return e.resume(ctx, run, why, false)
}

func (e *Engine) resume(ctx context.Context, run, why string, honoured bool) error {
	return e.write(ctx, journal.Person, func(c *change) error {
		r, err := c.Run(run)
		if err != nil || r.Status.Finished() {
			return err
		}
		if e.talking(run) {
			return fmt.Errorf("%w: a conversation about the run is open", ErrRefused)
		}
		asked, stands, err := PauseOf(c, r)
		if err != nil {
			return err
		}
		// An agent lifts what an agent paused and nothing else: not a person's pause, and not a
		// conversation's.
		if stands && c.by == journal.Agent && (asked.By != journal.Agent || talkPause(asked)) {
			return ErrPersonsPause
		}
		if stands && talkPause(asked) {
			return fmt.Errorf("%w: the run waits on a conversation: go on from there", ErrRefused)
		}
		paused := r.Status == RunWaiting && r.Need == NeedPaused
		if paused && !honoured {
			return fmt.Errorf("%w: the run has paused in the meantime: resume it", ErrRefused)
		}
		if !stands && !paused {
			return nil
		}
		if err := c.notCancelled(run); err != nil {
			return err
		}
		// A run that still runs would go on, and no write of its row would ask.
		if err := trusted(c, r.Project, ""); err != nil {
			return err
		}
		n, err := c.lastNode(run)
		if err != nil {
			return err
		}
		// First the word, or the move would meet the request it takes back.
		if err := c.askPause(&r, &n, resumeChoice, why); err != nil || !paused {
			return err
		}
		return c.goOn(&r)
	})
}

// Stop asks to end one attempt of a run. It is recorded before its process is stopped, and names the
// attempt so that a late press never ends the next one.
func (e *Engine) Stop(ctx context.Context, run, attempt, why string) error {
	return e.write(ctx, journal.Person, func(c *change) error {
		if _, err := c.Run(run); err != nil {
			return err
		}
		r, n, a, err := c.held(attempt)
		if err != nil {
			return err
		}
		if r.ID != run {
			return fmt.Errorf("%w: the attempt is of another run", ErrRefused)
		}
		if _, asked, err := StopOf(c, run, attempt); err != nil || asked {
			return err
		}
		if a.Status.Finished() {
			return fmt.Errorf("%w: it had ended already, so nothing was stopped", ErrRefused)
		}
		if err := c.notCancelled(run); err != nil {
			return err
		}
		return c.decide(Decision{Scope: attemptScope(&r, &n, &a), Kind: stopDecision, Question: "Stop the stage?", Options: []string{stopDecision, "keep"}, Choice: stopDecision, Reason: oneLine(why)})
	})
}

// StopRequested reports whether a person asked to stop an attempt. Whoever runs it stops it then.
func (e *Engine) StopRequested(ctx context.Context, attempt string) (requested bool, err error) {
	err = e.Store.Read(ctx, func(tx Tx) error {
		r, _, _, err := (&change{Tx: tx}).held(attempt)
		if err != nil {
			return err
		}
		_, requested, err = StopOf(tx, r.ID, attempt)
		return err
	})
	return requested, err
}

// stopped ends the stage a person stopped: its node is over and the run is theirs, or the stage runs
// again where it was stopped for an agreement.
func (e *Engine) stopped(c *change, r *Run, n *Node) error {
	if from, owed, err := c.unmet(r); err != nil {
		return err
	} else if owed {
		return e.redo(c, r, &from)
	}
	if err := c.moveNode(r, n, NodeCancelled, string(NeedStopped)); err != nil {
		return err
	}
	_, err := e.settle(c, r, n, Situation{Need: NeedStopped}, pending{})
	return err
}

// Lost are the attempts of unknown outcome whose processes nobody proved stopped, of every run that
// worked in the tree of this one, closed and replaced ones too.
func (e *Engine) Lost(ctx context.Context, run string) (lost []Attempt, err error) {
	err = e.Store.Read(ctx, func(tx Tx) error {
		r, err := tx.Run(run)
		if err != nil {
			return err
		}
		unknown, err := tx.UnknownAttempts(r.Project, r.Tree)
		if err != nil {
			return err
		}
		for _, a := range unknown {
			n, err := tx.Node(a.Node)
			if err != nil {
				return err
			}
			if said, err := saidGone(tx, n.Run, a.ID); err != nil {
				return err
			} else if !said {
				lost = append(lost, a)
			}
		}
		return nil
	})
	return lost, err
}

func saidGone(tx Tx, run, attempt string) (bool, error) {
	said, err := tx.RunEvents(EventFilter{Run: run, Types: []string{attemptGone}})
	return slices.ContainsFunc(said, func(ev journal.Event) bool { return ev.Attempt == attempt }), err
}

// Gone records that the processes of a lost attempt are stopped. It is said once.
func (e *Engine) Gone(ctx context.Context, attempt string) error {
	return e.write(ctx, journal.Reel, func(c *change) error {
		r, n, a, err := c.held(attempt)
		if err != nil {
			return err
		}
		return c.gone(&r, &n, &a)
	})
}

func (c *change) gone(r *Run, n *Node, a *Attempt) error {
	if said, err := saidGone(c, r.ID, a.ID); err != nil || said {
		return err
	}
	return c.event(attemptScope(r, n, a), attemptGone, "")
}

// MayRun has a running run wait, because a lost process may still work where its next attempt would.
// It is no failure of the run's own.
func (e *Engine) MayRun(ctx context.Context, run string) error {
	return e.write(ctx, journal.Reel, func(c *change) error {
		r, err := c.Run(run)
		if err != nil || r.Status != RunRunning {
			return err
		}
		n, err := c.lastNode(run)
		if err != nil {
			return err
		}
		return c.wait(&r, &n, NeedUnknown, StillRuns)
	})
}

// pullHeld is written when a merge is to be held: the forge is asked how the pull request stands
// before anything is said of it, since a merge may have gone through. Where Reel had left it and was to look
// again, nothing is asked, and the end that is written keeps the doubt there was.
const pullHeld = "pull.hold"

// HoldMerge is a person's word that the pull request of a finished run is not to be merged.
func (e *Engine) HoldMerge(ctx context.Context, run, why string) error {
	return e.write(ctx, journal.Person, func(c *change) error {
		r, err := c.Run(run)
		if err != nil {
			return err
		}
		p, err := PullOf(c, run)
		if err != nil || p.Held {
			return err
		}
		sent, err := c.sentPull(run)
		if err != nil {
			return err
		}
		switch {
		case r.Status != RunCompleted || r.Reach != reach.Merge || !sent:
			return fmt.Errorf("%w: the run has no pull request that waits to be merged", ErrRefused)
		case p.Ended:
			// Reel would look at it again by itself: that is over, by the person's own word.
			left, _, err := LeftPullOf(c, r, p)
			if err != nil || left.Looks.IsZero() || why == TalkHold {
				return errors.Join(err, fmt.Errorf("%w: the wait for the merge has ended", ErrRefused))
			}
			if err := c.event(runScope(&r), pullHeld, oneLine(why)); err != nil {
				return err
			}
			reason := LeftChosen
			if MayBeMerged(left.Reason) {
				reason = LeftHeldUnsure
			}
			return c.event(runScope(&r), PullLeft, reason)
		case p.Waits():
			return fmt.Errorf("%w: you are asked about the merge: answer that", ErrRefused)
		}
		return c.event(runScope(&r), pullHeld, oneLine(why))
	})
}

// sentPull reports whether a run sent a pull request or a branch.
func (c *change) sentPull(run string) (bool, error) {
	list, err := c.Nodes(run)
	if err != nil {
		return false, err
	}
	for _, n := range list {
		if n.Output == "" {
			continue
		}
		a, err := c.Artifact(n.Output)
		if err != nil || a.Kind == artifacts.PullRequest {
			return err == nil, err
		}
	}
	return false, nil
}
