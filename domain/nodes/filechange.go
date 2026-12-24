package nodes

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/reach"
)

// ChangeState is where a change of the team's file is.
type ChangeState string

const (
	// ChangeSending has a commit and steps outside this machine or in the person's repository ahead of
	// it, ChangeWaiting a pull request that is to be merged. In both the change is under way.
	ChangeSending ChangeState = "sending"
	ChangeWaiting ChangeState = "waiting"
	// The ends: merged; a pull request left open; a branch pushed; a branch kept in the project's own
	// repository; nothing of it sent.
	ChangeMerged ChangeState = "merged"
	ChangeOpened ChangeState = "opened"
	ChangePushed ChangeState = "pushed"
	ChangeKept   ChangeState = "kept"
	ChangeFailed ChangeState = "failed"
)

// UnderWay reports a state in which the project takes no other change.
func (s ChangeState) UnderWay() bool { return s == ChangeSending || s == ChangeWaiting }

// FileChange is one change of a project's team file that a person said yes to.
type FileChange struct {
	ID, Project string
	// Branch carries the commit, Base is the commit it stands on and BaseBranch where its pull
	// request goes. Level is how far the person's yes took it.
	Branch, Base, BaseBranch string
	Level                    reach.Level
	// Keys are the changed ones, Created says that the file is new, Text is the file as it was shown.
	Keys    []string
	Created bool
	Text    string
	// Commit is the hash of the one commit, At its time.
	Commit string
	At     time.Time
	State  ChangeState
	Reason string
	// PullURL and PullNumber are of the pull request, OpenedAt when it was opened.
	PullURL    string
	PullNumber int
	OpenedAt   time.Time
	// Landed is a commit of the default branch that holds the merge, "" when none is known.
	Landed    string
	UpdatedAt time.Time
}

// RecordFileChange writes a person's yes to a change. A project has one under way at a time.
func (e *Engine) RecordFileChange(ctx context.Context, c FileChange) error {
	return e.write(ctx, journal.Person, func(tx *change) error {
		all, err := tx.FileChanges(c.Project)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(all, func(o FileChange) bool { return o.State.UnderWay() }) {
			return fmt.Errorf("%w: the last change of the team's settings is still under way: wait until it is merged or left open", ErrRefused)
		}
		c.UpdatedAt = tx.now
		if err := tx.InsertFileChange(c); err != nil {
			return err
		}
		return tx.event(journal.Scope{Project: c.Project}, "team."+string(c.State), c.ID)
	})
}

// MoveFileChange writes where a change got. A change that has ended is not moved.
func (e *Engine) MoveFileChange(ctx context.Context, c FileChange) error {
	return e.write(ctx, journal.Reel, func(tx *change) error {
		was, err := tx.FileChange(c.ID)
		if err != nil {
			return err
		}
		if !was.State.UnderWay() || c.State == ChangeSending && was.State != ChangeSending {
			return fmt.Errorf("%w: a change cannot go from %s to %s", ErrRefused, was.State, c.State)
		}
		c.UpdatedAt = tx.now
		if err := tx.UpdateFileChange(c); err != nil {
			return err
		}
		reason := c.Reason
		if reason == "" {
			reason = c.ID
		}
		return tx.event(journal.Scope{Project: c.Project}, "team."+string(c.State), reason)
	})
}
