package lead

import (
	"context"
	"errors"
	"fmt"
	"uuid"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/settings"
	"github.com/fapost-reel/reel/domain/workspace"
)

// StartFix files a small fix as a task of class T0, never queued, and starts it at once: a manual
// run in a tree of Reel's own, made as the autopilot's is, from the default branch and not from what
// the person has checked out. So it asks neither for a clean checkout nor for one no run works in,
// takes no slot, and a refusal is a word to whoever asked: nothing is suspended. existing starts a
// task that an earlier call made and did not start.
//
// Everything that can be known to stop it is asked, and the tree is made, before the task's folder:
// the folder cannot be taken back. hold, which may be nil, is taken around making the folder and the
// run alone. A failure leaves no tree; what fails once the folder is there is nodes.ErrTaskSaved.
func (l *Leader) StartFix(ctx context.Context, project string, task nodes.NewTask, existing bool, hold func() (release func())) (nodes.Run, error) {
	var none nodes.Run
	if err := l.Engine.MayBegin(nodes.WorkRun); err != nil {
		return none, err
	}
	// The sweep of a start removes a tree that has no run, and this one has none until its run is written.
	if !l.swept.Load() {
		return none, errStarting
	}
	p, err := l.project(ctx, project)
	if err != nil {
		return none, err
	}
	if p.Tampered != "" {
		return none, fmt.Errorf("%w: %w", nodes.ErrRefused, workspace.ErrGitHeld)
	}
	if err := l.Engine.Drivable(ctx, p.Path); err != nil {
		return none, err
	}
	if existing {
		if task, err = l.leftFix(ctx, p, task.ID); err != nil {
			return none, err
		}
	} else {
		task.Class = process.T0
		if err := l.Engine.CheckTask(ctx, project, task); err != nil {
			return none, err
		}
	}
	if err := l.Engine.Tasks.MayFix(p.Path, task); err != nil {
		return none, err
	}
	base, err := l.fixBase(ctx, p)
	if err != nil {
		return none, err
	}
	team, err := l.Engine.Team(ctx, project, base)
	if errors.Is(err, settings.ErrInvalid) {
		return none, fmt.Errorf("%w: %w", nodes.ErrRefused, err)
	} else if err != nil {
		return none, err
	}
	// What stops every run, whatever its level.
	if err := team.Permits(reach.Commit, "", ""); err != nil {
		return none, fmt.Errorf("%w: %w", nodes.ErrRefused, err)
	}
	proc, err := l.Engine.Process(ctx, project, base)
	if errors.Is(err, process.ErrInvalid) {
		return none, fmt.Errorf("%w: %w", nodes.ErrRefused, err)
	} else if err != nil {
		return none, err
	}
	route, ok := proc.Route(process.T0, process.DepthFor(task.Depth, p.Depth, process.T0))
	if !ok {
		return none, fmt.Errorf("%w: there is no route for the class T0 on the default branch", nodes.ErrRefused)
	}
	if err := route.Startable(); err != nil {
		return none, fmt.Errorf("%w: %w", nodes.ErrRefused, err)
	}
	// The names are chosen now, while nothing is made: the forge may be asked about them.
	chosen, err := l.Engine.PrepareFix(ctx, project, task.ID, base)
	if err != nil {
		return none, err
	}
	if proc.Ships(process.T0) {
		if err := team.Permits(p.Reach, "", ""); err != nil {
			return none, fmt.Errorf("%w: %w", nodes.ErrRefused, err)
		}
		to, _ := reach.Effective(p.Reach, p.Reach)
		if err := l.Outbox.Ready(ctx, p.Path, p.Account, base, to); err != nil {
			return none, fmt.Errorf("%w: the work could not be sent: %w", nodes.ErrRefused, err)
		}
		if err := l.baseAllows(ctx, p, team, p.Reach); err != nil {
			return none, fmt.Errorf("%w: %w", nodes.ErrRefused, err)
		}
	}
	contained, programs, err := l.surroundings(ctx, p, base, team)
	if err != nil {
		return none, err
	}
	tree, without, err := l.fixTree(ctx, p, team, base, contained, nil)
	if err != nil {
		return none, err
	}
	run, err := l.fileFix(ctx, p, task, existing, chosen, tree, nodes.Begun{Level: p.Reach, Programs: programs}, hold)
	if err != nil {
		l.removeTree(ctx, tree)
		return none, err
	}
	if len(without) > 0 {
		if err := l.Engine.LeftOut(context.WithoutCancel(ctx), run.ID, without); err != nil {
			l.log().Error("what a tree was not given is not in the journal", "run", run.ID, "error", err)
		}
	}
	return run, nil
}

