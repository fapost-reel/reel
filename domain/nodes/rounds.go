package nodes

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/process"
)

// A run whose route has a reader of repairs goes in rounds: its readers read, a P0 or a P1 is sent
// back to the stage that wrote the change, and what was repaired is read again. Here is where such a
// run goes, what it records and what its stages are told. A run without one goes as it always did.

// step is a node of a chain that ended with an output.
type step struct {
	Node
	made artifacts.Envelope
}

type history []step

// history are the nodes of the run's chain that have an output, in order.
func (c *change) history(r *Run) (out history, err error) {
	runs, err := chain(c, *r)
	if err != nil {
		return nil, err
	}
	for _, run := range runs {
		list, err := c.Nodes(run.ID)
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
			out = append(out, step{n, a})
		}
	}
	return out, nil
}

// of are the steps of one run.
func (h history) of(run string) history {
	return slices.DeleteFunc(slices.Clone(h), func(s step) bool { return s.Run != run })
}

// wrote is the place of the run's last node that wrote a change, or -1.
func (h history) wrote(run string) int {
	for i, s := range slices.Backward(h) {
		if s.Run == run && s.made.Kind == artifacts.Change {
			return i
		}
	}
	return -1
}

// changeOf is the content of a change artifact.
func (c *change) changeOf(a artifacts.Envelope) (artifacts.ChangeContent, error) {
	content, err := c.content.Get(c.ctx, a.Digest)
	if err != nil {
		return artifacts.ChangeContent{}, err
	}
	return artifacts.ParseChange(content)
}

// inputsOf are a node's inputs of a kind, in order.
func (c *change) inputsOf(n Node, kind artifacts.Kind) (out []artifacts.Envelope, err error) {
	for _, id := range n.Inputs {
		a, err := c.Artifact(id)
		if err != nil {
			return nil, err
		}
		if a.Kind == kind {
			out = append(out, a)
		}
	}
	return out, nil
}

// reads are the changes that were read, each once, in the order they were first read. A reader that
// is given two reads the last.
func (c *change) reads(steps history) (out []artifacts.Envelope, err error) {
	for _, s := range steps {
		if s.made.Kind != artifacts.Review {
			continue
		}
		given, err := c.inputsOf(s.Node, artifacts.Change)
		if err != nil {
			return nil, err
		}
		if len(given) == 0 {
			continue
		}
		a := given[len(given)-1]
		out = append(slices.DeleteFunc(out, func(x artifacts.Envelope) bool { return x.ID == a.ID }), a)
	}
	return out, nil
}

