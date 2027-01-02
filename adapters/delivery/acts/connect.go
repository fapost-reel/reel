package acts

// Connecting a folder to Reel: what the page shows of it and the presses on it. Git is asked through
// attach.Folder, the forge through Sender.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/attach"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
)

// Sender sends a connection's branch out, while there is a leader to do it.
type Sender interface {
	// ConnectionBarred says why the branch can go out as no pull request, as far as is known without
	// asking the forge.
	ConnectionBarred(ctx context.Context, path string) error
	SendConnection(ctx context.Context, path, account, commit string) (lead.ConnectionSent, error)
	ConnectionRequest(ctx context.Context, path, account string) (forge.Sent, error)
	ConnectionLimits(ctx context.Context, path, account string, connecting bool) ([]attach.Limit, error)
	TakeBackConnection(ctx context.Context, path, account string, taken forge.Taken) error
}

// Places is the leader's one place of a folder.
type Places interface {
	HoldFolder(path string) (release func(), err error)
}

// hold takes the folder's place for a press on it, and refuses in words while an agent reads it.
func (a *Acts) hold(path string) (func(), error) {
	if a.Places == nil {
		return func() {}, nil
	}
	release, err := a.Places.HoldFolder(path)
	if err != nil {
		return nil, Refusal(err.Error())
	}
	return release, nil
}

// Readable is the folder an agent is asked to read, by its real name, or why none may. It starts no git.
func (a *Acts) Readable(ctx context.Context, home, path string) (string, error) {
	path, known, err := a.opened(ctx, home, path)
	if err != nil {
		return "", err
	}
	if err := a.Folder.Free(ctx, path); err != nil {
		return "", err
	}
	if known.ID == "" {
		return path, a.Engine.Addable(ctx, path)
	}
	return path, nil
}

// errListed is a project of the list where a board is set up with a connection: its own setup looks whether another
// section is on its way already.
const errListed = Refusal("This folder is a project of the list already. Its board is set up in its settings.")

// Unlisted is Readable for a folder whose board is set up with its connection, so a project of the list is none.
func (a *Acts) Unlisted(ctx context.Context, home, path string) (string, error) {
	path, err := a.Readable(ctx, home, path)
	if err != nil {
		return "", err
	}
	known, err := a.projectIn(ctx, path)
	if err == nil && known.ID != "" {
		err = errListed
	}
	return path, err
}

// DescribesBoard says whether the default branch of the folder has the text of a board. Of a folder that git is held
// off nothing is known.
func (a *Acts) DescribesBoard(ctx context.Context, path string) (bool, error) {
	if a.Folder == nil {
		return false, nil
	}
	if err := a.Folder.Free(ctx, path); err != nil {
		return false, err
	}
	branch, err := a.Folder.Branch(ctx, path)
	return branch.Board, err
}

// Refusal is why a folder is not taken up, in words for the person.
type Refusal string

func (r Refusal) Error() string { return string(r) }

func refusef(format string, args ...any) error { return Refusal(fmt.Sprintf(format, args...)) }

// Looked is a folder as it stands.
type Looked struct {
	// Path is the folder by its real name, Project the project it is in the list, "" when it is none.
	Path, Project string
	// Account is the one noted for a folder that is being connected.
	Account string
	// Noted says that the folder is on the list of those being connected.
	Noted bool
	// Place is what Reel made in a tracker for the cards of the folder, or asked for.
	Place  nodes.TrackerPlace
	Branch attach.Branch
	// Where the branch waits: the commits of the default branch that would go out with it, and why
	// no pull request can be opened of it.
	Unpushed []attach.Commit
	Barred   error
	// Plan is set where a commit can be made.
	Plan *attach.Proposal
	// Facts are what Reel does not carry of what the folder holds, or will with the plan or the waiting branch, and
	// Unread why they are not all known.
	Facts  attach.Facts
	Unread error
	// Reading is what an agent proposed for it, with the documents this plan would take.
	Reading *attach.Reading
	// Why none can be made, where nothing else says it: an attach.ErrNoJig among others.
	Why error
}

