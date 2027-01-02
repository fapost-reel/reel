package nodes

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/process"
)

// Claim records an attempt of a node as scheduled. It comes before the process is started, so
// that a crash in between leaves a trace.
func (e *Engine) Claim(ctx context.Context, node string) (Attempt, error) {
	var a Attempt
	held := false
	err := e.write(ctx, journal.Reel, func(c *change) error {
		r, n, before, err := c.claimable(node)
		if err != nil {
			return err
		}
		// The wait is committed, so the refusal comes after the transaction.
		if held, err = e.holdIfAsked(c, &r, &n); held || err != nil {
			return err
		}
		a, err = c.claim(&r, &n, before)
		return err
	})
	if err == nil && held {
		err = ErrHeld
	}
	return a, err
}

// claimable is a node that may be given an attempt, with its run and the attempts it has had.
func (c *change) claimable(node string) (r Run, n Node, before []Attempt, err error) {
	if n, err = c.Node(node); err != nil {
		return
	}
	if r, err = c.Run(n.Run); err != nil {
		return
	}
	if r.Status != RunRunning || n.Status != NodePending && n.Status != NodeRunning {
		err = fmt.Errorf("%w: the run is %s and the node %s", ErrRefused, r.Status, n.Status)
		return
	}
	if err = c.notCancelled(r.ID); err != nil {
		return
	}
	if before, err = c.Attempts(n.ID); err == nil && spent(before) >= n.MaxAttempts {
		err = fmt.Errorf("%w: the node has used its %d attempts", ErrRefused, n.MaxAttempts)
	}
	return
}

func (c *change) claim(r *Run, n *Node, before []Attempt) (Attempt, error) {
	// No stage begins while Reel waits to switch. Asked here, in the write that inserts the attempt:
	// either CloseIfIdle sees it, or it is refused and nothing is spent.
	if err := c.way.may(WorkRun); err != nil {
		return Attempt{}, err
	}
	if n.Status == NodePending {
		if err := c.choose(r, n); err != nil {
			return Attempt{}, err
		}
		if err := c.moveNode(r, n, NodeRunning, ""); err != nil {
			return Attempt{}, err
		}
	}
	a := Attempt{ID: newID(), Node: n.ID, Number: len(before) + 1, Status: AttemptScheduled, Requested: n.Executor, CreatedAt: c.now}
	if err := c.InsertAttempt(a); err != nil {
		return Attempt{}, err
	}
	return a, c.event(attemptScope(r, n, &a), "attempt.scheduled", "")
}

// choose gives a node that begins the person's choice of now, over what the route names. moveNode
// writes it in the update that leaves pending, after which it stays. A record that cannot be read
// leaves the route's, and the leader starts nothing on it.
func (c *change) choose(r *Run, n *Node) error {
	p, err := c.Project(r.Project)
	if err != nil {
		return err
	}
	if m, err := ModelsOf(p.Models); err == nil {
		n.Executor = m.Executor(r.Kind(), n.Stage, n.Executor)
	}
	return nil
}

// held is an attempt with the node and run it belongs to.
func (c *change) held(attempt string) (r Run, n Node, a Attempt, err error) {
	if a, err = c.Attempt(attempt); err != nil {
		return
	}
	if n, err = c.Node(a.Node); err != nil {
		return
	}
	r, err = c.Run(n.Run)
	return
}

// Started records that the process of an attempt runs.
func (e *Engine) Started(ctx context.Context, attempt string) error {
	return e.write(ctx, journal.Reel, func(c *change) error {
		r, n, a, err := c.held(attempt)
		if err != nil {
			return err
		}
		return c.moveAttempt(&r, &n, &a, AttemptRunning, "")
	})
}

// Record writes what a runtime saw into the journal.
func (e *Engine) Record(ctx context.Context, attempt string, ev executors.Event) error {
	return e.write(ctx, journal.Executor, func(c *change) error {
		r, n, a, err := c.held(attempt)
		if err != nil {
			return err
		}
		at := ev.At.UTC()
		if ev.At.IsZero() {
			at = c.now
		}
		return c.AppendEvent(journal.Event{
			Scope: attemptScope(&r, &n, &a), Type: "executor." + ev.Type, Actor: c.by, Reason: ev.Message,
			OccurredAt: at, RecordedAt: c.now,
		})
	})
}

