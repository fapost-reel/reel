package ship

import (
	"context"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
)

// DefaultBranch is the default branch of the repository that the checkout's origin names, as the
// account sees it: the branch a pull request of Reel goes into.
func (r *Runtime) DefaultBranch(ctx context.Context, root, account string) (string, error) {
	_, _, base, err := r.reached(ctx, root, account)
	return base, err
}

// ChecksRun looks whether checks run on the pull requests into the default branch of that repository.
func (r *Runtime) ChecksRun(ctx context.Context, root, account string) (forge.ChecksRun, error) {
	repository, account, base, err := r.reached(ctx, root, account)
	if err != nil {
		return forge.ChecksRun{}, err
	}
	return r.Forge.ChecksRun(ctx, repository, account, base)
}

// CheckNames are the names of the checks seen on the pull requests into that branch.
func (r *Runtime) CheckNames(ctx context.Context, root, account string) ([]string, error) {
	repository, account, base, err := r.reached(ctx, root, account)
	if err != nil {
		return nil, err
	}
	return r.Forge.CheckNames(ctx, repository, account, base)
}

// reached is target for a checkout nobody has looked at yet.
func (r *Runtime) reached(ctx context.Context, root, account string) (forge.Repository, string, string, error) {
	var none forge.Repository
	if r.Forge == nil {
		return none, "", "", refuse(executors.Configuration, "the runtime has no forge")
	}
	if err := checkout(root); err != nil {
		return none, "", "", err
	}
	git, err := program()
	if err != nil {
		return none, "", "", err
	}
	return r.target(ctx, git, root, account)
}
