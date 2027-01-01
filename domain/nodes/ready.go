package nodes

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
)

// Work is ready when its tests are proven and the records of the stages before its verification are
// all there. Here is what a verification is asked, what stops a run that lacks a record, and how the
// task's file is told and told back.

const (
	// runProven is not "run.ready": that is what a run that waits for a place says.
	runProven, runNotReady                = "run.proven", "run.not_ready"
	taskReady, taskNotReady, taskReopened = "task.ready", "task.not_ready", "task.reopened"
)

// riskDocuments are the kinds whose last one in a chain of runs may name the tests of what can break.
var riskDocuments = []artifacts.Kind{
	artifacts.Brief, artifacts.Discovery, artifacts.Design, artifacts.Specification, artifacts.Plan, artifacts.Change,
}

// Evidence is what the verification of a run is asked to prove of the tests, nil for nothing: a
// hotfix and a task of T2 or above are asked.
func (e *Engine) Evidence(ctx context.Context, run string) (*artifacts.Evidence, error) {
	var r Run
	var documents []artifacts.Envelope
	asked := false
	err := e.Store.Read(ctx, func(tx Tx) (err error) {
		if r, err = tx.Run(run); err != nil {
			return err
		}
		if asked = r.Route.Depth == process.Hotfix || r.Class >= process.T2; !asked {
			return nil
		}
		steps, err := (&change{Tx: tx}).history(&r)
		if err != nil {
			return err
		}
		for _, kind := range riskDocuments {
			last := steps.last(kind)
			if kind == artifacts.Brief {
				if last, err = tx.Artifact(r.Brief); err != nil {
					return err
				}
			}
			if last.ID != "" {
				documents = append(documents, last)
			}
		}
		return nil
	})
	if err != nil || !asked {
		return nil, err
	}
	explained, err := e.explainedBefore(ctx, r)
	if err != nil {
		return nil, err
	}
	out := &artifacts.Evidence{Hotfix: r.Route.Depth == process.Hotfix}
	for _, d := range documents {
		text, err := e.Content.Get(ctx, d.Digest)
		if err != nil {
			return nil, err
		}
		// The patch of a change is no document: only its report is read.
		if d.Kind == artifacts.Change {
			made, err := artifacts.ParseChange(text)
			if err != nil {
				return nil, err
			}
			text, out.Skips = []byte(made.Summary), artifacts.Skips(made.Summary)
		}
		paths, _ := artifacts.RiskTable(text)
		for _, p := range paths {
			if !slices.Contains(out.Tests, p) {
				out.Tests = append(out.Tests, p)
			}
		}
	}
	// A test explained before the conflict stays explained, and the run's own word of it wins.
	for _, s := range explained {
		if !slices.ContainsFunc(out.Skips, func(x artifacts.Skip) bool { return x.Path == s.Path }) {
			out.Skips = append(out.Skips, s)
		}
	}
	return out, nil
}

