// Package acts is what Reel does when it is asked to, by whichever way in: the buttons of the page
// and the tools of an agent share its checks, its locks and its reading of a run, so that neither
// does or says what the other would refuse. It knows no framework.
package acts

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/fapost-reel/reel/domain/attach"
	"github.com/fapost-reel/reel/domain/nodes"
)

// ReasonLimit is how many characters the reason for a pause, a stop or another action may have.
const ReasonLimit = 1000

// ErrMoved says that the run no longer stands where whoever asks saw it, so nothing was done.
var ErrMoved = errors.New("the run has moved on since this was shown")

// Machine is what starts and checks manual runs.
type Machine interface {
	StartManual(ctx context.Context, project, task string) (nodes.Run, error)
	// StartFix files a small fix and starts it in a tree of Reel's own. hold is taken around making
	// the task and the run.
	StartFix(ctx context.Context, project string, task nodes.NewTask, existing bool, hold func() func()) (nodes.Run, error)
	// ContinueOnFresh continues a run that waits at a red check on the newest commit of the default
	// branch, as another run. hold is taken around the replacing alone.
	ContinueOnFresh(ctx context.Context, run string, hold func() func()) (nodes.Run, error)
	// Stands says why a manual run may not go on where its checkout is now.
	Stands(ctx context.Context, run string) error
}

// Acts carries out actions. One instance serves the daemon, or two presses would not see each other.
type Acts struct {
	Engine *nodes.Engine
	// Machine starts runs; nil when this Reel starts none, and NoRuns says why.
	Machine Machine
	NoRuns  string
	// Specs drafts and sends edits of specifications; nil when this Reel sends none.
	Specs SpecDrafts
	// Folder is asked about folders that are connected, Sender sends their branch; without Folder none
	// is connected, without Sender none is sent.
	Folder attach.Folder
	Sender Sender
	// Places holds the one place of a folder against the agent that reads it; nil where none can.
	Places Places

	// One start at a time, so that of two presses the second is told of the run the first made, and
	// one action on a run at a time.
	starting, acting sync.Mutex
	// One adding or connecting of a folder at a time, so that two presses cannot both find it new or
	// both make its branch; and one sending of a connection, which waits for the forge.
	adding, sending sync.Mutex
}

// New are the actions of one daemon.
func New(engine *nodes.Engine, machine Machine, noRuns string) *Acts {
	return &Acts{Engine: engine, Machine: machine, NoRuns: noRuns}
}

// Starting holds off every other start, filing and edit until unlock is called.
func (a *Acts) Starting() (unlock func()) {
	a.starting.Lock()
	return a.starting.Unlock
}

// Acting holds off every other action on a run until unlock is called.
func (a *Acts) Acting() (unlock func()) {
	a.acting.Lock()
	return a.acting.Unlock
}

// File creates a batch of tasks and files them in the queue (nodes.Engine.FileTasks).
func (a *Acts) File(ctx context.Context, project string, batch []nodes.Filed) error {
	defer a.Starting()()
	return a.Engine.FileTasks(ctx, project, batch)
}

// Edit changes the brief of a task no run has read. Under the lock of a start, so that no manual run
// reads the brief while it changes.
func (a *Acts) Edit(ctx context.Context, project, task string, edit nodes.BriefEdit, digest string) error {
	defer a.Starting()()
	return a.Engine.EditBrief(ctx, project, task, edit, digest)
}

// ChangeQueue edits the project's queue.
func (a *Acts) ChangeQueue(ctx context.Context, project string, edit nodes.QueueChange) error {
	return a.Engine.ChangeQueue(ctx, project, edit)
}

// Start starts a manual run of a task, as the Start button does.
func (a *Acts) Start(ctx context.Context, project, task string) (nodes.Run, error) {
	if a.Machine == nil {
		return nodes.Run{}, fmt.Errorf("%w: %s", nodes.ErrRefused, a.noMachine())
	}
	defer a.Starting()()
	return a.Machine.StartManual(ctx, project, task)
}

