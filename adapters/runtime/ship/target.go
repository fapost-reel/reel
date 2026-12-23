package ship

import (
	"context"

	"github.com/fapost-reel/reel/domain/executors"
)

// DefaultBranch is the default branch of the repository that the checkout's origin names, as the
// account sees it: the branch a pull request of Reel goes into.
func (r *Runtime) DefaultBranch(ctx context.Context, root, account string) (string, error) {
	if r.Forge == nil {
		return "", refuse(executors.Configuration, "the runtime has no forge")
	}
	if err := checkout(root); err != nil {
		return "", err
	}
	git, err := program()
	if err != nil {
		return "", err
	}
	_, _, base, err := r.target(ctx, git, root, account)
	return base, err
}