// move creates the node that comes after n, sends the change back, waits, or completes the run.
func (e *Engine) move(c *change, r *Run, n *Node) error {
	steps, err := c.history(r)
	if err != nil {
		return err
	}
	list, err := ledger(c, *r, nil)
	if err != nil {
		return err
	}
	// What the runs this one continues have read, it has.
	own, err := ownRuns(c, *r)
	if err != nil {
		return err
	}
	read := func(name string) bool {
		return slices.ContainsFunc(steps, func(s step) bool {
			return own[s.Run] && s.made.Kind == artifacts.Review && s.Stage == name
		})
	}
	reviewed := slices.ContainsFunc(steps, func(s step) bool { return own[s.Run] && s.made.Kind == artifacts.Review })
	reader := func(s process.Stage) bool { return s.Output == artifacts.Review }
	stages := r.Route.Stages
	_, at := r.Route.Stage(n.Stage)
	wrote := steps.wrote(r.ID)
	if wrote >= 0 && (steps[wrote].ID == n.ID || n.Stage == process.ReReview) {
		// The route goes on from the stage that wrote what there is now.
		_, at = r.Route.Stage(steps[wrote].Stage)
	}
	// A stage before the change that ran again, as a conversation asks, has it written again along the
	// route: what was found in the old one stays in the ledger and holds no repair past the plan.
	if wrote >= 0 {
		if _, written := r.Route.Stage(steps[wrote].Stage); at < written {
			wrote = -1
		}
	}
	if wrote >= 0 && steps[wrote].ID == n.ID {
		resolves, err := Resolves(c, *r)
		if err != nil {
			return err
		}
		seen := steps
		// A resolution is read whatever the class and whatever was read before it, which was another change.
		if resolves {
			seen = steps.of(r.ID)
		}
		before := slices.ContainsFunc(steps[:wrote], func(s step) bool { return own[s.Run] && s.made.Kind == artifacts.Review })
		if resolves || before || blocking(list) && !slices.ContainsFunc(stages, reader) {
			last, moved, err := c.unread(seen, steps[wrote].made, asksEvidence(r.Route))
			if err != nil {
				return err
			}
			// What the writer of a resolution names as lost is judged, be the change the one that was read.
			if moved || resolves && slices.ContainsFunc(list, func(f Finding) bool { return f.FoundBy == foundByCount && f.Status == FindingFixed }) {
				return c.enter(r, r.Route.ReReview, last)
			}
		}
	}
	nodes, err := c.Nodes(r.ID)
	if err != nil {
		return err
	}
	// A plan is read once, and what a reader has read the reader of a repair reads for it.
	for at+1 < len(stages) && (stages[at+1].Output == artifacts.PlanCheck && slices.ContainsFunc(nodes, func(x Node) bool { return x.Stage == stages[at+1].Name && x.Status != NodeCancelled }) ||
		reader(stages[at+1]) && read(stages[at+1].Name)) {
		at++
	}
	end := at+1 >= len(stages)
	// The next reader reads also after a P0 or a P1.
	if !end && reader(stages[at+1]) {
		return e.next(c, r, n, stages[at+1], "")
	}
	// The one guard: nothing goes past a P0 or a P1, unless a reader of a new run is still to come.
	if blocking(list) && (wrote >= 0 || end) && (reviewed || !slices.ContainsFunc(stages[at+1:], reader)) {
		return e.hold(c, r, n, steps)
	}
	if end || stages[at+1].ActsOutside {
		for _, f := range list {
			if f.Minor() && f.Status == FindingOpen {
				f.Status = FindingDeferred
				if _, err := c.keep(nodeScope(r, n), journal.Reel, f); err != nil {
					return err
				}
			}
		}
	}
	if end {
		return c.completed(r)
	}
	return e.next(c, r, n, stages[at+1], "")
}

// unread reports whether a change is another than the one read last, whose artifact it names. With
// skips, so is one that says of other tests, or otherwise, why they were not seen red.
func (c *change) unread(steps history, now artifacts.Envelope, skips bool) (last string, moved bool, err error) {
	reads, err := c.reads(steps)
	if err != nil || len(reads) == 0 {
		return "", true, err
	}
	was, err := c.changeOf(reads[len(reads)-1])
	if err != nil {
		return "", false, err
	}
	is, err := c.changeOf(now)
	moved = !sameChange(was, is) || skips && artifacts.SkipsText(was.Summary) != artifacts.SkipsText(is.Summary)
	return reads[len(reads)-1].ID, moved, err
}

// hold is the stop at a P0 or a P1: Decide says whether Reel repairs it itself.
func (e *Engine) hold(c *change, r *Run, n *Node, steps history) error {
	repairs, err := c.repairs(r)
	if err != nil {
		return err
	}
	signs, err := c.stuckSigns(r, n, steps, repairs)
	if err != nil {
		return err
	}
	p := pending{signs: signs}
	if len(signs) > 0 {
		p.stuck = signs[0]
	}
	_, err = e.settle(c, r, n, Situation{Need: NeedReview, RepairsLeft: repairable(r, steps, repairs)}, p)
	return err
}

// repairable reports whether there is a change of the run to repair and a repair left for it.
func repairable(r *Run, steps history, repairs []Decision) bool {
	return steps.wrote(r.ID) >= 0 && len(repairs) < RepairLimit
}

