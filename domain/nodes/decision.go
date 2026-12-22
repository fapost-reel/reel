package nodes

import (
	"context"
	"fmt"
	"slices"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/process"
)

// pending is what a decision works with.
type pending struct {
	questions []artifacts.Question
	answers   answers
	raised    process.Class
	higher    higher
}

// onward is the status of a run that goes on: a waiting autopilot run queues for a slot again,
// ahead of new tasks.
func (r *Run) onward() RunStatus {
	if r.Status == RunRunning || r.Mode == Manual {
		return RunRunning
	}
	return RunReady
}

// settle is the one point a run passes when it needs a decision: it asks Decide and does what it
// says. It returns what was done.
func (e *Engine) settle(c *change, r *Run, n *Node, s Situation, p pending) (Action, error) {
	action := Decide(r.Mode, s)
	// A run that stops with no attempt left, or with an outcome nobody knows, is a failure even while
	// it waits, or the autopilot would go through the whole queue. It is counted as it stops, so a
	// later change of mode does not count it again. A run going in circles counts when it is closed.
	stops := r.Status == RunRunning && action != Retry && (s.Need == NeedAttempts || s.Need == NeedUnknown)
	if stops || s.Need == NeedCircling && action == Fail {
		if err := c.count(r, true); err != nil {
			return action, err
		}
	}
	if p.higher.err != nil {
		if err := c.event(runScope(r), "run.route_unreadable", p.higher.err.Error()); err != nil {
			return action, err
		}
	}
	if s.Need == NeedClass && p.higher.err == nil && !p.higher.found {
		if err := c.event(runScope(r), "run.route_missing", "the process has no route for the class "+string(p.raised)); err != nil {
			return action, err
		}
	}
	if action == StartNewRun && !p.higher.found {
		action = Wait
	}
	return action, e.apply(c, r, n, s, p, action)
}

func (e *Engine) apply(c *change, r *Run, n *Node, s Situation, p pending, action Action) error {
	switch action {
	case Wait:
		return c.wait(r, n, s.Need)
	case TakeRecommended:
		c.by = journal.Autopilot
		return e.answer(c, r, n, p.questions, p.answers)
	case StartNewRun:
		c.by = journal.Autopilot
		return e.supersede(c, r, n, p.raised, p.higher.route)
	case Fail:
		c.by = journal.Autopilot
		reason, other := "no attempt is left", "retry"
		if s.Need == NeedCircling {
			reason, other = "the stage goes round in circles with its questions", "answer"
		}
		if err := c.decide(Decision{Scope: nodeScope(r, n), Kind: "close", Question: "The run cannot go on by itself. Close it?", Options: []string{other, "close"}, Choice: "close", Reason: reason}); err != nil {
			return err
		}
		if !n.Status.Finished() {
			if err := c.moveNode(r, n, NodeFailed, reason); err != nil {
				return err
			}
		}
		return c.moveRun(r, RunFailed, reason)
	case Retry:
		c.by = journal.Autopilot
		return c.decide(Decision{Scope: nodeScope(r, n), Kind: "retry", Question: "The outcome of an attempt is unknown. Repeat it?", Options: []string{"retry", "wait"}, Choice: "retry", Reason: "the old process is stopped, the tree is clean and the stage works only there"})
	}
	return fmt.Errorf("%w: unknown action %q", ErrRefused, action)
}

func (c *change) wait(r *Run, n *Node, need Need) error {
	if (need == NeedAttempts || need == NeedUnknown || need == NeedAccess) && n.Status == NodeRunning {
		if err := c.moveNode(r, n, NodeWaiting, string(need)); err != nil {
			return err
		}
	}
	if r.Status == RunWaiting {
		return nil
	}
	r.Need = need
	return c.moveRun(r, RunWaiting, string(need))
}

