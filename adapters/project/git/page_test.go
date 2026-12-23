package git

import (
	"context"
	"testing"
)

// The page shows the team's settings from the commit Base names, and says that there is no file
// where that commit holds none, whatever the checkout has.
func TestThePageAsksTheCommitForTheTeamsFile(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	with, commit := newRepo(t, map[string]string{".ai/config.yaml": "forge: none\n"})
	if has, err := (Source{}).HasTeamFile(ctx, with.root, commit); err != nil || !has {
		t.Errorf("with the file: %v, %v", has, err)
	}
	without, first := newRepo(t, map[string]string{"a": "a\n"})
	without.write(".ai/config.yaml", "forge: none\n")
	if has, err := (Source{}).HasTeamFile(ctx, without.root, first); err != nil || has {
		t.Errorf("a file that is not committed: %v, %v", has, err)
	}
	if _, err := (Source{}).HasTeamFile(ctx, with.root, "main"); err == nil {
		t.Error("a branch name was read")
	}
	// With no origin fetched, the checkout's own commit.
	if base, err := (Source{}).Base(ctx, with.root); err != nil || base != commit {
		t.Errorf("%q, %v", base, err)
	}
}
