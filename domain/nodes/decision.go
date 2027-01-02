package nodes

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/process"
)

// pending is what a decision works with.
type pending struct {
	questions []artifacts.Question
	answers   answers
	// asked is another class, from the kind of document that asked for it and with its reason.
	asked process.Class
	from  artifacts.Kind
	// reason also says why a stage with no attempt left failed.
	reason string
	higher higher
	// stuck says why the run goes in circles, signs what shows it to the one who repairs.
	stuck string
	signs []string
	// judged is the class the classification of a run with none names; given says that asked is
	// another, the one a person wrote into the task's file.
	judged process.Class
	given  bool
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
	stage, _ := r.Route.Stage(n.Stage)
	s.OwnTreeOnly, s.Reader = !stage.ActsOutside, stage.Output == artifacts.PlanCheck
	switch s.Need {
	case NeedAttempts:
		ungrounded, refused, err := c.ungrounded(n)
		if err != nil {
			return "", err
		}
		s.Ungrounded = ungrounded
		foreign, err := c.foreign(r, n)
		if err != nil {
			return "", err
		}
		p.stuck = cmp.Or(foreign, p.stuck, refused)
	case NeedClass:
		if err := c.classFacts(r, p, &s); err != nil {
			return "", err
		}
	case NeedVerification, NeedHooks:
		why, err := c.checkFacts(r, n, &s)
		if err != nil {
			return "", err
		}
		// Asked again about a run that waits, there is nothing new to tell.
		if s.Repairable && r.Status == RunRunning {
			var err error
			if p.signs, err = c.checkSigns(r, n); err != nil {
				return "", err
			}
			if len(p.signs) > 0 {
				p.stuck = p.signs[0]
			}
		}
		// Why it waits, ahead of any sign; the signs still go to who repairs.
		p.stuck = cmp.Or(why, p.stuck)
	}
	action := Decide(r.Mode, s)
	// A run that stops with no attempt left, with an outcome nobody knows, with a verification
	// that did not pass or with a script that refused is a failure even while it waits, or the
	// autopilot would go through the whole queue. It is counted as it stops, so a later change of mode does not count it again, and a run
	// counts once however often it stops: count refuses a second failure of the same run. A run going
	// in circles counts when it is closed. A repair is no failure.
	stops := r.Status == RunRunning && action != Retry && action != GoOn && action != Repair && (s.Need == NeedAttempts || s.Need == NeedUnknown || s.Need == NeedVerification || s.Need == NeedHooks)
	if stops || s.Need == NeedCircling && action == Fail {
		if err := c.count(r, true); err != nil {
			return action, err
		}
	}
	if p.higher.err != nil && action != GoOn {
		if err := c.event(runScope(r), "run.route_unreadable", p.higher.err.Error()); err != nil {
			return action, err
		}
	}
	if s.Need == NeedClass && action != GoOn && p.higher.err == nil && !p.higher.found {
		if err := c.event(runScope(r), "run.route_missing", "the process has no route for the class "+string(p.asked)); err != nil {
			return action, err
		}
	}
	if action == StartNewRun {
		// A run is not replaced under a conversation or a draft that waits.
		held, err := e.talkHolds(c, r.ID)
		if err != nil {
			return action, err
		}
		// A run of another class would lose the pull request that a resolving run is to send to.
		resolves, err := Resolves(c, *r)
		if err != nil {
			return action, err
		}
		if held || resolves || !p.higher.found {
			action = Wait
		}
	}
	return action, e.apply(c, r, n, s, p, action)
}