// checkFacts says whether a verification that did not pass, or a refusal of the project's scripts,
// is repaired: what Reel ran itself, on a route whose repairs are read again. What was blocked is not
// the change's to mend, and what a stage that acts outside was refused may only be "not now". why is
// what a person is told where no repair is made and more is known than that it did not pass.
func (c *change) checkFacts(r *Run, n *Node, s *Situation) (why string, err error) {
	stage, _ := r.Route.Stage(n.Stage)
	// First, whoever ran the checks and whatever the route: what is not proven here is no fault to repair.
	if why, err := c.unproven(n, s); why != "" || err != nil {
		return why, err
	}
	if unready, err := c.waitsUnready(stage, n, s); unready || err != nil {
		return "", err
	}
	if !stage.Checks && !stage.Hooks || !r.Route.HasReReview() || n.Output == "" {
		return "", nil
	}
	a, err := c.Artifact(n.Output)
	if err != nil || !(stage.Checks && a.Kind == artifacts.Verification || stage.Hooks && a.Kind == artifacts.Refusal) {
		return "", err
	}
	content, err := c.content.Get(c.ctx, a.Digest)
	if err != nil {
		return "", err
	}
	checks := artifacts.ChecksOf(content)
	if checks == "" {
		return "", nil
	}
	steps, err := c.history(r)
	if err != nil {
		return "", err
	}
	repairs, err := c.repairs(r)
	if err != nil {
		return "", err
	}
	s.Repairable, s.RepairsLeft = true, checks != "blocked" && !stage.ActsOutside && repairable(r, steps, repairs)
	// The word of an author is of the red they saw, and says nothing of what blocks the checks now.
	if a.Kind == artifacts.Verification && artifacts.DidNotPass(a.Kind, content) && checks != "blocked" {
		reason, sent, err := c.nothingToRepair(r, steps)
		if err != nil {
			return "", err
		}
		if reason != "" {
			before, err := c.content.Get(c.ctx, sent.Digest)
			if err != nil {
				return "", err
			}
			if red, another := redNow(before, content); !another {
				s.RepairsLeft = false
				return nothingHere + strings.TrimRight(cutTo(reason, ignoredLimit), ".") + ". Red now: " + strings.TrimRight(cutTo(red, ignoredLimit), ".") + notEachTest, nil
			}
		}
	}
	// Beside a fault of the change it would hide what is still to mend.
	if checks == "blocked" {
		why = strings.TrimSpace(strings.Join(artifacts.OldRed(content), "; ") + " " + artifacts.PortAdvice(content))
		why = cmp.Or(why, cutTo(strings.Join(artifacts.BlockedChecks(content), "; "), ignoredLimit))
	}
	return why, nil
}

// nothingHere begins the reason of a run whose author found nothing to repair.
const nothingHere = "the author says there is nothing to repair: "

// notEachTest ends it: the word was of the red before, and redNow may not see that another test failed.
const notEachTest = ". The author said it of the red before. Reel compares the checks, and packages and files where it can read their names, but not each test, so this may be another red: see the output."

// unprovenHere begins the reason of a run that waits for what could not be proven here.
const unprovenHere = "not proven here: "

// unproven is why a run waits at a verification of work that could not be proven here, "" for any other stop.
// No repair brings the proof, so the run waits for a person.
func (c *change) unproven(n *Node, s *Situation) (string, error) {
	if s.Need != NeedVerification || n.Output == "" {
		return "", nil
	}
	a, err := c.Artifact(n.Output)
	if err != nil || a.Kind != artifacts.Verification {
		return "", err
	}
	content, err := c.content.Get(c.ctx, a.Digest)
	if err != nil {
		return "", err
	}
	var said []string
	for _, u := range artifacts.UnprovenOf(content) {
		said = append(said, u.What+": "+u.Why)
	}
	// Where only checks of the pull request are open, the stop is for something else.
	if len(said) == 0 {
		return "", nil
	}
	s.Repairable, s.RepairsLeft = true, false
	why := unprovenHere + strings.TrimRight(cutTo(strings.Join(said, "; "), ignoredLimit), ".") + "."
	return strings.TrimSpace(why + " " + artifacts.Advice(content)), nil
}

// redNow is what a verification calls red, and whether another red is in it than in the one before: a line of
// a check, with its note, a criterion, or a package or file its output names. An output cut only now may hide
// one. It does not compare each test or what it wrote: each runner writes those its own way, and anew.
func redNow(before, now []byte) (string, bool) {
	faults := func(content []byte) (red, all []string, cut bool) {
		red = slices.Concat(artifacts.RedChecks(content), artifacts.BrokenOf(content))
		names, cut := artifacts.FailedOrAside(content)
		return red, slices.Concat(red, names), cut
	}
	_, was, wasCut := faults(before)
	red, all, cut := faults(now)
	return strings.Join(red, "; "), len(red) == 0 || cut && !wasCut || slices.ContainsFunc(all, func(l string) bool { return !slices.Contains(was, l) })
}

