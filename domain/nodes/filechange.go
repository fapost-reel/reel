package nodes

import (
	"context"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/knowledge"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/settings"
)

// ChangeKind is what a change is of: the team's file or a set of decisions on knowledge.
type ChangeKind string

const (
	TeamSettings       ChangeKind = "team"
	KnowledgeDecisions ChangeKind = "knowledge"
)

// word is what the journal calls a change of the kind: "knowledge." names are taken by the runs.
func (k ChangeKind) word() string {
	if k == KnowledgeDecisions {
		return "decisions"
	}
	return string(k)
}

// ChangeState is where a change a person said yes to is.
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

// UnderWay reports a state in which the project takes no other change of the kind.
func (s ChangeState) UnderWay() bool { return s == ChangeSending || s == ChangeWaiting }

// FileChange is one change of files of a project that a person said yes to: of the team's file, or
// of documents of knowledge as their decisions leave them.
type FileChange struct {
	ID, Project string
	Kind        ChangeKind
	// Branch carries the commit, Base is the commit it stands on and BaseBranch where its pull
	// request goes. Level is how far the person's yes took it.
	Branch, Base, BaseBranch string
	Level                    reach.Level
	// Keys, Created and Text are of the team's file: the keys that change, whether the file is new,
	// and the file as it was shown.
	Keys    []string
	Created bool
	Text    string
	// Files and Decisions are of decisions on knowledge: each document whole, as it was and as it is
	// to be, and what the person decided.
	Files     []WrittenFile
	Decisions []knowledge.Decision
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

// WrittenFile is a file of a change, whole, as it was at the base and as it is to be.
type WrittenFile struct {
	Path          string
	Before, After []byte
}

// Commit is a commit of a change. The same one, built again by the same person, has the same hash.
type Commit struct {
	// Parent is the commit it stands on.
	Parent  string
	Files   []FileEdit
	Message string
	At      time.Time
}

// FileEdit is a file of a commit: Had says that it is there at the parent, Before what it holds
// there, After what it is to hold.
type FileEdit struct {
	Path          string
	Had           bool
	Before, After []byte
}

// Allowed refuses a commit that holds anything but the team's file alone, or documents of knowledge
// that are there already.
func (c Commit) Allowed() error {
	if len(c.Files) == 1 && c.Files[0].Path == settings.TeamFile {
		return nil
	}
	if len(c.Files) == 0 {
		return fmt.Errorf("%w: a commit of no file", ErrRefused)
	}
	seen := map[string]bool{}
	for _, f := range c.Files {
		p := f.Path
		if !f.Had || seen[p] || path.Clean(p) != p || !strings.HasPrefix(p, ".ai/knowledge/") || !strings.HasSuffix(p, ".md") {
			return fmt.Errorf("%w: a commit of decisions holds documents of .ai/knowledge that are there, each once, not %q", ErrRefused, p)
		}
		seen[p] = true
	}
	return nil
}

// HeldError names the documents that an earlier set decided and still holds.
type HeldError struct{ IDs []string }

func (e *HeldError) Error() string {
	return "decided in an earlier set that is not done with: " + strings.Join(e.IDs, ", ") + "; ask to decide them again if that set is to be passed over"
}

func (e *HeldError) Is(target error) bool { return target == ErrRefused }

// Holds reports whether the set still keeps the document of a decision, shown as it was to it, from
// being decided again. Whether its pull request was closed or its branch is gone is the caller's to
// ask.
func (c FileChange) Holds(d knowledge.Decision) bool {
	return c.Kind == KnowledgeDecisions && c.State != ChangeMerged &&
		slices.ContainsFunc(c.Decisions, func(e knowledge.Decision) bool { return e.Path == d.Path && e.Shown == d.Shown })
}

// Anew is what a set of decisions is recorded against: when it began to be prepared, before the
// default branch was read, and the earlier sets found to hold nothing any more.
type Anew struct {
	Since    time.Time
	Released []string
}

// RecordFileChange writes a person's yes to a change. A project has one of each kind under way at a
// time. A set of decisions takes no document an earlier set holds, unless the person asked for that
// document anew, and none is taken while another set merged since this one began.
func (e *Engine) RecordFileChange(ctx context.Context, c FileChange, anew Anew) error {
	return e.write(ctx, journal.Person, func(tx *change) error {
		all, err := tx.FileChanges(c.Project, c.Kind)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(all, func(o FileChange) bool { return o.State.UnderWay() }) {
			what := "change of the team's settings"
			if c.Kind == KnowledgeDecisions {
				what = "set of decisions"
			}
			return fmt.Errorf("%w: the last %s is still under way: wait until it is merged or left open", ErrRefused, what)
		}
		var held []string
		for _, o := range all {
			if c.Kind == KnowledgeDecisions && o.State == ChangeMerged && o.UpdatedAt.After(anew.Since) {
				return fmt.Errorf("%w: another set of decisions was merged while this one was prepared: decide again", ErrFileChanged)
			}
			if slices.Contains(anew.Released, o.ID) {
				continue
			}
			for _, d := range c.Decisions {
				if !d.Again && o.Holds(d) && !slices.Contains(held, d.ID) {
					held = append(held, d.ID)
				}
			}
		}
		if len(held) > 0 {
			return &HeldError{IDs: held}
		}
		c.UpdatedAt = tx.now
		if err := tx.InsertFileChange(c); err != nil {
			return err
		}
		return tx.event(journal.Scope{Project: c.Project}, c.Kind.word()+"."+string(c.State), c.ID)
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
		return tx.event(journal.Scope{Project: c.Project}, was.Kind.word()+"."+string(c.State), reason)
	})
}