func (e *Engine) apply(c *change, r *Run, n *Node, s Situation, p pending, action Action) error {
	switch action {
	case Wait:
		return c.wait(r, n, s.Need, p.stuck)
	case Repair:
		return e.repair(c, r, n, s.Need, p.signs)
	case Approve:
		c.by = journal.Autopilot
		return e.selfApprove(c, r, n)
	case TakeRecommended:
		// The number of a release is never taken by Reel, whatever the mode.
		if r.Release && asksNumber(p.questions) {
			return c.wait(r, n, s.Need)
		}
		c.by = journal.Autopilot
		return e.answer(c, r, n, p.questions, p.answers)
	case StartNewRun:
		c.by = journal.Autopilot
		if r.Mode == Manual {
			c.by = journal.Reel // only a class of the person's own starts one here
		}
		return e.supersede(c, r, n, p)
	case GoOn:
		return e.passBy(c, r, n, s, p)
	case Fail:
		c.by = journal.Autopilot
		reason, other := "no attempt is left", "retry"
		switch s.Need {
		case NeedCircling:
			reason, other = "the stage goes round in circles with its questions", "answer"
		case NeedVerification:
			reason, other = "the verification did not pass", "rework"
		}
		reason = cmp.Or(p.stuck, reason)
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
		return c.decide(Decision{Scope: nodeScope(r, n), Kind: "retry", Question: "The outcome of an attempt is unknown. Repeat it?", Options: []string{"retry", "wait"}, Choice: "retry", Reason: "the old process is stopped, the files are as the stage found them and the stage works only there"})
	}
	return fmt.Errorf("%w: unknown action %q", ErrRefused, action)
}

// passBy goes on past what needs nobody: a check of a plan that could not be made, and a class
// that is not obeyed. The journal says which.
func (e *Engine) passBy(c *change, r *Run, n *Node, s Situation, p pending) error {
	if s.Need == NeedClass {
		why := "a run without stops does not lower under T3"
		switch {
		case s.Declined:
			why = "a person declined it"
		case s.Unfounded && p.from == artifacts.Change:
			why = "the report of a change does not lower the class"
		case s.Unfounded:
			why = "it gives no reason"
		case s.Raised:
			why = "the class was raised before in these runs"
		}
		if err := c.event(runScope(r), "class.kept", fmt.Sprintf("%s was asked for and the class stays %s: %s", p.asked, r.Class, why)); err != nil {
			return err
		}
		return e.advance(c, r, n)
	}
	why := cmp.Or(p.reason, "no attempt is left")
	if err := c.moveNode(r, n, NodeFailed, why); err != nil {
		return err
	}
	if err := c.event(runScope(r), planUnchecked, why); err != nil {
		return err
	}
	return e.advance(c, r, n)
}

// planUnchecked says that a plan went on without its reader.
const planUnchecked = "plan.unchecked"

// ungrounded says whether an attempt of a node was refused for a result that nothing bears out, however
// the later ones ended: none of them showed a fault. why is the refusal of the last attempt, "" for another end.
func (c *change) ungrounded(n *Node) (any bool, why string, err error) {
	attempts, err := c.Attempts(n.ID)
	if err != nil || len(attempts) == 0 {
		return false, "", err
	}
	refused := func(a Attempt) bool {
		return a.Status == AttemptFailed && a.Failure.Kind == executors.Validation && strings.Contains(a.Failure.Message, artifacts.NoGrounds)
	}
	if last := attempts[len(attempts)-1]; refused(last) {
		why = cutTo(last.Failure.Message, ignoredLimit)
	}
	return slices.ContainsFunc(attempts, refused), why, nil
}

// foreign says why a resolution was not sent, and what a person can do, where somebody else pushed
// to the branch of its pull request: the same stage would be refused again. "" for any other reason.
func (c *change) foreign(r *Run, n *Node) (string, error) {
	attempts, err := c.Attempts(n.ID)
	if err != nil || len(attempts) == 0 || !strings.Contains(attempts[len(attempts)-1].Failure.Message, artifacts.ForeignCommit) {
		return "", err
	}
	refused := attempts[len(attempts)-1].Failure.Message
	conflict, err := c.conflictGiven(*r)
	if err != nil || conflict == nil {
		return "", err
	}
	_, commit, _ := strings.Cut(refused, artifacts.ForeignCommit+", ")
	commit, _, _ = strings.Cut(commit, ":")
	return fmt.Sprintf("%s: %s is in the branch of pull request %d, so the resolution was not sent over it. Settle the conflict in the pull request by hand and merge it: Reel sees the merge and ends this run. "+
		"Or take the commit out of the branch, cancel this run and press Check again on the run before it", ForeignStop, commit, conflict.Number), nil
}