// nothingToRepair is the reason the author of the run's last change gave for having nothing to repair,
// "" unless a verification sent them back, which is sent, and they left the tree as the change before had it.
func (c *change) nothingToRepair(r *Run, steps history) (reason string, sent artifacts.Envelope, err error) {
	at := steps.wrote(r.ID)
	if at < 0 {
		return "", sent, nil
	}
	now, err := c.changeOf(steps[at].made)
	if err != nil {
		return "", sent, err
	}
	if reason = artifacts.NothingToRepair(now.Summary); reason == "" {
		return "", sent, nil
	}
	given, err := c.inputsOf(steps[at].Node, artifacts.Verification)
	if err != nil || len(given) == 0 {
		return "", sent, err
	}
	first, changed, err := c.treeChanged(steps[:at], now)
	if first || changed {
		return "", sent, err
	}
	return reason, given[len(given)-1], nil
}

// treeChanged compares the tree of a change with that of the change before it; first says that there is none.
func (c *change) treeChanged(before history, now artifacts.ChangeContent) (first, changed bool, err error) {
	for _, s := range slices.Backward(before) {
		if s.made.Kind != artifacts.Change {
			continue
		}
		was, err := c.changeOf(s.made)
		return false, was.Tree != now.Tree, err
	}
	return true, true, nil
}

// checkSigns are the signs at a verification that did not pass.
func (c *change) checkSigns(r *Run, n *Node) ([]string, error) {
	steps, err := c.history(r)
	if err != nil {
		return nil, err
	}
	repairs, err := c.repairs(r)
	if err != nil {
		return nil, err
	}
	return c.stuckSigns(r, n, steps, repairs)
}

// stuckSigns journals what shows that the repairs go round in circles and returns it.
func (c *change) stuckSigns(r *Run, n *Node, steps history, repairs []Decision) ([]string, error) {
	// An author who left the tree alone and said why made no repair that could miss.
	if reason, _, err := c.nothingToRepair(r, steps); reason != "" || err != nil {
		return nil, err
	}
	signs, err := c.signs(r, steps, repairs)
	if err != nil {
		return nil, err
	}
	again, err := c.redAgain(n, steps, repairs)
	if err != nil {
		return nil, err
	}
	if again != "" {
		signs = append(signs, again)
	}
	for _, sign := range signs {
		if err := c.event(runScope(r), "run.stuck", sign); err != nil {
			return nil, err
		}
	}
	return signs, nil
}

// redLines are the failed checks and scripts of a step that is a verification or a refusal, none for
// any other.
func (c *change) redLines(a artifacts.Envelope) ([]string, error) {
	if a.Kind != artifacts.Verification && a.Kind != artifacts.Refusal {
		return nil, nil
	}
	content, err := c.content.Get(c.ctx, a.Digest)
	return artifacts.RedChecks(content), err
}

// redSignature names the failed checks as Jig does: each once, in order, without what follows "fail"
// and with numbers taken out.
func redSignature(lines []string) string {
	var out []string
	for _, line := range lines {
		name, _, _ := strings.Cut(line, ": fail")
		out = append(out, digitRun.ReplaceAllString(name+": fail", "#"))
	}
	slices.Sort(out)
	return strings.Join(slices.Compact(out), "; ")
}

// redAgain is Jig's sign that the checks of the verification at n are red as they were before the
// last repair, or "".
func (c *change) redAgain(n *Node, steps history, repairs []Decision) (string, error) {
	k := len(repairs)
	now := slices.IndexFunc(steps, func(s step) bool { return s.ID == n.ID })
	if k == 0 || now < 0 {
		return "", nil
	}
	// The checks were green when the change was sent back to read, so nothing is red "again".
	if forReading(repairs[k-1]) {
		return "", nil
	}
	lines, err := c.redLines(steps[now].made)
	if err != nil || len(lines) == 0 {
		return "", err
	}
	for i := slices.IndexFunc(steps, func(s step) bool { return s.ID == repairs[k-1].Node }); i >= 0; i-- {
		before, err := c.redLines(steps[i].made)
		if err != nil || len(before) == 0 {
			if err != nil {
				return "", err
			}
			continue
		}
		return stillRed(lines, before, k), nil
	}
	return "", nil
}

