package lead

import (
	"context"
	"errors"
	"slices"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/nodes"
)

// Aside is a start of any task in a tree of Reel's own that was asked for by a press: by hand in a copy or,
// with Now, by the autopilot past its places ("Run now").
type Aside struct {
	// Task is the one to make, or with Existing one that is there, of which the id alone is read.
	Task     nodes.NewTask
	Existing bool
	// Now gives the run to the autopilot, and Seen is how it went when that was shown (nodes.Project.Goes).
	Now  bool
	Seen string
	// Hold, which may be nil, is taken around making the task and the run alone.
	Hold func() (release func())
	// May, which may be nil, is whatever else has to hold for the start. It is asked first, and again with Hold
	// taken. Made, which may be nil, is told that the new task is there, before a run of it starts and also
	// when none does.
	May  func(context.Context) error
	Made func(context.Context)
}

// StartAside starts a run of a task in a tree of Reel's own from the default branch, whatever stands in the
// checkout. All that can be known to stop it is asked before anything is made, and again once the tree is. A
// refusal suspends nothing and leaves no tree. Of a task it made, a failure after that is nodes.ErrTaskSaved.
func (l *Leader) StartAside(ctx context.Context, project string, a Aside) (nodes.Run, error) {
	p, err := l.mayStartAside(ctx, project)
	if err != nil {
		return nodes.Run{}, err
	}
	task := a.Task
	if err := l.mayAside(ctx, p, a); err != nil {
		return nodes.Run{}, err
	}
	if a.Existing {
		task, err = l.standing(p, task.ID)
	} else {
		err = l.Engine.CheckTask(ctx, project, task)
	}
	if err != nil {
		return nodes.Run{}, err
	}
	prepare := func(ctx context.Context, project, _, base string) (nodes.Prepared, error) {
		return l.Engine.PrepareAside(ctx, project, base, task, a.Now)
	}
	return l.startAside(ctx, p, task, prepare, asideFile{hold: a.Hold, there: a.Existing, seen: a.Seen, file: func(ctx context.Context) error {
		if err := l.mayAside(ctx, p, a); err != nil || a.Existing {
			return err
		}
		err := l.Engine.CreateTask(ctx, p.ID, task)
		if a.Made != nil && (err == nil || errors.Is(err, nodes.ErrTaskSaved)) {
			a.Made(ctx)
		}
		return err
	}})
}

// mayAside is what the records and Jig's files hold against the start now.
func (l *Leader) mayAside(ctx context.Context, p nodes.Project, a Aside) error {
	if a.May != nil {
		if err := a.May(ctx); err != nil {
			return err
		}
	}
	err := l.Engine.Tasks.MayFix(p.Path, a.Task)
	if a.Existing {
		err = l.Engine.Tasks.MayStartAside(p.Path, a.Task.ID)
	}
	if err != nil {
		return err
	}
	if !a.Now {
		return l.Engine.MayCopy(ctx, p.ID, a.Task.ID)
	}
	held, err := l.Engine.MayStartNow(ctx, p.ID, a.Seen, a.Task.ID)
	if err != nil {
		return err
	}
	return held[0]
}

// standing is a task that is there, as a start of it needs it.
func (l *Leader) standing(p nodes.Project, id string) (task nodes.NewTask, err error) {
	files, err := l.Engine.Tasks.Read(p.Path, id)
	if err != nil {
		return task, err
	}
	return nodes.NewTask{ID: id, Class: files.Class, Depth: files.Depth}, artifacts.Check(artifacts.Brief, files.Brief)
}

// asideFile is how the task and the run of a start in a tree of Reel's own are made once the tree is.
type asideFile struct {
	hold func() (release func())
	// file makes the task, or asks again about one that is there.
	file func(context.Context) error
	// there says that the task was there before the press, so that a failure saves none.
	there bool
	seen  string
}

// orCopy is err, the refusal of a start in the checkout, and where that is for what stands there, whether a
// copy would start instead: mayStart is what Jig's files hold against one.
func orCopy(at *startCheck, err error, mayStart func(root string) error) error {
	var busy *nodes.CheckoutBusy
	o, unread := at.open()
	if !errors.As(err, &busy) || unread != nil {
		return err
	}
	// One look has the same refusal for all its tasks.
	said := *busy
	said.Copy = mayStart(o.project.Path) == nil
	return &said
}

// leftThere is the task whose run was the last of them in the checkout and left changes there, ""
// for none.
func leftThere(tx nodes.Tx, runs []nodes.Run) (task string, err error) {
	runs = slices.DeleteFunc(slices.Clone(runs), func(r nodes.Run) bool { return !r.InCheckout() })
	if len(runs) == 0 {
		return "", nil
	}
	last := runs[len(runs)-1]
	said, err := tx.RunEvents(nodes.EventFilter{Run: last.ID, Types: []string{nodes.CheckoutRestored, nodes.CheckoutLeft}, Limit: 1})
	if err != nil || len(said) == 0 || said[0].Type != nodes.CheckoutLeft {
		return "", err
	}
	return last.Task, nil
}
