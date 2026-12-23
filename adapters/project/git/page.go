package git

import (
	"context"

	"github.com/fapost-reel/reel/domain/settings"
)

// What the settings page asks of a repository beside what a run asks.

// Base is the commit the page shows the team's settings from, as the function Base names it.
func (Source) Base(ctx context.Context, root string) (string, error) { return Base(ctx, root) }

// HasTeamFile reports whether the commit holds the team's file. Team sets nothing both for no file
// and for one that names none of the keys, and the page says which it is.
func (s Source) HasTeamFile(ctx context.Context, root, commit string) (bool, error) {
	root, err := s.Copies.Holding(ctx, root, commit)
	if err != nil {
		return false, err
	}
	sha, err := resolve(ctx, root, commit)
	if err != nil {
		return false, err
	}
	entries, err := list(ctx, root, sha, "--", settings.TeamFile)
	return len(entries) > 0, err
}