// repair sends the change back for the P0 and P1 that stand, for a verification that did not pass
// or for a script that refused. A refused consolidation first tries itself, since a record in the
// knowledge is what is most often missing.
func (e *Engine) repair(c *change, r *Run, n *Node, need Need, signs []string) error {
	steps, err := c.history(r)
	if err != nil {
		return err
	}
	question, what := "The review found a P0 or a P1. Repair it?", ""
	var refusal artifacts.Envelope
	if need == NeedVerification || need == NeedHooks {
		a, err := c.Artifact(n.Output)
		if err != nil {
			return err
		}
		red, err := c.redLines(a)
		if err != nil {
			return err
		}
		question, what = "The verification did not pass. Repair it?", cmp.Or(strings.Join(red, "; "), "the verification did not pass")
		if need == NeedHooks {
			refusal = a
			question, what = "A script of the project refused. Repair it?", cmp.Or(strings.Join(red, "; "), "a script of the project refused")
		}
	} else {
		list, err := ledger(c, *r, nil)
		if err != nil {
			return err
		}
		var ids []string
		for _, f := range list {
			if f.Blocks() {
				ids = append(ids, f.ID)
			}
		}
		what = strings.Join(ids, ", ")
	}
	c.by = journal.Reel
	if err := c.decide(Decision{Scope: nodeScope(r, n), Kind: "repair", Question: question, Options: []string{"repair", "wait"}, Choice: "repair", Reason: what}); err != nil {
		return err
	}
	if err := c.event(runScope(r), "run.repair", what); err != nil {
		return err
	}
	c.repeats = signs
	if need == NeedHooks {
		if stage, _ := r.Route.Stage(n.Stage); stage.Output == artifacts.Knowledge {
			given, err := c.inputsOf(*n, artifacts.Refusal)
			if err != nil {
				return err
			}
			// In a run that resolves a conflict nobody writes there, so the change goes back at once.
			resolves, err := Resolves(c, *r)
			if err != nil {
				return err
			}
			if len(given) == 0 && !resolves {
				if err := c.newNode(r, stage, append(slices.Clone(n.Inputs), refusal.ID), n.ID); err != nil {
					return err
				}
				return c.goOn(r)
			}
		}
	}
	wrote := steps.wrote(r.ID)
	if wrote < 0 {
		return fmt.Errorf("%w: the run has written no change to repair", ErrRefused)
	}
	return e.sendBack(c, r, n, steps[wrote].made)
}

// sendBack gives the change to a new node of the stage that wrote it: what that stage was given, the
// change and every verification and review of it.
func (e *Engine) sendBack(c *change, r *Run, from *Node, changed artifacts.Envelope) error {
	wrote, err := c.Node(changed.Producer.Node)
	if err != nil {
		return err
	}
	var inputs, readBefore []string
	for _, id := range wrote.Inputs {
		a, err := c.Artifact(id)
		if err != nil {
			return err
		}
		// Those of an earlier round are out of date.
		switch a.Kind {
		case artifacts.Review:
			readBefore = append(readBefore, id)
		case artifacts.Change, artifacts.Verification, artifacts.Findings, artifacts.Refusal:
		default:
			inputs = append(inputs, id)
		}
	}
	inputs = append(inputs, changed.ID)
	list, err := c.Nodes(r.ID)
	if err != nil {
		return err
	}
	// A change sent back from a verification that passed is sent for reading. Given among the inputs,
	// that verification would read as one that did not pass.
	reading := false
	if stage, _ := r.Route.Stage(from.Stage); stage.Knowledge && from.Output != "" {
		a, err := c.Artifact(from.Output)
		if err != nil {
			return err
		}
		if reading, err = c.passed(r, a); err != nil {
			return err
		}
		// A run turned free while it waits for what was not proven is sent back for that all the same.
		reading = reading && !StoppedUnproven(*r)
	}
	if reading {
		if c.unreadKnowledge, err = c.notGiven(from); err != nil {
			return err
		}
	}
	reviewed := false
	// This round is what followed the node that wrote the change.
	for _, x := range list[slices.IndexFunc(list, func(x Node) bool { return x.ID == wrote.ID })+1:] {
		if x.Output == "" {
			continue
		}
		a, err := c.Artifact(x.Output)
		if err != nil {
			return err
		}
		if reading {
			passed, err := c.passed(r, a)
			if err != nil {
				return err
			}
			if passed {
				continue
			}
		}
		if a.Kind == artifacts.Verification || a.Kind == artifacts.Review {
			inputs = append(inputs, a.ID)
			reviewed = reviewed || a.Kind == artifacts.Review
		}
	}
	if r.Route.HasReReview() && !reviewed {
		inputs = append(inputs, readBefore...)
	}
	// What refused is told to who is sent back, and no older refusal is.
	if from.Output != "" {
		a, err := c.Artifact(from.Output)
		if err != nil {
			return err
		}
		if a.Kind == artifacts.Refusal {
			inputs = append(inputs, a.ID)
		}
	}
	stage, _ := r.Route.Stage(wrote.Stage)
	if err := c.newNode(r, stage, inputs, from.ID); err != nil {
		return err
	}
	return c.goOn(r)
}

