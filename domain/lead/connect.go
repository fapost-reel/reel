package lead

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/attach"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/settings"
)

// Connector is what sending a connection's branch asks of the repository and the forge, beside the
// Publisher that opens its pull request.
type Connector interface {
	// Attached reports whether the commit holds Reel's record.
	Attached(ctx context.Context, root, commit string) (bool, error)
	// PushReady pushes a branch that holds one commit on parent, which adds the record, without force.
	// It does nothing for a branch of the forge that holds the commit already. may is asked right
	// before the push.
	PushReady(ctx context.Context, root, account, branch, commit, parent string, may func() error) error
	// BranchSent is what the checkout and the forge hold of a branch with the commit.
	BranchSent(ctx context.Context, root, account, branch, commit string) forge.Sent
	// TakeBack closes the open pull request of the branch and deletes the branch on the forge, only
	// while it holds the commit and only what was shown of it. One that is gone already is done.
	TakeBack(ctx context.Context, root, account, branch string, taken forge.Taken) error
	// Reachable says why the forge of the checkout cannot be asked, nil where it can: forge.ErrNoRepository where there
	// is none.
	Reachable(ctx context.Context, root, account string) error
	// Signed asks whether the default branch of the forge takes only signed commits, and which of the others do, none of
	// which need be there. What was learned before an error is given beside it.
	Signed(ctx context.Context, root, account string, others ...string) (forge.Signing, error)
}

// ConnectionSent is the pull request a connection's branch went out as.
type ConnectionSent struct {
	URL    string
	Number int
}

var errNoConnector = fmt.Errorf("%w: this Reel sends no branch of a connection", nodes.ErrRefused)

// byHand is what a person can do instead of a pull request.
const byHand = "merge it here with `git merge " + attach.AttachBranch + "`"

// errNoOrigin is a folder with no forge to open a pull request on.
var errNoOrigin = fmt.Errorf("%w: the folder has no remote named origin, so no pull request can be opened: %s", nodes.ErrRefused, byHand)

// connected is a folder as the sending of its branch works from.
type connected struct {
	// project is the one the folder is in the list, zero for a folder that is none.
	project nodes.Project
	path    string
	// account is who it goes as: a project's own, else the one chosen now or before.
	account string
}

func (l *Leader) connectionOf(ctx context.Context, path, account string) (connected, error) {
	c := connected{path: path, account: account}
	if l.Publisher == nil || l.Connector == nil || l.Folder == nil || l.Bases == nil {
		return c, errNoConnector
	}
	err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		projects, err := tx.Projects()
		if err != nil {
			return err
		}
		if i := slices.IndexFunc(projects, func(p nodes.Project) bool { return nodes.SameFolder(p.Path, path) }); i >= 0 {
			c.project, c.account = projects[i], projects[i].Account
			return nil
		}
		kept, err := tx.Connections()
		if i := slices.IndexFunc(kept, func(k nodes.Connection) bool { return nodes.SameFolder(k.Path, path) }); i >= 0 {
			c.account = cmp.Or(account, kept[i].Account)
		}
		return err
	})
	return c, err
}

// mayOpen refuses a project whose level stops before a pull request. A folder that is no project has
// none: the press is the yes.
func (l *Leader) mayOpen(ctx context.Context, c connected) error {
	if err := l.Engine.Trusted(ctx, c.project.ID, c.path); err != nil {
		return err
	}
	if c.project.ID == "" {
		return nil
	}
	var p nodes.Project
	if err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		p, err = tx.Project(c.project.ID)
		return err
	}); err != nil {
		return err
	}
	if to, _ := reach.Effective(p.Reach, p.Reach); !opensPull(to) {
		return fmt.Errorf("%w: the level of this project stops before a pull request. Raise it in the project's settings, or %s", nodes.ErrRefused, byHand)
	}
	return nil
}

// ConnectionBarred says why the folder's branch can go out as no pull request, as far as is known
// without asking the forge: the project's level, or no origin.
func (l *Leader) ConnectionBarred(ctx context.Context, path string) error {
	c, err := l.connectionOf(ctx, path, "")
	if err != nil {
		return err
	}
	if err := l.mayOpen(ctx, c); err != nil {
		return err
	}
	origin, err := l.Publisher.HasOrigin(ctx, path)
	if err == nil && !origin {
		err = errNoOrigin
	}
	return err
}

