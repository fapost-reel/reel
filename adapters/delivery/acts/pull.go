package acts

import (
	"context"
	"time"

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

// Left is a pull request Reel stopped leading, as a page shows it (nodes.LeftPull).
type Left struct {
	Reason string `json:"reason"`
	URL    string `json:"url"`
	// Do is what the person can do about it.
	Do    string `json:"do"`
	Waits bool   `json:"waits"`
	// Again says that "Check again" is offered: it would be taken and may help.
	Again bool  `json:"again"`
	End   int64 `json:"end"`
	at    time.Time
}

// Says is the reason as a sentence of the lists.
func (l Left) Says() string { return "Reel stopped waiting for its merge: " + l.Reason }

// ReadLeft is the pull request of a run that Reel stopped leading, nil when there is none.
func ReadLeft(tx nodes.Tx, r nodes.Run, p nodes.PullStanding) (*Left, error) {
	left, ok, err := nodes.LeftPullOf(tx, r, p)
	if err != nil || !ok {
		return nil, err
	}
	do := "Reel does not look at it again: merge it yourself, or close it."
	if left.Again {
		do = `Once the reason is gone, press "Check again" on the page of its run: Reel merges it while its branch holds the commit Reel sent or made. Or merge it yourself, or close it.`
	}
	again := left.Again
	switch {
	// Another look ends the same way, and a merge by hand would publish notes that leave something out.
	case left.Reason == nodes.LeftMoved:
		do, again = `Press "Add them to the notes" on the page of the release.`, false
	case nodes.MayBeMerged(left.Reason):
		do = "See first whether it was merged. " + do
	}
	return &Left{Reason: left.Reason, URL: left.URL, Do: do, Waits: left.Waits, Again: again, End: left.End, at: left.At}, nil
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