// Connecting is a folder being connected that is no project yet.
type Connecting struct {
	nodes.Connection
	Branch attach.Branch
	// Why the folder was not read: then nothing is known of the branch.
	Why error
	// Proposed says that an agent's documents are kept for the folder.
	Proposed bool
}

// readWithin bounds the reading of one folder for the list of those being connected.
const readWithin = 3 * time.Second

// factsWithin bounds the reading of what Reel does not carry: the rest of the look waits for it.
const factsWithin = 20 * time.Second

// connectWithin bounds a commit and a taking back, which a gone page no longer ends: what hangs would
// hold every adding of a folder and every switch of builds.
const connectWithin = 5 * time.Minute

// repositoryAt is the folder a person typed, once it is the main folder of a repository.
func repositoryAt(home, path string) (string, error) {
	if rest, ok := strings.CutPrefix(path, "~/"); ok && home != "" {
		path = filepath.Join(home, rest)
	}
	if !filepath.IsAbs(path) {
		return "", refusef("Give the whole path of the folder, such as /Users/you/code/app or ~/code/app.")
	}
	path = filepath.Clean(path)
	if info, err := os.Stat(path); err != nil || !info.IsDir() {
		return "", refusef("%s is not a folder. Check the path.", path)
	}
	// A worktree has a file there, and Reel works only in a repository of its own.
	if git, err := os.Stat(filepath.Join(path, ".git")); err != nil || !git.IsDir() {
		return "", refusef("%s is not a git repository of its own. Give the main folder of one.", path)
	}
	return path, nil
}

// SetTrust is a person's answer on the page, about a project or else about the folder at path.
func (a *Acts) SetTrust(ctx context.Context, home, project, path string, yes bool) error {
	if project != "" {
		return a.Engine.SetTrust(ctx, project, "", yes)
	}
	path, err := repositoryAt(home, path)
	if err != nil {
		return err
	}
	a.adding.Lock()
	defer a.adding.Unlock()
	return a.Engine.SetTrust(ctx, "", path, yes)
}

// Question is what the answer about a folder is: the answer there is, "" while it waits for one.
type Question struct {
	Path  string
	Trust nodes.Trust
}

// Asked reads the answer about a repository, an error for what is none. Nothing is asked of git.
func (a *Acts) Asked(ctx context.Context, home, path string) (Question, error) {
	path, err := repositoryAt(home, path)
	if err != nil {
		return Question{}, err
	}
	out := Question{Path: path}
	err = a.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		out.Trust, err = nodes.TrustAt(tx, path)
		return err
	})
	return out, err
}

// WaitingBranch is the branch of a connection that waits to be merged, false where there is none or it
// cannot be read: what is shown beside the question about trust, so that it can be taken back.
func (a *Acts) WaitingBranch(ctx context.Context, home, path string) (attach.Branch, bool) {
	path, err := repositoryAt(home, path)
	if err != nil || a.Folder == nil {
		return attach.Branch{}, false
	}
	b, err := a.Folder.Branch(ctx, path)
	return b, err == nil && (b.State == attach.BranchWaits || b.State == attach.BranchBehind)
}

// Listed is the project the folder is, "" for none, and whether AddProject takes it. It starts no git.
func (a *Acts) Listed(ctx context.Context, home, path string) (project string, takes bool) {
	path, err := repositoryAt(home, path)
	if err != nil {
		return "", false
	}
	known, err := a.projectIn(ctx, path)
	return known.ID, err == nil && known.ID == "" && a.Engine.Addable(ctx, path) == nil
}

