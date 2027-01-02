package nodes

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/reach"
)

// A pull request that conflicts with its base branch is taken up by another run of the same task. It
// stands on the tip of the base branch, in a tree of Reel's own that holds the merge with git's
// markers, and goes on from the stage that wrote the change. The run before is completed and stays so:
// it is watched until the new one has sent the resolution, which makes the pull request its own.

// conflictDecision is Reel's word to have a conflict resolved. It is a decision of the run whose pull
// request conflicts, and alone says that the run after it resolves that conflict: a completed run is
// replaced by no other way.
const conflictDecision = "conflict"

// MaxResolutions is how often Reel takes up a conflict of one pull request since a person had it looked
// at again.
const MaxResolutions = 2

// Resolvable reports whether a conflict of r's pull request is one Reel has resolved by a run: a
// release has its notes written again, and a route with no reader for a resolution has none.
func Resolvable(r Run) bool { return !r.Release && r.Route.HasReReview() }

// ErrResolvedOften refuses one more: the wait ends, where every other refusal is looked at again.
var ErrResolvedOften = fmt.Errorf("%w: the conflict was resolved as often as it may be", ErrRefused)

// conflictTaken ends the reason of a merge that a new run took up, and HandedOver that of the watch
// that a sent resolution ends.
const (
	conflictTaken = ": a run was started that resolves it"
	HandedOver    = "its work goes on in the next run"
)

// ConflictIn says that a pull request conflicts with its base branch, and in which files.
func ConflictIn(files []string) string { return "it conflicts with its base branch" + inFiles(files) }

// LeftConflict ends the wait of a run whose conflict another run takes up.
func LeftConflict(files []string) string { return ConflictIn(files) + conflictTaken }

// LeftResolvedOften ends the wait of a run whose conflict Reel does not take up any more.
func LeftResolvedOften(files []string) string {
	return fmt.Sprintf("it conflicts with its base branch again%s, after %d resolutions", inFiles(files), MaxResolutions)
}

// LeftForConflict reports an end for the conflict alone, and not for what kept a run from being begun.
func LeftForConflict(reason string) bool {
	reason = strings.TrimSuffix(reason, conflictTaken)
	return strings.HasPrefix(reason, ConflictIn(nil)) && !strings.Contains(reason, ": ")
}

func inFiles(files []string) string {
	const shown = 3
	if len(files) == 0 {
		return ""
	}
	out := " in " + oneLine(strings.Join(files[:min(len(files), shown)], ", "))
	if n := len(files) - shown; n > 0 {
		out += fmt.Sprintf(" (and %d more)", n)
	}
	return out
}

// Resolves reports whether r was begun to resolve a conflict of the run it follows.
func Resolves(tx Tx, r Run) (bool, error) {
	if r.Previous == "" {
		return false, nil
	}
	said, err := tx.Decisions(r.Previous)
	return slices.ContainsFunc(said, func(d Decision) bool { return d.Kind == conflictDecision }), err
}

