package lead

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
)

// The two ways a run that was to be merged ends.
const (
	PullMerged = nodes.PullMerged
	PullLeft   = nodes.PullLeft
)

// Merging comes after a run and is no stage of it: it holds no slot and no process. All there is
// to know of it is read from the store, so a restart or a failed write loses nothing: what has no
// event yet is looked at again.

// merging looks at what waits to be merged, at once and then every MergePoll, until ctx ends.
func (l *Leader) merging(ctx context.Context) {
	ticker := time.NewTicker(orElse(l.MergePoll, 30*time.Second))
	defer ticker.Stop()
	seen := map[string]look{}
	for ctx.Err() == nil {
		due, err := l.due(ctx)
		if err != nil && ctx.Err() == nil {
			l.log().Error("what waits to be merged cannot be read", "error", err)
		}
		// Only the runs that are still due are kept, and a failed read makes every look the first.
		before := seen
		seen = map[string]look{}
		for _, d := range due {
			if ctx.Err() != nil {
				return
			}
			seen[d.run.ID] = l.merge(ctx, d, before[d.run.ID])
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// due is a completed run that was to be merged and has not said how that ended.
type due struct {
	run     nodes.Run
	root    string
	account string
	// now is the project's level when this was read.
	now reach.Level
	// output is the digest of what ship wrote, shipped when its node ended.
	output  string
	shipped time.Time
}

func (l *Leader) due(ctx context.Context) (out []due, err error) {
	err = l.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		runs, err := tx.Runs(nodes.RunFilter{Status: nodes.RunCompleted})
		if err != nil {
			return err
		}
		for _, r := range runs {
			if r.Reach != reach.Merge {
				continue
			}
			said, err := tx.RunEvents(nodes.EventFilter{Run: r.ID, Types: []string{PullMerged, PullLeft}, Limit: 1})
			if err != nil {
				return err
			}
			if len(said) > 0 {
				continue
			}
			p, err := tx.Project(r.Project)
			if err != nil {
				return err
			}
			d := due{run: r, root: p.Path, account: p.Account, now: p.Reach}
			made, err := tx.Nodes(r.ID)
			if err != nil {
				return err
			}
			at := slices.IndexFunc(made, func(n nodes.Node) bool { return n.Stage == process.Ship && n.Output != "" })
			if at < 0 {
				continue
			}
			output, err := tx.Artifact(made[at].Output)
			if err != nil {
				return err
			}
			events, err := tx.RunEvents(nodes.EventFilter{Run: r.ID, Types: []string{"node." + string(nodes.NodeCompleted)}})
			if err != nil {
				return err
			}
			for _, e := range events {
				if e.Node == made[at].ID {
					d.shipped = e.RecordedAt
				}
			}
			d.output = output.Digest
			out = append(out, d)
		}
		return nil
	})
	return out, err
}

// look is what one look at a pull request found with no check pending; "" is anything else.
type look string

const (
	green   look = "green"
	blocked look = "blocked"
)

// merge is one look at one pull request: it writes how the wait ended, merges, or leaves it for the
// next look. That it is green or blocked counts at the second look in a row: a check that waits for
// another one is listed only after that one has ended.
func (l *Leader) merge(ctx context.Context, d due, before look) look {
	content, err := l.Engine.Content.Get(ctx, d.output)
	var pull artifacts.PullRequestContent
	if err == nil {
		pull, err = artifacts.ParsePullRequest(content)
	}
	waited := l.Engine.Now().Sub(d.shipped)
	over := waited >= orElse(l.MergeWithin, 30*time.Minute)
	if err != nil {
		l.log().Error("what a run sent cannot be read", "run", d.run.ID, "error", err)
		if over {
			l.ended(ctx, d.run.ID, false, "what was sent cannot be read, so it was not merged")
		}
		return ""
	}
	// A run that went no further than a branch has nothing to merge.
	if pull.Number == 0 {
		return ""
	}
	const lowered = "the level of the project is no longer Merge"
	state, err := l.Outbox.State(ctx, d.root, d.account, pull)
	if ctx.Err() != nil {
		return ""
	}
	switch {
	case err != nil && d.now != reach.Merge:
		l.ended(ctx, d.run.ID, false, lowered)
	case err != nil:
		l.log().Warn("the pull request cannot be asked about", "run", d.run.ID, "error", err)
		if over {
			l.ended(ctx, d.run.ID, false, "GitHub could not be asked")
		}
	case state.Merged:
		l.ended(ctx, d.run.ID, true, "")
	case state.Closed:
		l.ended(ctx, d.run.ID, false, "the pull request was closed")
	case state.Draft:
		l.ended(ctx, d.run.ID, false, "the pull request is a draft")
	case state.Head != pull.Commit:
		l.ended(ctx, d.run.ID, false, "the branch holds another commit than the one that was verified")
	case d.now != reach.Merge:
		l.ended(ctx, d.run.ID, false, lowered)
	case state.Conflict:
		l.ended(ctx, d.run.ID, false, "it conflicts with its base branch")
	case state.Failed > 0:
		l.ended(ctx, d.run.ID, false, "a check failed")
	case over:
		l.ended(ctx, d.run.ID, false, "it could not be merged within "+span(orElse(l.MergeWithin, 30*time.Minute)))
	case state.Passed == 0 && state.Pending == 0:
		if waited >= orElse(l.MergeNoChecks, 2*time.Minute) {
			l.ended(ctx, d.run.ID, false, "no check ran")
		}
	case state.Pending > 0:
	case state.Blocked:
		if before == blocked {
			l.ended(ctx, d.run.ID, false, "the repository asks for a review or another rule")
		}
		return blocked
	default:
		if before == green {
			l.mergeNow(ctx, d, pull)
		}
		return green
	}
	return ""
}

// mergeNow merges, unless the level was lowered while the forge was asked. Whatever the answer does
// not settle is for the next look, which asks how the pull request stands before anything else.
func (l *Leader) mergeNow(ctx context.Context, d due, pull artifacts.PullRequestContent) {
	to, _, _, err := l.Engine.Sending(ctx, d.run.ID)
	if err != nil || ctx.Err() != nil {
		return
	}
	if to != reach.Merge {
		return
	}
	switch err := l.Outbox.Merge(ctx, d.root, d.account, pull); {
	case err == nil:
		l.ended(ctx, d.run.ID, true, "")
	case errors.Is(err, forge.ErrRefused):
		why := strings.TrimPrefix(err.Error(), forge.ErrRefused.Error()+": ")
		l.ended(ctx, d.run.ID, false, "GitHub refused to merge it: "+why)
	default:
		l.log().Warn("the merge did not answer", "run", d.run.ID, "error", err)
	}
}

func (l *Leader) ended(ctx context.Context, run string, merged bool, reason string) {
	// A daemon that stops writes nothing: the next one looks again.
	if ctx.Err() != nil {
		return
	}
	if err := l.Engine.Pull(context.WithoutCancel(ctx), run, merged, reason); err != nil {
		l.log().Error("how a merge ended could not be written", "run", run, "error", err)
	}
}

// span is a duration as a reason says it.
func span(d time.Duration) string {
	if d >= time.Minute && d%time.Minute == 0 {
		return fmt.Sprintf("%d minutes", int(d/time.Minute))
	}
	return d.String()
}
