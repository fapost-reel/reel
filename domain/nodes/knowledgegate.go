package nodes

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/knowledge"
	"github.com/fapost-reel/reel/domain/process"
)

// Work is ready only when every document its own change binds was given to a stage, as it is now:
// Jig's gate of "status ready". Reel gives the documents itself, so what was given stands for what
// Jig's agent acknowledges, and "now" is the base commit, which alone the stages read.

const (
	knowledgeGiven, knowledgeNotGiven = "knowledge.given", "knowledge.not_given"
	// unresolved begins a line of knowledge.not_given that names no document.
	unresolved = "unresolved: "
	// readQuestion is asked by no other repair, so it tells a change that was sent back to read from
	// one sent back to mend a fault.
	readQuestion = "The change binds knowledge no stage was given. Send it back to read it?"
)

// forReading reports whether a repair was such a return.
func forReading(d Decision) bool { return d.Question == readQuestion }

// written is a name as a line of the journal holds it. One with a line break or a tab would read as
// another line or field, so it is quoted, and so is one that begins as a quoted one does.
func written(name string) string {
	if strings.ContainsFunc(name, unicode.IsControl) || strings.HasPrefix(name, `"`) {
		return strconv.Quote(name)
	}
	return name
}

// givenLine is the line of knowledge.given for a document, which Gave writes and the gate reads.
func givenLine(g knowledge.Given) string {
	return g.Object + "\t" + written(g.Path) + "\t" + written(g.Reason)
}

// binding is what the change of a run's chain binds, or why that cannot be said.
type binding struct {
	given   []knowledge.Given
	problem string
}

// binds is read outside the write transaction, for it reads git and the task's files. A fault of
// the reading does not lose the attempt's result: the gate says it.
func (e *Engine) binds(ctx context.Context, p Project, r Run) binding {
	given, err := e.bound(ctx, p, r)
	switch {
	case errors.Is(err, knowledge.ErrInvalid):
		return binding{problem: oneLine(err.Error())}
	case err != nil:
		// Another error may name a path of the person's, which the journal does not keep.
		return binding{problem: "what the change binds could not be read"}
	}
	return binding{given: given}
}

// bound are the documents "jig context guard --stage implement" asks for the run's change.
func (e *Engine) bound(ctx context.Context, p Project, r Run) ([]knowledge.Given, error) {
	var last artifacts.Envelope
	err := e.Store.Read(ctx, func(tx Tx) error {
		steps, err := (&change{Tx: tx}).history(&r)
		last = steps.last(artifacts.Change)
		return err
	})
	if err != nil || last.ID == "" {
		return nil, err
	}
	content, err := e.Content.Get(ctx, last.Digest)
	if err != nil {
		return nil, err
	}
	made, err := artifacts.ParseChange(content)
	if err != nil {
		return nil, err
	}
	task, err := e.Tasks.Read(p.Path, r.Task)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	base, err := e.Source.Knowledge(ctx, p.Path, r.BaseCommit)
	if err != nil {
		return nil, err
	}
	chosen, err := knowledge.Resolve(base, knowledge.Selectors{Stage: "implement", Files: artifacts.ChangedPaths(made.Patch), Domains: task.Domains})
	if err != nil {
		return nil, err
	}
	_, given := knowledge.Request(base, chosen)
	return given, nil
}

// owed are the lines of the documents a run binds that no completed attempt of its chain was given
// as they are now.
func (c *change) owed(r *Run, b binding) ([]string, error) {
	if b.problem != "" {
		return []string{unresolved + b.problem}, nil
	}
	if len(b.given) == 0 {
		return nil, nil
	}
	runs, err := chain(c, *r)
	if err != nil {
		return nil, err
	}
	// Both a document as it was given and the name alone.
	had := map[string]bool{}
	for _, run := range runs {
		events, err := c.RunEvents(EventFilter{Run: run.ID, Types: []string{knowledgeGiven}})
		if err != nil {
			return nil, err
		}
		for _, ev := range events {
			a, err := c.Attempt(ev.Attempt)
			if err != nil {
				return nil, err
			}
			// An attempt that did not end may never have read it: the record is written before its start.
			if a.Status != AttemptCompleted {
				continue
			}
			for line := range strings.SplitSeq(ev.Reason, "\n") {
				if fields := strings.Split(line, "\t"); len(fields) == 3 {
					had[fields[0]+"\t"+fields[1]], had[fields[1]] = true, true
				}
			}
		}
	}
	var out []string
	for _, g := range b.given {
		if had[g.Object+"\t"+written(g.Path)] {
			continue
		}
		why := written(g.Reason)
		if had[written(g.Path)] {
			why += "; changed since it was given"
		}
		out = append(out, written(g.Path)+" ("+why+")")
	}
	return out, nil
}

