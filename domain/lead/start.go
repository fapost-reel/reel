package lead

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/settings"
	"github.com/fapost-reel/reel/domain/workspace"
)

// StartManual starts a run of a task in the project's main checkout, once everything that can be
// known to stop it has been asked: nothing is spent on a run that could not send its work. The
// run is then led as any other. A refusal is nodes.ErrRefused or workspace.ErrBusy and says what
// to do.
func (l *Leader) StartManual(ctx context.Context, project, task string) (nodes.Run, error) {
	var begun nodes.Begun
	at := l.startChecks(ctx, project)
	head, err := l.startable(ctx, at, task, &begun)
	if err != nil {
		return nodes.Run{}, orCopy(at, err, func(root string) error { return l.Engine.Tasks.MayStartAside(root, task) })
	}
	return l.Engine.StartManual(ctx, project, task, head, begun)
}

// TaskStart is what the presses that start a task would meet now.
type TaskStart struct {
	// Task is "" for one that is not made yet.
	Task string
	// Err is what a start in the checkout would be refused with, nil where nothing is known to hold it: a
	// nodes.CheckoutBusy where that is the checkout's.
	Err error
	// Now is what "Run now" would be refused with, as far as the records and Jig's files tell.
	Now error
	// Run is the run that holds it, "" where none does.
	Run string
}