// NoRepository reports whether the folder is there and stands in no repository, so that one can be
// made in it.
func (a *Acts) NoRepository(home, path string) bool {
	if rest, ok := strings.CutPrefix(path, "~/"); ok && home != "" {
		path = filepath.Join(home, rest)
	}
	if info, err := os.Stat(path); !filepath.IsAbs(path) || err != nil || !info.IsDir() {
		return false
	}
	for dir := filepath.Clean(path); ; dir = filepath.Dir(dir) {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); !errors.Is(err, os.ErrNotExist) {
			return false
		}
		if dir == filepath.Dir(dir) {
			return true
		}
	}
}

// projectIn is the project the folder is, under any of its names; its ID is "" when there is none.
func (a *Acts) projectIn(ctx context.Context, path string) (nodes.Project, error) {
	var all []nodes.Project
	if err := a.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		all, err = tx.Projects()
		return err
	}); err != nil {
		return nodes.Project{}, err
	}
	if i := slices.IndexFunc(all, func(p nodes.Project) bool { return nodes.SameFolder(p.Path, path) }); i >= 0 {
		return all[i], nil
	}
	return nodes.Project{}, nil
}

// AddProject adds the repository at path, unless it is a project already under any of its names.
func (a *Acts) AddProject(ctx context.Context, home, path string) (nodes.Project, error) {
	var none nodes.Project
	path, err := repositoryAt(home, path)
	if err != nil {
		return none, err
	}
	a.adding.Lock()
	defer a.adding.Unlock()
	release, err := a.hold(path)
	if err != nil {
		return none, err
	}
	defer release()
	known, err := a.projectIn(ctx, path)
	switch {
	case err != nil:
		return none, err
	case known.ID != "":
		return none, refusef("%s is already a project. Choose it in the list of projects.", path)
	}
	// A repository with no commit would be a project nothing can be done with. Git is not asked of a
	// folder that is held off it, and one it cannot read is added as before.
	if a.Folder != nil && a.Folder.Free(ctx, path) == nil {
		if empty, err := a.Folder.Empty(ctx, path); err == nil && empty {
			return none, Refusal(attach.NoCommit(path).Error())
		}
	}
	p, err := a.Engine.AddProject(ctx, path)
	if errors.Is(err, nodes.ErrRefused) && !errors.Is(err, nodes.ErrElsewhere) {
		return none, refusef("%s cannot be added.", path)
	}
	return p, err
}

var errNoFolder = fmt.Errorf("%w: this Reel connects no folders", nodes.ErrRefused)

// opened is a folder a press is about, by its real name, with the project it is. Git is not started
// where the folder is held off it.
func (a *Acts) opened(ctx context.Context, home, path string) (string, nodes.Project, error) {
	if a.Folder == nil {
		return "", nodes.Project{}, errNoFolder
	}
	path, err := repositoryAt(home, path)
	if err != nil {
		return "", nodes.Project{}, err
	}
	path = nodes.RealFolder(path)
	known, err := a.projectIn(ctx, path)
	return path, known, err
}

// noted is the connection of the folder, zero where there is none.
func (a *Acts) noted(ctx context.Context, path string) (nodes.Connection, error) {
	var all []nodes.Connection
	err := a.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		all, err = tx.Connections()
		return err
	})
	if i := slices.IndexFunc(all, func(c nodes.Connection) bool { return nodes.SameFolder(c.Path, path) }); i >= 0 {
		return all[i], err
	}
	return nodes.Connection{}, err
}

// Look says what connecting the folder would do, with the board of a tracker where one was chosen. It writes nothing.
// What stands in the way is in the result; an error is a folder that cannot be looked at.
func (a *Acts) Look(ctx context.Context, home, path string, with *attach.Tracker) (Looked, error) {
	out, err := a.look(ctx, home, path, with)
	if err != nil || out.Branch.State == "" {
		return out, err
	}
	commit, plan := out.Branch.Tip, (*attach.Plan)(nil)
	switch out.Branch.State {
	case attach.BranchWaits, attach.BranchBehind:
		commit = out.Branch.Commit
	case attach.Pull:
		commit = out.Branch.Origin
	}
	if out.Plan != nil {
		plan = &out.Plan.Plan
	}
	out.Facts, out.Unread = a.facts(ctx, out.Path, commit, plan)
	return out, nil
}