// explainedBefore are the tests that the runs whose conflicts r takes up said were not seen red, each by
// the last change of that run, the newest run first.
func (e *Engine) explainedBefore(ctx context.Context, r Run) (out []artifacts.Skip, err error) {
	var written []artifacts.Envelope
	err = e.Store.Read(ctx, func(tx Tx) error {
		before, err := resolved(tx, r)
		if err != nil || len(before) == 0 {
			return err
		}
		steps, err := (&change{Tx: tx}).history(&r)
		if err != nil {
			return err
		}
		for _, run := range before {
			if at := steps.wrote(run.ID); at >= 0 {
				written = append(written, steps[at].made)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, a := range written {
		text, err := e.Content.Get(ctx, a.Digest)
		if err != nil {
			return nil, err
		}
		made, err := artifacts.ParseChange(text)
		if err != nil {
			return nil, err
		}
		out = append(out, artifacts.Skips(made.Summary)...)
	}
	return out, nil
}

// last is the newest result of a kind, or the zero envelope.
func (h history) last(kind artifacts.Kind) artifacts.Envelope {
	for _, s := range slices.Backward(h) {
		if s.made.Kind == kind {
			return s.made
		}
	}
	return artifacts.Envelope{}
}

// asksEvidence reports whether a route's verification asks evidence: a run begun before Reel asked
// it goes on as it did.
func asksEvidence(r process.Route) bool {
	return slices.ContainsFunc(r.Stages, func(s process.Stage) bool { return s.Evidence })
}

// notReady stops a run whose verification passed while a record is lacking or a document its change
// binds was not given, or sends the change back to read it. It records that the work is proven only
// with neither.
func (e *Engine) notReady(c *change, r *Run, n *Node, stage process.Stage, out output) (bool, error) {
	if out.kind != artifacts.Verification {
		return false, nil
	}
	if waits, err := e.waitsUnproven(c, r, n, out); waits || err != nil {
		return waits, err
	}
	if !stage.Evidence && !stage.Knowledge {
		return false, nil
	}
	proven := false
	var lines []string
	if stage.Evidence {
		content, err := c.content.Get(c.ctx, out.digest)
		if err != nil {
			return false, err
		}
		// Where Reel checked nothing itself, the records are asked as after checks that passed.
		if checks := artifacts.ChecksOf(content); checks == "passed" || checks == "none" {
			proven = true
			if lines, err = c.missing(r, stage); err != nil {
				return false, err
			}
		}
	}
	if stage.Knowledge {
		sent, unread, err := e.readKnowledge(c, r, n, out.binding, lines)
		if sent || err != nil {
			return sent, err
		}
		lines = append(lines, unread...)
	}
	if len(lines) == 0 {
		if !proven {
			return false, nil
		}
		return false, c.event(runScope(r), runProven, "")
	}
	what := strings.Join(lines, "; ")
	if err := c.event(runScope(r), runNotReady, what); err != nil {
		return false, err
	}
	return true, c.wait(r, n, NeedVerification, "not ready: "+what)
}

// missing are the records a run lacks at the verification of the stage at, each with the stage that
// gives it. The route and the guard of findings lead nowhere with one lacking: this is the last lock.
func (c *change) missing(r *Run, at process.Stage) (out []string, err error) {
	gives := func(stage, what string) { out = append(out, what+": the stage "+stage+" gives this") }
	list, err := ledger(c, *r, nil)
	if err != nil {
		return nil, err
	}
	for _, f := range list {
		if f.Blocks() {
			gives(process.ReReview, "the "+f.Severity+" "+f.ID+" is not closed")
		}
	}
	steps, err := c.history(r)
	if err != nil {
		return nil, err
	}
	stages := r.Route.Stages
	_, end := r.Route.Stage(at.Name)
	stages = stages[:max(end, 0)]
	wrote := slices.IndexFunc(stages, func(s process.Stage) bool { return s.Output == artifacts.Change })
	now := steps.last(artifacts.Change)
	resolves, err := Resolves(c, *r)
	if err != nil {
		return nil, err
	}
	// A resolution is read in its own run, in every route.
	seen := steps
	if resolves {
		seen = steps.of(r.ID)
	}
	if wrote >= 0 && now.ID != "" && (resolves || slices.ContainsFunc(stages[wrote+1:], func(s process.Stage) bool { return s.Output == artifacts.Review })) {
		_, moved, err := c.unread(seen, now, true)
		if err != nil {
			return nil, err
		}
		if moved {
			gives(process.ReReview, "the change as it is now was not reviewed")
		}
	}
	runs, err := chain(c, *r)
	if err != nil {
		return nil, err
	}
	unchecked := false
	for _, run := range runs {
		events, err := c.RunEvents(EventFilter{Run: run.ID, Types: []string{planUnchecked}, Limit: 1})
		if err != nil {
			return nil, err
		}
		unchecked = unchecked || len(events) > 0
	}
	for _, s := range stages {
		// What an earlier run left is not made again, but a review counts by its stage alone.
		done := slices.ContainsFunc(steps, func(x step) bool {
			return x.made.Kind == s.Output && (x.Stage == s.Name || s.Output != artifacts.Review && x.Run != r.ID)
		})
		if !done && !(s.Output == artifacts.PlanCheck && unchecked) {
			gives(s.Name, "there is no "+string(s.Output)+" of the stage "+s.Name)
		}
	}
	if r.Route.Gated() {
		yes, err := c.approved(r)
		if err != nil {
			return nil, err
		}
		if !yes {
			what := "design as it is"
			if r.Class == process.T4 {
				what = "specification, the alternatives and the design as they are"
			}
			out = append(out, "nobody said yes to the "+what+" now: the gate of the design gives this")
		}
	}
	return out, nil
}

// waitsUnready says that a run stopped at a verification that passed lacks a record or a reading:
// no further repair brings one, so the run waits for a person whoever decides.
func (c *change) waitsUnready(stage process.Stage, n *Node, s *Situation) (bool, error) {
	if !stage.Evidence && !stage.Knowledge || n.Output == "" {
		return false, nil
	}
	a, err := c.Artifact(n.Output)
	if err != nil || a.Kind != artifacts.Verification {
		return false, err
	}
	content, err := c.content.Get(c.ctx, a.Digest)
	if err != nil || artifacts.DidNotPass(a.Kind, content) {
		return false, err
	}
	s.Repairable, s.RepairsLeft = true, false
	return true, nil
}

// proofLine is a line of a test that is not proved.
var proofLine = regexp.MustCompile(`^(risk|bug) test: (.*?): fail \((.*)\)$`)

// stillRed says what is red after repair k as it was before. A check is told by its name, with Jig's
// words; a test that is not proved by its whole line, and what it lacks is no expectation to update.
func stillRed(now, before []string, k int) string {
	checks := func(lines []string) []string {
		return slices.DeleteFunc(slices.Clone(lines), proofLine.MatchString)
	}
	var out []string
	if red := redSignature(checks(now)); red != "" && red == redSignature(checks(before)) {
		out = append(out, fmt.Sprintf("%s is red again after repair %d. If the failing test is outside your change and asserts what your change altered on purpose, update that expectation in this repair; otherwise the fix missed the cause — read the failure again from its first line.", red, k))
	}
	for _, line := range now {
		m := proofLine.FindStringSubmatch(line)
		if m == nil || !slices.Contains(before, line) {
			continue
		}
		must := "fail without the change's code, or the change report says under ## Tests not seen red first why it cannot"
		// A test refused at its run with the change lacks a pass, not a red.
		if m[1] == "bug" || strings.HasPrefix(m[3], "it does not pass run by itself") {
			must = "pass run by itself"
			if m[1] == "risk" {
				must += ", or the change report says under ## Tests not seen red first why it cannot"
			}
		}
		out = append(out, fmt.Sprintf("%s is still not proved after repair %d: %s. The test has to %s.", m[2], k, m[3], must))
	}
	return strings.Join(out, " ")
}

// evidenceNotes are what a pull request says of the tests, by the last verification of a run's chain.
func (c *change) evidenceNotes(r *Run) ([]string, error) {
	steps, err := c.history(r)
	if err != nil {
		return nil, err
	}
	last := steps.last(artifacts.Verification)
	if last.ID == "" {
		return nil, nil
	}
	content, err := c.content.Get(c.ctx, last.Digest)
	return artifacts.EvidenceNotes(content), err
}

// signReady writes "ready" into the file of a proven run's task, once and with no second try: the
// close after the merge writes all of it later. Only a task Reel will close itself is marked, so that
// none is left ready for good: the autopilot merges it, and no later run has the task.
func (e *Engine) signReady(ctx context.Context, run string) error {
	var r Run
	var root string
	err := e.Store.Read(ctx, func(tx Tx) (err error) {
		if r, err = tx.Run(run); err != nil || r.Status.Finished() || !r.Mode.Autopilot() || r.Reach != reach.Merge {
			return err
		}
		if _, at := r.Route.Stage(process.Ship); at < 0 {
			return nil
		}
		said, err := tx.RunEvents(EventFilter{Run: run, Types: []string{runProven, taskReady, taskNotReady}})
		if err != nil || len(said) == 0 || slices.ContainsFunc(said, func(ev journal.Event) bool { return ev.Type != runProven }) {
			return err
		}
		runs, err := tx.Runs(RunFilter{Project: r.Project, Task: r.Task})
		if err != nil || runs[len(runs)-1].ID != run {
			return err
		}
		// The mark of a run whose conflict this one resolves stands for this work too.
		before, err := resolved(tx, r)
		if err != nil {
			return err
		}
		for _, old := range before {
			said, err := tx.RunEvents(EventFilter{Run: old.ID, Types: []string{taskReady, taskReopened}, Limit: 1})
			if err != nil || len(said) == 1 && said[0].Type == taskReady {
				return err
			}
		}
		p, err := tx.Project(r.Project)
		root = p.Path
		return err
	})
	if err != nil || root == "" {
		return err
	}
	kind, why := taskReady, ""
	switch err := e.Tasks.Ready(root, r.Task); {
	case errors.Is(err, ErrRefused):
		kind, why = taskNotReady, err.Error()
	// Any other error may name a path of the person's, which the journal does not keep.
	case errors.Is(err, ErrNotFound):
		kind, why = taskNotReady, "the task is not there"
	case err != nil:
		kind, why = taskNotReady, "the task's file could not be written"
	}
	return e.once(ctx, run, kind, why, taskReady, taskNotReady)
}

// signUnfinished writes what a daemon that stopped did not.
func (e *Engine) signUnfinished(ctx context.Context) error {
	var unfinished []string
	if err := e.Store.Read(ctx, func(tx Tx) error {
		for _, status := range []RunStatus{RunRunning, RunWaiting, RunReady} {
			runs, err := tx.Runs(RunFilter{Status: status})
			if err != nil {
				return err
			}
			for _, r := range runs {
				unfinished = append(unfinished, r.ID)
			}
		}
		return nil
	}); err != nil {
		return err
	}
	for _, run := range unfinished {
		if err := e.signReady(ctx, run); err != nil {
			return err
		}
	}
	return nil
}

// takenBack reports whether the task of a run is still marked ready for work that will not be merged.
// A run that was replaced is answered for by the run that replaced it last, which is given back, and
// one whose conflict is taken up by the run that resolves it, unless that one sent nothing.
func takenBack(tx Tx, r Run) (open bool, last Run, err error) {
	said := func(run string) (func(string) bool, error) {
		events, err := tx.RunEvents(EventFilter{Run: run, Types: []string{taskReady, taskReopened, TaskClosed, TaskLeftOpen}})
		return func(kind string) bool {
			return slices.ContainsFunc(events, func(ev journal.Event) bool { return ev.Type == kind })
		}, err
	}
	// Asked first: every finished run is asked about at every turn, and few were ever marked.
	of, err := said(r.ID)
	if err != nil || !of(taskReady) || of(taskReopened) {
		return false, r, err
	}
	for last = r; ; {
		if last.Status == RunSuperseded {
			next, err := Successor(tx, last)
			if err != nil || next == "" {
				return false, last, err
			}
			if last, err = tx.Run(next); err != nil {
				return false, last, err
			}
			continue
		}
		next, found, err := resolving(tx, last)
		if err != nil {
			return false, last, err
		}
		if !found {
			break
		}
		last = next
	}
	end, err := said(last.ID)
	// A last run that marked the task itself answers for it itself.
	if err != nil || last.ID != r.ID && end(taskReady) || end(TaskClosed) || end(TaskLeftOpen) {
		return false, last, err
	}
	// One that is looked at again waits to be merged once more.
	pull, err := PullOf(tx, last.ID)
	return last.Status == RunFailed || last.Status == RunCancelled || last.Status.Finished() && pull.Left, last, err
}

// Unready are the runs whose task is to be taken back from ready.
func (e *Engine) Unready(ctx context.Context) (out []string, err error) {
	err = e.Store.Read(ctx, func(tx Tx) error {
		for _, status := range []RunStatus{RunCompleted, RunFailed, RunCancelled, RunSuperseded} {
			runs, err := connectedRuns(tx, RunFilter{Status: status})
			if err != nil {
				return err
			}
			for _, r := range runs {
				open, _, err := takenBack(tx, r)
				if err != nil {
					return err
				}
				if open {
					out = append(out, r.ID)
				}
			}
		}
		return nil
	})
	return out, err
}

// ReopenTask makes the task of such a run active again, or says why its file stays as it is. An error
// says that it is to be tried again.
func (e *Engine) ReopenTask(ctx context.Context, run string) error {
	var r Run
	var root string
	open, later := false, false
	err := e.Store.Read(ctx, func(tx Tx) (err error) {
		if r, err = tx.Run(run); err != nil || !r.Status.Finished() {
			return err
		}
		var last Run
		if open, last, err = takenBack(tx, r); err != nil || !open {
			return err
		}
		runs, err := tx.Runs(RunFilter{Project: r.Project, Task: r.Task})
		if err != nil {
			return err
		}
		counted, err := LastCounted(tx, runs)
		if err != nil {
			return err
		}
		at := func(id string) int { return slices.IndexFunc(runs, func(o Run) bool { return o.ID == id }) }
		later = at(counted.ID) > at(last.ID)
		p, err := tx.Project(r.Project)
		root = p.Path
		return err
	})
	if err != nil || !open {
		return err
	}
	why := ""
	if later {
		why = "the task has a later run"
	} else {
		switch err := e.Tasks.Reopen(root, r.Task); {
		case errors.Is(err, ErrNotFound):
			why = "the task is not there"
		case errors.Is(err, ErrRefused):
			why = err.Error()
		case err != nil:
			return err
		}
	}
	return e.once(ctx, run, taskReopened, why, taskReopened)
}
