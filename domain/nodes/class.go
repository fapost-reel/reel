package nodes

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/process"
)

// A run pins its route, so another class is another run. Both directions are here: what stands in
// the way of one, what the new run does not repeat, and the class written into the task's state.

const classDecision = "class"

// higher is the route of another class, loaded before the transaction that may follow it: the
// source runs git, and a write transaction locks the database of every project. Neither field is
// set when the process has no route for the class.
type higher struct {
	route process.Route
	found bool
	// err is why the process could not be read.
	err error
}

// loadRoute reads the route of another class from the commit the run started from, at the depth of
// the run. A process that cannot be read is in the result and not an error, so that what the caller
// records is not lost with it.
func (e *Engine) loadRoute(ctx context.Context, root, commit string, class process.Class, depth process.Depth) (higher, error) {
	p, err := e.Source.Process(ctx, root, commit)
	if err != nil {
		return higher{err: err}, nil
	}
	route, ok := p.Route(class, depth)
	if !ok {
		return higher{}, nil
	}
	if err := route.Validate(); err != nil {
		return higher{err: err}, nil
	}
	switch err := e.keepInstructions(ctx, p, route); {
	case errors.Is(err, process.ErrInvalid):
		return higher{err: err}, nil
	case err != nil:
		return higher{}, err
	}
	return higher{route: route, found: true}, nil
}

// classFacts puts into s what Decide asks about another class.
func (c *change) classFacts(r *Run, p pending, s *Situation) error {
	said, err := c.Decisions(r.ID)
	if err != nil {
		return err
	}
	s.Declined = slices.ContainsFunc(said, func(d Decision) bool {
		return d.Kind == classDecision && d.By == journal.Person && d.Choice == string(r.Class) &&
			len(d.Options) > 0 && d.Options[0] == string(p.asked)
	})
	if s.Lower = p.asked < r.Class; !s.Lower {
		return nil
	}
	// The report of a change argues for no lower class: by then the stages it would shed have run.
	s.Unfounded = p.reason == "" || p.from == artifacts.Change
	s.BelowGate = r.Class >= process.T3 && p.asked < process.T3
	// One raise in the chain and nothing lowers, or the runs could follow each other for ever.
	chain, err := chain(c, *r)
	for i := 1; i < len(chain); i++ {
		s.Raised = s.Raised || chain[i].Class > chain[i-1].Class
	}
	return err
}

// chain are the run and those it replaced, the oldest first.
func chain(tx Tx, r Run) ([]Run, error) {
	chain := []Run{r}
	for chain[0].Previous != "" {
		previous, err := tx.Run(chain[0].Previous)
		if err != nil {
			return nil, err
		}
		chain = slices.Insert(chain, 0, previous)
	}
	return chain, nil
}

// atHand are the results the runs before r left that r does not make again: the specification, the
// plan and its check. aside is a specification too short to plan from, kept beside.
func (c *change) atHand(r *Run) (have map[artifacts.Kind]artifacts.Envelope, aside []string, err error) {
	have = map[artifacts.Kind]artifacts.Envelope{}
	if r.Previous == "" {
		return have, nil, nil
	}
	chain, err := chain(c, *r)
	if err != nil {
		return nil, nil, err
	}
	short := false
	var checked artifacts.Envelope
	for _, run := range chain[:len(chain)-1] {
		list, err := c.Nodes(run.ID)
		if err != nil {
			return nil, nil, err
		}
		for _, n := range list {
			if n.Output == "" {
				continue
			}
			a, err := c.Artifact(n.Output)
			if err != nil {
				return nil, nil, err
			}
			switch a.Kind {
			case artifacts.Specification:
				have[a.Kind] = a
				// The analysis of a lean T1 is a few lines.
				short = run.Class == process.T1 && run.Route.Depth == process.Lean
			case artifacts.Plan:
				have[a.Kind] = a
			case artifacts.PlanCheck:
				checked = a
			}
		}
	}
	// A document that argued for less than the run now is, is written again. One that asked for more
	// holds: written again it would only raise the class back.
	for kind, a := range have {
		content, err := c.content.Get(c.ctx, a.Digest)
		if err != nil {
			return nil, nil, err
		}
		if class, _ := artifacts.AskedClass(kind, content); class != "" && process.Class(class) < r.Class {
			delete(have, kind)
		}
	}
	plans := slices.ContainsFunc(r.Route.Stages, func(s process.Stage) bool { return s.Output == artifacts.Plan })
	if a, ok := have[artifacts.Specification]; ok && short && !plans {
		delete(have, artifacts.Specification)
		aside = append(aside, a.ID)
	}
	if _, ok := have[artifacts.Plan]; ok && checked.ID != "" {
		have[artifacts.PlanCheck] = checked
	}
	return have, aside, nil
}

