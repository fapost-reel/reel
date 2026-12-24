package ship

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
)

// A pull request that fell behind its base branch gets a commit that joins the two, made the way a
// ship's commit is: outside the tree, in the person's name, pushed without force. The hash is known
// before the push, so that it can be recorded first: GitHub's own "update branch" makes a commit
// whose hash nobody knows until it is there, and somebody else's could not be told from it.

// Update brings the branch of a pull request, which holds pull.Commit, up to date with into, the
// branch it goes into. base is "" for a new update, which joins the tip of the default branch, and
// the recorded base when one that was cut short is done again: the same two commits give the same
// new one. record is asked right before the push with the new commit, and whether it raises the
// version or may; when it refuses, nothing is sent.
//
// A conflict is forge.ErrConflict; what no repeat changes is forge.ErrRefused or a failure of the
// kind validation or configuration.
func (r *Runtime) Update(ctx context.Context, root, account string, pull artifacts.PullRequestContent, into, base string,
	record func(commit, base string, held bool) error) error {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	stop := func(why string) error { return fmt.Errorf("%w: %s", forge.ErrRefused, why) }
	repository, account, err := r.at(ctx, root, account, pull)
	if err != nil {
		return err
	}
	git, err := program()
	if err != nil {
		return err
	}
	_, _, byDefault, err := r.target(ctx, git, root, account)
	switch {
	case err != nil:
		return err
	case into != byDefault:
		return stop("it no longer goes into the default branch")
	}
	if base == "" {
		if base, err = r.Fresh(ctx, root, account); err != nil {
			return err
		}
	}
	dir, err := r.scratchDir("update-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	bare, err := r.bareAt(ctx, git, dir, root, base)
	if err != nil {
		return err
	}
	address, settings := r.Forge.Remote(repository, account)
	there := remote{program: git, dir: bare.dir, address: address, settings: settings}
	held, err := there.head(ctx, pull.Branch)
	switch {
	case err != nil:
		return err
	case held == "":
		return stop("the branch is not there any more")
	}
	// With a ref on the base, the fetch brings only what the branch holds beside it.
	if _, err := bare.run(ctx, nil, "update-ref", "refs/heads/base", base); err != nil {
		return refuse(executors.Configuration, "%w", err)
	}
	fetching, args := there.git("fetch", "-q", "--no-tags", "--no-recurse-submodules", "--no-write-fetch-head",
		address, "+refs/heads/"+pull.Branch+":refs/heads/pull")
	fetching.args = append(slices.Clip(fetching.args), bare.args...)
	if _, err := fetching.run(ctx, nil, args...); err != nil {
		return explained(err)
	}
	if _, err := bare.run(ctx, nil, "cat-file", "-e", pull.Commit+"^{commit}"); err != nil {
		return stop("the branch holds another commit, " + held)
	}

	// git says 1 for "no" here, and for a conflict below; anything else is a failure.
	no := func(err error) bool {
		var exit *exec.ExitError
		return ctx.Err() == nil && errors.As(err, &exit) && exit.ExitCode() == 1
	}
	_, err = bare.run(ctx, nil, "merge-base", "--is-ancestor", base, pull.Commit)
	switch {
	case err == nil:
		// The forge has not caught up with an update yet, or the branch never was behind.
		return refuse(executors.Network, "the branch holds the default branch already")
	case !no(err):
		return refuse(executors.Configuration, "%w", err)
	}
	merged, err := bare.text(ctx, "merge-tree", "--write-tree", "--no-messages", pull.Commit, base)
	switch {
	case no(err):
		return forge.ErrConflict
	case err != nil:
		return refuse(executors.Configuration, "%w", err)
	}
	// The base's date, and no other: a repeat must come to the same hash.
	said, err := bare.text(ctx, "log", "-1", "--format=%ct", base)
	if err != nil {
		return refuse(executors.Configuration, "%w", err)
	}
	seconds, err := strconv.ParseInt(said, 10, 64)
	if err != nil {
		return refuse(executors.Configuration, "%w", err)
	}
	commit, _, err := commitOn(ctx, git, bare, root, merged, "Merge "+into+" into "+pull.Branch+"\n",
		time.Unix(seconds, 0), pull.Commit, base)
	if err != nil {
		return err
	}
	if held != pull.Commit && held != commit {
		return stop("the branch holds another commit, " + held)
	}
	raises := versionOf(ctx, bare, base, commit).Holds()
	_, err = pushBranch(ctx, ctx, there, commit, pull.Branch, pull.Commit, func() error { return record(commit, base, raises) })
	return err
}
