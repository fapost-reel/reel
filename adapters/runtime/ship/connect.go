package ship

import (
	"context"
	"os"
	"strings"

	"github.com/fapost-reel/reel/domain/attach"
	"github.com/fapost-reel/reel/domain/executors"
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
