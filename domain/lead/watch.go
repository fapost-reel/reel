package lead

import (
	"context"
	"errors"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

// A pull request that Reel does not merge, or has stopped waiting to merge, may still be merged by a
// person. It is watched until it is merged or closed: one look at a time, rarely, on a loop of its
// own, so that it holds no merge, run or place. When each was looked at is kept in memory alone: after
// a restart each is looked at once more.

const (
	// A look at a pull request comes again after this part of its age, no sooner than watchSoonest
	// and no later than watchLatest.
	watchPart    = 50
	watchSoonest = 5 * time.Minute
	watchLatest  = 24 * time.Hour
	// watchLook bounds one look: a forge that hangs holds the watch alone, and not for good.
	watchLook = 2 * time.Minute
)

// watching looks at one watched pull request at once and then every WatchPoll, until ctx ends.
func (l *Leader) watching(ctx context.Context) {
	ticker := time.NewTicker(orElse(l.WatchPoll, 30*time.Second))
	defer ticker.Stop()
	next := map[string]time.Time{}
	begun := false
	for ctx.Err() == nil {
		// Before the first look: a merge dated before this is older than the watch.
		if !begun {
			err := l.Engine.BeginWatch(context.WithoutCancel(ctx))
			if begun = err == nil; !begun {
				l.log().Error("that pull requests are watched could not be written", "error", err)
			}
		}
		if begun {
			l.watch(ctx, next)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// watched is a run whose pull request is watched.
type watched struct {
	run           nodes.Run
	root, account string
	// output is the digest of what ship wrote, shipped when its node ended.
	output  string
	shipped time.Time
}

// watchable are the completed runs that sent a pull request, or may have, and that neither say it is
// merged, nor gave the watch up, nor are waited for by merging.
func (l *Leader) watchable(ctx context.Context) (out []watched, err error) {
	err = l.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		runs, err := tx.Runs(nodes.RunFilter{Status: nodes.RunCompleted})
		if err != nil {
			return err
		}
		for _, r := range runs {
			standing, err := nodes.PullOf(tx, r.ID)
			if err != nil {
				return err
			}
			merged := standing.Ended && !standing.Left
			if merged || standing.Unwatched || r.Reach == reach.Merge && !standing.Ended && !standing.Waits() {
				continue
			}
			// A project that is gone is passed over, as a run that sent nothing.
			p, err := tx.Project(r.Project)
			if errors.Is(err, nodes.ErrNotFound) {
				continue
			} else if err != nil {
				return err
			}
			if p.Tampered != "" {
				continue
			}
			made, err := tx.Nodes(r.ID)
			if err != nil {
				return err
			}
			at, output, err := sentBy(tx, made)
			if err != nil {
				return err
			}
			if at < 0 {
				continue
			}
			w := watched{run: r, root: p.Path, account: p.Account, output: output.Digest, shipped: r.CreatedAt}
			events, err := tx.RunEvents(nodes.EventFilter{Run: r.ID, Types: []string{"node." + string(nodes.NodeCompleted)}})
			if err != nil {
				return err
			}
			for _, e := range events {
				if e.Node == made[at].ID {
					w.shipped = e.RecordedAt
				}
			}
			out = append(out, w)
		}
		return nil
	})
	return out, err
}

// watch looks at the pull request whose look is the most urgent. A run that turns out to have sent none
// takes no look.
func (l *Leader) watch(ctx context.Context, next map[string]time.Time) {
	all, err := l.watchable(ctx)
	if err != nil {
		if ctx.Err() == nil {
			l.log().Error("which pull requests are watched cannot be read", "error", err)
		}
		return
	}
	now := l.Engine.Now()
	for _, w := range all {
		if _, seen := next[w.run.ID]; !seen {
			next[w.run.ID] = now
		}
	}
	for ctx.Err() == nil {
		pick := urgent(all, next, now)
		if pick == nil {
			return
		}
		next[pick.run.ID] = now.Add(pick.every(now))
		if l.watchOne(ctx, *pick) {
			return
		}
	}
}

// every is how long the next look at a pull request may take to come.
func (w watched) every(now time.Time) time.Duration {
	return min(max(now.Sub(w.shipped)/watchPart, watchSoonest), watchLatest)
}

// urgent is the run whose pull request is to be looked at, nil when none is yet: of those that are due
// the one whose own time between two looks runs out first. So many old ones hold no new one up, and none
// waits for ever.
func urgent(all []watched, next map[string]time.Time, now time.Time) (pick *watched) {
	var until time.Time
	for i := range all {
		w := &all[i]
		at := next[w.run.ID]
		if at.After(now) {
			continue
		}
		if by := at.Add(w.every(now)); pick == nil || by.Before(until) || by.Equal(until) && w.shipped.After(pick.shipped) {
			pick, until = w, by
		}
	}
	return pick
}

// watchOne asks how one watched pull request ended, if it has, and reports false for a run with none to
// ask about. A failure is for the next look.
func (l *Leader) watchOne(ctx context.Context, w watched) (looked bool) {
	content, err := l.Engine.Content.Get(ctx, w.output)
	var pull artifacts.PullRequestContent
	if err == nil {
		pull, err = artifacts.ParsePullRequest(content)
	}
	if err != nil || pull.Number == 0 {
		if err != nil {
			l.log().Debug("what a run sent cannot be read", "run", w.run.ID, "error", err)
		}
		return false
	}
	asking, cancel := context.WithTimeout(ctx, watchLook)
	defer cancel()
	end, err := l.Outbox.Ending(asking, w.root, w.account, pull)
	live := context.WithoutCancel(ctx)
	switch {
	case ctx.Err() != nil:
		return true
	case err != nil:
		l.log().Debug("the pull request cannot be asked about", "run", w.run.ID, "error", err)
		return true
	case end.Open:
		return true
	case end.Merged && end.Holds:
		err = l.Engine.Landed(live, w.run.ID, end.At)
	case end.Merged:
		err = l.Engine.Unwatch(live, w.run.ID, unproven)
	default:
		err = l.Engine.Unwatch(live, w.run.ID, "the "+l.Outbox.Words(ctx, w.root).Request+" was closed")
	}
	if err != nil {
		l.log().Error("how a pull request ended could not be written", "run", w.run.ID, "error", err)
	}
	return true
}
