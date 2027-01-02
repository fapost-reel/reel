package nodes

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"
)

// WorkKind is a kind of work that a stop of the daemon would cut off.
type WorkKind string

const (
	// WorkRun is a running run, between its stages too while the gate is open. The store holds these.
	WorkRun WorkKind = "run"
	// The rest are counted while they are under way, by whoever does them.
	WorkScript WorkKind = "script" // a script after a merge
	WorkDialog WorkKind = "dialog" // a conversation about a new task, about a step where Run is set, or that reads the folder What
	WorkIssue  WorkKind = "issue"  // the reading of an issue from the tracker
	WorkMerge  WorkKind = "merge"  // a merge itself; the wait for CI is not it
	WorkUpdate WorkKind = "update" // a branch that fell behind being brought up to date
	WorkSend   WorkKind = "send"   // a change of the team's file or decisions on knowledge on their way out
	WorkLeave  WorkKind = "leave"  // a document being taken out of what the run would send, which writes its tree
	// WorkConnect is the commit that connects a folder, and the sending of its branch: a press that
	// begins something new, unlike a send of what was decided already.
	WorkConnect WorkKind = "connect"
	// WorkBoard is a conversation with a team's board, in which its cards may be moved.
	WorkBoard WorkKind = "board"
	// WorkMessage is a message to the team on its way.
	WorkMessage WorkKind = "message"
	// WorkPlace is a project of a tracker that is being made for the cards.
	WorkPlace WorkKind = "place"
)

// Work is one thing that is under way.
type Work struct {
	Kind WorkKind
	// Project and Task are read off the run where Run is set.
	Project, Task, Run string
	// Stage is that of a running run.
	Stage string
	// What names the thing where the kind does not: a script, an issue, what is sent.
	What  string
	Since time.Time
	// Folder is the folder of work that may be of no project.
	Folder string
	// Undo says that it takes something back, which needs no trust.
	Undo bool
	// Ending, where set, is how a no ends it.
	Ending *Ending
}

// WorkGate is the one way in to every piece of work that begins, and the count of who is inside. It is
// kept in memory: a process that ends takes its work with it, and after a crash it stands open. An
// engine copied by value shares it.
type WorkGate struct {
	mu     sync.Mutex
	state  GateState
	why    string
	inside map[*Work]struct{}
}

// GateState is how far the gate is shut.
type GateState int

const (
	// GateOpen lets everything in.
	GateOpen GateState = iota
	// GateDraining lets in what finishes work under way: merges, updates of branches and sends.
	// Everything else is refused: new runs, the next stage of a run, scripts after a merge, dialogs,
	// readings of issues, looks at a board, messages to the team, places made in a tracker, connecting a
	// folder, taking a document out of what is sent and whatever would set a waiting manual run going. A
	// run that runs may always be replaced.
	GateDraining
	// GateClosed lets nothing in.
	GateClosed
)

// ErrShut says that work is not begun because the gate is shut. It comes with ErrRefused and the
// reason the gate was shut with.
var ErrShut = errors.New("nodes: Reel begins nothing new")

// shutBy is a refusal by the gate, in the words it was shut with.
type shutBy string

func (s shutBy) Error() string        { return string(s) }
func (s shutBy) Is(target error) bool { return target == ErrShut }

// madeWay guards the making of an engine's gate, which stands outside the engine, a value that is
// copied.
var madeWay sync.Mutex

func (e *Engine) way() *WorkGate {
	madeWay.Lock()
	defer madeWay.Unlock()
	if e.Way == nil {
		e.Way = &WorkGate{}
	}
	return e.Way
}

// refusal is why work of the kind may not begin, nil when it may. The caller holds mu.
func (g *WorkGate) refusal(kind WorkKind) error {
	switch {
	case g.state == GateOpen,
		g.state == GateDraining && (kind == WorkMerge || kind == WorkUpdate || kind == WorkSend):
		return nil
	}
	return fmt.Errorf("%w: %w", ErrRefused, shutBy(g.why))
}

func (g *WorkGate) may(kind WorkKind) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.refusal(kind)
}

