package lead

import (
	"context"
	"time"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/settings"
)

// While a release of a project is under way Reel merges nothing else there: its notes would not tell
// it. Nothing is stored of that: it is read from the records at every look, so there is nothing to let
// go of and a restart loses nothing.

// heldForRelease reports whether merges of the project are held for a release, until when, zero
// while a release run works, and when the last hold that is over ended. A release holds while its run
// works; while it waits for the person, or for its merge to be made, no longer than within from the
// last thing that happened to it, so that it never holds the project for good.
func heldForRelease(tx nodes.Tx, project string, within time.Duration, now time.Time) (until time.Time, held bool, ended time.Time, err error) {
	runs, err := tx.Runs(nodes.RunFilter{Project: project})
	if err != nil {
		return until, false, ended, err
	}
	working := false
	for _, r := range runs {
		if !r.Release {
			continue
		}
		last, err := tx.RunEvents(nodes.EventFilter{Run: r.ID, Limit: 1})
		if err != nil {
			return until, false, ended, err
		}
		if len(last) == 0 {
			continue
		}
		at, waits := last[0].RecordedAt, false
		switch r.Status {
		case nodes.RunWaiting:
			waits = true
		case nodes.RunCompleted:
			if r.Reach == reach.Merge {
				standing, err := nodes.PullOf(tx, r.ID)
				if err != nil {
					return until, false, ended, err
				}
				waits = !standing.Ended
			}
		case nodes.RunFailed, nodes.RunCancelled, nodes.RunSuperseded:
		default:
			working, held = true, true
			continue
		}
		switch end := at.Add(within); {
		case waits && now.Before(end):
			held = true
			if end.After(until) {
				until = end
			}
		case waits && end.After(ended):
			ended = end
		case !waits && at.After(ended):
			ended = at
		}
	}
	if working {
		until = time.Time{}
	}
	return until, held, ended, nil
}

// holdWithin is how long a release that waits holds the merges of a project whose wait for checks is
// set to checks.
func (l *Leader) holdWithin(checks time.Duration) time.Duration {
	return orElse(l.MergeWithin, orElse(checks, settings.DefaultChecksWait*time.Minute))
}

// HeldMerges reports whether merges of the project are held for a release, and until when, zero while
// a release run works: the page says so.
func (l *Leader) HeldMerges(ctx context.Context, project string) (until time.Time, held bool, err error) {
	err = l.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		p, err := tx.Project(project)
		if err != nil {
			return err
		}
		until, held, _, err = heldForRelease(tx, project, l.holdWithin(time.Duration(p.ChecksWait)*time.Minute), l.Engine.Now())
		return err
	})
	return until, held, err
}

// heldNow is heldForRelease read on its own. What cannot be read holds: nothing is merged on a guess.
func (l *Leader) heldNow(ctx context.Context, project string, checks time.Duration) (held bool, ended time.Time) {
	err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		_, held, ended, err = heldForRelease(tx, project, l.holdWithin(checks), l.Engine.Now())
		return err
	})
	if err != nil {
		l.log().Error("whether merges are held cannot be read", "project", project, "error", err)
		return true, ended
	}
	return held, ended
}