// Finish ends an attempt with its runtime's result. A completed one publishes the artifact and
// moves the run on, all in one transaction.
func (e *Engine) Finish(ctx context.Context, attempt string, res executors.Result) error {
	// A measurement that cannot be read is a fault of the adapter and not of the work: it is kept
	// as unavailable with a warning, and the attempt ends as it did.
	usage, invalid := slices.Clone(res.Usage), []string(nil)
	for i, m := range usage {
		if err := m.Validate(); err != nil {
			usage[i], invalid = m.Discarded(), append(invalid, err.Error())
		}
	}
	// Without a count there is no row: how many events were lost is unknown, not 0.
	if res.Lost != nil {
		lost := float64(*res.Lost)
		usage = append(usage, journal.Measurement{Metric: "events.lost", Unit: "event", Source: "reel", Availability: journal.Measured, Value: &lost, MethodVersion: "1"})
	}
	// A check's end that cannot be read is left out: nothing of it can be kept as it is.
	var checks []journal.CheckEnd
	for _, check := range res.CheckResults {
		if err := check.Validate(); err != nil {
			invalid = append(invalid, err.Error())
			continue
		}
		checks = append(checks, check)
	}
	var run Run
	var stage process.Stage
	var project Project
	// given are the digests of the findings the node was told, checked that of the check it was
	// given.
	var given []string
	var checked string
	// released is the digest of what a release's run is told, changed that of its change so far.
	var released, changed string
	// conflict is the digest of the conflict that the node was given to resolve.
	var conflict string
	// agreed says that the node was given what a person agreed about its stage.
	var agreed bool
	var node Node
	if err := e.Store.Read(ctx, func(tx Tx) error {
		a, err := tx.Attempt(attempt)
		if err != nil {
			return err
		}
		n, err := tx.Node(a.Node)
		if err != nil {
			return err
		}
		if run, err = tx.Run(n.Run); err != nil {
			return err
		}
		stage, _ = run.Route.Stage(n.Stage)
		node = n
		if agreed, err = agreedOn(tx, run, n); err != nil {
			return err
		}
		for _, id := range n.Inputs {
			in, err := tx.Artifact(id)
			if err != nil {
				return err
			}
			switch in.Kind {
			case artifacts.Findings:
				given = append(given, in.Digest)
			case artifacts.PlanCheck:
				checked = in.Digest
			case artifacts.Release:
				released = in.Digest
			case artifacts.Change:
				changed = in.Digest
			case artifacts.Conflict:
				conflict = in.Digest
			}
		}
		project, err = tx.Project(run.Project)
		return err
	}); err != nil {
		return err
	}
	asked := artifacts.Asked{Agreed: agreed}
	if stage.Grounds && res.Kind == artifacts.Verification {
		var err error
		if asked, err = e.askedOf(ctx, run, node, agreed); err != nil {
			return err
		}
	}
	status, failure := Judge(stage, res, asked)
	if status == AttemptCompleted && run.Route.HasReReview() && stage.Output == artifacts.Review && res.Kind == artifacts.Review {
		// A list that cannot be read is Reel's fault and not the report's.
		listed, err := e.listed(ctx, given)
		if err != nil {
			return err
		}
		if err := answered(listed, res.Artifact); err != nil {
			status, failure = AttemptFailed, executors.Failure{Kind: executors.Validation, Message: err.Error()}
		}
	}
	// A change that resolves a conflict answers for every file of it and holds no marker.
	if status == AttemptCompleted && conflict != "" && res.Kind == artifacts.Change {
		why, err := e.unresolved(ctx, conflict, res.Artifact)
		if err != nil {
			return err
		}
		if why != "" {
			status, failure = AttemptFailed, executors.Failure{Kind: executors.Validation, Message: why}
		}
	}
	// The specification of T4 is read by a person at the gate, so it is held to that form. A run begun
	// before that writes no alternatives, and was not told the form.
	if status == AttemptCompleted && run.Route.Class == process.T4 && run.Route.Writes(artifacts.Alternatives) && res.Kind == artifacts.Specification {
		if err := artifacts.CheckShown(res.Kind, res.Artifact); err != nil {
			status, failure = AttemptFailed, executors.Failure{Kind: executors.Validation, Message: err.Error()}
		}
	}
	// The number of a release is a person's: an analysis that says what to do without their answer
	// is refused.
	if status == AttemptCompleted && run.Release && res.Kind == artifacts.Specification {
		var answer string
		if err := e.Store.Read(ctx, func(tx Tx) (err error) {
			answer, err = NumberAnswered(ctx, tx, e.Content, run)
			return err
		}); err != nil {
			return err
		}
		if answer == "" {
			status, failure = AttemptFailed, executors.Failure{Kind: executors.Validation, Message: "no person has answered which number the release gets: ask the one question " + ReleaseNumber + ", and write the specification after the answer"}
		}
	}
	// The report of a release is held to the files as the stage leaves them: the change's own, and
	// again after the knowledge, which may write in them.
	if status == AttemptCompleted && run.Release && (res.Kind == artifacts.Change || res.Kind == artifacts.Knowledge) {
		change := res.Artifact
		if res.Kind == artifacts.Knowledge {
			var err error
			if change, err = e.Content.Get(ctx, changed); err != nil {
				return err
			}
		}
		why, err := e.holds(ctx, run, project.Path, released, change)
		if err != nil {
			return err
		}
		if why != "" {
			status, failure = AttemptFailed, executors.Failure{Kind: executors.Validation, Message: why}
		}
	}
	// A design that was checked answers each finding of the check.
	if status == AttemptCompleted && checked != "" && res.Kind == artifacts.Design {
		report, err := e.Content.Get(ctx, checked)
		if err != nil {
			return err
		}
		findings, _ := artifacts.PlanFindings(report)
		if err := artifacts.CheckSettled(res.Artifact, findings); err != nil {
			status, failure = AttemptFailed, executors.Failure{Kind: executors.Validation, Message: err.Error()}
		}
	}
	// A number the ledger holds, a row written through Jig's too, is not given again. A file that
	// cannot be read gives none.
	taken := 0
	if run.Route.HasReReview() && (stage.Output == artifacts.Review || stage.Output == artifacts.Change) {
		taken, _ = e.Tasks.LastFinding(project.Path, run.Task)
	}
	var judged *consolidated
	if status == AttemptCompleted && stage.Settles && res.Kind == artifacts.Knowledge && e.Keeper != nil {
		var refused *executors.Failure
		var done context.CancelFunc
		var err error
		ctx, done, judged, refused, err = e.judgeKnowledge(ctx, run, project, res.Artifact)
		defer done()
		if err != nil {
			return err
		}
		if refused != nil {
			status, failure = AttemptFailed, *refused
		}
	}
	artifact := res.Artifact
	if judged != nil && judged.finished != nil {
		artifact = judged.finished
	}
	var out output
	if status == AttemptCompleted {
		var err error
		if out, err = e.keep(ctx, res.Kind, artifact); err != nil {
			return err
		}
		out.judged = judged
		if out.kind == artifacts.Verification {
			out.ran = ownChecks(res)
		}
		// A release has one route: the class a stage of it names counts for nothing.
		if run.Release {
			out.asked, out.reason = "", ""
		}
	}
	// What the change binds takes git and the task's files, so it is read before the transaction.
	if stage.Knowledge && out.kind == artifacts.Verification && !out.notPassed {
		out.binding = e.binds(ctx, project, run)
	}
	// Whether the run waits or goes on is decided in the transaction, by the mode it has then, so
	// the route of a higher class is read whatever the mode is now.
	var next higher
	// A class a person wrote while it was judged wins. A file that cannot be read gave none.
	var written process.Class
	depth := run.Route.Depth
	if out.kind == artifacts.Classification {
		files, err := e.Tasks.Read(project.Path, run.Task)
		if err == nil && files.Class.Valid() {
			written = files.Class
		}
		depth = depthAfter(run, cmp.Or(written, out.asked), files, err)
	}
	if target := cmp.Or(written, out.asked); target != "" && target != run.Class {
		var err error
		if next, err = e.loadRoute(ctx, project.Path, run.BaseCommit, target, depth); err != nil {
			return err
		}
	}

	var classToWrite process.Class
	err := e.write(ctx, journal.Executor, func(c *change) error {
		r, n, a, err := c.held(attempt)
		if err != nil {
			return err
		}
		c.taken, c.resets = taken, res.ResetsAt
		a.Model, a.RuntimeVersion, a.TreeHash, a.Failure = res.Model, res.RuntimeVersion, res.TreeHash, failure
		if err := c.moveAttempt(&r, &n, &a, status, string(failure.Kind)); err != nil {
			return err
		}
		for _, reason := range invalid {
			if err := c.event(attemptScope(&r, &n, &a), "observation.invalid", reason); err != nil {
				return err
			}
		}
		for _, m := range usage {
			o := journal.Observation{Scope: attemptScope(&r, &n, &a), Measurement: m, OccurredAt: c.now, RecordedAt: c.now}
			if err := c.AppendObservation(o); err != nil {
				return err
			}
		}
		// Written with the result, whatever becomes of the run: events may be dropped, and checks that did
		// not finish leave no document.
		for _, check := range checks {
			row := journal.CheckResult{Scope: attemptScope(&r, &n, &a), CheckEnd: check, OccurredAt: c.now, RecordedAt: c.now}
			if err := c.AppendCheckResult(row); err != nil {
				return err
			}
		}
		c.by = journal.Reel
		reason, cancelled, err := c.cancelRequest(r.ID)
		if err != nil {
			return err
		}
		if cancelled {
			// Unknown is as when the attempt was lost and nobody could check: the process may
			// still run, so the tree is not given up.
			if status == AttemptUnknown {
				return e.lost(c, &r, &n, Situation{}, "")
			}
			if status == AttemptCompleted {
				if err := c.deliver(&r, &n, &a, out); err != nil {
					return err
				}
			}
			return c.close(&r, &n, reason)
		}
		_, stop, err := StopOf(c, r.ID, a.ID)
		if err != nil {
			return err
		}
		if stop {
			// A result that was faster than the stop for an agreement stays on its node, and the stage
			// runs again all the same.
			if status == AttemptCompleted {
				from, owed, err := c.unmet(&r)
				if err != nil {
					return err
				}
				if owed {
					if err := c.deliver(&r, &n, &a, out); err != nil {
						return err
					}
					if r.Route.HasReReview() {
						if err := c.record(&r, &n, out.kind); err != nil {
							return err
						}
					}
					if from.ID == n.ID {
						from = n
					}
					return e.redo(c, &r, &from)
				}
			}
			switch status {
			case AttemptFailed, AttemptCancelled:
				return e.stopped(c, &r, &n)
			case AttemptCompleted:
				// The result was faster: it is kept, and nothing more is begun.
				if err := c.pauseForStop(&r, &n); err != nil {
					return err
				}
			}
		}
		switch status {
		case AttemptCompleted:
			if classToWrite, err = e.complete(c, &r, &n, &a, stage, out, written, next); err != nil {
				return err
			}
			return e.worked(c, &r)
		case AttemptUnknown:
			if res.Returned {
				if err := c.event(attemptScope(&r, &n, &a), attemptReturned, ""); err != nil {
					return err
				}
			}
			return e.lost(c, &r, &n, Situation{}, "")
		}
		return e.failed(c, &r, &n, failure)
	})
	if err != nil {
		return err
	}
	if out.kind == artifacts.Verification {
		return e.signReady(ctx, run.ID)
	}
	if classToWrite == "" {
		if out.kind == artifacts.Classification {
			return e.keepClass(ctx, run.ID)
		}
		return nil
	}
	return e.writeClass(ctx, run.ID)
}

