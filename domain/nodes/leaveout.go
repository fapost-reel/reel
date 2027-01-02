package nodes

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/knowledge"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/settings"
)

// What a person does with the work they look at before it is sent, besides saying yes to it. They leave
// out a document the knowledge stage wrote: no check and no reader has judged it with the change, so the
// work without it is the work that was proven. All else goes back to the stage that wrote it, with
// their words.

// leaveOutDecision is their word on one document: its choice is the path, its reason the artifact that
// tells it to the stages after. No record takes it back: a stage is given the person's later words
// beside it, and what is told of it goes by what is really sent (notSent).
const (
	leaveOutDecision = "leave_out"
	leaveOutQuestion = "Leave the document out of what is sent?"
	leftOutWords     = "The person left this document out of what is sent. Leave it as the project has it, and write it only where the person's own words, given after this, ask for it."
)

// ownWordsQuestion is asked by the agreement a person wrote without a conversation.
const ownWordsQuestion = "Run the step again with the person's words?"

// leaving is what the run that waits to be seen would send: the stop, the change and the knowledge,
// and the node that wrote the knowledge.
type leaving struct {
	run               Run
	project           Project
	stop, wrote       Node
	change, knowledge artifacts.Envelope
}

// atSend is a run that waits to be seen and its stop. A conversation, or what it agreed, is decided
// first, and a release is changed by the ways of its own page.
func (e *Engine) atSend(c *change, run string) (Run, Node, error) {
	r, n, err := c.waiting(run, NeedSend)
	if err != nil {
		return r, n, err
	}
	if r.Release {
		return r, n, fmt.Errorf("%w: a release is changed through its notes", ErrRefused)
	}
	held, err := e.talkHolds(c, r.ID)
	if err == nil && held {
		err = fmt.Errorf("%w: a conversation about the run is open, or what it agreed waits: decide that first", ErrRefused)
	}
	return r, n, err
}

// mayRunAgain refuses a step that may not run again.
func (c *change) mayRunAgain(r *Run, n *Node) error {
	redo, err := c.redoable(r, n)
	if err == nil && redo.Why != "" {
		err = fmt.Errorf("%w: it cannot be changed now: %s", ErrRefused, redo.Why)
	}
	return err
}

func (e *Engine) leavable(c *change, run string) (at leaving, err error) {
	if at.run, at.stop, err = e.atSend(c, run); err != nil {
		return at, err
	}
	if at.project, err = c.Project(at.run.Project); err != nil {
		return at, err
	}
	// It runs git in the run's tree.
	if err = at.project.Trust.Allows(); err != nil {
		return at, err
	}
	changes, err := c.inputsOf(at.stop, artifacts.Change)
	if err != nil {
		return at, err
	}
	known, err := c.inputsOf(at.stop, artifacts.Knowledge)
	if err != nil {
		return at, err
	}
	if len(changes) == 0 || len(known) == 0 {
		return at, fmt.Errorf("%w: no stage wrote knowledge beside the change, so there is nothing to leave out", ErrRefused)
	}
	at.change, at.knowledge = changes[len(changes)-1], known[len(known)-1]
	if at.wrote, err = c.Node(at.knowledge.Producer.Node); err != nil {
		return at, err
	}
	if at.wrote.Run != at.run.ID {
		return at, fmt.Errorf("%w: another run wrote the knowledge", ErrRefused)
	}
	return at, c.mayRunAgain(&at.run, &at.wrote)
}

// LeavesOut says whether this project lets a document be left out of what the run would send. A script
// of its own that judged the knowledge has judged it whole, and a release is changed through its notes.
func (e *Engine) LeavesOut(ctx context.Context, run string) (bool, error) {
	if e.Keeper == nil {
		return false, nil
	}
	var r Run
	if err := e.Store.Read(ctx, func(tx Tx) (err error) { r, err = tx.Run(run); return err }); err != nil || r.Release {
		return false, err
	}
	team, err := e.Team(ctx, r.Project, r.BaseCommit)
	return err == nil && len(team.Scripts("consolidate")) == 0, err
}

