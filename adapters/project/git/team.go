package git

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/settings"
	"github.com/fapost-reel/reel/domain/tracker"
	"github.com/fapost-reel/reel/domain/verify"
)

// Team is what the team's file sets at a commit. A commit without the file sets nothing.
func (s Source) Team(ctx context.Context, root, commit string) (settings.Team, error) {
	content, found, err := s.committed(ctx, root, commit, settings.TeamFile, settings.ErrInvalid)
	if err != nil || !found {
		return settings.Team{}, err
	}
	return settings.ParseTeam(content)
}

// Derived is what the profiles of a commit ask a run's tree to be given.
func (s Source) Derived(ctx context.Context, root, commit string, profiles []string) (settings.Derived, error) {
	files, err := s.profiles(ctx, root, commit, nil, nil)
	if err != nil {
		return settings.Derived{}, err
	}
	return verify.Derived(profiles, files)
}

// profiles are the manifests of the profiles at a commit and the other files that are named: those whose
// text is read, and those of which only the name is.
func (s Source) profiles(ctx context.Context, root, commit string, texts, names []string) (profileFiles, error) {
	var none profileFiles
	root, err := s.Copies.Holding(ctx, root, commit)
	if err != nil {
		return none, err
	}
	sha, err := resolve(ctx, root, commit)
	if err != nil {
		return none, err
	}
	// A link in place of .ai or of the folder below it has nothing under it, or is listed as a link.
	entries, err := list(ctx, root, slices.Concat([]string{"-r", sha, "--", ".ai/profiles"}, texts, names)...)
	if err != nil {
		return none, err
	}
	var wanted []entry
	for _, e := range entries {
		if e.regular() && (path.Base(e.path) == "profile.yaml" || slices.Contains(texts, e.path)) {
			wanted = append(wanted, e)
		}
	}
	contents, err := read(ctx, root, wanted)
	if err != nil {
		return none, err
	}
	return profileFiles{entries, contents}, nil
}

// profileFiles are files of a commit, as verify reads a tree. Only the text
// of regular ones is read.
type profileFiles struct {
	entries  []entry
	contents map[string][]byte
}

func (f profileFiles) Files() map[string]bool {
	out := make(map[string]bool, len(f.entries))
	for _, e := range f.entries {
		out[e.path] = e.mode == "120000"
	}
	return out
}

func (f profileFiles) Read(name string) ([]byte, error) { return f.contents[name], nil }

func (profileFiles) Shebang(string) string { return "" }

// Tracker is the project's tracker.File at a commit.
func (s Source) Tracker(ctx context.Context, root, commit string) (tracker.Config, bool, error) {
	content, found, err := s.committed(ctx, root, commit, tracker.File, tracker.ErrInvalid)
	if err != nil || !found {
		return tracker.Config{}, false, err
	}
	c, err := tracker.Parse(content)
	return c, err == nil, err
}

// committed is a file of a folder of the repository as the commit holds it. What is no regular
// file, or stands in what is no folder, is refused with invalid.
func (s Source) committed(ctx context.Context, root, commit, name string, invalid error) (content []byte, found bool, err error) {
	root, err = s.Copies.Holding(ctx, root, commit)
	if err != nil {
		return nil, false, err
	}
	sha, err := resolve(ctx, root, commit)
	if err != nil {
		return nil, false, err
	}
	// A link in place of the folder above would otherwise leave nothing to list, and say nothing.
	above, err := list(ctx, root, sha, "--", path.Dir(name))
	if err != nil {
		return nil, false, err
	}
	for _, e := range above {
		if e.mode != "040000" {
			return nil, false, fmt.Errorf("%w: %s is not a folder", invalid, e.path)
		}
	}
	entries, err := list(ctx, root, sha, "--", name)
	if err != nil || len(entries) == 0 {
		return nil, false, err
	}
	if !entries[0].regular() {
		return nil, false, fmt.Errorf("%w: %s is not a regular file", invalid, name)
	}
	contents, err := read(ctx, root, entries)
	return contents[name], err == nil, err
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