// connectionAllowed asks the team's rules, as the commit of the default branch has them, of the pull
// request, and names the branch it goes into. No script of the project ran over the connection, so
// one that sets any gets none.
func (l *Leader) connectionAllowed(ctx context.Context, c connected, commit string) (string, error) {
	content, had, err := l.Publisher.TeamFile(ctx, c.path, commit)
	if err != nil {
		return "", err
	}
	want := changing{project: nodes.Project{Path: c.path, Account: c.account}, to: reach.PullRequest}
	if had {
		if want.team, err = settings.ParseTeam(content); err != nil {
			return "", fmt.Errorf("%w: %w", nodes.ErrRefused, err)
		}
	}
	err = permits(want.team, want.to, "", "")
	if err == nil {
		want, err = l.into(ctx, want)
	}
	// What the team's rules offer instead, a lower level, is not this press's to take.
	if err != nil {
		return "", fmt.Errorf("%w. You can still %s", err, byHand)
	}
	return want.baseBranch, nil
}

// SendConnection sends the branch of the connection of the folder and opens its pull request. It
// sends only the commit that was shown and merges nothing at any level: whether the project leaves Jig is the team's to decide. A repeat finds
// the branch and the pull request the last try left.
func (l *Leader) SendConnection(ctx context.Context, path, account, commit string) (ConnectionSent, error) {
	var none ConnectionSent
	c, err := l.connectionOf(ctx, path, account)
	if err != nil {
		return none, err
	}
	if err := l.mayOpen(ctx, c); err != nil {
		return none, err
	}
	leave, err := l.Engine.Enter(ctx, nodes.Work{Kind: nodes.WorkConnect, Project: c.project.ID, What: path, Folder: path})
	if err != nil {
		return none, err
	}
	defer leave()
	origin, err := l.Publisher.HasOrigin(ctx, path)
	if err != nil {
		return none, err
	}
	if !origin {
		return none, errNoOrigin
	}
	branch, err := l.Folder.Branch(ctx, path)
	if err != nil {
		return none, err
	}
	if branch.State != attach.BranchWaits && branch.State != attach.BranchBehind {
		return none, fmt.Errorf("%w: no branch %s of this folder waits to be sent. Look at the folder again", nodes.ErrRefused, attach.AttachBranch)
	}
	// The press was a yes to the commit that was shown, and to none put in its place since.
	if branch.Commit != commit {
		return none, fmt.Errorf("%w: the branch %s holds another commit than the one that was shown. Look at the folder again", nodes.ErrRefused, attach.AttachBranch)
	}
	fresh, err := l.Bases.Fresh(ctx, path, c.account)
	if err != nil {
		return none, err
	}
	switch attached, err := l.Connector.Attached(ctx, path, fresh); {
	case err != nil:
		return none, err
	case attached:
		return none, fmt.Errorf("%w: the project is connected on the forge already. Bring your default branch up to date with `git pull`, then add the folder", nodes.ErrRefused)
	}
	into, err := l.connectionAllowed(ctx, c, fresh)
	if err != nil {
		return none, err
	}
	board, err := l.boardAdded(ctx, path, branch)
	if err != nil {
		return none, err
	}
	// Commits of the default branch that are not on the forge would go out with the branch.
	if err := l.Outbox.Ready(ctx, path, c.account, branch.Parent, reach.PullRequest); err != nil {
		return none, err
	}
	switch over, merged, found, err := l.Publisher.Ended(ctx, path, c.account, attach.AttachBranch, branch.Commit); {
	case err != nil:
		return none, err
	case found && merged:
		return none, fmt.Errorf("%w: %s is merged already. Bring your default branch up to date with `git pull`, then add the folder", nodes.ErrRefused, over.URL)
	case found:
		return none, fmt.Errorf("%w: %s was closed without a merge. Press “Take it back” on this page, then connect again", nodes.ErrRefused, over.URL)
	}
	// The level may have been lowered while the forge was asked.
	may := func() error { return l.mayOpen(ctx, c) }
	if err := l.Connector.PushReady(ctx, path, c.account, attach.AttachBranch, branch.Commit, branch.Parent, may); err != nil {
		return none, err
	}
	// The account that got the branch there is the one a repeat and the project go on with.
	if c.project.ID == "" && c.account != "" {
		if err := l.Engine.KeepConnection(ctx, path, c.account); err != nil {
			return none, err
		}
	}
	request := forge.NewPullRequest{Title: connectTitle, Body: connectBody, Head: attach.AttachBranch, Base: into}
	// Where Jig never was, nobody is told that it stops.
	if branch.Bare {
		request.Title, request.Body = beginTitle, beginBody
		if board.extends {
			request.Body = strings.Replace(beginBody, beginKeeps, "The section board is added at the end of "+process.ProjectPath+". No other file of the project is written over.", 1)
		}
	}
	request.Body += board.text
	pr, err := l.Publisher.Open(ctx, path, c.account, request, may)
	if err != nil {
		return none, err
	}
	return ConnectionSent{URL: pr.URL, Number: pr.Number}, nil
}

// addedBoard is what the pull request of a connection says of the board that its commit adds; extends says that the
// section went to the end of a file the project has.
type addedBoard struct {
	text    string
	extends bool
}

