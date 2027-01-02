package nodes

import (
	"context"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/knowledge"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/settings"
)

// ChangeKind is what a change is of: the team's file, a set of decisions on knowledge, a set of
// edits of a roadmap, an edit of a specification or the section of the board.
type ChangeKind string

const (
	TeamSettings       ChangeKind = "team"
	KnowledgeDecisions ChangeKind = "knowledge"
	RoadmapEdits       ChangeKind = "roadmap"
	SpecEdits          ChangeKind = "spec"
	BoardText          ChangeKind = "board"
)

// ChangeKinds are all of them: what is sent, and what holds a project, asks for each.
func ChangeKinds() []ChangeKind {
	return []ChangeKind{TeamSettings, KnowledgeDecisions, RoadmapEdits, SpecEdits, BoardText}
}

// word is what the journal calls a change of the kind: "knowledge." names are taken by the runs.
func (k ChangeKind) word() string {
	switch k {
	case KnowledgeDecisions:
		return "decisions"
	// "spec." would read as a specification's own event.
	case SpecEdits:
		return "spectext"
	// "board." are the events of the yes to one.
	case BoardText:
		return "boardtext"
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
	// and the file as it was shown. Where the board is set up, Created and Text are of the process file
	// and Keys the address of the tracker and then the columns.
	Keys    []string
	Created bool
	Text    string
	// Files and Decisions are of decisions on knowledge: each document whole, as it was and as it is
	// to be, and what the person decided. Of roadmap edits Files is the one roadmap, of an edit of a
	// specification its spec.md, its roadmap.md or both.
	Files     []WrittenFile
	Decisions []knowledge.Decision
	// Edits are of roadmap edits: each item as the person saw it and what was done with it.
	Edits []RoadmapEdit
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

// The actions of an edit of a roadmap: a task is named on an item, or an item is checked.
const (
	EditFile  = "file"
	EditCheck = "check"
)

// RoadmapEdit is one item of a set of roadmap edits: the item as the person was shown it, and what
// was done with it. Task is the id named on the item, or the one whose item was checked.
type RoadmapEdit struct {
	Spec, Handle, Text string
	Phase              int
	Action, Task       string
}

// SpecID is the specification an edit of one is of.
func (c FileChange) SpecID() string {
	if c.Kind != SpecEdits || len(c.Files) == 0 {
		return ""
	}
	return jigformat.SpecOfPath(c.Files[0].Path)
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

// Allowed refuses a commit that holds anything but the team's file alone, the process file alone, the spec.md, the
// roadmap.md or both of one specification that are there, or documents of knowledge that are there already.
func (c Commit) Allowed() error {
	if len(c.Files) == 1 && (c.Files[0].Path == settings.TeamFile || c.Files[0].Path == process.ProjectPath) || ofOneSpec(c.Files) {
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

// ofOneSpec reports files of one specification that are there: its spec.md, its roadmap.md or both.
func ofOneSpec(files []FileEdit) bool {
	if len(files) == 0 || len(files) > 2 {
		return false
	}
	id := jigformat.SpecOfPath(files[0].Path)
	for i, f := range files {
		if !f.Had || id == "" || jigformat.SpecOfPath(f.Path) != id || i > 0 && f.Path == files[0].Path {
			return false
		}
	}
	return true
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

// HoldsStill reports whether the first of the sets, which come in the order they were made in, holds the document
// of a decision. One made again passes over the set it names and those before it: a newer one the person has not
// seen, and a set nobody knows passes over none.
func HoldsStill(sets []FileChange, d knowledge.Decision) bool {
	return sets[0].Holds(d) && !slices.ContainsFunc(sets, func(o FileChange) bool { return o.ID == d.Again })
}

// ItemsHeldError names the items of a roadmap that an earlier set changed and still holds.
type ItemsHeldError struct{ Handles []string }

func (e *ItemsHeldError) Error() string {
	return "changed in an earlier set that is not done with: " + strings.Join(e.Handles, ", ")
}

func (e *ItemsHeldError) Is(target error) bool { return target == ErrRefused }

// HoldsItem reports whether the set still keeps an item of a specification's roadmap from being
// edited again. Whether its pull request was closed or its branch is gone is the caller's to ask.
func (c FileChange) HoldsItem(spec, handle string) bool {
	return c.Kind == RoadmapEdits && c.State != ChangeMerged &&
		slices.ContainsFunc(c.Edits, func(e RoadmapEdit) bool { return e.Spec == spec && e.Handle == handle })
}

// HoldsAsItStands is HoldsItem for an item as the default branch has it now, with the task it names
// there and whether it is checked. An edit that is in place is done with, however its set ended: a
// person may have merged its pull request. A checked item takes no edit, and one that names a task
// takes no other.
func (c FileChange) HoldsAsItStands(spec, handle, task string, checked bool) bool {
	return !checked && c.HoldsItem(spec, handle) && slices.ContainsFunc(c.Edits, func(e RoadmapEdit) bool {
		return e.Spec == spec && e.Handle == handle && (e.Action == EditCheck || task == "")
	})
}

// Anew is what a set of decisions or of roadmap edits is recorded against: when it began to be prepared, before the
// default branch was read, and the earlier sets found to hold nothing any more.
type Anew struct {
	Since    time.Time
	Released []string
}

// RecordFileChange writes a person's yes to a change. A project has one of each kind under way at a
// time. A set of decisions takes no document an earlier set holds, unless the person asked to pass that
// set over, and a set of roadmap edits no item an earlier one holds. Neither is taken while
// another set of its kind merged since it began.
func (e *Engine) RecordFileChange(ctx context.Context, c FileChange, anew Anew) error {
	return e.write(ctx, journal.Person, func(tx *change) error {
		// It would be sent by itself, now or at a later yes.
		if err := trusted(tx, c.Project, ""); err != nil {
			return err
		}
		all, err := tx.FileChanges(c.Project, c.Kind)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(all, func(o FileChange) bool { return o.State.UnderWay() }) {
			what := "change of the team's settings"
			switch c.Kind {
			case KnowledgeDecisions:
				what = "set of decisions"
				if slices.ContainsFunc(all, func(o FileChange) bool {
					_, edit := knowledge.EditOf(o.Decisions)
					return edit && o.State.UnderWay()
				}) {
					what = "edit of a document"
				}
			case RoadmapEdits:
				what = "set of roadmap edits"
			case SpecEdits:
				what = "edit of a specification"
			case BoardText:
				what = "text of the board"
			}
			return fmt.Errorf("%w: the last %s is still under way: wait until it is merged or left open", ErrRefused, what)
		}
		var held, items []string
		for i, o := range all {
			// An edit of another specification touched no file of this one.
			if c.Kind != TeamSettings && o.State == ChangeMerged && o.UpdatedAt.After(anew.Since) && c.SpecID() == o.SpecID() {
				if c.Kind == SpecEdits {
					return fmt.Errorf("%w: another edit of this specification was merged while this one was sent: press again", ErrFileChanged)
				}
				if c.Kind == BoardText {
					return fmt.Errorf("%w: another text of the board was merged while this one was sent: read the page again", ErrFileChanged)
				}
				if c.Kind == RoadmapEdits {
					return fmt.Errorf("%w: another set of roadmap edits was merged while this one was prepared: read the page again", ErrFileChanged)
				}
				if _, edit := knowledge.EditOf(c.Decisions); edit {
					return fmt.Errorf("%w: other documents of knowledge were merged while this edit was sent: press again", ErrFileChanged)
				}
				return fmt.Errorf("%w: another set of decisions was merged while this one was prepared: decide again", ErrFileChanged)
			}
			if slices.Contains(anew.Released, o.ID) {
				continue
			}
			for _, d := range c.Decisions {
				if HoldsStill(all[i:], d) && !slices.Contains(held, d.Name()) {
					held = append(held, d.Name())
				}
			}
			for _, e := range c.Edits {
				if o.HoldsItem(e.Spec, e.Handle) && !slices.Contains(items, e.Handle) {
					items = append(items, e.Handle)
				}
			}
		}
		if len(held) > 0 {
			return &HeldError{IDs: held}
		}
		if len(items) > 0 {
			return &ItemsHeldError{Handles: items}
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