// answer records the decisions, publishes them and grows a new node of the same stage from the
// one that asked, which does not change.
func (e *Engine) answer(c *change, r *Run, n *Node, questions []artifacts.Question, a answers) error {
	for _, q := range questions {
		i := slices.IndexFunc(a.list, func(x artifacts.Answer) bool { return x.ID == q.ID })
		d := Decision{Scope: nodeScope(r, n), Kind: "answer", Question: q.Text, Options: q.Options, Choice: a.list[i].Choice, Reason: a.list[i].Reason}
		if err := c.decide(d); err != nil {
			return err
		}
	}
	id, err := c.publish(nodeScope(r, n), artifacts.Answers, artifacts.Producer{Actor: c.by}, []string{n.Output}, a.digest, a.size)
	if err != nil {
		return err
	}
	stage, _ := r.Route.Stage(n.Stage)
	if err := c.newNode(r, stage, append(slices.Clone(n.Inputs), n.Output, id), n.ID); err != nil {
		return err
	}
	return c.goOn(r)
}

func (c *change) goOn(r *Run) error {
	if to := r.onward(); to != r.Status {
		return c.moveRun(r, to, "")
	}
	return nil
}

// advance creates the node of the next stage, or completes the run after the last one.
func (e *Engine) advance(c *change, r *Run, n *Node) error {
	_, at := r.Route.Stage(n.Stage)
	if at+1 >= len(r.Route.Stages) {
		if err := c.count(r, false); err != nil {
			return err
		}
		return c.moveRun(r, RunCompleted, "")
	}
	next := r.Route.Stages[at+1]
	list, err := c.Nodes(r.ID)
	if err != nil {
		return err
	}
	var made []artifacts.Envelope
	for _, node := range list {
		if node.Output == "" {
			continue
		}
		a, err := c.Artifact(node.Output)
		if err != nil {
			return err
		}
		made = append(made, a)
	}
	var inputs []string
	for _, kind := range next.Inputs {
		if kind == artifacts.Brief {
			inputs = append(inputs, r.Brief)
			continue
		}
		a, ok := outputOf(made, kind)
		if !ok {
			return fmt.Errorf("%w: the stage %s has no %s to read", ErrRefused, next.Name, kind)
		}
		inputs = append(inputs, a.ID)
	}
	if err := c.newNode(r, next, inputs, ""); err != nil {
		return err
	}
	return c.goOn(r)
}

// supersede replaces a run by one along the route of the higher class. The new run gets the
// analysis that raised the class beside the brief.
func (e *Engine) supersede(c *change, r *Run, n *Node, class process.Class, route process.Route) error {
	status := r.onward()
	if err := c.decide(Decision{Scope: nodeScope(r, n), Kind: "class", Question: "The analysis raised the class. Start again along its route?", Options: []string{string(class), string(r.Class)}, Choice: string(class), Reason: "a higher class has another route"}); err != nil {
		return err
	}
	if err := c.moveRun(r, RunSuperseded, "class "+string(class)); err != nil {
		return err
	}
	next := *r
	next.ID, next.Status, next.Reason, next.Class, next.Route = newID(), status, "", class, route
	next.Previous, next.CreatedAt = r.ID, c.now
	if err := c.InsertRun(next); err != nil {
		return err
	}
	if err := c.event(runScope(&next), "run.started", string(next.Mode)); err != nil {
		return err
	}
	inputs := []string{next.Brief}
	if n.Output != "" {
		inputs = append(inputs, n.Output)
	}
	return c.newNode(&next, route.Stages[0], inputs, n.ID)
}