// leftFix is a task an earlier fix made and did not start, as it stands now.
func (l *Leader) leftFix(ctx context.Context, p nodes.Project, id string) (nodes.NewTask, error) {
	var task nodes.NewTask
	if err := l.Engine.Unqueued(ctx, p.ID, id); err != nil {
		return task, err
	}
	files, err := l.Engine.Tasks.Read(p.Path, id)
	if err != nil {
		return task, err
	}
	if files.Class != process.T0 {
		return task, fmt.Errorf("%w: %s is %q and not a small fix: start it or queue it as any task", nodes.ErrRefused, id, files.Class)
	}
	return nodes.NewTask{ID: id, Class: files.Class, Depth: files.Depth}, nil
}

// fixBase is the commit a fix starts from: what the forge names as the default branch in this call,
// and at the level commit, where nothing is sent, that branch as last fetched.
func (l *Leader) fixBase(ctx context.Context, p nodes.Project) (string, error) {
	if level, _ := reach.Effective(p.Reach, p.Reach); l.Bases != nil && level != reach.Commit {
		base, err := l.Bases.Fresh(ctx, p.Path, p.Account)
		if err != nil {
			return "", fmt.Errorf("%w: the default branch could not be fetched, so nothing was started: %w: try again", nodes.ErrRefused, err)
		}
		return base, nil
	}
	base, err := l.Base(ctx, p.Path)
	if err != nil {
		return "", fmt.Errorf("%w: there is no commit to start from in %s (%w): commit, then try again", nodes.ErrRefused, p.Path, err)
	}
	return base, nil
}

// fixTree makes the tree of a fix, or of a run continued on a newer commit, filled and, where its
// checks run in a container, placed beside the project. put, when set, writes into it before anything
// else can. without names what it was not given. A failure leaves no tree.
func (l *Leader) fixTree(ctx context.Context, p nodes.Project, team settings.Team, base string, contained bool, put func(workspace.Tree) error) (tree workspace.Tree, without []string, err error) {
	derived, err := l.Engine.Source.Derived(ctx, p.Path, base, team.Profiles)
	if err != nil {
		return tree, nil, fmt.Errorf("what the profiles ask a tree to be given cannot be read: %w", err)
	}
	// The tree is made from the repository that has the base.
	from := p.Path
	if l.Bases != nil {
		if from, err = l.Bases.Holding(ctx, p.Path, base); err != nil {
			return tree, nil, fmt.Errorf("the commit to start from cannot be had: %w", err)
		}
	}
	tree, err = l.Trees.Create(ctx, uuid.NewV7().String(), from, p.Path, base, team.Carry)
	if err != nil {
		return tree, nil, fmt.Errorf("a tree of the run could not be made: %w", err)
	}
	left, err := l.Trees.Fill(ctx, tree, p.Path, beyond(derived, team.Carry))
	if err != nil {
		l.removeTree(ctx, tree)
		return tree, nil, fmt.Errorf("a tree of the run could not be made: %w", err)
	}
	for _, x := range left {
		l.log().Warn("a tree is made without something", "project", p.Path, "what", x.What, "error", x.Err)
		without = append(without, x.What)
	}
	if put != nil {
		if err := put(tree); err != nil {
			l.removeTree(ctx, tree)
			return tree, nil, err
		}
	}
	// Filled first: until then git works there outside a sandbox, and the container must not see it.
	if contained {
		placed, err := l.Trees.Place(ctx, tree, runsBeside(p.Path))
		if err != nil {
			l.removeTree(ctx, tree)
			return tree, nil, fmt.Errorf("a tree of the run could not be put beside the project: %w", err)
		}
		tree = placed
	}
	return tree, without, nil
}

// fileFix makes the task, unless it is there, and the run of it in the tree, with hold taken.
func (l *Leader) fileFix(ctx context.Context, p nodes.Project, task nodes.NewTask, existing bool, chosen nodes.Prepared, tree workspace.Tree, begun nodes.Begun, hold func() func()) (nodes.Run, error) {
	var none nodes.Run
	if hold != nil {
		defer hold()()
	}
	// What was begun is finished, also when whoever asked has gone.
	ctx = context.WithoutCancel(ctx)
	var err error
	if existing {
		// Asked again with the lock held: it may have been started or queued since.
		err = l.Engine.Unqueued(ctx, p.ID, task.ID)
	} else {
		err = l.Engine.CreateFix(ctx, p.ID, task)
	}
	if err != nil {
		return none, err
	}
	run, err := l.Engine.StartFix(ctx, p.ID, task.ID, chosen, tree.Path, begun)
	if err != nil {
		return none, fmt.Errorf("%w: %w", nodes.ErrTaskSaved, err)
	}
	return run, nil
}
