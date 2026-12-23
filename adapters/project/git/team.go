package git

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/fapost-reel/reel/domain/settings"
)

// Team is what the team's file sets at a commit. A commit without the file sets nothing.
func (s Source) Team(ctx context.Context, root, commit string) (settings.Team, error) {
	var none settings.Team
	root, err := s.Copies.Holding(ctx, root, commit)
	if err != nil {
		return none, err
	}
	sha, err := resolve(ctx, root, commit)
	if err != nil {
		return none, err
	}
	// A link in place of the folder above would otherwise leave nothing to list, and say nothing.
	above, err := list(ctx, root, sha, "--", ".ai")
	if err != nil {
		return none, err
	}
	for _, e := range above {
		if e.mode != "040000" {
			return none, fmt.Errorf("%w: %s is not a folder", settings.ErrInvalid, e.path)
		}
	}
	entries, err := list(ctx, root, sha, "--", settings.TeamFile)
	if err != nil || len(entries) == 0 {
		return none, err
	}
	if !entries[0].regular() {
		return none, fmt.Errorf("%w: %s is not a regular file", settings.ErrInvalid, settings.TeamFile)
	}
	contents, err := read(ctx, root, entries)
	if err != nil {
		return none, err
	}
	return settings.ParseTeam(contents[settings.TeamFile])
}

// BranchTaken reports whether the repository has a branch of that name, its own or one fetched
// from origin, or branches below the name, which leave no room for it. A name git would not take
// for a branch is settings.ErrInvalid: it comes from the team's template.
func (Source) BranchTaken(ctx context.Context, root, name string) (bool, error) {
	invalid := fmt.Errorf("%w: %s: git.branch_template makes %q, which git takes for no branch name", settings.ErrInvalid, settings.TeamFile, name)
	// "--branch" reads "@{-1}" as the name of another branch.
	if strings.Contains(name, "@{") {
		return false, invalid
	}
	_, err := git(ctx, root, nil, "check-ref-format", "--branch", name)
	var exit *exec.ExitError
	if errors.As(err, &exit) && ctx.Err() == nil {
		return false, invalid
	}
	if err != nil {
		return false, err
	}
	out, err := git(ctx, root, nil, "for-each-ref", "--format=%(refname)", "refs/heads/"+name, "refs/remotes/origin/"+name)
	return len(out) > 0, err
}
