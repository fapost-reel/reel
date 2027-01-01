package acts_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/domain/attach"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/nodes"
)

const (
	tracked     = "https://team.youtrack.cloud"
	processFile = ".reel/process.yaml"
)

// bookshelf is a board that a person set up for a folder.
func bookshelf() *attach.Tracker {
	d := external.DeclaredBoard{
		HTTP: &external.BoardHTTP{Address: tracked, Auth: external.BoardAuth{Header: "Authorization", Prefix: "Bearer "},
			Who: external.Whose{Call: external.Call{Get: "/api/users/me?fields=login"}, Name: "login"}},
		Columns: []string{"Open", "Done"}, Policy: external.Forward, Moves: external.BoardMoves{Merged: "Done"},
	}
	d.Read.Get, d.Read.Column = "/api/issues/{issue}?fields=state", "state"
	d.Move.Post, d.Move.Body = "/api/issues/{issue}", map[string]any{"state": "{column}"}
	return &attach.Tracker{Board: d, Numbers: external.Numbers{Example: "BOOK-1", Pattern: "BOOK-[0-9]+"}}
}

// lookedWith is the look at a folder with a board, and the press that answers it.
func (f *fixture) lookedWith(root string, with *attach.Tracker) (acts.Looked, acts.Shown) {
	f.Helper()
	seen, err := f.acts.Look(f.ctx, "", root, with)
	f.must(err)
	if seen.Plan == nil || seen.Plan.Board == nil {
		f.Fatalf("no plan with a board: %+v", seen)
	}
	press := asShown(seen)
	press.Tracker = with
	return seen, press
}

// AC-11: a project of the list has a setup of its own, which looks whether another section is on its way. A folder that
// was added in a second tab gets none past it.
func TestAProjectOfTheListGetsNoBoardWithItsConnection(t *testing.T) {
	f, _, root, plain := connecting(t)
	_, press := f.lookedWith(root, bookshelf())
	_, err := f.acts.AddProject(f.ctx, "", root)
	f.must(err)
	seen, err := f.acts.Look(f.ctx, "", root, bookshelf())
	f.must(err)
	if seen.Plan != nil || seen.Why == nil || !strings.Contains(seen.Why.Error(), "settings") {
		t.Errorf("%+v", seen)
	}
	if _, err := f.acts.Connect(f.ctx, "", root, press); err == nil || !strings.Contains(err.Error(), "settings") {
		t.Errorf("connected: %v", err)
	}
	if _, err := f.acts.Unlisted(f.ctx, "", root); err == nil || !strings.Contains(err.Error(), "settings") {
		t.Errorf("a step of a setup: %v", err)
	}
	if branches(t, root) != "" {
		t.Errorf("left %q", branches(t, root))
	}
	// Without a board it is connected as before.
	if _, err := f.acts.Connect(f.ctx, "", root, asShown(plain)); err != nil || branches(t, root) == "" {
		t.Errorf("%v, %q", err, branches(t, root))
	}
}

func TestABoardIsNotAnsweredWithABranchThatIsMade(t *testing.T) {
	f, _, root, plain := connecting(t)
	_, press := f.lookedWith(root, bookshelf())
	made, err := f.acts.Connect(f.ctx, "", root, asShown(plain))
	f.must(err)
	if got, err := f.acts.Connect(f.ctx, "", root, press); err == nil || !strings.Contains(err.Error(), "made already") || got.Branch.Commit != "" {
		t.Errorf("%+v %v", got, err)
	}
	if now := gitIn(t, root, "rev-parse", attach.AttachBranch); now != made.Branch.Commit {
		t.Errorf("the branch moved from %s to %s", made.Branch.Commit, now)
	}
}

// AC-07: the text of the board is on the default branch, and nobody said yes to it.
func TestNoYesToABoardComesWithItsConnection(t *testing.T) {
	f, _, root, _ := connecting(t)
	f.must(f.engine.AskPlace(f.ctx, root, nodes.TrackerPlace{Address: tracked, Name: "Bookshelf", Short: "BOOK", By: "1-7", Login: "olena"}))
	seen, press := f.lookedWith(root, bookshelf())
	if seen.Place.State != nodes.PlaceAsked || seen.Place.Short != "BOOK" {
		t.Errorf("the place is not said: %+v", seen.Place)
	}
	// The folder is on the list since the answer.
	if len(f.connections()) != 1 {
		t.Errorf("a look and a place connect: %+v", f.connections())
	}
	_, err := f.acts.Connect(f.ctx, "", root, press)
	f.must(err)
	if got := gitIn(t, root, "show", attach.AttachBranch+":"+processFile); !strings.Contains(got, "board:") || !strings.Contains(got, tracked) {
		t.Errorf("the commit has no board: %s", got)
	}
	gitIn(t, root, "merge", "-q", "--ff-only", attach.AttachBranch)
	if describes, err := f.acts.DescribesBoard(f.ctx, root); err != nil || !describes {
		t.Errorf("%t %v", describes, err)
	}
	p, err := f.acts.AddProject(f.ctx, "", root)
	f.must(err)
	if p.BoardDigest != "" || p.BoardSince != 0 {
		t.Errorf("allowed: %+v", p)
	}
	f.must(f.store.Read(f.ctx, func(tx nodes.Tx) error {
		events, err := tx.Events(0, 1000)
		for _, e := range events {
			if e.Type == nodes.BoardAllowed {
				t.Errorf("%+v", e)
			}
		}
		return err
	}))
}

// Neither takes the place of the other: the commit has the documents a person accepted and the board they set up.
func TestDocumentsAndABoardGoInOneCommit(t *testing.T) {
	f, root, plain := read(t)
	seen, press := f.lookedWith(root, bookshelf())
	press.Decisions = decided(seen, attach.Glossary).Decisions
	// Answered to the plan without the board, or without its board to the plan with one, nothing is done.
	other := press
	other.Tracker = nil
	stale := decided(plain, attach.Glossary)
	stale.Tracker = bookshelf()
	before := untouched(t, root)
	for name, shown := range map[string]acts.Shown{"with no board": other, "to the plan with none": stale} {
		if _, err := f.acts.Connect(f.ctx, "", root, shown); !errors.Is(err, attach.ErrMoved) || untouched(t, root) != before {
			t.Errorf("%s: %v", name, err)
		}
	}
	_, err := f.acts.Connect(f.ctx, "", root, press)
	f.must(err)
	if got := gitIn(t, root, "show", attach.AttachBranch+":"+attach.Glossary); got != strings.TrimSpace(glossary) {
		t.Errorf("the document: %q", got)
	}
	if got := gitIn(t, root, "show", attach.AttachBranch+":"+processFile); !strings.Contains(got, tracked) {
		t.Errorf("the board: %q", got)
	}
	if got := gitIn(t, root, "show", attach.AttachBranch+":.ai/config.yaml"); !slices.Contains(strings.Split(got, "\n"), "task.issue_pattern: 'BOOK-[0-9]+'") {
		t.Errorf("the config: %q", got)
	}
}