// LeaveOut is a person's word that the documents, which the knowledge stage of a run that waits to be
// seen wrote, are not sent. They are put back in the run's tree, and the knowledge without them stands
// as a node of its own beside the former, which does not change. Nothing is sent: the run waits to be
// seen again. Where the files were written and the records were not, the same word again finishes it.
func (e *Engine) LeaveOut(ctx context.Context, run string, documents []string) error {
	documents = slices.Compact(slices.Sorted(slices.Values(documents)))
	if e.Keeper == nil {
		return fmt.Errorf("%w: this Reel cannot write knowledge", ErrRefused)
	}
	leave, err := e.Enter(ctx, Work{Kind: WorkLeave, Run: run})
	if err != nil {
		return err
	}
	defer leave()
	var at leaving
	if err := e.Store.Read(ctx, func(tx Tx) (err error) {
		at, err = e.leavable(&change{Tx: tx, ctx: ctx, content: e.Content}, run)
		return err
	}); err != nil {
		return err
	}
	team, err := e.Team(ctx, at.run.Project, at.run.BaseCommit)
	if err != nil {
		return err
	}
	if len(team.Scripts("consolidate")) > 0 {
		return fmt.Errorf("%w: the project's scripts in hooks.consolidate judged the knowledge as it is: send the work back instead", ErrRefused)
	}
	left, err := e.without(ctx, at, team, documents)
	if err != nil {
		return err
	}
	content, err := artifacts.EncodeChange(left.content)
	if err != nil {
		return err
	}
	digest, err := e.Content.Put(ctx, content)
	if err != nil {
		return err
	}
	told := make([]answers, len(documents))
	for i, doc := range documents {
		if told[i], err = e.keepAnswers(ctx, []artifacts.Answer{{ID: leaveOutDecision, Choice: doc, Reason: leftOutWords}}); err != nil {
			return err
		}
	}
	return e.write(ctx, journal.Person, func(c *change) error {
		now, err := e.leavable(c, run)
		if err != nil {
			return err
		}
		if now.stop.ID != at.stop.ID || now.knowledge.ID != at.knowledge.ID {
			return fmt.Errorf("%w: the run moved in the meantime", ErrRefused)
		}
		r, stop := now.run, now.stop
		for i, doc := range documents {
			id, err := c.publish(nodeScope(&r, &stop), artifacts.Answers, artifacts.Producer{Actor: c.by}, []string{now.knowledge.ID}, told[i].digest, told[i].size)
			if err != nil {
				return err
			}
			if err := c.decide(Decision{Scope: nodeScope(&r, &stop), Kind: leaveOutDecision, Question: leaveOutQuestion,
				Options: []string{doc, "keep"}, Choice: doc, Reason: id}); err != nil {
				return err
			}
		}
		if err := c.unsettle(&r, &stop, documents, left.kept); err != nil {
			return err
		}
		if err := c.moveNode(&r, &stop, NodeCancelled, "what it would send was changed"); err != nil {
			return err
		}
		stage, _ := r.Route.Stage(now.wrote.Stage)
		n, err := c.stand(&r, stage, now.wrote.Inputs, now.wrote, artifacts.Knowledge, digest, len(content), "without what the person left out of "+now.wrote.ID)
		if err != nil {
			return err
		}
		said := append([]string{"left out by the person: " + strings.Join(documents, ", ")}, left.said...)
		if err := c.event(nodeScope(&r, &n), knowledgeSettled, strings.Join(said, "\n")); err != nil {
			return err
		}
		// The run goes on waiting, whatever its level says now: what was shown is not what would be sent.
		inputs := slices.Clone(stop.Inputs)
		inputs[slices.Index(inputs, now.knowledge.ID)] = n.Output
		stage, _ = r.Route.Stage(stop.Stage)
		return c.newNode(&r, stage, inputs, stop.ID)
	})
}

// remainder is the knowledge without the documents left out.
type remainder struct {
	content artifacts.ChangeContent
	// said is what it leaves for a person to decide, kept the documents of the stage that stay.
	said, kept []string
}

