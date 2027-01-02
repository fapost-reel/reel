package git

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/settings"
	"github.com/fapost-reel/reel/domain/tracker"
	"github.com/fapost-reel/reel/domain/verify"
	"github.com/fapost-reel/reel/internal/foldergit"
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
// text is read, and those of which only the name is. The maps of the tests are read wherever they are named.
func (s Source) profiles(ctx context.Context, root, commit string, texts, names []string) (profileFiles, error) {
	var none profileFiles
	root, sha, err := s.Copies.holding(ctx, root, commit)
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
		if e.regular() && (path.Base(e.path) == "profile.yaml" || path.Dir(e.path) == ".ai/verify" || slices.Contains(texts, e.path)) {
			wanted = append(wanted, e)
		}
	}
	contents, err := read(ctx, root, wanted)
	if err != nil {
		return none, err
	}
	return profileFiles{entries, contents}, nil
}

// profileFiles are files of a commit, as verify reads a tree. Only the text of regular ones is read.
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
	root, sha, err := s.Copies.holding(ctx, root, commit)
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
func (s Source) BranchTaken(ctx context.Context, root, name string) (bool, error) {
	tips, err := s.BranchTips(ctx, root, name)
	return len(tips) > 0, err
}

// BranchTips are those branches with the commits at their tips.
func (Source) BranchTips(ctx context.Context, root, name string) ([]nodes.Tip, error) {
	invalid := fmt.Errorf("%w: %s: git.branch_template makes %q, which git takes for no branch name", settings.ErrInvalid, settings.TeamFile, name)
	// "--branch" reads "@{-1}" as the name of another branch.
	if strings.Contains(name, "@{") {
		return nil, invalid
	}
	_, err := git(ctx, root, nil, "check-ref-format", "--branch", name)
	var exit *exec.ExitError
	if errors.As(err, &exit) && ctx.Err() == nil {
		return nil, invalid
	}
	if err != nil {
		return nil, err
	}
	out, err := git(ctx, root, nil, "for-each-ref", "--format=%(objectname) %(refname) %(worktreepath)", "refs/heads/"+name, "refs/remotes/origin/"+name)
	if err != nil {
		return nil, err
	}
	// %(worktreepath) misses the main checkout, as git's stand-in has no HEAD: it is asked itself.
	main := root
	if at, err := foldergit.Find(root); err == nil && filepath.Base(at.Common) == ".git" {
		main = filepath.Dir(at.Common)
	}
	head, err := git(ctx, main, nil, "branch", "--show-current")
	if err != nil {
		return nil, err
	}
	var tips []nodes.Tip
	for line := range strings.Lines(string(out)) {
		commit, rest, _ := strings.Cut(strings.TrimSuffix(line, "\n"), " ")
		ref, folder, _ := strings.Cut(rest, " ")
		branch, own := strings.CutPrefix(ref, "refs/heads/")
		if !own {
			branch = strings.TrimPrefix(ref, "refs/remotes/origin/")
		}
		tips = append(tips, nodes.Tip{Name: branch, Commit: commit, Fetched: !own, CheckedOut: own && (folder != "" || branch == strings.TrimSpace(string(head)))})
	}
	return tips, nil
}

// Contains reports whether the history of commit holds tip. It asks the repository that holds the
// commit, the project's or Reel's copy: one that lacks the tip has no commit that holds it.
func (s Source) Contains(ctx context.Context, root, commit, tip string) (bool, error) {
	dir, sha, err := s.Copies.holding(ctx, root, commit)
	if err != nil {
		return false, err
	}
	// git says 1 for an object that is not there, and for a commit that is not held.
	no := func(err error) bool {
		var exit *exec.ExitError
		return errors.As(err, &exit) && exit.ExitCode() == 1 && ctx.Err() == nil
	}
	if _, err := git(ctx, dir, nil, "cat-file", "-e", tip); err != nil {
		if no(err) {
			return false, nil
		}
		return false, err
	}
	if _, err := git(ctx, dir, nil, "merge-base", "--is-ancestor", tip, sha); err != nil {
		if no(err) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}