// wait stops the run for a person; why stands for the need as its reason when there is more to say.
func (c *change) wait(r *Run, n *Node, need Need, why ...string) error {
	if (need == NeedAttempts || need == NeedUnknown || need == NeedAccess) && n.Status == NodeRunning {
		if err := c.moveNode(r, n, NodeWaiting, string(need)); err != nil {
			return err
		}
	}
	reason := cmp.Or(cmp.Or(why...), string(need))
	if r.Status != RunWaiting {
		r.Need = need
		return c.moveRun(r, RunWaiting, reason)
	}
	if r.Need == need {
		return nil
	}
	// It waited for something else, and what came after that stops it here.
	r.Need, r.Reason = need, reason
	if err := c.UpdateRun(*r); err != nil {
		return err
	}
	return c.event(runScope(r), "run."+string(RunWaiting), reason)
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
		// A run asked to pause does not stand ready in front of new tasks. One that runs is held where
		// its attempt would be taken.
		if to == RunReady {
			asked, stands, err := PauseOf(c, *r)
			if err != nil {
				return err
			}
			if stands {
				n, err := c.lastNode(r.ID)
				if err != nil {
					return err
				}
				return c.wait(r, &n, heldAs(asked))
			}
		}
		return c.moveRun(r, to, "")
	}
	return nil
}

// advance creates the node of the next stage, or completes the run after the last one.
func (e *Engine) advance(c *change, r *Run, n *Node) error {
	if r.Route.HasReReview() {
		return e.move(c, r, n)
	}
	_, at := r.Route.Stage(n.Stage)
	list, err := c.Nodes(r.ID)
	if err != nil {
		return err
	}
	// A plan is read once.
	for at+1 < len(r.Route.Stages) && r.Route.Stages[at+1].Output == artifacts.PlanCheck &&
		slices.ContainsFunc(list, func(x Node) bool { return x.Stage == r.Route.Stages[at+1].Name && x.Status != NodeCancelled }) {
		at++
	}
	if at+1 >= len(r.Route.Stages) {
		return c.completed(r)
	}
	return e.next(c, r, n, r.Route.Stages[at+1], "")
}

func (c *change) completed(r *Run) error {
	if err := c.count(r, false); err != nil {
		return err
	}
	c.touch(r.ID)
	if err := c.moveRun(r, RunCompleted, ""); err != nil {
		return err
	}
	if err := c.beginExternal(r); err != nil {
		return err
	}
	return c.holdForPause(r)
}

// enter creates the node of a stage from the results there are. before is the change a reader of a
// repair is given ahead of the present one, or "". A document of a gate that the run wrote already
// is written once more from what it was written from, see again.
func (c *change) enter(r *Run, next process.Stage, before string) error {
	if r.Route.Gated() && (next.Output == artifacts.Alternatives || next.Output == artifacts.Design) {
		inputs, err := c.again(r, next)
		if err != nil {
			return err
		}
		if len(inputs) > 0 {
			if err := c.newNode(r, next, inputs, ""); err != nil {
				return err
			}
			return c.goOn(r)
		}
	}
	list, err := c.Nodes(r.ID)
	if err != nil {
		return err
	}
	have, _, err := c.atHand(r)
	if err != nil {
		return err
	}
	// What the run made itself comes later, so it is what is read.
	made := slices.Collect(maps.Values(have))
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
		if !ok && kind == artifacts.PlanCheck {
			continue // a plan goes on without its reader
		}
		if !ok {
			return fmt.Errorf("%w: the stage %s has no %s to read", ErrRefused, next.Name, kind)
		}
		if kind == artifacts.Change && before != "" {
			inputs = append(inputs, before)
		}
		inputs = append(inputs, a.ID)
	}
	// Who reads or checks a resolution is shown both sides, and what is sent names what it joins.
	if next.Name == process.ReReview || next.Name == process.Ship || next.Output == artifacts.Verification {
		conflict, err := c.conflictOf(*r)
		if err != nil {
			return err
		}
		if conflict != "" {
			inputs = append(inputs, conflict)
		}
	}
	if err := c.newNode(r, next, inputs, ""); err != nil {
		return err
	}
	return c.goOn(r)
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
	list, err := c.Nodes(run)
	if err != nil {
		return r, Node{}, err
	}
	// What a person does to a run held at ship for a lowered level, they do to its verification.
	if n, ok := LoweredAt(r, list); ok {
		return r, n, nil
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

// asked is the class the seen node's output asks for, when it is another than the run's.
func (e *Engine) asked(ctx context.Context, s seen) (p pending, err error) {
	if s.run.Release {
		return p, nil
	}
	switch s.output.Kind {
	case artifacts.Discovery, artifacts.Design, artifacts.Specification, artifacts.Alternatives, artifacts.Plan, artifacts.Change, artifacts.Classification:
	default:
		return p, nil
	}
	content, err := e.Content.Get(ctx, s.output.Digest)
	class, reason := artifacts.AskedClass(s.output.Kind, content)
	p = pending{asked: process.Class(class), reason: oneLine(reason), from: s.output.Kind}
	p.judged = p.asked
	return p, err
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
		if r.Release {
			if err := e.laterNumber(ctx, c, n, list); err != nil {
				return err
			}
		}
		return e.answer(c, &r, &n, questions, a)
	})
}