// repairs are the decisions to repair in the run's chain since a person last sent the change back, or
// the run was continued, on a newer commit or to resolve a conflict, which starts a round of its own.
func (c *change) repairs(r *Run) (out []Decision, err error) {
	runs, err := chain(c, *r)
	if err != nil {
		return nil, err
	}
	for _, run := range runs {
		list, err := c.Decisions(run.ID)
		if err != nil {
			return nil, err
		}
		for _, d := range list {
			switch {
			case d.Kind == "rework" && d.By == journal.Person, d.Kind == freshDecision, d.Kind == conflictDecision:
				out = nil
			case d.Kind == "repair":
				out = append(out, d)
			}
		}
	}
	return out, nil
}

// record moves the findings by what a review or a change says.
func (c *change) record(r *Run, n *Node, kind artifacts.Kind) error {
	switch kind {
	case artifacts.Review:
		return c.recordReview(r, n)
	case artifacts.Change:
		if err := c.recordChange(r, n); err != nil {
			return err
		}
		return c.countLosses(r, n)
	}
	return nil
}

func (c *change) recordReview(r *Run, n *Node) error {
	a, err := c.Artifact(n.Output)
	if err != nil {
		return err
	}
	content, err := c.content.Get(c.ctx, a.Digest)
	if err != nil {
		return err
	}
	report, err := artifacts.ParseReview(content)
	if err != nil {
		return err
	}
	if err := c.keepAsked(r, n, content); err != nil {
		return err
	}
	steps, err := c.history(r)
	if err != nil {
		return err
	}
	reads, err := c.reads(steps)
	if err != nil {
		return err
	}
	list, err := ledger(c, *r, nil)
	if err != nil {
		return err
	}
	scope := nodeScope(r, n)
	for _, v := range report.Verdicts {
		i := slices.IndexFunc(list, func(f Finding) bool { return f.ID == v.ID && !f.Minor() })
		if i < 0 {
			continue
		}
		f := list[i]
		// One reader of a round saying it is not repaired holds against another saying it is, and
		// what a person dismissed stays so.
		switch {
		case v.Repaired && f.Status == FindingFixed:
			f.Status = FindingClosed
		case !v.Repaired && (f.Status == FindingFixed || f.Status == FindingClosed):
			f.Status = FindingOpen
		default:
			continue
		}
		f.Reason = v.Evidence
		list[i], err = c.keep(scope, journal.Reel, f)
		if err == nil && f.FoundBy == foundByCount {
			err = c.event(scope, "conflict.judged", cutTo(fmt.Sprintf("%s: repaired: %t: %s", f.ID, v.Repaired, f.Reason), 2*ignoredLimit))
		}
		if err != nil {
			return err
		}
	}
	// Every P0 and P1, and the first minor ones, P2 before P3.
	recorded := make([]bool, len(report.Findings))
	minor, leftOut := 0, 0
	for _, severity := range []string{"P0", "P1", "P2", "P3"} {
		for i, f := range report.Findings {
			switch {
			case f.Severity != severity:
			case severity < "P2":
				recorded[i] = true
			case minor < minorLimit:
				recorded[i], minor = true, minor+1
			default:
				leftOut++
			}
		}
	}
	for i, said := range report.Findings {
		if !recorded[i] {
			continue
		}
		found := Finding{Severity: said.Severity, Where: said.Where, Summary: said.Summary, Status: FindingOpen, FoundBy: "review", Round: len(reads)}
		same := func(f Finding) bool {
			return f.FoundBy != foundByCount && f.Where == said.Where && (said.Where != "-" || f.Summary == said.Summary)
		}
		at := slices.IndexFunc(list, func(f Finding) bool {
			return same(f) && (f.Status == FindingOpen || f.Status == FindingFixed)
		})
		switch {
		case at >= 0:
			was := list[at]
			if !found.Minor() {
				was.Status = FindingOpen
			}
			was.Severity = min(was.Severity, found.Severity)
			if !strings.Contains(was.Summary, found.Summary) {
				was.Summary += "; " + found.Summary
			}
			found = was
		case found.Minor() && slices.ContainsFunc(list, func(f Finding) bool { return f.Minor() && same(f) }):
			continue // settled already
		}
		if found, err = c.keep(scope, journal.Reel, found); err != nil {
			return err
		}
		if at >= 0 {
			list[at] = found
		} else {
			list = append(list, found)
		}
	}
	if leftOut > 0 {
		return c.event(scope, "finding.left_out", fmt.Sprintf("%d more P2 and P3 are not recorded", leftOut))
	}
	return nil
}