// FolderLimits are what Reel does not carry of what the folder holds, as its branch stands, or origin's where the
// connection is not pulled yet, with an error where not all of it is known. Nothing is read of a folder without the
// person's yes.
func (a *Acts) FolderLimits(ctx context.Context, home, path string) ([]attach.Limit, error) {
	path, _, err := a.opened(ctx, home, path)
	if err != nil {
		return nil, err
	}
	asked, err := a.Asked(ctx, home, path)
	if err != nil {
		return nil, err
	}
	if err := asked.Trust.Allows(); err != nil {
		return nil, err
	}
	if err := a.Folder.Free(ctx, path); err != nil {
		return nil, err
	}
	branch, err := a.Folder.Branch(ctx, path)
	if err != nil {
		return nil, err
	}
	facts, err := a.facts(ctx, path, cmp.Or(branch.Origin, branch.Tip), nil)
	return facts.Limits(), err
}

// facts are what the folder's git says of the commit within the time there is for it.
func (a *Acts) facts(ctx context.Context, path, commit string, plan *attach.Plan) (attach.Facts, error) {
	ctx, cancel := context.WithTimeout(ctx, factsWithin)
	defer cancel()
	facts, err := a.Folder.Facts(ctx, path, commit, plan)
	if err != nil && ctx.Err() != nil {
		err = ctx.Err()
	}
	return facts, err
}

func (a *Acts) look(ctx context.Context, home, path string, with *attach.Tracker) (Looked, error) {
	path, known, err := a.opened(ctx, home, path)
	if err != nil {
		return Looked{}, err
	}
	kept, err := a.noted(ctx, path)
	if err != nil {
		return Looked{}, err
	}
	out := Looked{Path: path, Project: known.ID, Account: kept.Account, Noted: kept.Path != ""}
	if err := a.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) { out.Place, err = nodes.PlaceOf(tx, path); return err }); err != nil {
		return Looked{}, err
	}
	if with != nil && known.ID != "" {
		out.Why = errListed
		return out, nil
	}
	if out.Why = a.Folder.Free(ctx, path); out.Why != nil {
		return out, nil
	}
	switch empty, err := a.Folder.Empty(ctx, path); {
	case err != nil:
		out.Why = err
		return out, nil
	case empty:
		out.Why = attach.NoCommit(path)
		return out, nil
	}
	if out.Branch, err = a.Folder.Branch(ctx, path); err != nil {
		out.Why = err
		return out, nil
	}
	// Whatever the other line keeps is not taken up here, connected or not.
	if known.ID == "" {
		if out.Why = a.Engine.Addable(ctx, path); out.Why != nil {
			return out, nil
		}
	}
	switch out.Branch.State {
	case attach.BranchNone:
	case attach.BranchWaits, attach.BranchBehind:
		if out.Unpushed, err = a.Folder.Unpushed(ctx, path, out.Branch.On, out.Branch.Parent); err != nil {
			out.Why = err
		}
		if a.Sender == nil {
			out.Barred = fmt.Errorf("%w: %s", nodes.ErrRefused, a.noMachine())
		} else {
			out.Barred = a.Sender.ConnectionBarred(ctx, path)
		}
		return out, nil
	default:
		return out, nil
	}
	plan, err := a.Folder.Propose(ctx, path, with)
	if err != nil {
		out.Why = err
		return out, nil
	}
	out.Plan = &plan
	if plan.Bare {
		if out.Reading, err = a.proposed(ctx, path, plan); err != nil {
			return Looked{}, err
		}
	}
	return out, nil
}

