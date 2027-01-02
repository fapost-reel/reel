// Package forges picks the adapter of the forge a project's origin is on.
package forges

import (
	"context"

	"github.com/fapost-reel/reel/adapters/forge/github"
	"github.com/fapost-reel/reel/adapters/forge/gitlab"
	"github.com/fapost-reel/reel/domain/forge"
)

// Forges implements forge.Forge over the adapters.
type Forges struct {
	GitHub *github.Forge
	GitLab *gitlab.Forge
}

var _ forge.Forge = Forges{}

// of is the adapter that read the repository.
func (f Forges) of(r forge.Repository) forge.Forge {
	if r.Kind == gitlab.Kind {
		return f.GitLab
	}
	return f.GitHub
}

// Parse asks GitHub first, then GitLab. One that could not tell is no "not mine".
func (f Forges) Parse(ctx context.Context, remote string) (forge.Repository, bool, error) {
	if r, ok, err := f.GitHub.Parse(ctx, remote); ok || err != nil {
		return r, ok, err
	}
	r, ok, err := f.GitLab.Parse(ctx, remote)
	// An address of GitHub that names no repository is no GitLab to sign in to.
	if !ok && (r.Host == "github.com" || r.Host == "ssh.github.com") {
		r = forge.Repository{}
	}
	return r, ok, err
}

// Words of a repository that nobody read say how to sign in to its host, should it be a GitLab.
func (f Forges) Words(r forge.Repository) forge.Words {
	if r.Kind == "" {
		return forge.Words{Service: "GitHub or GitLab", Request: "pull request", SignIn: f.GitLab.Words(r).SignIn}
	}
	return f.of(r).Words(r)
}
func (f Forges) Accounts(ctx context.Context, r forge.Repository) ([]string, error) {
	return f.of(r).Accounts(ctx, r)
}
func (f Forges) Owns(r forge.Repository, a string) bool     { return f.of(r).Owns(r, a) }
func (f Forges) Defuse(r forge.Repository, s string) string { return f.of(r).Defuse(r, s) }
func (f Forges) Check(ctx context.Context, r forge.Repository, a string) (string, error) {
	return f.of(r).Check(ctx, r, a)
}
func (f Forges) Remote(r forge.Repository, a string) (string, []string) { return f.of(r).Remote(r, a) }
func (f Forges) Find(ctx context.Context, r forge.Repository, a, h string) (forge.PullRequest, bool, error) {
	return f.of(r).Find(ctx, r, a, h)
}
func (f Forges) All(ctx context.Context, r forge.Repository, a, h string) ([]forge.PullRequest, error) {
	return f.of(r).All(ctx, r, a, h)
}
func (f Forges) Open(ctx context.Context, r forge.Repository, a string, p forge.NewPullRequest) (forge.PullRequest, error) {
	return f.of(r).Open(ctx, r, a, p)
}
func (f Forges) State(ctx context.Context, r forge.Repository, a string, n int, required []string) (forge.State, error) {
	return f.of(r).State(ctx, r, a, n, required)
}
func (f Forges) Ending(ctx context.Context, r forge.Repository, a string, n int, c string) (forge.Ending, error) {
	return f.of(r).Ending(ctx, r, a, n, c)
}
func (f Forges) Reviews(ctx context.Context, r forge.Repository, a string, n int) (forge.Reviews, error) {
	return f.of(r).Reviews(ctx, r, a, n)
}
func (f Forges) Asked(ctx context.Context, r forge.Repository, a string, numbers []int) ([]forge.Asked, error) {
	return f.of(r).Asked(ctx, r, a, numbers)
}
func (f Forges) Number(r forge.Repository, address string) (int, bool) {
	return f.of(r).Number(r, address)
}
func (f Forges) ChecksRun(ctx context.Context, r forge.Repository, a, b string) (forge.ChecksRun, error) {
	return f.of(r).ChecksRun(ctx, r, a, b)
}
func (f Forges) Signed(ctx context.Context, r forge.Repository, a, b string) (bool, error) {
	return f.of(r).Signed(ctx, r, a, b)
}
func (f Forges) CheckNames(ctx context.Context, r forge.Repository, a, b string) ([]string, error) {
	return f.of(r).CheckNames(ctx, r, a, b)
}

func (f Forges) Merge(ctx context.Context, r forge.Repository, a string, n int, c string, required []string) error {
	return f.of(r).Merge(ctx, r, a, n, c, required)
}
func (f Forges) MergeUnchecked(ctx context.Context, r forge.Repository, a string, n int, c string) error {
	return f.of(r).MergeUnchecked(ctx, r, a, n, c)
}
func (f Forges) Close(ctx context.Context, r forge.Repository, a string, n int, c string) error {
	return f.of(r).Close(ctx, r, a, n, c)
}
func (f Forges) Touching(ctx context.Context, r forge.Repository, a, b string) ([]forge.PullRequest, error) {
	return f.of(r).Touching(ctx, r, a, b)
}