// writeClass puts a raised class into the task's state, if the file still holds the class the
// replaced run was pinned to: any other is somebody's edit and stays. The run is already replaced,
// so a class that is not written is a warning in the journal and not an error.
func (e *Engine) writeClass(ctx context.Context, project, task string, pinned, class process.Class) error {
	if class == "" {
		return nil
	}
	p, err := e.project(ctx, project)
	if err != nil {
		return err
	}
	files, err := e.Tasks.Read(p.Path, task)
	switch {
	case err != nil:
	case files.Class == class:
		return nil
	case files.Class != pinned:
		err = fmt.Errorf("%w: state holds the class %q, not the run's %q, so %q is not written", ErrFileChanged, files.Class, pinned, class)
	default:
		err = e.Tasks.SetState(p.Path, task, "class", string(class), files.StateDigest)
	}
	if err == nil {
		return nil
	}
	return e.write(ctx, journal.Reel, func(c *change) error {
		return c.event(journal.Scope{Project: project, Task: task}, "task.class_not_written", err.Error())
	})
}

// waiting loads a run that waits for one of the needs, with the node it stopped at.
func (c *change) waiting(run string, needs ...Need) (Run, Node, error) {
	r, err := c.Run(run)
	if err != nil {
		return r, Node{}, err
	}
	if r.Status != RunWaiting || !slices.Contains(needs, r.Need) {
		return r, Node{}, fmt.Errorf("%w: the run does not wait for %v", ErrRefused, needs)
	}
	if err := c.notCancelled(run); err != nil {
		return r, Node{}, err
	}
	n, err := c.lastNode(run)
	return r, n, err
}

// seen is what a command read of a run before writing: the run, the node it is at and that node's
// output, all from one view.
type seen struct {
	run    Run
	node   Node
	output artifacts.Envelope
}

func (e *Engine) look(ctx context.Context, run string) (s seen, err error) {
	err = e.Store.Read(ctx, func(tx Tx) error {
		if s.run, err = tx.Run(run); err != nil {
			return err
		}
		if s.node, err = (&change{Tx: tx}).lastNode(run); err != nil || s.node.Output == "" {
			return err
		}
		s.output, err = tx.Artifact(s.node.Output)
		return err
	})
	return s, err
}

// still refuses, in the writing transaction, when the run is no longer what was seen.
func (s seen) still(r Run, n Node) error {
	if r.Status != s.run.Status || r.Need != s.run.Need || n.ID != s.node.ID || n.Output != s.node.Output {
		return fmt.Errorf("%w: the run moved in the meantime", ErrRefused)
	}
	return nil
}

// questions are those the seen node ended with, if it ended with questions.
func (e *Engine) questions(ctx context.Context, s seen) ([]artifacts.Question, error) {
	if s.output.Kind != artifacts.Questions {
		return nil, nil
	}
	content, err := e.Content.Get(ctx, s.output.Digest)
	if err != nil {
		return nil, err
	}
	return artifacts.ParseQuestions(content)
}

// raisedBy is the class asked for by the specification the seen node ended with.
func (e *Engine) raisedBy(ctx context.Context, s seen) (process.Class, error) {
	if s.output.Kind != artifacts.Specification {
		return "", nil
	}
	content, err := e.Content.Get(ctx, s.output.Digest)
	return process.Class(artifacts.RaisedClass(content)), err
}

// Answer is a person's answer to every question a run waits on.
func (e *Engine) Answer(ctx context.Context, run string, list []artifacts.Answer) error {
	before, err := e.look(ctx, run)
	if err != nil {
		return err
	}
	questions, err := e.questions(ctx, before)
	if err != nil {
		return err
	}
	a, err := e.keepAnswers(ctx, list)
	if err != nil {
		return err
	}
	return e.write(ctx, journal.Person, func(c *change) error {
		r, n, err := c.waiting(run, NeedAnswer, NeedCircling)
		if err != nil {
			return err
		}
		if err := before.still(r, n); err != nil {
			return err
		}
		if len(list) != len(questions) || slices.ContainsFunc(questions, func(q artifacts.Question) bool {
			return !slices.ContainsFunc(list, func(x artifacts.Answer) bool { return x.ID == q.ID })
		}) {
			return fmt.Errorf("%w: every question needs one answer", ErrRefused)
		}
		return e.answer(c, &r, &n, questions, a)
	})
}