// Enter counts a piece of work as under way until the function it returns is called, once or more
// often, and refuses it where the gate is shut to it or the project is not trusted. Every way to begin
// work that the records do not show passes here, so that there is one place that knows who is inside. The
// END of work that is under way asks nothing here.
func (e *Engine) Enter(ctx context.Context, w Work) (leave func(), err error) {
	w.Since = e.Now()
	if w.Project == "" && w.Run != "" {
		err := e.Store.Read(ctx, func(tx Tx) error {
			r, err := tx.Run(w.Run)
			w.Project = r.Project
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	entry := &w
	g := e.way()
	g.mu.Lock()
	if err := g.refusal(w.Kind); err != nil {
		g.mu.Unlock()
		return nil, err
	}
	if g.inside == nil {
		g.inside = map[*Work]struct{}{}
	}
	g.inside[entry] = struct{}{}
	g.mu.Unlock()
	leave = func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		delete(g.inside, entry)
	}
	// Counted first and asked second: a no said at this moment either sees the work or keeps it out. The
	// store is not read under the gate's lock, which CloseIfIdle takes inside a write.
	if !w.Undo {
		if err := e.Trusted(ctx, w.Project, w.Folder); err != nil {
			leave()
			return nil, err
		}
	}
	return leave, nil
}

// MayBegin says why work of the kind would not be let in now, without counting it: what is asked
// before anything is spent. Both are asked again where the work begins.
func (e *Engine) MayBegin(ctx context.Context, kind WorkKind, project string) error {
	if err := e.way().may(kind); err != nil {
		return err
	}
	return e.Trusted(ctx, project, "")
}

// Drain shuts the gate to everything new, the next stage of a running run among it, and leaves what
// finishes work under way. why is what a refusal says.
func (e *Engine) Drain(why string) { e.shut(GateDraining, why) }

// Reopen lets everything in again.
func (e *Engine) Reopen() { e.shut(GateOpen, "") }

// Shut closes the gate to everything, without looking who is inside: for a build that was started
// and may not begin yet.
func (e *Engine) Shut(why string) { e.shut(GateClosed, why) }

func (e *Engine) shut(state GateState, why string) (before GateState, said string) {
	g := e.way()
	g.mu.Lock()
	defer g.mu.Unlock()
	before, said = g.state, g.why
	g.state, g.why = state, why
	return before, said
}

// GateState is how far the gate is shut now.
func (e *Engine) GateState() GateState {
	g := e.way()
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.state
}

// CloseIfIdle closes the gate first and looks second, so that nothing begins in between. Where
// something is in the way the gate is put back as it was and it is returned; with nothing inside the
// gate stays closed. The look is one transaction that writes, so that no run changes under it.
func (e *Engine) CloseIfIdle(ctx context.Context, why string) (inTheWay []Work, err error) {
	err = e.Store.Write(ctx, func(tx Tx) error {
		before, said := e.shut(GateClosed, why)
		// By how the gate stood before this look shut it.
		inTheWay, err = e.inTheWay(tx, before != GateOpen)
		if err != nil || len(inTheWay) > 0 {
			e.shut(before, said)
		}
		return err
	})
	return inTheWay, err
}

func (e *Engine) entered() (out []Work) {
	g := e.way()
	g.mu.Lock()
	defer g.mu.Unlock()
	for w := range g.inside {
		out = append(out, *w)
	}
	return out
}

// InTheWay is what a stop of the daemon would cut off now, over every project: the running runs and
// what has entered, each kind oldest first. A run that waits, is paused or ready, a message on its
// way and a wait for CI are not in the way, and neither, once the gate is shut, is a running run
// with no unfinished attempt: it begins no stage until the gate opens.
func (e *Engine) InTheWay(tx Tx) ([]Work, error) {
	return e.inTheWay(tx, e.GateState() != GateOpen)
}

func (e *Engine) inTheWay(tx Tx, shut bool) ([]Work, error) {
	running, err := tx.Runs(RunFilter{Status: RunRunning})
	if err != nil {
		return nil, err
	}
	var out []Work
	for _, r := range running {
		w := Work{Kind: WorkRun, Project: r.Project, Task: r.Task, Run: r.ID, Since: r.CreatedAt}
		made, err := tx.Nodes(r.ID)
		if err != nil {
			return nil, err
		}
		busy := false
		if len(made) > 0 {
			node := made[len(made)-1]
			w.Stage, w.Since = node.Stage, node.CreatedAt
			// A later try of a node began when it did, not when the node was made.
			attempts, err := tx.Attempts(node.ID)
			if err != nil {
				return nil, err
			}
			if len(attempts) > 0 {
				last := attempts[len(attempts)-1]
				w.Since, busy = last.CreatedAt, !last.Status.Finished()
			}
		}
		if busy || !shut {
			out = append(out, w)
		}
	}
	others := e.entered()
	for i, w := range others {
		if w.Run == "" {
			continue
		}
		r, err := tx.Run(w.Run)
		if err != nil {
			return nil, err
		}
		others[i].Project, others[i].Task = r.Project, r.Task
	}
	byAge := func(a, b Work) int {
		return cmp.Or(a.Since.Compare(b.Since), cmp.Compare(a.Run, b.Run), cmp.Compare(a.What, b.What))
	}
	slices.SortFunc(out, byAge)
	slices.SortFunc(others, byAge)
	return append(out, others...), nil
}