// TaskStarts asks what StartManual and "Run now" would refuse for each task, "" for a new one, and starts and
// writes nothing of a task. What is of the checkout is asked once for all of them. It fails as a whole where the asking
// does: that is no reason of a task. A press asks anew.
func (l *Leader) TaskStarts(ctx context.Context, project string, tasks []string) ([]TaskStart, error) {
	at := l.startChecks(ctx, project)
	p, err := at.open()
	if err != nil {
		return nil, err
	}
	now, unread := l.Engine.MayStartNow(ctx, project, p.project.Goes(), tasks...)
	out := make([]TaskStart, 0, len(tasks))
	for i, task := range tasks {
		s := TaskStart{Task: task, Now: cmp.Or(at.mayBegin(), unread)}
		if s.Now == nil {
			s.Now = now[i]
		}
		mayStart := func(root string) error { return l.Engine.Tasks.MayStartAside(root, task) }
		var begun nodes.Begun
		if task == "" {
			// Jig has no file of it yet that could hold it.
			mayStart = func(string) error { return nil }
			_, s.Err = l.startableNew(ctx, at, nodes.NewTask{}, &begun)
		} else {
			_, s.Err = l.startable(ctx, at, task, &begun)
		}
		if s.Now == nil {
			s.Now = mayStart(p.project.Path)
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		s.Err = orCopy(at, s.Err, mayStart)
		var held heldByRun
		var busy *nodes.CheckoutBusy
		if errors.As(s.Err, &held) {
			s.Run = held.run
		} else if errors.As(s.Err, &busy) {
			s.Run = busy.Run
		}
		out = append(out, s)
	}
	return out, nil
}

// startable asks all that would stop a manual run of a task that is filed, and gives the commit it
// would start from.
func (l *Leader) startable(ctx context.Context, at *startCheck, task string, begun *nodes.Begun) (string, error) {
	mayStart := func(root string) error { return l.Engine.Tasks.MayStart(root, task) }
	head, err := l.ready(ctx, at, task, begun, mayStart, func(root string) process.Class {
		// Files that cannot be read give no class; the route says why.
		files, err := l.Engine.Tasks.Read(root, task)
		if err != nil {
			return ""
		}
		return files.Class
	})
	if err != nil {
		return "", err
	}
	// What the start itself asks of the task's files and route, asked here so that it can be said
	// before the press.
	p, err := at.open()
	if err != nil {
		return "", err
	}
	files, err := l.Engine.Tasks.Read(p.project.Path, task)
	if err != nil {
		return "", err
	}
	if err := artifacts.Check(artifacts.Brief, files.Brief); err != nil {
		return "", err
	}
	proc, err := at.process()
	if errors.Is(err, process.ErrInvalid) {
		return "", fmt.Errorf("%w: %w", nodes.ErrRefused, err)
	}
	if err != nil {
		return "", err
	}
	_, err = nodes.TaskRoute(proc, files, p.project.Depth, task)
	return head, err
}

// StartNew creates a task and starts a manual run of it. The task's folder cannot be taken back, so
// whatever can refuse the start is asked before it is made; a refusal leaves nothing behind. What stands in
// the checkout is nodes.CheckoutBusy. What fails once the task is made is nodes.ErrTaskSaved. The task is not queued: Jig would advise it to its own sessions,
// which do not see the run.
func (l *Leader) StartNew(ctx context.Context, project string, task nodes.NewTask) (nodes.Run, error) {
	var none nodes.Run
	if err := l.Engine.CheckTask(ctx, project, task); err != nil {
		return none, err
	}
	var begun nodes.Begun
	at := l.startChecks(ctx, project)
	head, err := l.startableNew(ctx, at, task, &begun)
	if err != nil {
		return none, orCopy(at, err, func(root string) error { return l.Engine.Tasks.MayFix(root, task) })
	}
	if err := l.Engine.CreateTask(ctx, project, task); err != nil {
		return none, err
	}
	run, err := l.Engine.StartManual(ctx, project, task.ID, head, begun)
	if err != nil {
		return none, fmt.Errorf("%w: %w", nodes.ErrTaskSaved, err)
	}
	return run, nil
}

// startableNew asks all that would stop a manual run of a task that is about to be made, whose id may be ""
// while nobody has chosen one, and gives the commit it would start from.
func (l *Leader) startableNew(ctx context.Context, at *startCheck, task nodes.NewTask, begun *nodes.Begun) (string, error) {
	mayStart := func(root string) error { return l.Engine.Tasks.MayStartNew(root, task) }
	head, err := l.ready(ctx, at, task.ID, begun, mayStart, func(string) process.Class { return task.Class })
	if err != nil {
		return "", err
	}
	proc, err := at.process()
	if errors.Is(err, process.ErrInvalid) {
		return "", fmt.Errorf("%w: %w", nodes.ErrRefused, err)
	}
	if err != nil {
		return "", err
	}
	route, ok := proc.Route(task.Class, task.Depth)
	if !ok {
		return "", fmt.Errorf("%w: there is no route for the class %s at the checkout's commit: add the task to the queue, where it waits for one, or choose another class", nodes.ErrRefused, task.Class)
	}
	if err := route.Startable(); err != nil {
		return "", fmt.Errorf("%w: %w", nodes.ErrRefused, err)
	}
	return head, nil
}

// Stands refuses to take a manual run further while its checkout stands on another commit.
func (l *Leader) Stands(ctx context.Context, run string) error {
	var r nodes.Run
	var p nodes.Project
	if err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		if r, err = tx.Run(run); err != nil {
			return err
		}
		p, err = tx.Project(r.Project)
		return err
	}); err != nil || !r.InCheckout() {
		return err
	}
	head, err := l.Head(ctx, p.Path)
	if err != nil {
		return fmt.Errorf("%w: the commit of the project folder cannot be read (%w)", nodes.ErrRefused, err)
	}
	if head != r.BaseCommit {
		short := func(hash string) string { return hash[:min(len(hash), 7)] }
		return fmt.Errorf("%w: the project folder stands on %s, and this run began from %s: check out %s, then try again, or cancel the run",
			nodes.ErrRefused, short(head), short(r.BaseCommit), short(r.BaseCommit))
	}
	return nil
}