// ConfirmClass is a person's word on another class: a new run along its route, or on with this one.
func (e *Engine) ConfirmClass(ctx context.Context, run string, take bool) error {
	before, err := e.look(ctx, run)
	if err != nil {
		return err
	}
	if before.run.Release {
		return errReleaseClass
	}
	if before.run.Class == "" {
		return fmt.Errorf("%w: the task has no class to keep: choose one", ErrRefused)
	}
	p, err := e.asked(ctx, before)
	if err != nil {
		return err
	}
	if take {
		return e.takeClass(ctx, before, p)
	}
	// Declining needs no route, so a process that cannot be read does not stand in its way.
	return e.write(ctx, journal.Person, func(c *change) error {
		r, n, err := c.waiting(run, NeedClass)
		if err != nil {
			return err
		}
		if err := before.still(r, n); err != nil {
			return err
		}
		if err := e.classFree(c, run); err != nil {
			return err
		}
		if err := c.decide(Decision{Scope: nodeScope(&r, &n), Kind: classDecision, Question: "The work is of another class. Start again along its route?", Options: []string{string(p.asked), string(r.Class)}, Choice: string(r.Class)}); err != nil {
			return err
		}
		return e.advance(c, &r, &n)
	})
}

// classFree refuses a word on a class while a conversation holds the run.
func (e *Engine) classFree(tx Tx, run string) error {
	held, err := e.talkHolds(tx, run)
	if err == nil && held {
		err = fmt.Errorf("%w: a conversation about the run is open, or what it agreed waits: decide that first", ErrRefused)
	}
	return err
}

// takeClass replaces a run that waits on a class by one along its route, on a person's word, and
// writes the class.
func (e *Engine) takeClass(ctx context.Context, before seen, p pending) error {
	var err error
	if p.higher, err = e.routeFor(ctx, before, p.asked); err != nil {
		return err
	}
	err = e.write(ctx, journal.Person, func(c *change) error {
		r, n, err := c.waiting(before.run.ID, NeedClass)
		if err != nil {
			return err
		}
		if err := before.still(r, n); err != nil {
			return err
		}
		if err := e.classFree(c, r.ID); err != nil {
			return err
		}
		if is, err := Resolves(c, r); err != nil || is {
			return cmp.Or(err, fmt.Errorf("%w: a run of another class would not have the pull request whose conflict this one resolves: keep the class, or cancel the run and press \"Check again\" on the one before", ErrRefused))
		}
		if p.higher.unstartable {
			why := strings.TrimPrefix(p.higher.err.Error(), "process: ")
			return fmt.Errorf("%w: no run can start along the route of %s: %s", ErrRefused, p.asked, why)
		}
		if p.higher.err != nil {
			return fmt.Errorf("%w: the route of the class %s cannot be read: %w", ErrRefused, p.asked, p.higher.err)
		}
		if !p.higher.found {
			return fmt.Errorf("%w: there is no route for the class %s", ErrRefused, p.asked)
		}
		return e.supersede(c, &r, &n, p)
	})
	if err != nil {
		return err
	}
	return e.writeClass(ctx, before.run.ID)
}