// unresolved says why a change does not resolve the conflict, "" when it does.
func (e *Engine) unresolved(ctx context.Context, conflict string, change []byte) (string, error) {
	content, err := e.Content.Get(ctx, conflict)
	if err != nil {
		return "", err
	}
	// Reel wrote it: one that cannot be read is its fault and not the report's.
	given, err := artifacts.ParseConflict(content)
	if err != nil {
		return "", err
	}
	made, err := artifacts.ParseChange(change)
	if err == nil {
		err = artifacts.CheckResolved(given, made)
	}
	if err != nil {
		return err.Error(), nil
	}
	return "", nil
}

// output is what a stage wrote, kept and ready to be published. answers is what the autopilot
// would answer when the output is questions.
type output struct {
	kind   artifacts.Kind
	digest string
	size   int
	// asked is the class the output names, with the reason it gives.
	asked  process.Class
	reason string
	// notPassed says that the output is a verification or a review of work that did not pass.
	notPassed bool
	// left are the names of what a verification says was left to CI.
	left []string
	// macOnly are the tests built for macOS alone that a verification says did not run.
	macOnly []string
	// named are the criteria a verification leaves to checks of the pull request.
	named []artifacts.CIRow
	// ran is what a verification says of the checks Reel ran itself (checksRan).
	ran string
	// findings is how many a check of a plan reports.
	findings  int
	questions []artifacts.Question
	answers   answers
	// judged is what came of judging the knowledge a stage wrote.
	judged *consolidated
	// binding is what the change of a run binds, at a verification that passed.
	binding binding
	// opened is the address of the pull request that ship opened, "" when it opened none.
	opened string
}

