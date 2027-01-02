package ship

import (
	"context"
	"slices"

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

// Signed asks whether that branch takes only signed commits, and which of the others do.
func (r *Runtime) Signed(ctx context.Context, root, account string, others ...string) (forge.Signing, error) {
	var out forge.Signing
	repository, account, base, err := r.reached(ctx, root, account)
	if err != nil {
		return out, err
	}
	out.Base = base
	if out.Into, err = r.Forge.Signed(ctx, repository, account, base); err != nil {
		return out, err
	}
	for _, branch := range others {
		signed, err := r.Forge.Signed(ctx, repository, account, branch)
		if err != nil {
			return out, err
		}
		if signed {
			out.On = append(out.On, branch)
		}
	}
	return out, nil
}

// CheckNames are the names of the checks seen on the pull requests into that branch.
func (r *Runtime) CheckNames(ctx context.Context, root, account string) ([]string, error) {
	repository, account, base, err := r.reached(ctx, root, account)
	if err != nil {
		return nil, err
	}
	return r.Forge.CheckNames(ctx, repository, account, base)
}

// Asked are the pull requests of that repository that the account may have to review, and those that the addresses lead
// to. An address of anything else is left out.
func (r *Runtime) Asked(ctx context.Context, root, account string, addresses []string) (found forge.Found, err error) {
	found.Repository, found.Account, _, err = r.reached(ctx, root, account)
	if err != nil {
		return forge.Found{}, err
	}
	found.Numbers = map[string]int{}
	var numbers []int
	for _, address := range addresses {
		n, ok := r.Forge.Number(found.Repository, address)
		if !ok {
			continue
		}
		found.Numbers[address] = n
		if !slices.Contains(numbers, n) {
			numbers = append(numbers, n)
		}
	}
	found.Pulls, err = r.Forge.Asked(ctx, found.Repository, found.Account, numbers)
	return found, err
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