// ConfirmClass is a person's word on a raised class: a new run along its route, or on with this one.
func (e *Engine) ConfirmClass(ctx context.Context, run string, raise bool) error {
	before, err := e.look(ctx, run)
	if err != nil {
		return err
	}
	raised, err := e.raisedBy(ctx, before)
	if err != nil {
		return err
	}
	// Declining needs no route, so a process that cannot be read does not stand in its way.
	var next higher
	if raise {
		if next, err = e.higherFor(ctx, before, raised); err != nil {
			return err
		}
	}
	err = e.write(ctx, journal.Person, func(c *change) error {
		r, n, err := c.waiting(run, NeedClass)
		if err != nil {
			return err
		}
		if err := before.still(r, n); err != nil {
			return err
		}
		if !raise {
			if err := c.decide(Decision{Scope: nodeScope(&r, &n), Kind: "class", Question: "The analysis raised the class. Start again along its route?", Options: []string{string(raised), string(r.Class)}, Choice: string(r.Class)}); err != nil {
				return err
			}
			return e.advance(c, &r, &n)
		}
		if next.err != nil {
			return fmt.Errorf("%w: the route of the class %s cannot be read: %w", ErrRefused, raised, next.err)
		}
		if !next.found {
			return fmt.Errorf("%w: there is no route for the class %s", ErrRefused, raised)
		}
		return e.supersede(c, &r, &n, raised, next.route)
	})
	if err != nil || !raise {
		return err
	}
	return e.writeClass(ctx, before.run.Project, before.run.Task, before.run.Class, raised)
}

// higherFor loads the route of a raised class for a run that was seen waiting on it. Any other
// run is refused by the transaction that follows.
func (e *Engine) higherFor(ctx context.Context, s seen, class process.Class) (higher, error) {
	if class == "" || s.run.Status != RunWaiting || s.run.Need != NeedClass {
		return higher{}, nil
	}
	p, err := e.project(ctx, s.run.Project)
	if err != nil {
		return higher{}, err
	}
	return e.loadHigher(ctx, p.Path, s.run.BaseCommit, class)
}

// Repeat tries the stage of a waiting run again, after its attempts ran out, an outcome is
// unknown or the access was mended. A node with attempts left takes another; otherwise a new node grows from it.
func (e *Engine) Repeat(ctx context.Context, run string) error {
	return e.write(ctx, journal.Person, func(c *change) error {
		r, n, err := c.waiting(run, NeedAttempts, NeedUnknown, NeedAccess)
		if err != nil {
			return err
		}
		if err := c.decide(Decision{Scope: nodeScope(&r, &n), Kind: "retry", Question: "Repeat the stage?", Options: []string{"retry", "close"}, Choice: "retry"}); err != nil {
			return err
		}
		list, err := c.Attempts(n.ID)
		if err != nil {
			return err
		}
		if len(list) < n.MaxAttempts {
			err = c.moveNode(&r, &n, NodeRunning, "repeat")
		} else {
			stage, _ := r.Route.Stage(n.Stage)
			if err = c.moveNode(&r, &n, NodeFailed, "repeated as a new node"); err == nil {
				err = c.newNode(&r, stage, n.Inputs, n.ID)
			}
		}
		if err != nil {
			return err
		}
		return c.goOn(&r)
	})
}

