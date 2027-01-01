package lead

import (
	"context"
	"errors"
	"fmt"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/workspace"
)

// errMeanwhile says that the run or its level changed while a conflict was taken up or its branch brought up to date.
var errMeanwhile = errors.New("the run changed meanwhile")

// resolve has the conflict of a run's pull request taken up by another run of its task, which stands on
// the tip of the base branch in a tree of Reel's own that holds the merge. What no repeat mends ends the
// wait, anything else is for the next look, and with last there is none.
func (l *Leader) resolve(ctx context.Context, d due, pull artifacts.PullRequestContent, into string, last bool) look {
	files, err := l.beginResolving(ctx, d, pull, into, last)
	switch {
	case err == nil || ctx.Err() != nil:
	case errors.Is(err, nodes.ErrResolvedOften):
		l.ended(ctx, d.run.ID, false, nodes.LeftResolvedOften(files))
	// What changed meanwhile, such as a person's hold, ends the wait in its own words at the next look.
	case errors.Is(err, errMeanwhile):
		l.log().Info("the conflict is not taken up", "run", d.run.ID, "error", err)
		return conflicted
	case last, errors.Is(err, forge.ErrRefused), lasting(err):
		l.ended(ctx, d.run.ID, false, nodes.ConflictIn(files)+": "+cause(err))
	default:
		l.log().Warn("the conflict is not taken up yet", "run", d.run.ID, "error", err)
		return conflicted
	}
	return ""
}

// beginResolving begins that run, and leaves no tree where it does not. files are those in conflict, where they
// were learned. A forge.ErrRefused is a person's matter, whoever says it.
func (l *Leader) beginResolving(ctx context.Context, d due, pull artifacts.PullRequestContent, into string, last bool) (files []string, err error) {
	// What a run in a tree of Reel's own asks before anything of it is made.
	p, may := l.mayStartAside(ctx, d.run.Project)
	var run nodes.Run
	if may == nil {
		run, may = l.Engine.MayResolve(ctx, d.run.ID)
	}
	// Where no run begins and no further look comes, the conflict is still read for the names of its files.
	if may != nil && !last && !errors.Is(may, nodes.ErrResolvedOften) {
		return nil, may
	}
	joined, err := l.Outbox.Conflict(ctx, d.root, d.account, pull, into)
	c := joined.Conflict
	for _, f := range c.Files {
		files = append(files, f.Path)
	}
	if may != nil {
		return files, may
	}
	if err != nil {
		return nil, err
	}
	forGood := func(err error) error { return fmt.Errorf("%w: %w", forge.ErrRefused, err) }
	team, err := l.mayRun(ctx, p, run, c.Main)
	var fault interface{ Fault() executors.Failure }
	// A forge that did not answer is among its refusals.
	if errors.Is(err, nodes.ErrRefused) && !(errors.As(err, &fault) && passes(fault.Fault().Kind)) {
		err = forGood(err)
	}
	if err != nil {
		return files, err
	}
	contained, programs, err := l.surroundings(ctx, p, c.Main, team)
	if err != nil {
		return files, err
	}
	tree, without, err := l.fixTree(ctx, p, team, c.Main, contained, func(tree workspace.Tree) error {
		// A merge that left main's files as they are has nothing to put.
		if joined.Patch == "" {
			return nil
		}
		_, err := l.Trees.Put(ctx, tree, c.Main, []byte(joined.Patch))
		if errors.Is(err, workspace.ErrMoved) {
			err = forGood(err)
		}
		return err
	})
	if err != nil {
		return files, err
	}
	var next nodes.Run
	// A daemon that stops writes nothing. What was begun is finished.
	if err = ctx.Err(); err == nil {
		next, err = l.Engine.Resolve(context.WithoutCancel(ctx), run, c, tree.Path, nodes.Begun{Level: p.Reach, Programs: programs})
	}
	if err != nil {
		l.removeTree(context.WithoutCancel(ctx), tree)
		if errors.Is(err, nodes.ErrRefused) {
			err = fmt.Errorf("%w: %w", errMeanwhile, err)
		}
		return files, err
	}
	if len(without) > 0 {
		if err := l.Engine.LeftOut(context.WithoutCancel(ctx), next.ID, without); err != nil {
			l.log().Error("what a tree was not given is not in the journal", "run", next.ID, "error", err)
		}
	}
	return files, nil
}
