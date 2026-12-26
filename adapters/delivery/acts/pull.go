package acts

import (
	"context"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

// AsksMerge reports whether a finished run waits for a person's answer about its merge: a manual run
// that was to be merged, or one of the autopilot whose change raises the version or
// was not all checked here.
func AsksMerge(tx nodes.Tx, r nodes.Run) (bool, error) {
	if r.Status != nodes.RunCompleted || r.Reach != reach.Merge {
		return false, nil
	}
	p, err := nodes.PullOf(tx, r.ID)
	return err == nil && MergeAsked(r, p), err
}

// MergeAsked is AsksMerge for whoever has read how the pull request stands.
func MergeAsked(r nodes.Run, p nodes.PullStanding) bool {
	return r.Status == nodes.RunCompleted && r.Reach == reach.Merge && p.Waits()
}

// Pull does one thing to the pull request of a finished run of the project, if it still stands as
// whoever asks saw it. The run has ended, so no stop names what is answered.
func (a *Acts) Pull(ctx context.Context, project, run string, shown func(nodes.PullStanding) bool, do func(context.Context, string) error) error {
	defer a.Acting()()
	return a.pull(ctx, project, run, shown, do)
}

// pull is Pull with the lock of the actions held.
func (a *Acts) pull(ctx context.Context, project, run string, shown func(nodes.PullStanding) bool, do func(context.Context, string) error) error {
	var now nodes.PullStanding
	if err := a.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		r, err := tx.Run(run)
		if err != nil {
			return err
		}
		if r.Project != project {
			return nodes.ErrNotFound
		}
		now, err = nodes.PullOf(tx, run)
		return err
	}); err != nil {
		return err
	}
	if !shown(now) {
		return ErrMoved
	}
	return do(ctx, run)
}

// Merge is the person's answer to whether the pull request of a finished run is merged. The commit
// names the question: another one, or a question that was answered, is refused like any stale page.
func (a *Acts) Merge(ctx context.Context, project, run, commit string, merge bool) error {
	defer a.Acting()()
	return a.merge(ctx, project, run, commit, merge)
}

func (a *Acts) merge(ctx context.Context, project, run, commit string, merge bool) error {
	do := a.Engine.LeaveOpen
	if merge {
		do = a.Engine.AllowMerge
	}
	return a.pull(ctx, project, run, func(p nodes.PullStanding) bool { return p.Waits() && p.Commit == commit },
		func(ctx context.Context, run string) error { return do(ctx, run, commit) })
}