// ignoredLimit is how much of a line that moved nothing the journal keeps.
const ignoredLimit = 300

// recordChange reads the lines of the author's report. A change that left the tree as it was has
// fixed nothing, and no word of an author closes a P0 or a P1.
func (c *change) recordChange(r *Run, n *Node) error {
	steps, err := c.history(r)
	if err != nil {
		return err
	}
	at := slices.IndexFunc(steps, func(s step) bool { return s.ID == n.ID })
	now, err := c.changeOf(steps[at].made)
	if err != nil {
		return err
	}
	first, changed, err := c.treeChanged(steps[:at], now)
	if err != nil {
		return err
	}
	list, err := ledger(c, *r, nil)
	if err != nil {
		return err
	}
	scope := nodeScope(r, n)
	lines := artifacts.ParseAuthor(now.Summary)
	ignored, reasons := lines.Ignored, map[string]string{}
	for _, s := range lines.Settled {
		i := slices.IndexFunc(list, func(f Finding) bool { return f.ID == s.ID })
		switch {
		case i >= 0 && !list[i].Minor():
			reasons[s.ID] = s.Reason
			continue
		case i >= 0 && list[i].Status == FindingOpen && (s.Dismissed || changed):
			f := list[i]
			f.Status, f.Reason = FindingDismissed, s.Reason
			if !s.Dismissed {
				f.Status, f.Reason = FindingClosed, "evidence: "+s.Reason
			}
			if list[i], err = c.keep(scope, journal.Reel, f); err != nil {
				return err
			}
			continue
		}
		word := "fixed"
		if s.Dismissed {
			word = "dismissed"
		}
		ignored = append(ignored, "- "+s.ID+" | "+word+" | "+s.Reason)
	}
	for _, line := range ignored {
		if err := c.event(scope, "finding.line_ignored", cutTo(line, ignoredLimit)); err != nil {
			return err
		}
	}
	if changed {
		given, err := c.inputsOf(*n, artifacts.Findings)
		if err != nil {
			return err
		}
		for _, a := range given {
			content, err := c.content.Get(c.ctx, a.Digest)
			if err != nil {
				return err
			}
			entries, err := artifacts.ParseFindings(content)
			if err != nil {
				return err
			}
			for _, f := range list {
				if !f.Minor() && f.Status == FindingOpen && slices.ContainsFunc(entries, func(x artifacts.LedgerEntry) bool { return x.ID == f.ID }) {
					f.Status, f.Reason = FindingFixed, reasons[f.ID]
					if _, err := c.keep(scope, journal.Reel, f); err != nil {
						return err
					}
				}
			}
		}
	}
	if !first {
		return nil
	}
	for _, f := range lines.Noticed[:min(len(lines.Noticed), minorLimit)] {
		noticed := Finding{Severity: f.Severity, Where: f.Where, Summary: f.Summary, Status: FindingDeferred, FoundBy: n.Stage}
		if _, err := c.keep(scope, journal.Reel, noticed); err != nil {
			return err
		}
	}
	return nil
}