// resolved are the runs whose conflicts r and the runs before it took up, the newest first.
func resolved(tx Tx, r Run) (out []Run, err error) {
	for {
		is, err := Resolves(tx, r)
		if err != nil || !is {
			return out, err
		}
		if r, err = tx.Run(r.Previous); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
}

// sentNothing reports whether a run that took up a conflict ended with nothing to show for it.
func sentNothing(r Run) bool { return r.Status == RunFailed || r.Status == RunCancelled }

// LastCounted is the last run of a task that says how its work stands: one that took up a conflict and
// failed or was cancelled sent nothing, and the run before it still has the pull request. runs are those
// of the task, the oldest first.
func LastCounted(tx Tx, runs []Run) (Run, error) {
	for i := len(runs) - 1; i > 0; i-- {
		if !sentNothing(runs[i]) {
			return runs[i], nil
		}
		if is, err := Resolves(tx, runs[i]); err != nil || !is {
			return runs[i], err
		}
	}
	return runs[0], nil
}

// resolving is the newest run that took up a conflict of r and may still send its resolution, or has.
func resolving(tx Tx, r Run) (next Run, found bool, err error) {
	runs, err := tx.Runs(RunFilter{Project: r.Project, Task: r.Task})
	if err != nil {
		return next, false, err
	}
	for _, x := range slices.Backward(runs) {
		if x.Previous != r.ID || sentNothing(x) {
			continue
		}
		found, err = Resolves(tx, x)
		return x, found, err
	}
	return next, false, nil
}

// resolutions is how often a conflict was taken up along the chain of r since a person had the pull
// request looked at again.
func resolutions(tx Tx, r Run) (n int, err error) {
	runs, err := chain(tx, r)
	if err != nil {
		return 0, err
	}
	var said []journal.Event
	for _, run := range runs {
		events, err := tx.RunEvents(EventFilter{Run: run.ID, Types: []string{PullAgain, "decision." + conflictDecision}})
		if err != nil {
			return 0, err
		}
		said = append(said, events...)
	}
	slices.SortFunc(said, bySeq)
	for _, e := range said {
		switch {
		case e.Type != PullAgain:
			n++
		// A look of Reel's own is no new word of a person's.
		case e.Actor != journal.Autopilot:
			n = 0
		}
	}
	return n, nil
}

// MayResolve is a finished run whose pull request may be given a run that resolves its conflict: one
// that still waits to be merged, with nothing that holds the merge. ErrResolvedOften says that nothing
// but the limit stands in the way.
func (e *Engine) MayResolve(ctx context.Context, run string) (r Run, err error) {
	err = e.Store.Read(ctx, func(tx Tx) error {
		r, err = e.mayResolve(&change{Tx: tx, ctx: ctx, content: e.Content}, run)
		return err
	})
	return r, err
}

func (e *Engine) mayResolve(c *change, run string) (Run, error) {
	r, err := c.Run(run)
	if err != nil {
		return r, err
	}
	refuse := func(why string) (Run, error) { return r, fmt.Errorf("%w: %s", ErrRefused, why) }
	switch {
	case r.Status != RunCompleted:
		return refuse("the run has not completed")
	case r.Release:
		return refuse("the conflict of a release is not resolved by a run")
	case !Resolvable(r):
		return refuse("the route of the run has no reader for a resolution")
	}
	p, err := c.Project(r.Project)
	if err != nil {
		return r, err
	}
	// A run started by hand goes on as the person's, whatever the autopilot does.
	if r.Mode.Autopilot() && (p.Autopilot == Off || p.Suspended != "") {
		return refuse("the autopilot of the project is off or suspended")
	}
	if to, _ := reach.Effective(r.Reach, p.Reach); to != reach.Merge {
		return refuse("the level of the project is not Merge")
	}
	pull, err := PullOf(c, run)
	if err != nil {
		return r, err
	}
	if !pull.Sent || pull.Ended || pull.Held {
		return refuse("the run does not wait for its pull request to be merged")
	}
	if held, err := e.talkHolds(c, run); err != nil || held {
		return r, cmp.Or(err, fmt.Errorf("%w: a conversation about the run is open, or what it agreed waits", ErrRefused))
	}
	runs, err := c.Runs(RunFilter{Project: r.Project, Task: r.Task})
	if err != nil {
		return r, err
	}
	if last, err := LastCounted(c, runs); err != nil || last.ID != run {
		return r, cmp.Or(err, fmt.Errorf("%w: the task has a later run", ErrRefused))
	}
	if given, err := c.returned(runs); err != nil || given {
		return r, cmp.Or(err, fmt.Errorf("%w: the task was given back to the autopilot", ErrRefused))
	}
	// Last, so that it is said only of a run that would be taken up but for it.
	if n, err := resolutions(c, r); err != nil || n >= MaxResolutions {
		return r, cmp.Or(err, ErrResolvedOften)
	}
	return r, nil
}

// branchMayHold reports whether the records allow that the branch of r's pull request holds commit:
// the last commit made for it, or the one before, where an update was recorded and never pushed.
func (c *change) branchMayHold(r Run, commit string) (bool, error) {
	commits, err := c.shipped(r)
	if err != nil {
		return false, err
	}
	p, err := PullOf(c, r.ID)
	if err != nil {
		return false, err
	}
	for _, u := range p.Updates {
		commits = append(commits, u.Commit)
	}
	return slices.Contains(commits[max(len(commits)-2, 0):], commit), nil
}

// shipped are the commits that the ship of a run sent.
func (c *change) shipped(r Run) (sent []string, err error) {
	made, err := c.Nodes(r.ID)
	if err != nil {
		return nil, err
	}
	for _, n := range made {
		if n.Output == "" {
			continue
		}
		a, err := c.Artifact(n.Output)
		if err != nil {
			return nil, err
		}
		if a.Kind != artifacts.PullRequest {
			continue
		}
		content, err := c.content.Get(c.ctx, a.Digest)
		if err != nil {
			return nil, err
		}
		pull, err := artifacts.ParsePullRequest(content)
		if err != nil {
			return nil, err
		}
		sent = append(sent, pull.Commit)
	}
	return sent, nil
}

// JoinedCommits are the commits that only joined the branch of a run's pull request with its base:
// every update, and every resolution of a conflict, of the run and of those it had the request from.
// None of them answers a review.
func (e *Engine) JoinedCommits(ctx context.Context, run string) (out []string, err error) {
	err = e.Store.Read(ctx, func(tx Tx) error {
		out = nil
		c := &change{Tx: tx, ctx: ctx, content: e.Content}
		r, err := c.Run(run)
		if err != nil {
			return err
		}
		before, err := resolved(c, r)
		if err != nil {
			return err
		}
		for i, one := range append([]Run{r}, before...) {
			// The oldest sent the work itself.
			if i < len(before) {
				sent, err := c.shipped(one)
				if err != nil {
					return err
				}
				out = append(out, sent...)
			}
			p, err := PullOf(c, one.ID)
			if err != nil {
				return err
			}
			for _, u := range p.Updates {
				out = append(out, u.Commit)
			}
		}
		return nil
	})
	return out, err
}

// Resolve begins the run that resolves the conflict of seen, in the tree at path that holds the merge.
// Everything MayResolve asked is asked again in the one transaction that writes it: the decision, the
// end of the wait, the new run, the conflict and its first node.
func (e *Engine) Resolve(ctx context.Context, seen Run, conflict artifacts.ConflictContent, path string, begun Begun) (Run, error) {
	var next Run
	content, err := artifacts.EncodeConflict(conflict)
	if err != nil {
		return next, err
	}
	digest, err := e.Content.Put(ctx, content)
	if err != nil {
		return next, err
	}
	err = e.write(ctx, journal.Reel, func(c *change) error {
		r, err := e.mayResolve(c, seen.ID)
		if err != nil {
			return err
		}
		p, err := c.Project(r.Project)
		if err != nil {
			return err
		}
		if begun.Level != "" && p.Reach != begun.Level {
			return fmt.Errorf("%w: the level of the project changed while the tree was made", ErrRefused)
		}
		if holds, err := c.branchMayHold(r, conflict.Commit); err != nil || !holds {
			return cmp.Or(err, fmt.Errorf("%w: the branch was brought up to date since", ErrRefused))
		}
		steps, err := c.history(&r)
		if err != nil {
			return err
		}
		at := steps.wrote(r.ID)
		if at < 0 {
			return fmt.Errorf("%w: the run has written no change to resolve", ErrRefused)
		}
		wrote := steps[at].Node
		stage, _ := r.Route.Stage(wrote.Stage)
		inputs, err := c.writerInputs(r, wrote)
		if err != nil {
			return err
		}
		files := make([]string, len(conflict.Files))
		for i, f := range conflict.Files {
			files[i] = f.Path
		}
		// Ahead of the node: the guard of a gated route follows the approval through this decision.
		if err := c.decide(Decision{Scope: runScope(&r), Kind: conflictDecision, Question: "Resolve the conflict with the base branch?",
			Options: []string{"resolve", "wait"}, Choice: "resolve", Reason: conflict.Commit + " " + conflict.Main}); err != nil {
			return err
		}
		if err := c.event(runScope(&r), PullLeft, LeftConflict(files)); err != nil {
			return err
		}
		next = r
		next.ID, next.Status, next.Reason, next.Previous = newID(), r.onward(), "", r.ID
		next.BaseCommit, next.Tree, next.OwnTree, next.CreatedAt = conflict.Main, path, true, c.now
		if err := c.InsertRun(next); err != nil {
			return err
		}
		if err := c.event(runScope(&next), "run.started", string(next.Mode)); err != nil {
			return err
		}
		if begun.Programs != "" {
			if err := c.event(runScope(&next), otherPrograms, begun.Programs); err != nil {
				return err
			}
		}
		id, err := c.publish(runScope(&next), artifacts.Conflict, artifacts.Producer{Actor: journal.Reel}, nil, digest, len(content))
		if err != nil {
			return err
		}
		return c.newNode(&next, stage, append(inputs, id), wrote.ID)
	})
	if err != nil {
		return Run{}, err
	}
	return next, nil
}

// writerInputs are what the writer of r was given that holds of another change too: not what was read
// or found of the old one, nor what a person accepted of it.
func (c *change) writerInputs(r Run, wrote Node) (out []string, err error) {
	stands, gone, err := pressesOf(c, r)
	if err != nil {
		return nil, err
	}
	presses := slices.Concat(stands, gone)
	for _, id := range wrote.Inputs {
		a, err := c.Artifact(id)
		if err != nil {
			return nil, err
		}
		switch a.Kind {
		case artifacts.Change, artifacts.Verification, artifacts.Findings, artifacts.Refusal, artifacts.Review, artifacts.Conflict:
			continue
		}
		if !slices.ContainsFunc(presses, func(p Pressed) bool { return p.Artifact == id }) {
			out = append(out, id)
		}
	}
	return out, nil
}

// conflictOf is the conflict that a resolving run was begun with, "" for any other run.
func (c *change) conflictOf(r Run) (string, error) {
	made, err := c.Nodes(r.ID)
	if err != nil || len(made) == 0 {
		return "", err
	}
	given, err := c.inputsOf(made[0], artifacts.Conflict)
	if err != nil || len(given) == 0 {
		return "", err
	}
	return given[0].ID, nil
}

// handOver makes the pull request that a resolving run has just sent its own: every run before it
// that had it waits for nothing outside any more and is watched no longer. A run that is being cancelled
// takes over nothing.
func (c *change) handOver(r *Run) error {
	_, cancelled, err := c.cancelRequest(r.ID)
	if err != nil || cancelled {
		return err
	}
	before, err := resolved(c, *r)
	if err != nil {
		return err
	}
	for _, old := range before {
		p, err := PullOf(c, old.ID)
		if err != nil {
			return err
		}
		if p.Unwatched {
			continue
		}
		waits, err := WaitsOf(c, old)
		if err != nil {
			return err
		}
		if at := slices.IndexFunc(waits, external.Wait.Open); at >= 0 {
			// Cut at the open one, so that no next stage begins.
			if err := c.endWait(&old, waits[:at+1], at, c.now); err != nil {
				return err
			}
		}
		if err := c.event(runScope(&old), PullUnwatched, HandedOver); err != nil {
			return err
		}
	}
	return nil
}

// dropResolution asks for the cancel of the run that takes up a conflict of r, whose pull request has
// ended without it.
func (c *change) dropResolution(r Run, why string) error {
	next, found, err := resolving(c, r)
	if err != nil || !found || next.Status.Finished() {
		return err
	}
	return c.askCancel(&next, why)
}