// startCheck is what stands against a manual start whatever the task is. Each is asked when a start
// first comes to it, and once: a press has its own, one look has one for all its tasks.
type startCheck struct {
	mayBegin func() error
	open     func() (opened, error)
	head     func() (string, error)
	clean    func() error
	team     func() (settings.Team, error)
	programs func() (string, error)
	// process is the one at the checkout's commit.
	process func() (process.Process, error)
	// sendable is asked for a task whose route sends its work, at the project's level.
	sendable func() error
}

// opened is the project with its runs that stand against a start.
type opened struct {
	project    nodes.Project
	unfinished []nodes.Run
	// left is the task whose run left changes in the checkout, see leftThere.
	left string
}

func (l *Leader) startChecks(ctx context.Context, project string) *startCheck {
	at := &startCheck{}
	// Asked before anything is made or fetched, and again where the run is written.
	at.mayBegin = sync.OnceValue(func() error { return l.Engine.MayBegin(ctx, nodes.WorkRun, project) })
	at.open = sync.OnceValues(func() (out opened, err error) {
		err = l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
			if out.project, err = tx.Project(project); err != nil {
				return err
			}
			out.unfinished, err = tx.Runs(nodes.RunFilter{Project: project})
			if err != nil {
				return err
			}
			out.left, err = leftThere(tx, out.unfinished)
			out.unfinished = slices.DeleteFunc(out.unfinished, func(r nodes.Run) bool { return r.Status.Finished() })
			return err
		})
		return out, err
	})
	// Those below come after open, which a start has asked by then.
	at.head = sync.OnceValues(func() (string, error) {
		p, err := at.open()
		if err != nil {
			return "", err
		}
		head, err := l.Head(ctx, p.project.Path)
		if err != nil {
			return "", fmt.Errorf("%w: %s has no commit to start from (%w): commit, then run again", nodes.ErrRefused, p.project.Path, err)
		}
		return head, nil
	})
	at.clean = sync.OnceValue(func() error {
		p, err := at.open()
		if err != nil {
			return err
		}
		head, err := at.head()
		if err != nil {
			return err
		}
		// The id names nothing here: the run has none yet and Main makes no tree.
		_, err = l.Trees.Main(ctx, "manual", p.project.Path, head)
		var changed *workspace.Changed
		if errors.As(err, &changed) {
			busy := &nodes.CheckoutBusy{Kind: nodes.BusyChanges, Files: changed.Files, Hint: changed.Hint, Err: err}
			// Who wrote a file nobody can tell, but that the last run there left some is known.
			if p.left != "" {
				busy.Kind, busy.Task = nodes.BusyLeft, p.left
			}
			return busy
		}
		if errors.Is(err, workspace.ErrBusy) {
			return fmt.Errorf("the checkout %s is not clean: %w: commit or stash the changes, then run again", p.project.Path, err)
		} else if err != nil {
			return fmt.Errorf("the checkout %s cannot be used: %w", p.project.Path, err)
		}
		return nil
	})
	at.team = sync.OnceValues(func() (settings.Team, error) {
		head, err := at.head()
		if err != nil {
			return settings.Team{}, err
		}
		team, err := l.Engine.Team(ctx, project, head)
		if errors.Is(err, settings.ErrInvalid) {
			return team, fmt.Errorf("%w: %w", nodes.ErrRefused, err)
		}
		return team, err
	})
	at.programs = sync.OnceValues(func() (string, error) {
		p, err := at.open()
		if err != nil {
			return "", err
		}
		team, err := at.team()
		if err != nil {
			return "", err
		}
		head, err := at.head()
		if err != nil {
			return "", err
		}
		_, programs, err := l.surroundings(ctx, p.project, head, team)
		return programs, err
	})
	at.process = sync.OnceValues(func() (process.Process, error) {
		p, err := at.open()
		if err != nil {
			return process.Process{}, err
		}
		head, err := at.head()
		if err != nil {
			return process.Process{}, err
		}
		return l.Engine.Source.Process(ctx, p.project.Path, head)
	})
	at.sendable = sync.OnceValue(func() error {
		o, err := at.open()
		if err != nil {
			return err
		}
		p := o.project
		team, err := at.team()
		if err != nil {
			return err
		}
		head, err := at.head()
		if err != nil {
			return err
		}
		// The run would begin under the project's level, so that is what has to be possible.
		to, _ := reach.Effective(p.Reach, p.Reach)
		if err := l.Outbox.Ready(ctx, p.Path, p.Account, head, to); errors.Is(err, forge.ErrUnpushed) {
			return &nodes.CheckoutBusy{Kind: nodes.BusyAhead, Err: err}
		} else if err != nil {
			return fmt.Errorf("%w: the work could not be sent: %w", nodes.ErrRefused, err)
		}
		if err := l.baseAllows(ctx, p, team, p.Reach); err != nil {
			return fmt.Errorf("%w: %w", nodes.ErrRefused, err)
		}
		return nil
	})
	return at
}