// routeFor loads the route of another class for a run that was seen waiting on it. Any other run is
// refused by the transaction that follows.
func (e *Engine) routeFor(ctx context.Context, s seen, class process.Class) (higher, error) {
	if class == "" || s.run.Status != RunWaiting || s.run.Need != NeedClass {
		return higher{}, nil
	}
	p, err := e.project(ctx, s.run.Project)
	if err != nil {
		return higher{}, err
	}
	depth := s.run.Route.Depth
	if s.run.Class == "" {
		written, files, err := e.classFile(ctx, s.run)
		depth = depthAfter(s.run, written, files, err)
	}
	return e.loadRoute(ctx, p.Path, s.run.BaseCommit, class, depth)
}

// Repeat tries the stage of a waiting run again, after its attempts ran out, an outcome is
// unknown, the access was mended, its verification or review did not pass or a script refused. A
// stage of an agent's takes a new node; Reel's own goes on with its node while attempts are left.
func (e *Engine) Repeat(ctx context.Context, run string) error {
	return e.write(ctx, journal.Person, func(c *change) error {
		r, n, err := c.waiting(run, NeedAttempts, NeedUnknown, NeedAccess, NeedVerification, NeedReview, NeedHooks, NeedStopped)
		if err != nil {
			return err
		}
		_, due, err := c.unmet(&r)
		if err != nil {
			return err
		}
		if !due && r.Need == NeedReview && r.Route.HasReReview() {
			return fmt.Errorf("%w: a second reader of the same change could only overrule the finding: send the change back, dismiss the finding or cancel the run", ErrRefused)
		}
		return e.repeat(c, &r, &n, "")
	})
}

// repeat is Repeat of a run that may be repeated, by whoever writes the change and for the reason they give.
func (e *Engine) repeat(c *change, r *Run, n *Node, reason string) error {
	if err := c.decide(Decision{Scope: nodeScope(r, n), Kind: "retry", Question: "Repeat the stage?", Options: []string{"retry", "close"}, Choice: "retry", Reason: reason}); err != nil {
		return err
	}
	// An agreement that could not be carried out yet takes a new node, attempts left or not.
	if from, owed, err := c.unmet(r); err != nil {
		return err
	} else if owed {
		return e.redo(c, r, &from)
	}
	list, err := c.Attempts(n.ID)
	if err != nil {
		return err
	}
	stage, _ := r.Route.Stage(n.Stage)
	switch {
	// The node did its work and is finished: the stage is judged again by a new one.
	// A stopped node is over too, and the new one has all its attempts.
	case r.Need == NeedVerification || r.Need == NeedReview || r.Need == NeedHooks || r.Need == NeedStopped:
		err = c.newNode(r, stage, n.Inputs, n.ID)
	// A stage of an agent's takes a new node, attempts left or not, so that it runs on the model
	// chosen now: after a wrong name the old node would repeat the mistake.
	case len(list) < n.MaxAttempts && stage.Executor.Runtime == executors.Reel:
		err = c.moveNode(r, n, NodeRunning, "repeat")
	default:
		if err = c.moveNode(r, n, NodeFailed, "repeated as a new node"); err == nil {
			err = c.newNode(r, stage, n.Inputs, n.ID)
		}
	}
	if err != nil {
		return err
	}
	return c.goOn(r)
}

// SentBack is written when a person sends a run back to an earlier stage and names why. Its reason
// is a BackCause, and it follows the decision it is of.
const SentBack = "stage.sent_back"

// BackCause is why a person sent a run back, one of a short list that can be counted.
type BackCause string

const (
	FailedCheck   BackCause = "failed_check"
	WrongResult   BackCause = "wrong_result"
	MissingPart   BackCause = "missing_part"
	OtherApproach BackCause = "other_approach"
	UnclearTask   BackCause = "unclear_task"
	OtherCause    BackCause = "other"
)

// known refuses a word that is no cause; "" names none.
func (b BackCause) known() error {
	switch b {
	case "", FailedCheck, WrongResult, MissingPart, OtherApproach, UnclearTask, OtherCause:
		return nil
	}
	return fmt.Errorf("%w: %q is no cause to send a run back", ErrRefused, string(b))
}

