package ship

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/fapost-reel/reel/domain/attach"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
)

// The branch of a connection is a commit made already, of files a person was shown as a list. It is
// sent as it is: the one difference from every other sending, which builds its own commit.

// holdsRecord reports whether a commit has Reel's record.
func holdsRecord(ctx context.Context, g repo, commit string) (bool, error) {
	found, err := entries(ctx, g, commit, "--", attach.RecordPath)
	return len(found) == 1 && found[0].regular(), err
}

// Attached reports whether the commit holds Reel's record.
func (r *Runtime) Attached(ctx context.Context, root, commit string) (bool, error) {
	g, err := r.holding(ctx, root, commit)
	if err != nil {
		return false, err
	}
	return holdsRecord(ctx, g, commit)
}

// PushReady pushes a branch that holds the commit, one commit on parent that adds Reel's record, to
// the forge, without force and over no other work. A branch there that holds it already is left.
func (r *Runtime) PushReady(ctx context.Context, root, account, branch, commit, parent string, may func() error) error {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	git, err := opened(root)
	if err != nil {
		return err
	}
	if !fullCommit.MatchString(commit) || !fullCommit.MatchString(parent) {
		return refuse(executors.Configuration, "a commit to push is named by its full hash")
	}
	mine := source(git, root)
	held, err := mine.text(ctx, "rev-parse", "--verify", "-q", "refs/heads/"+branch)
	if err != nil || held != commit {
		return refuse(executors.Validation, "the branch %s of the folder does not hold the commit %s: look at the folder again", branch, commit[:12])
	}
	line, err := mine.text(ctx, "rev-list", "--parents", "-n", "1", commit)
	if err != nil {
		return refuse(executors.Configuration, "%w", err)
	}
	made, err := holdsRecord(ctx, mine, commit)
	if err != nil {
		return err
	}
	before, err := holdsRecord(ctx, mine, parent)
	if err != nil {
		return err
	}
	if strings.Join(strings.Fields(line), " ") != commit+" "+parent || !made || before {
		return refuse(executors.Validation, "%s is not the one commit that connects the project: look at the folder again", branch)
	}
	repository, account, err := r.forgeOf(ctx, root, account)
	if err != nil {
		return err
	}
	dir, err := r.scratchDir("connect-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	// Pushed from a repository of Reel's own, which reads no setting of the person's.
	bare, err := r.bareAt(ctx, git, dir, root, commit)
	if err != nil {
		return err
	}
	_, err = pushBranch(ctx, ctx, r.remote(git, bare.dir, repository, account), commit, branch, "", may)
	return err
}

// TakeBack closes the open pull request of the branch and deletes the branch on the forge, only while
// it holds taken.Commit and only as far as taken says it was shown. What is gone already is done. The
// request is closed first: a forge may not say how an open one stands once its branch is gone.
func (r *Runtime) TakeBack(ctx context.Context, root, account, branch string, taken forge.Taken) error {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	commit := taken.Commit
	if !fullCommit.MatchString(commit) {
		return refuse(executors.Validation, "the commit to take back is named by its full hash: look at the folder again")
	}
	repository, account, base, err := r.reached(ctx, root, account)
	if err != nil {
		return err
	}
	words := r.Forge.Words(repository)
	service, request := words.Service, words.Request
	if base == branch {
		return refuse(executors.Validation, "%s is the default branch on %s, which is never deleted. Choose another default branch there, then take it back", branch, service)
	}
	git, err := opened(root)
	if err != nil {
		return err
	}
	dir, err := r.scratchDir("takeback-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	// The deletion sends no commit, so the repository it is pushed from is empty.
	bare, err := emptyRepository(ctx, git, dir, commit)
	if err != nil {
		return err
	}
	there := r.remote(git, bare.dir, repository, account)
	held, err := there.head(ctx, branch)
	switch {
	case err != nil:
		return fmt.Errorf("%w. Nothing was removed: try again", err)
	case held != "" && held != commit:
		return refuse(executors.Validation, "the branch %s on %s holds another commit than the one Reel made, so nothing was removed. Look at it there", branch, service)
	case held != "" && !taken.Sent:
		return refuse(executors.Validation, "the branch %s is on %s now, which was not shown. Look again, then take it back", branch, service)
	}
	state, pr := r.pullOf(ctx, repository, account, branch, commit, heldBeside(held, commit))
	switch state {
	case forge.PullNone, forge.PullClosed, forge.PullUnattributed:
	case forge.PullOpen:
		if pr.URL != taken.Pull {
			return refuse(executors.Validation, "the %s %s is open, which was not shown. Look again, then take it back", request, pr.URL)
		}
	case forge.PullMerged:
		return refuse(executors.Validation, "the %s %s is merged, so the connection stays. Bring your default branch up to date with `git pull`", request, pr.URL)
	default:
		return refuse(executors.Network, "whether the branch %s has a %s could not be read, so nothing was removed. Try again in a moment", branch, request)
	}
	// Deleting a branch ends every request from it and into it: none but the one shown may be there.
	if held != "" {
		all, err := r.Forge.Touching(ctx, repository, account, branch)
		if err != nil {
			return fmt.Errorf("which %ss hang on the branch %s could not be read: %w. Nothing was removed: try again", request, branch, err)
		}
		for _, other := range all {
			if other.URL != taken.Pull {
				return refuse(executors.Validation, "the %s %s hangs on the branch too, and deleting the branch would end it, so nothing was removed. Close it or give it another branch, then take it back", request, other.URL)
			}
		}
	}
	if state == forge.PullOpen {
		switch err := r.Forge.Close(ctx, repository, account, pr.Number, commit); {
		case errors.Is(err, forge.ErrUnknown):
			return fmt.Errorf("whether the %s %s was closed is not known: %w. Look again, then take it back", request, pr.URL, err)
		case err != nil:
			return fmt.Errorf("the %s %s could not be closed: %w. Nothing was removed: close it on %s, or try again", request, pr.URL, err, service)
		}
	}
	if held == "" {
		return nil
	}
	err = there.delete(ctx, commit, branch)
	if err == nil {
		return nil
	}
	// Whether it is gone, only the forge knows.
	switch now, asked := there.head(ctx, branch); {
	case asked != nil:
		err = fmt.Errorf("whether the branch %s was deleted on %s is not known: %w: %w", branch, service, forge.ErrUnknown, err)
	case now == "":
		return nil
	default:
		err = fmt.Errorf("the branch %s could not be deleted on %s: %w", branch, service, err)
	}
	if state == forge.PullOpen || state == forge.PullClosed {
		return fmt.Errorf("the %s %s is closed, but %w. Take it back again to go on", request, pr.URL, err)
	}
	return fmt.Errorf("%w. Take it back again", err)
}

// Reachable says why the forge of the checkout cannot be asked, nil where it can.
func (r *Runtime) Reachable(ctx context.Context, root, account string) error {
	_, _, err := r.forgeOf(ctx, root, account)
	return err
}