type answers struct {
	list   []artifacts.Answer
	digest string
	size   int
}

func (e *Engine) keep(ctx context.Context, kind artifacts.Kind, content []byte) (out output, err error) {
	out = output{kind: kind, size: len(content)}
	if out.digest, err = e.Content.Put(ctx, content); err != nil {
		return out, err
	}
	class, reason := artifacts.AskedClass(kind, content)
	out.asked, out.reason = process.Class(class), oneLine(reason)
	switch kind {
	case artifacts.Verification, artifacts.Review:
		out.notPassed = artifacts.DidNotPass(kind, content)
		if kind == artifacts.Verification {
			out.left = artifacts.LeftToCI(content)
			out.macOnly = artifacts.MacOnly(content)
			out.named = artifacts.CIRows(content)
		}
	case artifacts.PullRequest:
		if sent, err := artifacts.ParsePullRequest(content); err == nil && sent.Number > 0 {
			out.opened = sent.URL
		}
	case artifacts.PlanCheck:
		out.findings, _ = artifacts.PlanFindings(content)
	case artifacts.Questions:
		if out.questions, err = artifacts.ParseQuestions(content); err != nil {
			return out, err
		}
		out.answers, err = e.recommended(ctx, out.questions)
	}
	return out, err
}

// recommended keeps the answers that take every recommendation.
func (e *Engine) recommended(ctx context.Context, questions []artifacts.Question) (answers, error) {
	var list []artifacts.Answer
	for _, q := range questions {
		list = append(list, artifacts.Answer{ID: q.ID, Choice: q.Recommended, Reason: q.Reason})
	}
	return e.keepAnswers(ctx, list)
}

