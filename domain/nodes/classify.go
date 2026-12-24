package nodes

import (
	"context"
	"fmt"
	"slices"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/process"
)

// A run of a task with no class has one stage, which judges it. Its class is raised over nothing:
// what stands here is that first word, the agent's or a person's, and where it is read from.

// firstClass is the decision that gives a run its class: the agent's, then the one taken.
func firstClass(scope journal.Scope, p pending) Decision {
	d := Decision{Scope: scope, Kind: classDecision, Question: "What class is the work?",
		Options: []string{string(p.judged), string(p.asked)}, Choice: string(p.asked), Reason: p.reason}
	switch {
	case p.given:
		d.Options = []string{string(p.asked)}
	case p.asked != p.judged:
		d.Reason = fmt.Sprintf("a person chose it; the agent judged %s: %s", p.judged, p.reason)
	}
	return d
}

// classOf is the decision on the class of a run that had none.
func classOf(tx Tx, run string) (Decision, bool, error) {
	said, err := tx.Decisions(run)
	i := slices.IndexFunc(said, func(d Decision) bool { return d.Kind == classDecision })
	if err != nil || i < 0 {
		return Decision{}, false, err
	}
	return said[i], true, nil
}

// Judged is the decision on the class of a run that had none: that of r itself or of a run it
// replaced.
func Judged(tx Tx, r Run) (Decision, bool, error) {
	chain, err := chain(tx, r)
	if err != nil {
		return Decision{}, false, err
	}
	for _, x := range chain {
		if x.Class == "" {
			return classOf(tx, x.ID)
		}
	}
	return Decision{}, false, nil
}

// CriteriaFrom are the documents the criteria of a run are read from: the newest specification or
// design made for it, zero when there is none, and its brief.
func CriteriaFrom(tx Tx, r Run) (spec, brief artifacts.Envelope, err error) {
	if brief, err = tx.Artifact(r.Brief); err != nil {
		return spec, brief, err
	}
	chain, err := chain(tx, r)
	if err != nil {
		return spec, brief, err
	}
	for _, x := range chain {
		list, err := tx.Nodes(x.ID)
		if err != nil {
			return spec, brief, err
		}
		for _, n := range list {
			if n.Output == "" {
				continue
			}
			a, err := tx.Artifact(n.Output)
			if err != nil {
				return spec, brief, err
			}
			switch a.Kind {
			case artifacts.Specification:
				spec = a
			case artifacts.Design:
				// At T4 the specification states them all, and its design those it is built for.
				if x.Class != process.T4 || spec.Kind != artifacts.Specification {
					spec = a
				}
			}
		}
	}
	return spec, brief, nil
}

// Successor is the run that replaced r, or "".
func Successor(tx Tx, r Run) (string, error) {
	runs, err := tx.Runs(RunFilter{Project: r.Project, Task: r.Task})
	for _, x := range runs {
		if x.Previous == r.ID {
			return x.ID, err
		}
	}
	return "", err
}

// recorded is the class Reel wrote into the task's state for a run that waited with none, or "".
func recorded(tx Tx, r Run) (process.Class, error) {
	events, err := tx.RunEvents(EventFilter{Run: r.ID, Types: []string{classWritten}, Limit: 1})
	if err != nil || len(events) == 0 {
		return "", err
	}
	return process.Class(events[0].Reason), nil
}

// ChooseClass is a person's word on the class of a run that has none and waits for it: any class
// the process has a route for. A class written into the task's file meanwhile is not passed over.
func (e *Engine) ChooseClass(ctx context.Context, run string, class process.Class) error {
	before, err := e.look(ctx, run)
	if err != nil {
		return err
	}
	if before.run.Class != "" || before.run.Status != RunWaiting || before.run.Need != NeedClass {
		return fmt.Errorf("%w: the run does not wait for the class of its task", ErrRefused)
	}
	if !class.Valid() {
		return fmt.Errorf("%w: %q is no class", ErrRefused, class)
	}
	p, err := e.asked(ctx, before)
	if err != nil {
		return err
	}
	written, files, err := e.classFile(ctx, before.run)
	if err != nil {
		return fmt.Errorf("%w: the task's files cannot be read: %w", ErrRefused, err)
	}
	held := files.Class
	if held.Valid() && held != written && held != class {
		return fmt.Errorf("%w: the task's file now holds the class %s, which is not the one Reel wrote: choose %s, or take the line out of state",
			ErrRefused, held, held)
	}
	p.asked = class
	return e.takeClass(ctx, before, p)
}

// classFile is the class Reel wrote for a run with none, and the task's files as they are now.
func (e *Engine) classFile(ctx context.Context, r Run) (written process.Class, files TaskFiles, err error) {
	p, err := e.project(ctx, r.Project)
	if err != nil {
		return "", TaskFiles{}, err
	}
	if err := e.Store.Read(ctx, func(tx Tx) (err error) {
		written, err = recorded(tx, r)
		return err
	}); err != nil {
		return "", TaskFiles{}, err
	}
	files, err = e.Tasks.Read(p.Path, r.Task)
	return written, files, err
}

// fileWins takes, for a run with no class that decides for itself, a class a person wrote into the
// task's file while it waited. A file that cannot be read gave none.
func (e *Engine) fileWins(ctx context.Context, s seen, p *pending) error {
	if s.run.Class != "" || s.run.Need != NeedClass {
		return nil
	}
	written, files, err := e.classFile(ctx, s.run)
	held := files.Class
	if err == nil && held.Valid() && held != written && held != p.asked {
		p.asked, p.reason, p.given = held, "it was set in the task's file while the run waited", true
	}
	return nil
}

// keepClass writes the class a run with none judged into the task's state while the run waits with
// it, so that the person finds it there. A class somebody wrote stays. An event says how it went, so
// that it is done once, and a class that is not written is a warning and not an error.
func (e *Engine) keepClass(ctx context.Context, run string) error {
	s, err := e.look(ctx, run)
	if err != nil || s.run.Class != "" || s.run.Status != RunWaiting || s.run.Need != NeedClass {
		return err
	}
	var done bool
	var p Project
	if err := e.Store.Read(ctx, func(tx Tx) error {
		events, err := tx.RunEvents(EventFilter{Run: run, Types: []string{classWritten, classNotWritten}, Limit: 1})
		if done = len(events) > 0; err != nil || done {
			return err
		}
		p, err = tx.Project(s.run.Project)
		return err
	}); err != nil || done {
		return err
	}
	asked, err := e.asked(ctx, s)
	if err != nil || asked.asked == "" {
		return err
	}
	files, err := e.Tasks.Read(p.Path, s.run.Task)
	switch {
	case err != nil:
	case files.Class == asked.asked:
	case files.Class != "":
		err = fmt.Errorf("%w: state holds the class %q already, so %q is not written", ErrFileChanged, files.Class, asked.asked)
	default:
		err = e.Tasks.SetClass(p.Path, s.run.Task, asked.asked, asked.reason, files.StateDigest)
	}
	kind, said := classWritten, string(asked.asked)
	if err != nil {
		kind, said = classNotWritten, err.Error()
	}
	return e.write(ctx, journal.Reel, func(c *change) error {
		return c.event(runScope(&s.run), kind, said)
	})
}