// Fix files a small fix and starts it in a tree of Reel's own; existing starts one that was filed
// and not started. The lock of the starts is taken by the Machine, around the task and the run alone.
func (a *Acts) Fix(ctx context.Context, project string, task nodes.NewTask, existing bool) (nodes.Run, error) {
	if a.Machine == nil {
		return nodes.Run{}, fmt.Errorf("%w: %s", nodes.ErrRefused, a.noMachine())
	}
	return a.Machine.StartFix(ctx, project, task, existing, a.Starting)
}

// Fresh continues a run that waits at a red check on the newest commit of the default branch, and gives
// the run that took its place. The tree is made with no lock held: it takes as long as the network does.
func (a *Acts) Fresh(ctx context.Context, project, run string, at Named) (nodes.Run, error) {
	if a.Machine == nil {
		return nodes.Run{}, fmt.Errorf("%w: %s", nodes.ErrRefused, a.noMachine())
	}
	if err := a.Act(ctx, project, run, &at, func(context.Context, string) error { return nil }); err != nil {
		return nodes.Run{}, err
	}
	return a.Machine.ContinueOnFresh(ctx, run, a.Acting)
}

func (a *Acts) noMachine() string {
	if a.NoRuns == "" {
		return "This Reel starts no runs."
	}
	return a.NoRuns
}

// Act does one thing to a run of the project, after seeing that the run still stands where whoever
// asks saw it; at is nil for what fits any state. Nothing but an action moves a run that waits, so it
// stands where it was seen until this one is done.
func (a *Acts) Act(ctx context.Context, project, run string, at *Named, do func(ctx context.Context, run string) error) error {
	defer a.Acting()()
	return a.act(ctx, project, run, at, do)
}

// act is Act with the lock of the actions held.
func (a *Acts) act(ctx context.Context, project, run string, at *Named, do func(ctx context.Context, run string) error) error {
	var now Named
	if err := a.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		r, err := tx.Run(run)
		if err != nil {
			return err
		}
		if r.Project != project {
			return nodes.ErrNotFound
		}
		now, err = StopOf(tx, r)
		return err
	}); err != nil {
		return err
	}
	if at != nil && *at != now {
		return ErrMoved
	}
	return do(ctx, run)
}

// Reason is a reason as it is kept, on one line.
func Reason(why string) (string, error) {
	why = strings.Join(strings.Fields(why), " ")
	if utf8.RuneCountInString(why) > ReasonLimit {
		return "", fmt.Errorf("%w: shorten the reason to %d characters", nodes.ErrRefused, ReasonLimit)
	}
	return why, nil
}

// Pause asks a run to begin nothing more.
func (a *Acts) Pause(ctx context.Context, project, run, why string) error {
	why, err := Reason(why)
	if err != nil {
		return err
	}
	return a.Act(ctx, project, run, nil, func(ctx context.Context, run string) error { return a.Engine.Pause(ctx, run, why) })
}

// Resume goes on from the pause whoever asks saw, or with no stop named takes back one that was only
// asked for.
func (a *Acts) Resume(ctx context.Context, project, run, why string, at *Named) error {
	why, err := Reason(why)
	if err != nil {
		return err
	}
	return a.Act(ctx, project, run, at, func(ctx context.Context, run string) error {
		if at == nil {
			return a.Engine.TakeBack(ctx, run, why)
		}
		if err := a.Stands(ctx, run, nodes.NeedPaused); err != nil {
			return err
		}
		return a.Engine.Resume(ctx, run, why)
	})
}

// Stop ends the attempt whoever asks saw, and no other.
func (a *Acts) Stop(ctx context.Context, project, run, attempt, why string) error {
	why, err := Reason(why)
	if err != nil {
		return err
	}
	return a.Act(ctx, project, run, nil, func(ctx context.Context, run string) error { return a.Engine.Stop(ctx, run, attempt, why) })
}

// Stands asks, before a run that waits for one of the needs, or for anything when none is named, goes
// on, whether its checkout is still where the run began. A Reel that leads no runs has nothing to ask.
func (a *Acts) Stands(ctx context.Context, run string, needs ...nodes.Need) error {
	if a.Machine == nil {
		return nil
	}
	var r nodes.Run
	if err := a.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		r, err = tx.Run(run)
		return err
	}); err != nil || r.Status != nodes.RunWaiting || len(needs) > 0 && !slices.Contains(needs, r.Need) {
		return err
	}
	return a.Machine.Stands(ctx, run)
}