// inform adds what review found to the inputs of a node that is to be told it: a writer of the
// change while a P0 or a P1 stands or something repeats, a reader when there is something or it reads
// a repair, and the consolidation when there is something to keep.
func (c *change) inform(r *Run, stage process.Stage, inputs []string) ([]string, error) {
	told := Node{Inputs: inputs}
	if given, err := c.inputsOf(told, artifacts.Findings); err != nil || len(given) > 0 {
		return inputs, err
	}
	if stage.Output != artifacts.Change && stage.Output != artifacts.Review && stage.Output != artifacts.Knowledge {
		return inputs, nil
	}
	steps, err := c.history(r)
	if err != nil {
		return nil, err
	}
	var skip func(Finding) bool
	if wrote := steps.wrote(r.ID); stage.Output == artifacts.Review && wrote >= 0 {
		// The second reader of a round is not led by the first. What a person said at a stop is no
		// word of a reader.
		skip = func(f Finding) bool {
			return f.By != journal.Person && slices.ContainsFunc(steps[wrote+1:], func(s step) bool { return s.ID == f.Node && s.made.Kind == artifacts.Review })
		}
	}
	if stage.Output == artifacts.Review && r.Class == process.T4 {
		// What the author noticed on the way is a part of the author's report, which an independent
		// reader is not given.
		round := skip
		skip = func(f Finding) bool {
			return round != nil && round(f) || slices.ContainsFunc(steps, func(s step) bool { return s.Stage == f.FoundBy && s.made.Kind == artifacts.Change })
		}
	}
	list, err := ledger(c, *r, skip)
	if err != nil {
		return nil, err
	}
	content := artifacts.FindingsContent{Repeats: c.repeats}
	for _, f := range list {
		content.Entries = append(content.Entries, artifacts.LedgerEntry{ID: f.ID, Severity: f.Severity, Status: string(f.Status), Where: f.Where, Summary: f.Summary, Reason: f.Reason})
	}
	switch stage.Output {
	case artifacts.Change:
		content.Knowledge = c.unreadKnowledge
		if !blocking(list) && len(c.repeats) == 0 && len(content.Knowledge) == 0 {
			return inputs, nil
		}
	case artifacts.Review:
		if len(list) == 0 && stage.Name != process.ReReview {
			return inputs, nil
		}
		changes, err := c.inputsOf(told, artifacts.Change)
		if err != nil {
			return nil, err
		}
		if len(changes) == 2 {
			before, err := c.changeOf(changes[0])
			if err != nil {
				return nil, err
			}
			now, err := c.changeOf(changes[1])
			if err != nil {
				return nil, err
			}
			content.Previous, content.Changed = true, artifacts.ChangedBetween(before.Patch, now.Patch)
		}
	case artifacts.Knowledge:
		for _, s := range steps {
			if s.made.Kind != artifacts.Review {
				continue
			}
			report, err := c.content.Get(c.ctx, s.made.Digest)
			if err != nil {
				return nil, err
			}
			if said, err := artifacts.ParseReview(report); err == nil && said.Consolidation != "" {
				content.Consolidation = append(content.Consolidation, said.Consolidation)
			}
		}
		if len(list) == 0 && len(content.Consolidation) == 0 {
			return inputs, nil
		}
	}
	encoded := artifacts.EncodeFindings(content)
	digest, err := c.content.Put(c.ctx, encoded)
	if err != nil {
		return nil, err
	}
	scope := runScope(r)
	nodes, err := c.Nodes(r.ID)
	if err != nil {
		return nil, err
	}
	if len(nodes) > 0 {
		scope = nodeScope(r, &nodes[len(nodes)-1])
	}
	id, err := c.publish(scope, artifacts.Findings, artifacts.Producer{Actor: journal.Reel}, nil, digest, len(encoded))
	return append(slices.Clone(inputs), id), err
}

// listed are the entries of the findings artifacts of the digests, by id.
func (e *Engine) listed(ctx context.Context, digests []string) (map[string]artifacts.LedgerEntry, error) {
	out := map[string]artifacts.LedgerEntry{}
	for _, digest := range digests {
		content, err := e.Content.Get(ctx, digest)
		if err != nil {
			return nil, err
		}
		entries, err := artifacts.ParseFindings(content)
		if err != nil {
			return nil, err
		}
		for _, x := range entries {
			out[x.ID] = x
		}
	}
	return out, nil
}

// answered holds a report of a review against what its reader was given: a verdict for each P0 and
// P1 listed as fixed, none for one that is not listed or is minor, and no "repaired" for one that
// nobody repaired.
func answered(listed map[string]artifacts.LedgerEntry, report []byte) error {
	said, err := artifacts.ParseReview(report)
	if err != nil {
		return err
	}
	major := func(x artifacts.LedgerEntry) bool { return x.Severity == "P0" || x.Severity == "P1" }
	for _, v := range said.Verdicts {
		x, ok := listed[v.ID]
		if !ok || !major(x) {
			return fmt.Errorf("artifacts: the review has a verdict on %s, which is no P0 or P1 it was given", v.ID)
		}
		if v.Repaired && x.Status == string(FindingOpen) {
			return fmt.Errorf("artifacts: the review says %s was repaired, and nothing was changed for it", v.ID)
		}
		delete(listed, v.ID)
	}
	for id, x := range listed {
		if major(x) && x.Status == string(FindingFixed) {
			return fmt.Errorf("artifacts: the review gives no verdict on %s, which was repaired; %s", id, artifacts.VerdictForm(id))
		}
	}
	return nil
}
