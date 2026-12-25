package nodes

import (
	"cmp"
	"slices"
	"sync"
	"time"
)

// WorkKind is a kind of work that a stop of the daemon would cut off.
type WorkKind string

const (
	// WorkRun is a running run, between its stages too. The store holds these.
	WorkRun WorkKind = "run"
	// The rest are counted while they are under way, by whoever does them.
	WorkScript WorkKind = "script" // a script after a merge
	WorkDialog WorkKind = "dialog" // a conversation about a new task, or about a step where Run is set
	WorkIssue  WorkKind = "issue"  // the reading of an issue from the tracker
	WorkMerge  WorkKind = "merge"  // a merge itself; the wait for CI is not it
	WorkUpdate WorkKind = "update" // a branch that fell behind being brought up to date
	WorkSend   WorkKind = "send"   // a change of the team's file or decisions on knowledge on their way out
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
}

// insideMu guards Engine.inside. It stands outside the engine, which is copied by value.
var insideMu sync.Mutex

// Enter counts a piece of work as under way until the function it returns is called, once or more
// often. Every way to begin work that the records do not show passes here, so that there is one
// place that knows who is inside. It is kept in memory: a process that ends takes its work with it.
func (e *Engine) Enter(w Work) (leave func()) {
	w.Since = e.Now()
	entry := &w
	insideMu.Lock()
	defer insideMu.Unlock()
	if e.inside == nil {
		e.inside = map[*Work]struct{}{}
	}
	in := e.inside
	in[entry] = struct{}{}
	return func() {
		insideMu.Lock()
		defer insideMu.Unlock()
		delete(in, entry)
	}
}

func (e *Engine) entered() (out []Work) {
	insideMu.Lock()
	defer insideMu.Unlock()
	for w := range e.inside {
		out = append(out, *w)
	}
	return out
}

// InTheWay is what a stop of the daemon would cut off now, over every project: the running runs and
// what has entered, each kind oldest first. A run that waits, is paused or ready, a message on its
// way and a wait for CI are not in the way.
func (e *Engine) InTheWay(tx Tx) ([]Work, error) {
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
		if len(made) > 0 {
			node := made[len(made)-1]
			w.Stage, w.Since = node.Stage, node.CreatedAt
			// A later try of a node began when it did, not when the node was made.
			attempts, err := tx.Attempts(node.ID)
			if err != nil {
				return nil, err
			}
			if len(attempts) > 0 {
				w.Since = attempts[len(attempts)-1].CreatedAt
			}
		}
		out = append(out, w)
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