func (e *Engine) keepAnswers(ctx context.Context, list []artifacts.Answer) (answers, error) {
	content, err := artifacts.EncodeAnswers(list)
	if err != nil {
		return answers{}, err
	}
	if err := artifacts.Check(artifacts.Answers, content); err != nil {
		return answers{}, err
	}
	digest, err := e.Content.Put(ctx, content)
	return answers{list, digest, len(content)}, err
}

// failed handles an attempt that did not complete: the node may be tried again while it has
// attempts left, unless it acts outside: what it did there is looked at first (resend.go). A
// failure of access would only repeat itself, so the run waits at once and no attempt is left to burn
// the task with. Without stops Reel tries that run again later, and a limit of the provider or a lost
// network uses up no attempt.
func (e *Engine) failed(c *change, r *Run, n *Node, failure executors.Failure) error {
	if suspendsAt(failure.Kind) {
		if r.Mode.Autopilot() {
			if err := c.suspend(r.Project, "a run failed with "+string(failure.Kind)+": "+failure.Message); err != nil {
				return err
			}
		}
		_, err := e.settle(c, r, n, Situation{Need: NeedAccess}, pending{})
		return err
	}
	// Ahead of the circles: the same words of a limit are no sign of one.
	if waits, err := c.postpone(r, n); waits || err != nil {
		return err
	}
	stuck, err := c.circling(r, n, failure)
	if err != nil {
		return err
	}
	if stage, _ := r.Route.Stage(n.Stage); stuck == "" && !stage.ActsOutside {
		list, err := c.Attempts(n.ID)
		// What waited for the provider is no attempt without stops. In the other modes it is, or it would
		// be repeated for ever.
		used := len(list)
		if r.Mode == AutopilotFree {
			used = spent(list)
		}
		if err != nil || used < n.MaxAttempts {
			return err
		}
	}
	if stuck != "" {
		if err := c.event(runScope(r), "run.stuck", stuck); err != nil {
			return err
		}
	}
	_, err = e.settle(c, r, n, Situation{Need: NeedAttempts, Interrupted: failure.Kind == executors.Cancelled},
		pending{reason: string(failure.Kind), stuck: stuck})
	return err
}