// boardAdded compares the commit of a connection with the one it stands on. A board that was there is none of its.
func (l *Leader) boardAdded(ctx context.Context, path string, b attach.Branch) (out addedBoard, err error) {
	if l.BoardSource == nil {
		return out, nil
	}
	file, err := l.BoardSource.BoardFile(ctx, path, b.Parent)
	if errors.Is(err, process.ErrInvalid) {
		return out, nil
	} else if err != nil {
		return out, err
	}
	described := func(commit string) (setup external.Setup, found bool, err error) {
		setup, found, err = l.BoardSource.Board(ctx, path, commit)
		if errors.Is(err, external.ErrBoard) {
			return setup, true, nil
		}
		return setup, found, err
	}
	if _, was, err := described(b.Parent); err != nil || was {
		return out, err
	}
	setup, _, err := described(b.Commit)
	if err != nil || setup.HTTP == nil {
		return out, err
	}
	where := "to " + process.ProjectPath
	if out.extends = file.Had; out.extends {
		where = "at the end of " + process.ProjectPath
	}
	out.text = "\nIt adds the section board " + where + ". " + cardsOf(boardAt(setup), setup.Columns) +
		"\nReel moves no card until a person allows it in the settings of the project.\n"
	return out, nil
}

const connectTitle = "Run the project with Reel in place of Jig"

const connectBody = `This takes Jig's scripts, skills and hooks out of the project and puts Reel's skill and tools in their place. Knowledge, specifications, tasks and the queue stay.

Once it is merged Jig stops working for everyone in the project, and whoever works on it with an agent needs Reel. Finish what is started in Jig before the merge, or start it anew in Reel.

Back to Jig: ` + "`reel detach`" + `.
`

const beginTitle = "Run the project with Reel"

// beginKeeps holds unless the commit adds a board to a file of the project's.
const beginKeeps = "No file of the project is written over."

const beginBody = `This puts Reel's skill and tools into the project, with an empty or accepted knowledge under ` + "`.ai/`" + ` and the checks Reel runs. ` + beginKeeps + `

Once it is merged, whoever works on it with an agent through Reel needs Reel.

To take Reel out again: ` + "`reel detach`" + `.
`

// ConnectionRequest is what the checkout and the forge hold of the folder's branch. It changes nothing.
// Where the forge was not heard, why it cannot be asked comes with what is known.
func (l *Leader) ConnectionRequest(ctx context.Context, path, account string) (forge.Sent, error) {
	c, err := l.connectionOf(ctx, path, account)
	if err != nil {
		return forge.Sent{}, err
	}
	origin, err := l.Publisher.HasOrigin(ctx, path)
	if err != nil {
		return forge.Sent{}, err
	}
	if !origin {
		return forge.Sent{Branch: attach.AttachBranch, Remote: forge.HeldNone, Pull: forge.PullNone, NoOrigin: true}, nil
	}
	branch, err := l.Folder.Branch(ctx, path)
	if err != nil {
		return forge.Sent{}, err
	}
	sent := l.Connector.BranchSent(ctx, path, c.account, attach.AttachBranch, branch.Commit)
	switch {
	case sent.Remote == forge.HeldUnknown || sent.Remote == forge.HeldUnasked || sent.Remote == forge.HeldNoForge,
		sent.Pull == forge.PullUnknown || sent.Pull == forge.PullUnasked || sent.Pull == forge.PullNoForge:
		err = l.Connector.Reachable(ctx, path, c.account)
	}
	return sent, err
}

// TakeBackConnection closes the pull request of the folder's branch and deletes the branch on the
// forge, as far as taken says they were shown. The branch in the folder is the caller's to remove. The
// project's level is not asked: it bounds what goes out, and this takes back.
func (l *Leader) TakeBackConnection(ctx context.Context, path, account string, taken forge.Taken) error {
	c, err := l.connectionOf(ctx, path, account)
	if err != nil {
		return err
	}
	origin, err := l.Publisher.HasOrigin(ctx, path)
	switch {
	case err != nil:
		return err
	case !origin && (taken.Sent || taken.Pull != ""):
		return fmt.Errorf("%w: the folder has no remote named origin any more, so what was shown on the forge cannot be removed. Look again, then take it back", nodes.ErrRefused)
	case !origin:
		return nil
	}
	fresh, err := l.Bases.Fresh(ctx, path, c.account)
	if err != nil {
		return err
	}
	switch attached, err := l.Connector.Attached(ctx, path, fresh); {
	case err != nil:
		return err
	case attached:
		return fmt.Errorf("%w: the project is connected on the forge already, so the connection stays. Bring your default branch up to date with `git pull`, then add the folder", nodes.ErrRefused)
	}
	return l.Connector.TakeBack(ctx, path, c.account, attach.AttachBranch, taken)
}