// without has the documents put back and judges what remains as the stage's own work was judged.
func (e *Engine) without(ctx context.Context, at leaving, team settings.Team, documents []string) (out remainder, err error) {
	ctx, done := context.WithTimeout(ctx, readingLimit)
	defer done()
	c := &change{ctx: ctx, content: e.Content}
	verified, err := c.changeOf(at.change)
	if err != nil {
		return out, err
	}
	written, err := c.changeOf(at.knowledge)
	if err != nil {
		return out, err
	}
	before, err := e.Source.Knowledge(ctx, at.project.Path, at.run.BaseCommit)
	if err != nil {
		return out, err
	}
	stage, _ := at.run.Route.Stage(at.wrote.Stage)
	out.content, err = e.Keeper.LeaveOut(ctx, at.project.Path, at.run.Tree, verified, written, documents, func(after knowledge.Base) error {
		if !stage.Settles || len(before.Docs) == 0 {
			return nil
		}
		replaced, err := artifacts.ParseReplaced(written.Summary)
		if err != nil {
			return err
		}
		var named []knowledge.Replacement
		for _, pair := range replaced {
			// What was to replace another and is left out replaces nothing.
			if after.Holds(pair[1]) {
				named = append(named, knowledge.Replacement{Old: pair[0], New: pair[1]})
			}
		}
		day := e.Now().Local().Format(time.DateOnly)
		judged := knowledge.Settle(before, after, named, day, !team.FrontmatterOptional)
		refused := judged.Refused
		for _, doc := range documents {
			if _, again := judged.Edits[doc]; again {
				refused = append(refused, doc+": a document that stays replaces it")
			}
		}
		if len(refused) > 0 {
			return fmt.Errorf("%w: the rest of the knowledge does not hold without it, so nothing was left out. Leave out together what belongs together, or send the work back. %s",
				ErrRefused, strings.Join(refused[:min(len(refused), refusedLines)], "\n"))
		}
		out.said = said(judged, day)[1:]
		return nil
	})
	out.content.Summary = artifacts.WithoutKnowledge(out.content.Summary, documents, declared(before, written.Patch, documents))
	out.kept = slices.DeleteFunc(artifacts.ChangedBetween(verified.Patch, out.content.Patch), func(p string) bool { return !strings.HasPrefix(p, knowledgeFolder) })
	return out, err
}

var idLine = regexp.MustCompile(`(?m)^\+id:[ \t]*["']?([^"'\s]+)`)