func (c *change) suspend(project, reason string) error {
	p, err := c.Project(project)
	if err != nil || p.Suspended != "" {
		return err
	}
	p.Suspended = reason
	if err := c.UpdateProject(p); err != nil {
		return err
	}
	return c.event(journal.Scope{Project: project}, suspendedEvent, reason)
}

// failureCounted is the event that marks a run as counted among the failures in a row.
const failureCounted = "run.failure_counted"

// count keeps the number of autopilot runs that failed in a row. A run adds at most one failure,
// however often it stops and a person repeats it, or continues it on a newer commit; the journal, not
// memory, tells that it was counted.
func (c *change) count(r *Run, failure bool) error {
	if !r.Mode.Autopilot() {
		return nil
	}
	if failure {
		// A run that resolves a conflict fails on its own: the one before it had done its work.
		runs, err := followed(c, *r, ContinuedOnFresh)
		if err != nil {
			return err
		}
		for _, run := range runs {
			counted, err := c.RunEvents(EventFilter{Run: run.ID, Types: []string{failureCounted}, Limit: 1})
			if err != nil || len(counted) > 0 {
				return err
			}
		}
	}
	p, err := c.Project(r.Project)
	if err != nil {
		return err
	}
	suspended := p.Suspended
	if failure {
		p.runFailed()
		if err := c.event(runScope(r), failureCounted, ""); err != nil {
			return err
		}
	} else {
		// A run that completed answers the failures that suspended, and no refusal of access: that one
		// is tried again.
		lifts := p.Failures >= failuresToSuspend && byItself(p)
		if p.Failures = 0; lifts {
			s, err := suspensionOf(c, p.ID)
			if err != nil {
				return err
			}
			if len(s.refused) == 0 {
				return c.liftSuspension(p)
			}
		}
	}
	if err := c.UpdateProject(p); err != nil {
		return err
	}
	if p.Suspended != suspended {
		return c.event(journal.Scope{Project: p.ID}, suspendedEvent, p.Suspended)
	}
	return nil
}

// lost handles an attempt of unknown outcome, the last of its node. What is known about its process
// comes in s; why is the reason the run waits with, where there is more to say than "unknown".
func (e *Engine) lost(c *change, r *Run, n *Node, s Situation, why string) error {
	list, err := c.Attempts(n.ID)
	if err != nil {
		return err
	}
	last := ""
	if len(list) > 0 {
		last = list[len(list)-1].ID
	}
	// A cancelled run is closed once its process is known to be gone, and never repeated.
	reason, cancelled, stopped, err := c.lostFacts(r, n, last, &s)
	switch {
	case err != nil:
		return err
	case cancelled && s.ProcessStopped:
		return c.close(r, n, reason)
	case cancelled:
		return c.wait(r, n, NeedUnknown, why)
	// Nor is a stage a person stopped: proved gone it is stopped, otherwise the outcome stays unknown
	// and no mode repeats it.
	case stopped && s.ProcessStopped:
		return e.stopped(c, r, n)
	case stopped:
		return c.wait(r, n, NeedUnknown, why)
	}
	_, err = e.settle(c, r, n, s, pending{stuck: why})
	return err
}