// heldByRun is a refusal because of an unfinished run of the task itself.
type heldByRun struct {
	error
	run string
}

func (h heldByRun) Unwrap() error { return h.error }

// ready asks what would stop a manual run of the task in the project's checkout, and gives the
// commit it would start from. may says what Jig's files hold against the start, and is asked before
// git and the forge. class is the task's, read once the checkout has passed. begun gets what the run is
// to say of its start.
func (l *Leader) ready(ctx context.Context, at *startCheck, task string, begun *nodes.Begun, may func(root string) error, class func(root string) process.Class) (string, error) {
	if err := at.mayBegin(); err != nil {
		return "", err
	}
	o, err := at.open()
	if err != nil {
		return "", err
	}
	p := o.project
	if p.Tampered != "" {
		return "", fmt.Errorf("%w: %w", nodes.ErrRefused, workspace.ErrGitHeld)
	}
	for _, r := range o.unfinished {
		if r.Task == task {
			return "", heldByRun{fmt.Errorf("%w: %s has a run that is not finished: answer it or cancel it first", nodes.ErrRefused, task), r.ID}
		}
	}
	if i := slices.IndexFunc(o.unfinished, nodes.Run.InCheckout); i >= 0 {
		r := o.unfinished[i]
		busy := &nodes.CheckoutBusy{Kind: nodes.BusyRun, Task: r.Task, Run: r.ID}
		if r.Status == nodes.RunWaiting {
			busy.Kind = nodes.BusyHeld
		}
		return "", busy
	}
	if err := may(p.Path); err != nil {
		return "", err
	}
	head, err := at.head()
	if err != nil {
		return "", err
	}
	if err := at.clean(); err != nil {
		return "", err
	}
	team, err := at.team()
	if err != nil {
		return "", err
	}
	if begun.Programs, err = at.programs(); err != nil {
		return "", err
	}
	// Asked here and not only at the start: a new task's folder is made in between, and stays.
	if task == "" {
		// A task that is not made has no name for a branch yet.
	} else if err := l.Engine.CheckBranch(ctx, p.ID, task, team); errors.Is(err, settings.ErrInvalid) {
		return "", fmt.Errorf("%w: %w", nodes.ErrRefused, err)
	} else if err != nil {
		return "", err
	}
	// A run that sends nothing is held only by what stops every run.
	ships, level := at.ships(class(p.Path)), reach.Commit
	if ships {
		level = p.Reach
	}
	if err := team.Permits(level, "", ""); err != nil {
		return "", fmt.Errorf("%w: %w", nodes.ErrRefused, err)
	}
	if ships {
		if err := at.sendable(); err != nil {
			return "", err
		}
	}
	return head, nil
}

// ships reports whether the route of the class sends its work, and without a class whether any
// route does. A project's own route may not, and then nothing is asked of the forge. When the route
// cannot be told, the start says why.
func (at *startCheck) ships(class process.Class) bool {
	proc, err := at.process()
	if err != nil {
		return false
	}
	// No depth takes the sending out of a route.
	return proc.Ships(class)
}