// declared are the ids of the documents, of a new one by the patch that brought it.
func declared(before knowledge.Base, patch string, documents []string) (ids []string) {
	byFile := artifacts.ByFile(patch)
	for _, doc := range documents {
		id := knowledge.About(before, doc).ID
		if m := idLine.FindStringSubmatch(byFile[doc]); id == "" && m != nil {
			id = m[1]
		}
		if id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

// unsettle defers again each minor finding that only a document now left out had settled.
func (c *change) unsettle(r *Run, n *Node, left, kept []string) error {
	list, err := ledger(c, *r, nil)
	if err != nil {
		return err
	}
	for _, f := range list {
		names := func(p string) bool { return strings.Contains(f.Reason, p) }
		if !f.Minor() || f.Status != FindingClosed || f.Node == "" || !slices.ContainsFunc(left, names) || slices.ContainsFunc(kept, names) {
			continue
		}
		by, err := c.Node(f.Node)
		if err != nil {
			return err
		}
		if stage, _ := r.Route.Stage(by.Stage); stage.Output != artifacts.Knowledge {
			continue
		}
		f.Status, f.Reason = FindingDeferred, "the document that settled it was left out"
		if _, err := c.keep(nodeScope(r, n), c.by, f); err != nil {
			return err
		}
	}
	return nil
}

// notSent are the documents a person left out that are not among what is sent: one the knowledge
// stage wrote again since is.
func (c *change) notSent(r Run) (out []string, err error) {
	left, _, err := wordsOf(c, r, leaveOutDecision)
	if err != nil || len(left) == 0 {
		return nil, err
	}
	steps, err := c.history(&r)
	if err != nil {
		return nil, err
	}
	var sent []string
	if made := steps.last(artifacts.Knowledge); made.ID != "" {
		written, err := c.changeOf(made)
		if err != nil {
			return nil, err
		}
		sent = artifacts.ChangedPaths(written.Patch)
	}
	for _, p := range left {
		if !slices.Contains(sent, p.What) {
			out = append(out, p.What)
		}
	}
	return out, nil
}

// SendBack is a person's word that the work they were shown before it is sent is to be done again: the
// stage that wrote the change, or the knowledge, runs with their words, and the route goes on from
// there as after an agreement. Reel's own repairs are counted anew. cause is why, "" when none is named.
// The questions are matched by resources/js/history.ts.
func (e *Engine) SendBack(ctx context.Context, run string, kind artifacts.Kind, cause BackCause, words string) error {
	if err := cause.known(); err != nil {
		return err
	}
	question, known := map[artifacts.Kind]string{artifacts.Change: "Send the change back?", artifacts.Knowledge: "Send the knowledge back?"}[kind]
	if !known {
		return fmt.Errorf("%w: only the change or the knowledge is sent back, not %q", ErrRefused, kind)
	}
	if strings.TrimSpace(words) == "" {
		return fmt.Errorf("%w: say what is to be done again", ErrRefused)
	}
	text, err := agreementText(words)
	if err != nil {
		return err
	}
	a, err := e.keepAnswers(ctx, []artifacts.Answer{{ID: agreementDecision, Choice: text}})
	if err != nil {
		return err
	}
	return e.write(ctx, journal.Person, func(c *change) error {
		r, stop, err := e.atSend(c, run)
		if err != nil {
			return err
		}
		list, err := c.Nodes(r.ID)
		if err != nil {
			return err
		}
		var from Node
		for _, n := range list {
			if stage, _ := r.Route.Stage(n.Stage); stage.Output == kind && n.Output != "" {
				from = n
			}
		}
		if from.ID == "" {
			return fmt.Errorf("%w: no stage of this run wrote a %s", ErrRefused, kind)
		}
		if err := c.mayRunAgain(&r, &from); err != nil {
			return err
		}
		id, err := c.publish(nodeScope(&r, &from), artifacts.Answers, artifacts.Producer{Actor: c.by}, []string{from.Output}, a.digest, a.size)
		if err != nil {
			return err
		}
		if err := c.decide(Decision{Scope: nodeScope(&r, &from), Kind: agreementDecision, Question: ownWordsQuestion,
			Options: []string{agreementConfirmed, agreementDropped}, Choice: agreementConfirmed, Reason: "words " + id}); err != nil {
			return err
		}
		if err := c.decide(Decision{Scope: nodeScope(&r, &stop), Kind: "rework", Question: question,
			Options: []string{"rework", "close"}, Choice: "rework", Reason: oneLine(text)}); err != nil {
			return err
		}
		if err := c.cause(&r, &stop, cause); err != nil {
			return err
		}
		return e.redo(c, &r, &from)
	})
}

// stand makes a node that is done without an attempt of its own: what it holds is the work of from, put
// together by Reel.
func (c *change) stand(r *Run, stage process.Stage, inputs []string, from Node, kind artifacts.Kind, digest string, size int, why string) (Node, error) {
	if err := c.newNode(r, stage, inputs, from.ID); err != nil {
		return Node{}, err
	}
	n, err := c.lastNode(r.ID)
	if err != nil {
		return n, err
	}
	if n.Output, err = c.publish(nodeScope(r, &n), kind, artifacts.Producer{Actor: journal.Reel, Node: n.ID}, n.Inputs, digest, size); err != nil {
		return n, err
	}
	// No attempt of its own chooses it: what the writer ran on stays with the work.
	n.Executor = from.Executor
	if err := c.moveNode(r, &n, NodeRunning, ""); err != nil {
		return n, err
	}
	return n, c.moveNode(r, &n, NodeCompleted, why)
}