// deliver publishes what the stage wrote and completes its node.
func (c *change) deliver(r *Run, n *Node, a *Attempt, out output) error {
	producer := artifacts.Producer{Actor: journal.Executor, Node: n.ID, Attempt: a.ID}
	if out.judged != nil {
		if err := c.event(attemptScope(r, n, a), knowledgeSettled, strings.Join(out.judged.said, "\n")); err != nil {
			return err
		}
	}
	id, err := c.publish(nodeScope(r, n), out.kind, producer, n.Inputs, out.digest, out.size)
	if err != nil {
		return err
	}
	if out.kind == artifacts.Verification {
		if err := c.keepLeft(r, out.left); err != nil {
			return err
		}
		if err := c.keepMacOnly(r, out.macOnly); err != nil {
			return err
		}
		if err := c.keepNamed(r, out.named); err != nil {
			return err
		}
		if err := c.event(runScope(r), checksRan, out.ran); err != nil {
			return err
		}
	}
	if out.opened != "" {
		// Before the run says it opened it: to what reads the journal the request is never closed between.
		if err := c.handOver(r); err != nil {
			return err
		}
		if err := c.once(r, PullOpened, out.opened, PullOpened); err != nil {
			return err
		}
	}
	n.Output = id
	return c.moveNode(r, n, NodeCompleted, "")
}

// complete publishes what the stage wrote and moves the run on. It returns the class to write
// into the task's state when the run was replaced for another one.
func (e *Engine) complete(c *change, r *Run, n *Node, a *Attempt, stage process.Stage, out output, given process.Class, next higher) (process.Class, error) {
	if err := c.deliver(r, n, a, out); err != nil {
		return "", err
	}
	if out.kind == artifacts.Questions {
		rounds, err := c.questionRounds(r.ID, n.Stage)
		if err != nil {
			return "", err
		}
		need := NeedAnswer
		if rounds >= 3 {
			need = NeedCircling
		}
		_, err = e.settle(c, r, n, Situation{Need: need}, pending{questions: out.questions, answers: out.answers})
		return "", err
	}
	// The class of a run with none: it never goes on along its own route.
	if out.kind == artifacts.Classification {
		p := pending{asked: out.asked, reason: out.reason, from: out.kind, higher: next, judged: out.asked}
		if given != "" {
			p.asked, p.reason, p.given = given, "it was set in the task's file while the class was judged", true
		}
		action, err := e.settle(c, r, n, Situation{Need: NeedClass}, p)
		if action == StartNewRun {
			return p.asked, err
		}
		return "", err
	}
	if out.kind == artifacts.Refusal {
		_, err := e.settle(c, r, n, Situation{Need: NeedHooks}, pending{})
		return "", err
	}
	// In a run that repairs, what a review found goes into the ledger and advance acts on it.
	if r.Route.HasReReview() {
		if err := c.record(r, n, out.kind); err != nil {
			return "", err
		}
		out.notPassed = out.notPassed && out.kind != artifacts.Review
		if out.judged != nil {
			if err := cmp.Or(c.keepUnsound(r, n, out.judged.unsound), c.settleFindings(r, n, out.judged)); err != nil {
				return "", err
			}
		}
	}
	// Whatever the stage is called, one that verifies or reviews says whether the run may go on.
	if out.notPassed {
		need := NeedVerification
		if out.kind == artifacts.Review {
			need = NeedReview
		}
		_, err := e.settle(c, r, n, Situation{Need: need}, pending{})
		return "", err
	}
	if out.findings > 0 {
		if sent, err := c.replan(r, n); sent || err != nil {
			return "", err
		}
	}
	if out.asked != "" && out.asked != r.Class {
		action, err := e.settle(c, r, n, Situation{Need: NeedClass}, pending{asked: out.asked, reason: out.reason, from: out.kind, higher: next})
		if action == StartNewRun {
			return out.asked, err
		}
		return "", err
	}
	if waits, err := e.notReady(c, r, n, stage, out); waits || err != nil {
		return "", err
	}
	return "", e.advance(c, r, n)
}

// questionRounds counts how often a stage of a run has stopped to ask.
func (c *change) questionRounds(run, stage string) (rounds int, err error) {
	list, err := c.Nodes(run)
	if err != nil {
		return 0, err
	}
	for _, n := range list {
		if n.Stage != stage || n.Output == "" {
			continue
		}
		out, err := c.Artifact(n.Output)
		if err != nil {
			return 0, err
		}
		if out.Kind == artifacts.Questions {
			rounds++
		}
	}
	return rounds, nil
}