// cause records why the run of n was sent back, when somebody said.
func (c *change) cause(r *Run, n *Node, cause BackCause) error {
	if cause == "" {
		return nil
	}
	return c.event(nodeScope(r, n), SentBack, string(cause))
}

// Rework sends a run whose verification or review did not pass, or that a script refused, back to the
// stage that wrote the change: a new node of it, given what that stage was given, the change and every verification and
// review of it. The run then goes on as before, so the new change is read and verified again. cause is
// why, "" when none is named.
func (e *Engine) Rework(ctx context.Context, run string, cause BackCause) error {
	if err := cause.known(); err != nil {
		return err
	}
	return e.write(ctx, journal.Person, func(c *change) error {
		r, n, err := c.waiting(run, NeedVerification, NeedReview, NeedHooks)
		if err != nil {
			return err
		}
		changed, err := c.reworked(&r, n)
		if err != nil {
			return err
		}
		question := "The verification did not pass. Send the change back?"
		switch r.Need {
		case NeedReview:
			question = "The review found a P0 or a P1. Send the change back?"
		case NeedHooks:
			question = "A script of the project refused. Send the change back?"
		}
		if err := c.decide(Decision{Scope: nodeScope(&r, &n), Kind: "rework", Question: question, Options: []string{"rework", "close"}, Choice: "rework"}); err != nil {
			return err
		}
		if err := c.cause(&r, &n, cause); err != nil {
			return err
		}
		return e.sendBack(c, &r, &n, changed)
	})
}

// reworked is the change a person sends back: the one the stopped node was given, or in a run that
// repairs, the last the run wrote.
func (c *change) reworked(r *Run, n Node) (changed artifacts.Envelope, err error) {
	if r.Route.HasReReview() {
		steps, err := c.history(r)
		if err != nil {
			return changed, err
		}
		if i := steps.wrote(r.ID); i >= 0 {
			changed = steps[i].made
		}
	} else {
		given, err := c.inputsOf(n, artifacts.Change)
		if err != nil {
			return changed, err
		}
		if len(given) > 0 {
			changed = given[len(given)-1]
		}
	}
	if changed.ID == "" {
		err = fmt.Errorf("%w: the verification read no change, so there is nothing to rework", ErrRefused)
	}
	return changed, err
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
	p, err := e.asked(ctx, before)
	if err != nil {
		return err
	}
	if mode == AutopilotFree {
		if err := e.fileWins(ctx, before, &p); err != nil {
			return err
		}
		if p.higher, err = e.routeFor(ctx, before, p.asked); err != nil {
			return err
		}
	}
	p.questions, p.answers = questions, a
	replaced := false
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
		// Nobody was told of it while it was Reel's to send again.
		_, unsent, err := unsentOf(c, r)
		if err == nil && unsent && r.Need != NeedAccess {
			err = c.event(runScope(&r), sendingLeft, "")
		}
		if err != nil {
			return err
		}
		r.Mode = mode
		if err := c.UpdateRun(r); err != nil {
			return err
		}
		if r.Status != RunWaiting || mode != AutopilotFree {
			return nil
		}
		// Nobody has checked the process here, and nobody but the person may say yes to sending:
		// both stay for a person.
		// Nor does a mode lift what a person asked for, or raise a level.
		if r.Need == NeedVerification && n.Stage == process.Ship {
			return nil
		}
		if r.Need == NeedUnknown || r.Need == NeedSend || r.Need == NeedPaused || r.Need == NeedStopped || r.Need == NeedDiscussed {
			return nil
		}
		if strings.HasPrefix(r.Reason, circles) {
			p.stuck = r.Reason
		}
		action, err := e.settle(c, &r, &n, Situation{Need: r.Need}, p)
		replaced = action == StartNewRun
		return err
	})
	if err != nil || !replaced {
		return err
	}
	return e.writeClass(ctx, run)
}

// ReturnToAutopilot is a person giving a task back: the autopilot may take it once more. The
// decision is kept on the task's last run, so the next run uses it up. A task that never had a run,
// or is given back already, is left as it is. While Reel leads the pull request of an earlier run none is
// given back.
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
		if err := noPullLed(c, project, task); err != nil {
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
