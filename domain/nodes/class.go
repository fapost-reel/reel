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

// The events of a run that say whether a class was written into its task's state.
const classWritten, classNotWritten = "task.class_written", "task.class_not_written"

// higher is the route of another class, loaded before the transaction that may follow it: the
// source runs git, and a write transaction locks the database of every project. Neither field is
// set when the process has no route for the class.
type higher struct {
	route process.Route
	found bool
	// err is why the process could not be read, or why its route may not be started.
	err         error
	unstartable bool
}

// depthAfter is the depth of the run that follows r, by the task's files as they are: what they
// read, or why they could not be read. A run with no class pinned a hotfix at its start, and the
// task may have left it since, as it does with a class of T3 or T4. known is the class judged.
func depthAfter(r Run, known process.Class, files TaskFiles, unread error) process.Depth {
	if r.Class != "" || r.Route.Depth != process.Hotfix {
		return r.Route.Depth
	}
	if unread == nil && files.Depth != process.Hotfix || unread != nil && known >= process.T3 {
		return process.Full
	}
	return process.Hotfix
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
	if err := route.Startable(); err != nil {
		return higher{err: err, unstartable: true}, nil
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
	// Nothing is raised, lowered or declined before there is a class.
	if s.First, s.Given = r.Class == "", p.given; s.First {
		return nil
	}
	// A no to a class holds in the runs that continue the one it was said in.
	runs, err := continued(c, *r)
	if err != nil {
		return err
	}
	for _, run := range runs {
		said, err := c.Decisions(run.ID)
		if err != nil {
			return err
		}
		s.Declined = s.Declined || slices.ContainsFunc(said, func(d Decision) bool {
			return d.Kind == classDecision && d.By == journal.Person && d.Choice == string(r.Class) &&
				len(d.Options) > 0 && d.Options[0] == string(p.asked)
		})
	}
	if s.Lower = p.asked < r.Class; !s.Lower {
		return nil
	}
	// The report of a change argues for no lower class: by then the stages it would shed have run.
	s.Unfounded = p.reason == "" || p.from == artifacts.Change
	s.BelowGate = r.Class >= process.T3 && p.asked < process.T3
	// One raise in the chain and nothing lowers, or the runs could follow each other for ever.
	chain, err := chain(c, *r)
	for i := 1; i < len(chain); i++ {
		s.Raised = s.Raised || chain[i-1].Class != "" && chain[i].Class > chain[i-1].Class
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

// atHand are the results the runs before r left that r does not make again: the discovery, the
// specification, the plan and its check. A design is always written again, for its yes is a run's.
// aside is what no stage of r is given and its first one reads beside: a specification too short to
// plan from, and on a gated route any specification and plan, the last alternatives and design and
// the answers given at their gates, which hold the person's decisions.
//
// A run that continues another writes no document again: it is given those of that run as they are.
func (c *change) atHand(r *Run) (have map[artifacts.Kind]artifacts.Envelope, aside []string, err error) {
	have = map[artifacts.Kind]artifacts.Envelope{}
	if r.Previous == "" {
		return have, nil, nil
	}
	runs, err := continued(c, *r)
	if err != nil {
		return nil, nil, err
	}
	if len(runs) > 1 {
		have, err = c.handedOn(runs[len(runs)-2])
		return have, nil, err
	}
	chain, err := chain(c, *r)
	if err != nil {
		return nil, nil, err
	}
	short := false
	var checked, laid, designed artifacts.Envelope
	designs := map[string]bool{}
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
			case artifacts.Discovery:
				have[a.Kind] = a
			case artifacts.Specification:
				have[a.Kind] = a
				// The analysis of a lean T1 is a few lines.
				short = run.Class == process.T1 && run.Route.Depth == process.Lean
			case artifacts.Plan:
				have[a.Kind] = a
			case artifacts.PlanCheck:
				checked = a
			case artifacts.Alternatives:
				laid = a
			case artifacts.Design:
				designed, designs[a.ID] = a, true
			}
		}
	}
	if r.Route.Gated() {
		for _, kind := range []artifacts.Kind{artifacts.Specification, artifacts.Plan} {
			if a, ok := have[kind]; ok {
				delete(have, kind)
				aside = append(aside, a.ID)
			}
		}
		for _, a := range []artifacts.Envelope{laid, designed} {
			if a.ID != "" {
				aside = append(aside, a.ID)
			}
		}
		answers, err := c.gateAnswers(r, designs)
		if err != nil {
			return nil, nil, err
		}
		aside = append(aside, answers...)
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

// handedOn are the documents a run had for its stages: those it was handed and, over them, those it
// wrote itself.
func (c *change) handedOn(r Run) (map[artifacts.Kind]artifacts.Envelope, error) {
	have, _, err := c.atHand(&r)
	if err != nil {
		return nil, err
	}
	list, err := c.Nodes(r.ID)
	if err != nil {
		return nil, err
	}
	for _, n := range list {
		if n.Output == "" {
			continue
		}
		a, err := c.Artifact(n.Output)
		if err != nil {
			return nil, err
		}
		switch a.Kind {
		case artifacts.Discovery, artifacts.Specification, artifacts.Alternatives, artifacts.Plan, artifacts.PlanCheck, artifacts.Design:
			have[a.Kind] = a
		}
	}
	return have, nil
}

// supersede replaces a run by one along the route of another class. The new run starts at the first
// stage whose result is not at hand, with what asked for the class beside. After a run with no
// class that is all the node that judged it read too, so that a person's answer is not lost, and
// the classification only when its class was taken.
func (e *Engine) supersede(c *change, r *Run, n *Node, p pending) error {
	status := r.onward()
	why := "a higher class has another route"
	if p.asked < r.Class {
		why = p.reason
	}
	decision := Decision{Scope: nodeScope(r, n), Kind: classDecision, Question: "The work is of another class. Start again along its route?", Options: []string{string(p.asked), string(r.Class)}, Choice: string(p.asked), Reason: why}
	if r.Class == "" {
		decision = firstClass(nodeScope(r, n), p)
	}
	by := c.by
	if p.given {
		c.by = journal.ExternalEdit
	}
	if err := c.decide(decision); err != nil {
		return err
	}
	c.by = by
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
	beside := append(aside, n.Output)
	if r.Class == "" {
		// A classification that was overruled argues for a class the run is not of.
		if p.asked != p.judged {
			beside = aside
		}
		beside = append(slices.Clone(n.Inputs), beside...)
	}
	for _, id := range beside {
		if id != "" && !slices.Contains(inputs, id) {
			inputs = append(inputs, id)
		}
	}
	if err := c.newNode(&next, first, inputs, n.ID); err != nil {
		return err
	}
	at, err := c.lastNode(next.ID)
	if err != nil {
		return err
	}
	_, err = e.holdIfAsked(c, &next, &at)
	return err
}

// oneLine is a reason as Jig's state takes it: one line with no tab.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// writeClass puts the class of the run that replaced previous into the task's state, if the file
// still holds the class previous was pinned to: any other is somebody's edit and stays. The run is
// already replaced, so a class that is not written is a warning in the journal and not an error.
// Either way an event of the new run says that this is done, so that a recovery after a crash knows
// what is not.
func (e *Engine) writeClass(ctx context.Context, previous string) error {
	var old, next Run
	var known process.Class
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
		// A run continued on a newer commit is of the class it was: there is none to write.
		if next = runs[i]; next.Class == old.Class {
			done = true
			return nil
		}
		events, err := tx.RunEvents(EventFilter{Run: next.ID, Types: []string{classWritten, classNotWritten}, Limit: 1})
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
		if known = old.Class; known == "" {
			if known, err = recorded(tx, old); err != nil {
				return err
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
	case files.Class != old.Class && files.Class != known:
		err = fmt.Errorf("%w: state holds the class %q, not the run's %q, so %q is not written", ErrFileChanged, files.Class, old.Class, next.Class)
	default:
		err = e.Tasks.SetClass(p.Path, next.Task, next.Class, reason, files.StateDigest)
	}
	kind, said := classWritten, string(next.Class)
	if err != nil {
		kind, said = classNotWritten, err.Error()
	}
	return e.write(ctx, journal.Reel, func(c *change) error {
		return c.event(runScope(&next), kind, said)
	})
}
