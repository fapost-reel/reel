package ship

import (
	"context"
	"errors"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
)

// What a ship with no known outcome left is asked of both places it may have written, whatever the
// level of the run is now: it may have been lowered since. A branch or a pull request is the run's
// only by its commit, and whatever cannot be learned is unknown.

// Sent is what is out there of the run of a request, which made commit, "" where nobody can tell. It
// reads the project's .git and asks the forge, and changes neither.
func (r *Runtime) Sent(ctx context.Context, req executors.Request, commit string) forge.Sent {
	return r.BranchSent(ctx, req.Run.Repository, req.Run.Account, branchOf(req.Run), commit)
}

// BranchSent is Sent of a branch and a commit of the checkout at root, as the account.
func (r *Runtime) BranchSent(ctx context.Context, root, account, branch, commit string) forge.Sent {
	sent := forge.Sent{Branch: branch, Local: forge.HeldUnknown, Remote: forge.HeldUnknown, Pull: forge.PullUnknown}
	git, err := opened(root)
	if err != nil {
		return sent
	}
	if held, _, err := source(git, root).held(ctx, "refs/heads/"+sent.Branch); err == nil {
		sent.Local = heldBeside(held, commit)
	}
	if r.Forge == nil {
		return sent
	}
	repository, account, err := r.forgeOf(ctx, root, account)
	switch {
	case errors.Is(err, ErrNoRepository):
		sent.Remote, sent.Pull = forge.HeldNoForge, forge.PullNoForge
		return sent
	case errors.Is(err, forge.ErrAccount) || errors.Is(err, ErrChooseAccount):
		sent.Remote, sent.Pull = forge.HeldUnasked, forge.PullUnasked
		return sent
	case err != nil:
		return sent
	}
	if held, err := r.remote(git, "/", repository, account).head(ctx, sent.Branch); err == nil {
		sent.Remote = heldBeside(held, commit)
	}
	sent.Pull, sent.PullRequest = r.pullOf(ctx, repository, account, sent.Branch, commit, sent.Remote)
	return sent
}

// heldBeside is what a branch that stands at held is to the commit of a run.
func heldBeside(held, commit string) forge.Held {
	switch {
	case held == "":
		return forge.HeldNone
	case commit == "":
		return forge.HeldThere
	case held == commit:
		return forge.HeldOurs
	}
	return forge.HeldOther
}

// pullOf is the pull request of the branch that holds the commit: an open one before a merged one
// before a closed one. That there is none is said only of a branch that never had any. remote is what the branch on the forge is to the commit: an open pull request
// of a branch that holds it is the run's.
func (r *Runtime) pullOf(ctx context.Context, repository forge.Repository, account, branch, commit string, remote forge.Held) (forge.PullState, forge.PullRequest) {
	var none, merged, closed forge.PullRequest
	open, found, err := r.Forge.Find(ctx, repository, account, branch)
	if err != nil {
		return forge.PullUnknown, none
	}
	if found && remote == forge.HeldOurs {
		return forge.PullOpen, open
	}
	all, err := r.Forge.All(ctx, repository, account, branch)
	switch {
	case err != nil:
		return forge.PullUnknown, none
	case len(all) == 0 && !found:
		return forge.PullNone, none
	case commit == "":
		return forge.PullUnattributed, none
	}
	unread := false
	for _, pr := range all {
		state, err := r.Forge.State(ctx, repository, account, pr.Number, nil)
		switch {
		// Only an open one is refused. Its last commit is what the branch holds, and one of a branch
		// that holds the run's commit was answered above.
		case errors.Is(err, forge.ErrRefused) && remote != forge.HeldUnknown && remote != forge.HeldNone:
		case err != nil:
			unread = true
		case state.Head != commit && state.Merged:
			// Somebody may have added to it before the merge.
			end, err := r.Forge.Ending(ctx, repository, account, pr.Number, commit)
			switch {
			case err != nil:
				unread = true
			case end.Merged && end.Holds:
				merged = pr
			}
		case state.Head != commit:
		case state.Merged:
			merged = pr
		case state.Closed:
			closed = pr
		default:
			return forge.PullOpen, pr
		}
	}
	switch {
	case merged != none:
		return forge.PullMerged, merged
	// One that was not read may be the run's own.
	case unread:
		return forge.PullUnknown, none
	case closed != none:
		return forge.PullClosed, closed
	}
	// Each holds more or other than the commit: somebody may have added to the run's own.
	return forge.PullUnattributed, none
}