// readKnowledge is the gate at a verification that passed, with the records the run lacks besides.
// It sends the change back once for the same documents, within the repairs of a run, and reports
// what still keeps the work from being ready.
func (e *Engine) readKnowledge(c *change, r *Run, n *Node, b binding, lacking []string) (sent bool, kept []string, err error) {
	owed, err := c.owed(r, b)
	if err != nil || len(owed) == 0 {
		return false, nil, err
	}
	list := strings.Join(owed, "\n")
	if r.Class == process.T0 {
		return false, nil, c.event(nodeScope(r, n), knowledgeNotGiven, "a T0 task passes:\n"+list)
	}
	returned, err := c.returnedFor(r, list)
	if err != nil {
		return false, nil, err
	}
	if err := c.event(nodeScope(r, n), knowledgeNotGiven, list); err != nil {
		return false, nil, err
	}
	steps, err := c.history(r)
	if err != nil {
		return false, nil, err
	}
	repairs, err := c.repairs(r)
	if err != nil {
		return false, nil, err
	}
	if len(lacking) == 0 && b.problem == "" && !returned && r.Route.HasReReview() && repairable(r, steps, repairs) {
		c.by = journal.Reel
		what := strings.Join(owed, "; ")
		if err := c.decide(Decision{Scope: nodeScope(r, n), Kind: "repair", Question: readQuestion,
			Options: []string{"repair", "wait"}, Choice: "repair", Reason: what}); err != nil {
			return false, nil, err
		}
		if err := c.event(runScope(r), "run.repair", what); err != nil {
			return false, nil, err
		}
		return true, nil, e.sendBack(c, r, n, steps[steps.wrote(r.ID)].made)
	}
	if b.problem != "" {
		return false, []string{b.problem}, nil
	}
	writer := "implement"
	for _, s := range slices.Backward(steps) {
		if s.made.Kind == artifacts.Change {
			writer = s.Stage
			break
		}
	}
	for _, line := range owed {
		kept = append(kept, line+": the stage "+writer+" reads it")
	}
	return false, kept, nil
}

// returnedFor reports whether the chain already sent the change back for this very list.
func (c *change) returnedFor(r *Run, list string) (bool, error) {
	runs, err := chain(c, *r)
	if err != nil {
		return false, err
	}
	for _, run := range runs {
		events, err := c.RunEvents(EventFilter{Run: run.ID, Types: []string{knowledgeNotGiven}})
		if err != nil {
			return false, err
		}
		decisions, err := c.Decisions(run.ID)
		if err != nil {
			return false, err
		}
		for _, ev := range events {
			if ev.Reason == list && slices.ContainsFunc(decisions, func(d Decision) bool { return forReading(d) && d.Node == ev.Node }) {
				return true, nil
			}
		}
	}
	return false, nil
}

// passed reports whether an artifact is a verification of work that passed.
func (c *change) passed(a artifacts.Envelope) (bool, error) {
	if a.Kind != artifacts.Verification {
		return false, nil
	}
	content, err := c.content.Get(c.ctx, a.Digest)
	return err == nil && !artifacts.DidNotPass(a.Kind, content), err
}

// notGiven are the documents the gate found not given at a node, for whoever is sent back from it.
func (c *change) notGiven(n *Node) ([]string, error) {
	events, err := c.RunEvents(EventFilter{Run: n.Run, Types: []string{knowledgeNotGiven}})
	if err != nil {
		return nil, err
	}
	for _, ev := range events {
		if ev.Node == n.ID {
			return slices.DeleteFunc(strings.Split(ev.Reason, "\n"), func(line string) bool { return strings.HasPrefix(line, unresolved) }), nil
		}
	}
	return nil, nil
}