// supersede replaces a run by one along the route of another class. The new run starts at the first
// stage whose result is not at hand, with what asked for the class beside.
func (e *Engine) supersede(c *change, r *Run, n *Node, p pending) error {
	status := r.onward()
	why := "a higher class has another route"
	if p.asked < r.Class {
		why = p.reason
	}
	if err := c.decide(Decision{Scope: nodeScope(r, n), Kind: classDecision, Question: "The work is of another class. Start again along its route?", Options: []string{string(p.asked), string(r.Class)}, Choice: string(p.asked), Reason: why}); err != nil {
		return err
	}
	if err := c.moveRun(r, RunSuperseded, "class "+string(p.asked)); err != nil {
		return err
	}
	next := *r
	next.ID, next.Status, next.Reason, next.Class, next.Route = newID(), status, "", p.asked, p.higher.route
	next.Previous, next.CreatedAt = r.ID, c.now
	if err := c.InsertRun(next); err != nil {
		return err
	}
	if err := c.event(runScope(&next), "run.started", string(next.Mode)); err != nil {
		return err
	}
	have, aside, err := c.atHand(&next)
	if err != nil {
		return err
	}
	first := next.Route.Stages[0]
	for _, s := range next.Route.Stages {
		if _, ok := have[s.Output]; !ok {
			first = s
			break
		}
	}
	inputs := []string{next.Brief}
	for _, kind := range first.Inputs {
		if a, ok := have[kind]; ok {
			inputs = append(inputs, a.ID)
		}
	}
	for _, id := range append(aside, n.Output) {
		if id != "" && !slices.Contains(inputs, id) {
			inputs = append(inputs, id)
		}
	}
	return c.newNode(&next, first, inputs, n.ID)
}

// oneLine is a reason as Jig's state takes it: one line with no tab.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// writeClass puts the class of the run that replaced previous into the task's state, if the file
// still holds the class previous was pinned to: any other is somebody's edit and stays. The run is
// already replaced, so a class that is not written is a warning in the journal and not an error.
// Either way an event of the new run says that this is done, so that a recovery after a crash knows
// what is not.
func (e *Engine) writeClass(ctx context.Context, previous string) error {
	const written, notWritten = "task.class_written", "task.class_not_written"
	var old, next Run
	var p Project
	var reason string
	var done bool
	err := e.Store.Read(ctx, func(tx Tx) (err error) {
		if old, err = tx.Run(previous); err != nil {
			return err
		}
		runs, err := tx.Runs(RunFilter{Project: old.Project, Task: old.Task})
		if err != nil {
			return err
		}
		i := slices.IndexFunc(runs, func(r Run) bool { return r.Previous == previous })
		if i < 0 {
			return fmt.Errorf("%w: no run replaced %s", ErrNotFound, previous)
		}
		next = runs[i]
		events, err := tx.RunEvents(EventFilter{Run: next.ID, Types: []string{written, notWritten}, Limit: 1})
		if done = len(events) > 0; err != nil || done {
			return err
		}
		said, err := tx.Decisions(previous)
		if err != nil {
			return err
		}
		for _, d := range said {
			if d.Kind == classDecision && d.Choice == string(next.Class) {
				reason = d.Reason
			}
		}
		p, err = tx.Project(old.Project)
		return err
	})
	if err != nil || done {
		return err
	}
	files, err := e.Tasks.Read(p.Path, next.Task)
	switch {
	case err != nil:
	case files.Class == next.Class:
	case files.Class != old.Class:
		err = fmt.Errorf("%w: state holds the class %q, not the run's %q, so %q is not written", ErrFileChanged, files.Class, old.Class, next.Class)
	default:
		err = e.Tasks.SetClass(p.Path, next.Task, next.Class, reason, files.StateDigest)
	}
	kind, said := written, string(next.Class)
	if err != nil {
		kind, said = notWritten, err.Error()
	}
	return e.write(ctx, journal.Reel, func(c *change) error {
		return c.event(runScope(&next), kind, said)
	})
}
