package lead

import (
	"context"
	"errors"
	"fmt"

	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/settings"
	"github.com/fapost-reel/reel/domain/workspace"
)

// Parting says how two commits of a checkout have parted.
type Parting interface {
	Apart(ctx context.Context, root, commit, tip string) (forge.Apart, error)
}

// ContinueOnFresh continues a run that waits at a red check on the newest commit of the default
// branch: a person's press alone. The run's change is put into a tree of Reel's own made from that
// commit, and a new run takes the old one's place. What a start asks of the commit is asked, and the
// tree is made, before the run is touched: a failure leaves it waiting as it was, and no tree. hold,
// which may be nil, is taken around the replacing alone.
func (l *Leader) ContinueOnFresh(ctx context.Context, run string, hold func() (release func())) (nodes.Run, error) {
	var none nodes.Run
	// The sweep of a start removes a tree that has no run, and this one has none until its run is written.
	if !l.swept.Load() {
		return none, errStarting
	}
	stuck, err := l.Engine.MayContinue(ctx, run)
	if err != nil {
		return none, err
	}
	old := stuck.Run
	p, err := l.project(ctx, old.Project)
	if err != nil {
		return none, err
	}
	if err := l.Engine.MayBegin(ctx, nodes.WorkRun, p.ID); err != nil {
		return none, err
	}
	if p.Tampered != "" {
		return none, fmt.Errorf("%w: %w", nodes.ErrRefused, workspace.ErrGitHeld)
	}
	if err := l.Engine.Drivable(ctx, p.Path); err != nil {
		return none, err
	}
	base, err := l.fixBase(ctx, p)
	if err != nil {
		return none, err
	}
	if err := l.mayCarry(ctx, p, old.BaseCommit, base); err != nil {
		return none, err
	}
	team, err := l.mayRun(ctx, p, old, base)
	if err != nil {
		return none, err
	}
	contained, programs, err := l.surroundings(ctx, p, base, team)
	if err != nil {
		return none, err
	}
	var hash string
	tree, without, err := l.fixTree(ctx, p, team, base, contained, func(tree workspace.Tree) (err error) {
		if hash, err = l.Trees.Put(ctx, tree, old.BaseCommit, []byte(stuck.Change.Patch)); errors.Is(err, workspace.ErrMoved) {
			err = fmt.Errorf("%w: %w", nodes.ErrRefused, err)
		}
		return err
	})
	if err != nil {
		return none, err
	}
	next, err := l.replace(ctx, stuck, base, tree.Path, hash, nodes.Begun{Level: p.Reach, Programs: programs}, hold)
	if err != nil {
		l.removeTree(context.WithoutCancel(ctx), tree)
		return none, err
	}
	ctx = context.WithoutCancel(ctx)
	if len(without) > 0 {
		if err := l.Engine.LeftOut(ctx, next.ID, without); err != nil {
			l.log().Error("what a tree was not given is not in the journal", "run", next.ID, "error", err)
		}
	}
	// The files the old run wrote into the checkout go back, and its tree goes, with nothing left
	// reading it.
	l.endLooks(ctx, old.ID)
	l.tidy(ctx, old.ID)
	return next, nil
}

// replace writes the new run in place of the old one, with hold taken.
func (l *Leader) replace(ctx context.Context, stuck nodes.Stuck, base, tree, hash string, begun nodes.Begun, hold func() func()) (nodes.Run, error) {
	if hold != nil {
		defer hold()()
	}
	// What was begun is finished, also when whoever asked has gone.
	return l.Engine.ContinueOnFresh(context.WithoutCancel(ctx), stuck, base, tree, hash, begun)
}

// mayCarry refuses a commit that holds nothing the run's base lacks, where there is nothing to gain,
// and one that lacks commits of that base, which the change may stand on.
func (l *Leader) mayCarry(ctx context.Context, p nodes.Project, was, base string) error {
	apart, err := l.Parting.Apart(ctx, p.Path, was, base)
	switch {
	case err != nil:
		return fmt.Errorf("%w: the run's base cannot be compared with the default branch: %w", nodes.ErrRefused, err)
	case apart.Only > 0:
		return fmt.Errorf("%w: the run began from commits the default branch lacks, and its change may need them: merge them into it, or cancel the run", nodes.ErrRefused)
	case apart.New == 0:
		return fmt.Errorf("%w: the default branch has nothing new since this run began", nodes.ErrRefused)
	}
	return nil
}

// mayRun asks of the newer commit what a start asks of its base: the team's settings, and, where the
// run's route sends, whether the work could be sent.
func (l *Leader) mayRun(ctx context.Context, p nodes.Project, run nodes.Run, base string) (settings.Team, error) {
	team, err := l.Engine.Team(ctx, p.ID, base)
	if errors.Is(err, settings.ErrInvalid) {
		return team, fmt.Errorf("%w: %w", nodes.ErrRefused, err)
	} else if err != nil {
		return team, err
	}
	// What stops every run, whatever its level.
	if err := team.Permits(reach.Commit, "", ""); err != nil {
		return team, fmt.Errorf("%w: %w", nodes.ErrRefused, err)
	}
	if _, at := run.Route.Stage(process.Ship); at < 0 {
		return team, nil
	}
	level, _ := reach.Effective(run.Reach, p.Reach)
	if err := team.Permits(level, "", ""); err != nil {
		return team, fmt.Errorf("%w: %w", nodes.ErrRefused, err)
	}
	if err := l.Outbox.Ready(ctx, p.Path, p.Account, base, level); err != nil {
		return team, fmt.Errorf("%w: the work could not be sent: %w", nodes.ErrRefused, err)
	}
	if err := l.baseAllows(ctx, p, team, level); err != nil {
		return team, fmt.Errorf("%w: %w", nodes.ErrRefused, err)
	}
	return team, nil
}
