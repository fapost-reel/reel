package attach

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/fapost-reel/reel/domain/external"
)

// AttachBranch is the branch a connection is made on, beside the default one.
const AttachBranch = "reel/attach"

// BranchState is how far the connection of a folder is.
type BranchState string

const (
	BranchNone    BranchState = "none"    // no reel/attach: a plan can be made
	BranchWaits   BranchState = "waits"   // ours, on the tip of the default branch
	BranchBehind  BranchState = "behind"  // ours, the default branch moved on since
	BranchOld     BranchState = "old"     // ours, but merged and taken back, or its parent is not in the default branch
	BranchForeign BranchState = "foreign" // the name is taken by a commit that does not add the record
	Pull          BranchState = "pull"    // origin's default branch, as last fetched, has the record and the folder's has not
	Connected     BranchState = "connected"
)

// Branch is how far the connection of a folder is, read from its git alone.
type Branch struct {
	State BranchState
	// On is the default branch and Tip the commit the folder has at its end. Origin is what it stands at on origin, as
	// last fetched, in the state Pull alone.
	On, Tip, Origin string
	// Commit is what reel/attach holds, Parent its parent when it is ours.
	Commit, Parent string
	Files          int
	Since          time.Time
	// Bare says that the commit reel/attach stands on had no Jig.
	Bare bool
	// Board says that Tip describes a board, one that cannot be read included.
	Board bool
}

// Tracker is what a person chose for the cards of a folder that is being connected, and how the issues there are
// numbered.
type Tracker struct {
	Board   external.DeclaredBoard
	Numbers external.Numbers
}

// AddedBoard is the process file with the section board that a plan adds at its end.
type AddedBoard struct {
	// Old is the file as the project has it, with no Had where it has none.
	Old, New []byte
	Had      bool
	// Setup is the board as it is read back from New.
	Setup external.Setup
	// Pattern says that the plan begins the config and names the issues of the place there.
	Pattern bool
}

// Commit is a commit as a person is shown it.
type Commit struct{ Hash, Title string }

// Proposal is a plan with all a person is shown of it.
type Proposal struct {
	Plan
	// Jig is the version that wrote the project, "" where there was none.
	Jig string
	// Base is the commit it is made on, On the branch that stands there and Branch the one it makes.
	Base, On, Branch string
	// Mentions are the files that still name Jig's scripts afterwards.
	Mentions, OpenTasks []string
	Uncommitted         int
	// Unpushed are the commits of the default branch that origin, as last fetched, lacks.
	Unpushed []Commit
	// OwnHooks says that the person's own settings of Claude Code call Jig's scripts.
	OwnHooks bool
	// Where the plan is bare: Was is what a file it changes holds now, Total the files of the commit.
	Was   map[string][]byte
	Total int
	// Overview is what an agent that reads the folder is given first: the documents asked for, then
	// the folders, manifests and documents by name.
	Overview []byte
	// Board is what a Tracker that was asked for adds, and NoBoard why the plan is without it.
	Board   *AddedBoard
	NoBoard error
}

// Digest names what was shown: the commit it stands on, every file it changes and every question.
func (p Proposal) Digest() string {
	sum := sha256.New()
	put := func(parts ...string) {
		for _, part := range parts {
			// Its length first, so that no two lists read as one.
			_, _ = io.WriteString(sum, fmt.Sprintf("%d:%s", len(part), part))
		}
	}
	put(p.Base, p.On)
	for _, c := range p.Preview() {
		put("change", c.Path, c.Mode, c.Blob, string(c.Content))
	}
	for _, q := range p.Questions {
		put("question", q.ID)
	}
	return hex.EncodeToString(sum.Sum(nil))
}

// Answer is a person's yes to what was shown.
type Answer struct {
	// Base and Digest name the plan, Yes are the edited files it was given to by their IDs.
	Base, Digest string
	Yes          map[string]bool
	// Knowledge are the accepted documents of a bare plan by their paths; what is not here stays an
	// empty form.
	Knowledge map[string]string
	// Tracker is the one the plan was shown with, nil for none.
	Tracker *Tracker
}

// NoCommit is the folder, by its path, of a repository with no commit: nothing to add or to connect.
type NoCommit string

func (f NoCommit) Error() string {
	return string(f) + " has no commit yet. Make the first one with `git commit`, then look again."
}

// Is makes it an ErrNoCommit, and an ErrRefused: nothing was done.
func (NoCommit) Is(target error) bool { return target == ErrNoCommit || target == ErrRefused }

// ErrNoCommit is what a NoCommit is, of whatever folder.
var ErrNoCommit = errors.New("the repository has no commit yet")

// Folder is what connecting asks of a project's folder. cmd/reel gives one to the command and to the page.
type Folder interface {
	// Free refuses a project whose git is held off, by the records of both lines, and starts no git.
	Free(ctx context.Context, root string) error
	Branch(ctx context.Context, root string) (Branch, error)
	// Propose plans the connection, with the board of a Tracker where one is given.
	Propose(ctx context.Context, root string, with *Tracker) (Proposal, error)
	// Unpushed are the commits up to of that origin's branch on, as last fetched, lacks.
	Unpushed(ctx context.Context, root, on, of string) ([]Commit, error)
	// Facts are what Reel does not carry of the commit, once the plan, nil for none, is merged. They are read from the
	// folder's git alone; what was read before an error is given beside it.
	Facts(ctx context.Context, root, commit string, plan *Plan) (Facts, error)
	// Commit plans again and commits only the plan of that base and digest; else ErrMoved, nothing done.
	Commit(ctx context.Context, root string, a Answer) (string, error)
	// Empty reports whether the repository holds no commit.
	Empty(ctx context.Context, root string) (bool, error)
	// Removable refuses, an ErrRefused, unless AttachBranch holds commit, a full hash of a commit Reel
	// made, nothing has moved the branch since, and no checkout stands on it.
	Removable(ctx context.Context, root, commit string) error
	// Remove removes the branch once Removable, while it holds the commit; one that is gone is done.
	Remove(ctx context.Context, root, commit string) error
}