// proposed is what an agent proposed for the folder, nil when nothing is kept, with the documents the
// plan would take: one the project has by now is not offered.
func (a *Acts) proposed(ctx context.Context, path string, plan attach.Proposal) (*attach.Reading, error) {
	kept, err := a.Engine.ReadingOf(ctx, path)
	if errors.Is(err, nodes.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	r, err := attach.StoredReading(kept.Content)
	if err != nil {
		return nil, fmt.Errorf("the documents proposed for %s cannot be read: %w", path, err)
	}
	maps.DeleteFunc(r.Documents, func(file, _ string) bool { return !slices.Contains(plan.Blank, file) })
	return &r, nil
}

// accepted are the texts a yes was given to, from Reel's own record and never from the page. Where
// documents are kept for the plan, each of them needs a decision on exactly the text that is kept;
// where none are, a decision is of another page. Else ErrMoved.
func (a *Acts) accepted(ctx context.Context, path string, shown Shown) (map[string]string, error) {
	var kept *attach.Reading
	_, err := a.Engine.ReadingOf(ctx, path)
	if errors.Is(err, nodes.ErrNotFound) {
		if len(shown.Decisions) > 0 {
			return nil, attach.ErrMoved
		}
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	plan, err := a.Folder.Propose(ctx, path, shown.Tracker)
	if err != nil {
		return nil, err
	}
	if plan.Base != shown.Base || plan.Digest() != shown.Digest {
		return nil, attach.ErrMoved
	}
	if kept, err = a.proposed(ctx, path, plan); err != nil || kept == nil {
		return nil, cmp.Or(err, attach.ErrMoved)
	}
	undecided := maps.Clone(kept.Documents)
	texts := map[string]string{}
	for _, d := range shown.Decisions {
		text, waits := undecided[d.Path]
		if !waits || attach.TextDigest(text) != d.Digest {
			return nil, attach.ErrMoved
		}
		delete(undecided, d.Path)
		if d.Accept {
			texts[d.Path] = text
		}
	}
	if len(undecided) > 0 {
		return nil, attach.ErrMoved
	}
	return texts, nil
}

// Shown is a press on "Connect": what the page showed and what the person said to it.
type Shown struct {
	// Base and Digest name the plan; Yes are the IDs of its questions that have a yes.
	Base, Digest string
	Yes          map[string]bool
	// Decisions are on the proposed documents, one for each that was shown.
	Decisions []Decision
	// Tracker is the one the plan was shown with, nil for none.
	Tracker *attach.Tracker
}

// Decision is a person's yes or no to one proposed document, named by the digest of the text shown.
type Decision struct {
	Path, Digest string
	Accept       bool
}

// Connect makes the commit of the plan that was shown. A folder whose branch waits already is answered
// with its state, unless there is more in the press than that branch may hold.
func (a *Acts) Connect(ctx context.Context, home, path string, shown Shown) (Looked, error) {
	var none Looked
	a.adding.Lock()
	defer a.adding.Unlock()
	path, known, err := a.opened(ctx, home, path)
	if err != nil {
		return none, err
	}
	release, err := a.hold(path)
	if err != nil {
		return none, err
	}
	defer release()
	// Everything that can refuse is asked before git starts.
	if err := a.Folder.Free(ctx, path); err != nil {
		return none, err
	}
	if known.ID == "" {
		if err := a.Engine.Addable(ctx, path); err != nil {
			return none, err
		}
	} else if shown.Tracker != nil {
		return none, errListed
	}
	leave, err := a.Engine.Enter(ctx, nodes.Work{Kind: nodes.WorkConnect, Project: known.ID, What: path, Folder: path})
	if err != nil {
		return none, err
	}
	defer leave()
	// A page that goes away must not leave a branch that nothing remembers.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), connectWithin)
	defer cancel()
	out := Looked{Path: path, Project: known.ID}
	if out.Branch, err = a.Folder.Branch(ctx, path); err != nil {
		return none, err
	}
	switch {
	case out.Branch.State != attach.BranchWaits && out.Branch.State != attach.BranchBehind:
		answer := attach.Answer{Base: shown.Base, Digest: shown.Digest, Yes: shown.Yes, Tracker: shown.Tracker}
		if answer.Knowledge, err = a.accepted(ctx, path, shown); err != nil {
			return none, err
		}
		if _, err := a.Folder.Commit(ctx, path, answer); err != nil {
			return none, err
		}
		if out.Branch, err = a.Folder.Branch(ctx, path); err != nil {
			return none, fmt.Errorf("the branch %s was made, but it cannot be read: %w. Look at the folder again", attach.AttachBranch, err)
		}
	// Decisions on documents, and a board, are never answered with a branch that may hold others.
	case len(shown.Decisions) > 0 || shown.Tracker != nil:
		return none, refusef("The branch %s is made already, so this answer was not used. Look at the folder again.", attach.AttachBranch)
	}
	// A folder that is no project goes on the list, and what was proposed for any folder is used up.
	if err := a.Engine.KeepConnection(ctx, path, ""); err != nil {
		return none, fmt.Errorf("the branch %s was made, but Reel could not note the folder: %w. Look at the folder again", attach.AttachBranch, err)
	}
	return out, nil
}

// sendable is the folder of a press that asks the forge.
func (a *Acts) sendable(ctx context.Context, home, path string) (string, error) {
	path, known, err := a.opened(ctx, home, path)
	switch {
	case err != nil:
		return "", err
	case a.Sender == nil:
		return "", fmt.Errorf("%w: %s", nodes.ErrRefused, a.noMachine())
	}
	// A branch that the command made of a folder of the other line's is not sent from here either.
	if known.ID == "" {
		if err := a.Engine.Addable(ctx, path); err != nil {
			return "", err
		}
	}
	return path, a.Folder.Free(ctx, path)
}

// SendConnection sends the branch of the folder, which was shown to hold the commit, and opens its pull
// request. account is for a folder that is no project; a project has its own.
func (a *Acts) SendConnection(ctx context.Context, home, path, account, commit string) (lead.ConnectionSent, error) {
	a.sending.Lock()
	defer a.sending.Unlock()
	path, err := a.sendable(ctx, home, path)
	if err != nil {
		return lead.ConnectionSent{}, err
	}
	return a.Sender.SendConnection(ctx, path, account, commit)
}

// ConnectionRequest is what the forge and the checkout hold of the folder's branch.
func (a *Acts) ConnectionRequest(ctx context.Context, home, path, account string) (forge.Sent, error) {
	path, err := a.sendable(ctx, home, path)
	if err != nil {
		return forge.Sent{}, err
	}
	return a.Sender.ConnectionRequest(ctx, path, account)
}

// ConnectionLimits are what the forge of the folder's origin does not allow, or did not say. connecting asks about the
// sending of a connection too.
func (a *Acts) ConnectionLimits(ctx context.Context, home, path, account string, connecting bool) ([]attach.Limit, error) {
	path, err := a.sendable(ctx, home, path)
	if err != nil {
		return nil, err
	}
	return a.Sender.ConnectionLimits(ctx, path, account, connecting)
}

// TakeBack gives up the connection of the folder, whose branch was shown to hold taken.Commit: the
// pull request is closed and the branch deleted on the forge as far as they were shown, then the branch
// here and the folder's place on the list. The branch here goes last: it alone says which commit Reel
// made, so a press that stopped half way is finished by the next. With the branch gone nothing is
// removed anywhere, and only the note goes, where the forge holds no branch.
func (a *Acts) TakeBack(ctx context.Context, home, path, account string, taken forge.Taken) error {
	// No sending of the branch, and no other press on the folder, runs beside it.
	a.sending.Lock()
	defer a.sending.Unlock()
	path, err := a.sendable(ctx, home, path)
	if err != nil {
		return err
	}
	release, err := a.hold(path)
	if err != nil {
		return err
	}
	defer release()
	known, err := a.projectIn(ctx, path)
	if err != nil {
		return err
	}
	leave, err := a.Engine.Enter(ctx, nodes.Work{Kind: nodes.WorkConnect, Project: known.ID, What: path, Folder: path, Undo: true})
	if err != nil {
		return err
	}
	defer leave()
	// A page that goes away must not leave it half done.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), connectWithin)
	defer cancel()
	branch, err := a.Folder.Branch(ctx, path)
	if err != nil {
		return err
	}
	// No branch is left of a press that could not drop the note.
	gone := branch.State == attach.BranchNone
	switch {
	case gone:
	case branch.State != attach.BranchWaits && branch.State != attach.BranchBehind:
		return refusef("No branch %s of this folder waits to be merged, so nothing was removed. Look at the folder again.", attach.AttachBranch)
	case branch.Commit != taken.Commit:
		return refusef("The branch %s holds another commit than the one that was shown, so nothing was removed. Look at the folder again.", attach.AttachBranch)
	}
	if gone {
		// Nothing says any more which commit was Reel's, so what the forge holds is nobody's to delete.
		sent, err := a.Sender.ConnectionRequest(ctx, path, account)
		switch {
		case err != nil:
			return err
		case sent.Remote == forge.HeldUnknown:
			return refusef("The branch %s is not in this folder any more, and the server did not say whether it is there. Try again in a moment.", attach.AttachBranch)
		case sent.Remote != forge.HeldNone:
			return refusef("The branch %s is not in this folder any more, so the one on the server is left. Remove it there if nothing on it is wanted.", attach.AttachBranch)
		}
	} else {
		// What cannot be removed here is left on the forge too.
		if err := a.Folder.Removable(ctx, path, taken.Commit); err != nil {
			return err
		}
		if err := a.Sender.TakeBackConnection(ctx, path, account, taken); err != nil {
			return err
		}
	}
	a.adding.Lock()
	defer a.adding.Unlock()
	if !gone {
		if err := a.Folder.Remove(ctx, path, taken.Commit); err != nil {
			return fmt.Errorf("the branch %s stays in this folder: %w", attach.AttachBranch, err)
		}
	} else {
		// Documents kept for a folder with no branch are a newer attempt's, and so is its note.
		if _, err := a.Engine.ReadingOf(ctx, path); !errors.Is(err, nodes.ErrNotFound) {
			return err
		}
	}
	if err := a.Engine.ForgetConnection(ctx, path); err != nil {
		return fmt.Errorf("the branch %s is removed, but the folder could not be taken off “Being connected”: %w. Press “Take it back” again", attach.AttachBranch, err)
	}
	return nil
}

// ForgetConnection takes the folder off the list of those being connected. Its branch stays.
func (a *Acts) ForgetConnection(ctx context.Context, path string) error {
	a.adding.Lock()
	defer a.adding.Unlock()
	release, err := a.hold(path)
	if err != nil {
		return err
	}
	defer release()
	return a.Engine.ForgetConnection(ctx, path)
}

// Connecting are the folders being connected, each with its state now.
func (a *Acts) Connecting(ctx context.Context) ([]Connecting, error) {
	var all []nodes.Connection
	if err := a.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		all, err = tx.Connections()
		return err
	}); err != nil || a.Folder == nil {
		return nil, err
	}
	out := make([]Connecting, len(all))
	for i, c := range all {
		out[i] = Connecting{Connection: c}
		switch _, err := a.Engine.ReadingOf(ctx, c.Path); {
		case err == nil:
			out[i].Proposed = true
		case !errors.Is(err, nodes.ErrNotFound):
			return nil, err
		}
		within, cancel := context.WithTimeout(ctx, readWithin)
		if out[i].Why = a.Folder.Free(within, c.Path); out[i].Why == nil {
			out[i].Branch, out[i].Why = a.Folder.Branch(within, c.Path)
		}
		cancel()
	}
	return out, nil
}