// SetRunMode changes who decides for one autopilot run. A run that waits and now decides for
// itself does so at once.
func (e *Engine) SetRunMode(ctx context.Context, run string, mode Mode) error {
	before, err := e.look(ctx, run)
	if err != nil {
		return err
	}
	questions, err := e.questions(ctx, before)
	if err != nil {
		return err
	}
	var a answers
	if len(questions) > 0 {
		if a, err = e.recommended(ctx, questions); err != nil {
			return err
		}
	}
	raised, err := e.raisedBy(ctx, before)
	if err != nil {
		return err
	}
	var next higher
	if mode == AutopilotFree {
		if next, err = e.higherFor(ctx, before, raised); err != nil {
			return err
		}
	}
	var classToWrite process.Class
	err = e.write(ctx, journal.Person, func(c *change) error {
		r, err := c.Run(run)
		if err != nil || r.Mode == mode && mode.Autopilot() {
			return err
		}
		if !r.Mode.Autopilot() || !mode.Autopilot() || r.Status.Finished() {
			return fmt.Errorf("%w: only an unfinished autopilot run changes its mode, between stops and free", ErrRefused)
		}
		n, err := c.lastNode(run)
		if err != nil {
			return err
		}
		if err := before.still(r, n); err != nil {
			return err
		}
		if err := c.notCancelled(run); err != nil {
			return err
		}
		if err := c.decide(Decision{Scope: runScope(&r), Kind: "mode", Question: "Who decides for this run?", Options: []string{string(AutopilotStop), string(AutopilotFree)}, Choice: string(mode)}); err != nil {
			return err
		}
		r.Mode = mode
		if err := c.UpdateRun(r); err != nil {
			return err
		}
		if r.Status != RunWaiting || mode != AutopilotFree {
			return nil
		}
		if r.Need == NeedUnknown {
			return nil // nobody has checked the process here, so it stays for a person
		}
		action, err := e.settle(c, &r, &n, Situation{Need: r.Need}, pending{questions: questions, answers: a, raised: raised, higher: next})
		if action == StartNewRun {
			classToWrite = raised
		}
		return err
	})
	if err != nil {
		return err
	}
	return e.writeClass(ctx, before.run.Project, before.run.Task, before.run.Class, classToWrite)
}

// ReturnToAutopilot is a person giving a task back: the autopilot may take it once more. The
// decision is kept on the task's last run, so the next run uses it up. A task that never had a run,
// or is given back already, is left as it is.
func (e *Engine) ReturnToAutopilot(ctx context.Context, project, task, reason string) error {
	return e.write(ctx, journal.Person, func(c *change) error {
		if _, err := c.Task(project, task); err != nil {
			return err
		}
		runs, err := c.Runs(RunFilter{Project: project, Task: task})
		if err != nil || len(runs) == 0 {
			return err
		}
		last := runs[len(runs)-1]
		if !last.Status.Finished() {
			return fmt.Errorf("%w: %s has an unfinished run", ErrRefused, task)
		}
		if given, err := c.returned(runs); err != nil || given {
			return err
		}
		return c.decide(Decision{Scope: runScope(&last), Kind: returnDecision, Question: "Give the task back to the autopilot?", Options: []string{returnDecision, "keep"}, Choice: returnDecision, Reason: reason})
	})
}

const returnDecision = "return"

// returned reports whether a person gave the task back after its last run.
func (c *change) returned(runs []Run) (bool, error) {
	if len(runs) == 0 {
		return false, nil
	}
	list, err := c.Decisions(runs[len(runs)-1].ID)
	return slices.ContainsFunc(list, func(d Decision) bool { return d.Kind == returnDecision }), err
}

// Accept is a person's verdict on a completed run. The autopilot never gives one.
func (e *Engine) Accept(ctx context.Context, run string, accept bool, reason string) error {
	verdict := Rejected
	if accept {
		verdict = Accepted
	}
	return e.write(ctx, journal.Person, func(c *change) error {
		r, err := c.Run(run)
		if err != nil {
			return err
		}
		if given, err := c.Acceptance(run); err != nil || given == verdict {
			return err
		}
		if r.Status != RunCompleted {
			return fmt.Errorf("%w: only a completed run is accepted or rejected", ErrRefused)
		}
		if err := c.Accept(run, verdict); err != nil {
			return err
		}
		return c.decide(Decision{Scope: runScope(&r), Kind: "acceptance", Question: "Is the result taken?", Options: []string{string(Accepted), string(Rejected)}, Choice: string(verdict), Reason: reason})
	})
}
