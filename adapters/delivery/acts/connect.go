package acts

// Connecting a folder to Reel: what the page shows of it and the presses on it. Git is asked through
// attach.Folder, the forge through Sender.

import (
	"context"
	"errors"
	"fmt"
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
	Noted  bool
	Branch attach.Branch
	// Where the branch waits: the commits of the default branch that would go out with it, and why
	// no pull request can be opened of it.
	Unpushed []attach.Commit
	Barred   error
	// Plan is set where a commit can be made.
	Plan *attach.Proposal
	// Why none can be made, where nothing else says it: an attach.ErrNoJig among others.
	Why error
}

// Connecting is a folder being connected that is no project yet.
type Connecting struct {
	nodes.Connection
	Branch attach.Branch
	// Why the folder was not read: then nothing is known of the branch.
	Why error
}

// readWithin bounds the reading of one folder for the list of those being connected.
const readWithin = 3 * time.Second

// connectWithin bounds a commit that a gone page no longer ends: what hangs would hold every adding
// of a folder and every switch of builds.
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
	known, err := a.projectIn(ctx, path)
	switch {
	case err != nil:
		return none, err
	case known.ID != "":
		return none, refusef("%s is already a project. Choose it in the list of projects.", path)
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

// Look says what connecting the folder would do. It writes nothing. What stands in the way is in the
// result; an error is a folder that cannot be looked at.
func (a *Acts) Look(ctx context.Context, home, path string) (Looked, error) {
	path, known, err := a.opened(ctx, home, path)
	if err != nil {
		return Looked{}, err
	}
	kept, err := a.noted(ctx, path)
	if err != nil {
		return Looked{}, err
	}
	out := Looked{Path: path, Project: known.ID, Account: kept.Account, Noted: kept.Path != ""}
	if out.Why = a.Folder.Free(ctx, path); out.Why != nil {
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
	plan, err := a.Folder.Propose(ctx, path)
	if err != nil {
		out.Why = err
		return out, nil
	}
	out.Plan = &plan
	return out, nil
}

// Shown is a press on "Connect": what the page showed and what the person said to it.
type Shown struct {
	// Base and Digest name the plan; Yes are the IDs of its questions that have a yes.
	Base, Digest string
	Yes          map[string]bool
}

// Connect makes the commit of the plan that was shown. A folder whose branch waits already is answered
// with its state.
func (a *Acts) Connect(ctx context.Context, home, path string, shown Shown) (Looked, error) {
	var none Looked
	a.adding.Lock()
	defer a.adding.Unlock()
	path, known, err := a.opened(ctx, home, path)
	if err != nil {
		return none, err
	}
	// Everything that can refuse is asked before git starts.
	if err := a.Folder.Free(ctx, path); err != nil {
		return none, err
	}
	if known.ID == "" {
		if err := a.Engine.Addable(ctx, path); err != nil {
			return none, err
		}
	}
	leave, err := a.Engine.Enter(nodes.Work{Kind: nodes.WorkConnect, Project: known.ID, What: path})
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
	if out.Branch.State != attach.BranchWaits && out.Branch.State != attach.BranchBehind {
		answer := attach.Answer{Base: shown.Base, Digest: shown.Digest, Yes: shown.Yes}
		if _, err := a.Folder.Commit(ctx, path, answer); err != nil {
			return none, err
		}
		if out.Branch, err = a.Folder.Branch(ctx, path); err != nil {
			return none, fmt.Errorf("the branch %s was made, but it cannot be read: %w. Look at the folder again", attach.AttachBranch, err)
		}
	}
	// A project of the list has a row of its own.
	if known.ID == "" {
		if err := a.Engine.KeepConnection(ctx, path, ""); err != nil {
			return none, fmt.Errorf("the branch %s was made, but Reel could not note the folder: %w. Look at the folder again", attach.AttachBranch, err)
		}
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

// ForgetConnection takes the folder off the list of those being connected. Its branch stays.
func (a *Acts) ForgetConnection(ctx context.Context, path string) error {
	a.adding.Lock()
	defer a.adding.Unlock()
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
		within, cancel := context.WithTimeout(ctx, readWithin)
		if out[i].Why = a.Folder.Free(within, c.Path); out[i].Why == nil {
			out[i].Branch, out[i].Why = a.Folder.Branch(within, c.Path)
		}
		cancel()
	}
	return out, nil
}
