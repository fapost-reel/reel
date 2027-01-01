package main

// "make main" builds the newest commit of main that GitHub's check passed on and that holds the build that runs, for a person who
// has Reel's own development Mac on main. It switches nothing: the person does, on This Mac.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/adapters/builds/local"
	"github.com/fapost-reel/reel/domain/builds"
	"github.com/fapost-reel/reel/domain/report"
)

// reelsOwn is the one repository whose main may take over a person's records, whatever a clone names as its origin. A test sets it.
var reelsOwn = report.Repository

// looksBack is how many commits of main are asked about before it is said that none passed.
const looksBack = 50

// placeMain builds the commit and puts it among the builds.
func (m maker) placeMain(ctx context.Context, folder local.Folder) error {
	state, ok, err := folder.Load()
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%s has no builds to follow: run `make stable` first", folder.Data)
	}
	r, _, err := m.account(ctx)
	if err != nil {
		return err
	}
	if !m.forge.Owns(r, reelsOwn) {
		return fmt.Errorf("origin is %s/%s, and only the main of %s takes over your records", r.Owner, r.Name, reelsOwn)
	}
	return m.inClone(ctx, true, func(clone string) error {
		commit, err := m.passing(ctx, clone, state.Current)
		if err != nil || commit == "" {
			return err
		}
		when, err := m.git(ctx, clone, "show", "-s", "--format=%cI", commit)
		if err != nil {
			return err
		}
		at, err := readTime(commit, when)
		if err != nil {
			return err
		}
		if _, err := m.git(ctx, clone, "checkout", "--quiet", "--detach", commit); err != nil {
			return err
		}
		return m.put(ctx, folder, clone, builds.Build{Commit: commit, At: at, Main: &builds.Main{Holds: state.Current}})
	})
}

// passing is the newest commit past current that the check passed on, "" where there is none yet. Only main's first-parent
// line counts: the last commit of a pull request has a green check too, but of another tree.
func (m maker) passing(ctx context.Context, clone, current string) (string, error) {
	said, err := m.git(ctx, clone, "rev-list", "--first-parent", "HEAD")
	if err != nil {
		return "", err
	}
	line := strings.Fields(said)
	past := slices.Index(line, current)
	switch {
	case past < 0:
		return "", fmt.Errorf("the build that runs, %s, is not on main: main was rewritten, or that build was made of something else. Nothing was built", current)
	case past == 0:
		fmt.Fprintf(m.out, "%s runs already: main has nothing newer.\n", current)
		return "", nil
	}
	for i, commit := range line[:min(past, looksBack)] {
		switch check := m.github(ctx, commit); {
		case ctx.Err() != nil:
			return "", ctx.Err()
		case check == builds.Passed:
			return commit, nil
		case check == builds.Failed:
			fmt.Fprintf(m.out, "%s: the check “checks” failed\n", commit)
		case i == 0:
			fmt.Fprintf(m.out, "%s: the check “checks” is not known to have passed\n", commit)
		}
	}
	return "", errors.New("no commit of main past the build that runs is known to have passed its check: nothing was built. Run `make main` again once one has")
}
