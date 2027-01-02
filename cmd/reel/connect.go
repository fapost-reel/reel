package main

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/fapost-reel/reel/adapters/delivery/daemon"
	"github.com/fapost-reel/reel/adapters/project/git"
	"github.com/fapost-reel/reel/adapters/store/sqlite"
	"github.com/fapost-reel/reel/domain/attach"
	"github.com/fapost-reel/reel/domain/workspace"
)

// connectFolder is a project's folder as connecting it asks about it, from the command and the page.
type connectFolder struct {
	// records are the data folders of the Reels of this Mac that may have the project.
	records []string
}

var _ attach.Folder = connectFolder{}

// newConnectFolder is the one of a daemon on the data folder: it asks both lines where it is one of
// the two, and itself alone where it was given another.
func newConnectFolder(data string) (connectFolder, error) {
	stable, next, err := usualDirs(daemon.Stable)
	if err != nil {
		return connectFolder{}, err
	}
	data, err = filepath.Abs(data)
	if sameFolder(data, stable) || sameFolder(data, next) {
		return connectFolder{records: []string{stable, next}}, err
	}
	return connectFolder{records: []string{data}}, err
}

// standing refuses a project Reel holds git off, before anything starts git there, and asks may of
// every record of it.
func (f connectFolder) standing(ctx context.Context, root string, may func(sqlite.Standing) error) error {
	for _, dir := range f.records {
		all, err := sqlite.Standings(ctx, dir)
		if err != nil {
			return fmt.Errorf("whether Reel works on this project is not known: %w. Start this Reel once, then try again", err)
		}
		for _, p := range all {
			if !sameFolder(p.Path, root) {
				continue
			}
			// Only told, not held in this process: the line whose record it is lifts it.
			if p.Held {
				return fmt.Errorf("%s: %w", p.Path, workspace.ErrGitHeld)
			}
			if may != nil {
				if err := may(p); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (f connectFolder) Free(ctx context.Context, root string) error {
	return f.standing(ctx, root, nil)
}

func (f connectFolder) Branch(ctx context.Context, root string) (attach.Branch, error) {
	return git.BranchOf(ctx, root)
}

func (f connectFolder) Propose(ctx context.Context, root string, with *attach.Tracker) (attach.Proposal, error) {
	p, err := git.Propose(ctx, root, with)
	if err != nil {
		return attach.Proposal{}, err
	}
	p.OpenTasks, err = tasksOpen(root)
	return p, err
}

func (f connectFolder) Unpushed(ctx context.Context, root, on, of string) ([]attach.Commit, error) {
	return git.Unpushed(ctx, root, on, of)
}

func (f connectFolder) Facts(ctx context.Context, root, commit string, plan *attach.Plan) (attach.Facts, error) {
	return git.FactsOf(ctx, root, commit, plan)
}

func (f connectFolder) Commit(ctx context.Context, root string, a attach.Answer) (string, error) {
	return git.CommitShown(ctx, root, a)
}

func (f connectFolder) Empty(ctx context.Context, root string) (bool, error) {
	return git.Empty(ctx, root)
}

func (f connectFolder) Removable(ctx context.Context, root, commit string) error {
	return git.Removable(ctx, root, commit)
}

func (f connectFolder) Remove(ctx context.Context, root, commit string) error {
	return git.Remove(ctx, root, commit)
}
