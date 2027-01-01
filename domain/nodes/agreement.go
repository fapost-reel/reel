package nodes

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/process"
)

// An agreement is what a person confirmed of a draft. It is an artifact of answers, as the answer at
// a gate is, so every stage instruction already says to follow it. It is carried out by a new node of
// the step's stage, beside the old one, which does not change; the route then goes on from there. It
// is owed while no node of that stage was given it, which lasts only as long as an attempt is being
// stopped or nobody knows how one ended.

const (
	agreementDecision  = "agreement"
	agreementConfirmed = "confirmed"
	agreementDropped   = "dropped"
)

// Redo says whether a step can be run again from a conversation.
type Redo struct {
	Stage string
	// Why says why it cannot, "" when it can.
	Why string
	// Stops says that the attempt under way is stopped first.
	Stops bool
	// Then are the stages that run again after it.
	Then []string
}

// Redo reports whether the node of a run can be run again, and what follows.
func (e *Engine) Redo(ctx context.Context, run, node string) (out Redo, err error) {
	err = e.Store.Read(ctx, func(tx Tx) error {
		c := &change{Tx: tx, ctx: ctx, content: e.Content}
		r, err := c.Run(run)
		if err != nil {
			return err
		}
		n, err := c.Node(node)
		if err != nil {
			return err
		}
		if n.Run != r.ID {
			return fmt.Errorf("%w: the step is of another run", ErrRefused)
		}
		out, err = c.redoable(&r, &n)
		return err
	})
	return out, err
}

func (c *change) redoable(r *Run, n *Node) (out Redo, err error) {
	out.Stage = n.Stage
	no := func(why string) (Redo, error) {
		out.Why = why
		return out, nil
	}
	if r.Status.Finished() {
		return no("the run is " + string(r.Status))
	}
	if _, cancelled, err := c.cancelRequest(r.ID); err != nil {
		return out, err
	} else if cancelled {
		return no("the run is being cancelled")
	}
	if n.Stage == process.Ship {
		return no("what Reel sends is not run again from a conversation")
	}
	list, err := c.Nodes(r.ID)
	if err != nil {
		return out, err
	}
	at := slices.IndexFunc(list, func(x Node) bool { return x.ID == n.ID })
	if slices.ContainsFunc(list[at+1:], func(x Node) bool { return x.Stage == n.Stage }) {
		return no("the stage has run again since")
	}
	for _, x := range list {
		if x.Stage != process.Ship {
			continue
		}
		attempts, err := c.Attempts(x.ID)
		if err != nil {
			return out, err
		}
		refused := false
		if x.Output != "" {
			a, err := c.Artifact(x.Output)
			if err != nil {
				return out, err
			}
			refused = a.Kind == artifacts.Refusal
		}
		if len(attempts) > 0 && !refused {
			return no("Reel has begun to send the work")
		}
	}
	stage, order := r.Route.Stage(n.Stage)
	if r.Route.Gated() && stage.Output == artifacts.Change {
		if yes, err := c.approved(r); err != nil {
			return out, err
		} else if !yes {
			return no("the design waits for your yes")
		}
	}
	if out.Stops, _, err = c.atWork(list[len(list)-1]); err != nil {
		return out, err
	}
	wrote := slices.IndexFunc(r.Route.Stages, func(s process.Stage) bool { return s.Output == artifacts.Change })
	written := slices.ContainsFunc(list, func(x Node) bool {
		s, i := r.Route.Stage(x.Stage)
		return i >= 0 && s.Output == artifacts.Change && x.Output != ""
	})
	ran := func(stage string) bool {
		return slices.ContainsFunc(list, func(x Node) bool { return x.Stage == stage && x.Status != NodeCancelled && x.Status != NodePending })
	}
	for _, s := range r.Route.Stages[order+1:] {
		switch {
		case !ran(s.Name) || s.Output == artifacts.PlanCheck:
		// What was read and is written again is read by the reader of repairs.
		case s.Output == artifacts.Review && order <= wrote && written && r.Route.HasReReview():
			if !slices.Contains(out.Then, process.ReReview) {
				out.Then = append(out.Then, process.ReReview)
			}
		default:
			out.Then = append(out.Then, s.Name)
		}
	}
	return out, nil
}

func (c *change) settleDraft(r *Run, t Talk, choice, artifact string) error {
	n, err := c.Node(t.DraftNode)
	if err != nil {
		return err
	}
	return c.decide(Decision{Scope: nodeScope(r, &n), Kind: agreementDecision, Question: "Run the step again as agreed?",
		Options: []string{agreementConfirmed, agreementDropped}, Choice: choice, Reason: strings.TrimSpace(t.Draft + " " + artifact)})
}

// waitingDraft is the draft of the digest that waits for a decision.
func (c *change) waitingDraft(run, digest string) (Talk, error) {
	t, err := TalkOf(c, run)
	if err == nil && (digest == "" || t.Draft != digest) {
		err = fmt.Errorf("%w: no agreement of that text waits", ErrRefused)
	}
	return t, err
}

// ConfirmAgreement is a person's word on the draft of that digest, with the text as they left it.
// The step's stage runs again with it: at once, or when the attempt under way has been stopped, or
// by Repeat when nobody knows how an attempt ended. takeBack names the accepted criteria they take
// back with it: empty for none, nil only where the page had none to list.
func (e *Engine) ConfirmAgreement(ctx context.Context, run, draft, text string, takeBack []string) error {
	text, err := agreementText(text)
	if err != nil {
		return err
	}
	a, err := e.keepAnswers(ctx, []artifacts.Answer{{ID: agreementDecision, Choice: text}})
	if err != nil {
		return err
	}
	return e.write(ctx, journal.Person, func(c *change) error {
		r, err := c.Run(run)
		if err != nil {
			return err
		}
		t, err := c.waitingDraft(run, draft)
		if err != nil {
			return err
		}
		n, err := c.Node(t.DraftNode)
		if err != nil {
			return err
		}
		redo, err := c.redoable(&r, &n)
		if err != nil {
			return err
		}
		if redo.Why != "" {
			return fmt.Errorf("%w: it cannot be run again: %s", ErrRefused, redo.Why)
		}
		var on []string
		if n.Output != "" {
			on = []string{n.Output}
		}
		id, err := c.publish(nodeScope(&r, &n), artifacts.Answers, artifacts.Producer{Actor: c.by}, on, a.digest, a.size)
		if err != nil {
			return err
		}
		if err := c.settleDraft(&r, t, agreementConfirmed, id); err != nil {
			return err
		}
		// Before the stage runs again, so that it is given only what still stands.
		if err := c.takeBack(&r, &n, takeBack, id); err != nil {
			return err
		}
		if !e.talking(run) {
			if err := c.lift(&r, "", false); err != nil {
				return err
			}
		}
		from, owed, err := c.unmet(&r)
		if err != nil || !owed {
			return err
		}
		last, err := c.lastNode(run)
		if err != nil {
			return err
		}
		active, at, err := c.atWork(last)
		if err != nil {
			return err
		}
		if active {
			if _, asked, err := StopOf(c, run, at.ID); err != nil || asked {
				return err
			}
			return c.decide(Decision{Scope: attemptScope(&r, &last, &at), Kind: stopDecision, Question: "Stop the stage?",
				Options: []string{stopDecision, "keep"}, Choice: stopDecision, Reason: "to run it again as agreed"})
		}
		// A process that may still run keeps the tree: the person repeats.
		if r.Status == RunWaiting && r.Need == NeedUnknown {
			return nil
		}
		return e.redo(c, &r, &from)
	})
}

// DropAgreement is a person's word that the draft of that digest is not to be followed.
func (e *Engine) DropAgreement(ctx context.Context, run, draft string) error {
	err := e.write(ctx, journal.Person, func(c *change) error {
		r, err := c.Run(run)
		if err != nil {
			return err
		}
		t, err := c.waitingDraft(run, draft)
		if err != nil {
			return err
		}
		if err := c.settleDraft(&r, t, agreementDropped, ""); err != nil || e.talking(run) {
			return err
		}
		return c.lift(&r, "", false)
	})
	if err != nil {
		return err
	}
	return e.decideClass(ctx, run)
}

// Agreement is a confirmed one: the stage of its step and the artifact that holds it.
type Agreement struct{ Stage, Artifact string }

// AgreementsOf are the confirmed agreements of a run, in their order.
func AgreementsOf(tx Tx, run string) (out []Agreement, err error) {
	list, err := tx.Decisions(run)
	if err != nil {
		return nil, err
	}
	for _, d := range list {
		a, confirmed, err := agreementOf(tx, d)
		if err != nil {
			return nil, err
		}
		if confirmed {
			out = append(out, a)
		}
	}
	return out, nil
}

// agreementOf reads a decision as an agreement, which it is where confirmed is true.
func agreementOf(tx Tx, d Decision) (a Agreement, confirmed bool, err error) {
	if d.Kind != agreementDecision || d.Choice != agreementConfirmed {
		return a, false, nil
	}
	_, id, _ := strings.Cut(d.Reason, " ")
	n, err := tx.Node(d.Node)
	return Agreement{n.Stage, id}, err == nil, err
}

// agreedOn reports whether a node was given an agreement about its own stage.
func agreedOn(tx Tx, r Run, n Node) (bool, error) {
	runs, err := chain(tx, r)
	if err != nil {
		return false, err
	}
	for _, run := range runs {
		list, err := AgreementsOf(tx, run.ID)
		if err != nil {
			return false, err
		}
		if slices.ContainsFunc(list, func(a Agreement) bool { return a.Stage == n.Stage && slices.Contains(n.Inputs, a.Artifact) }) {
			return true, nil
		}
	}
	return false, nil
}

// agreed adds to the inputs of a node what was agreed about its stage, in this run and those it
// replaced, and for a reader of the change all that was agreed: it was written by it.
func (c *change) agreed(r *Run, stage process.Stage, inputs []string) ([]string, error) {
	runs, err := chain(c, *r)
	if err != nil {
		return nil, err
	}
	reader := stage.Output == artifacts.Review || stage.Output == artifacts.Verification || stage.Output == artifacts.Knowledge
	// A press is told to whoever reads the change and to whoever writes it next, and owes no run of a stage. What was
	// given to an earlier node and taken back since is not handed on.
	pressed, gone, err := pressesOf(c, *r)
	if err != nil {
		return nil, err
	}
	// What a person left out of the sent work is told the same way.
	left, back, err := wordsOf(c, *r, leaveOutDecision)
	if err != nil {
		return nil, err
	}
	pressed, gone = append(pressed, left...), append(gone, back...)
	inputs = slices.DeleteFunc(slices.Clone(inputs), func(id string) bool {
		return slices.ContainsFunc(gone, func(p Pressed) bool { return p.Artifact == id })
	})
	// In the order it was said, whatever its kind: a stage reads the later word over the former.
	for _, run := range runs {
		list, err := c.Decisions(run.ID)
		if err != nil {
			return nil, err
		}
		for _, d := range list {
			a, confirmed, err := agreementOf(c, d)
			if err != nil {
				return nil, err
			}
			id, told := a.Artifact, confirmed && (reader || a.Stage == stage.Name)
			if !confirmed && (reader || stage.Output == artifacts.Change) {
				id, _, _ = strings.Cut(d.Reason, " ")
				told = slices.ContainsFunc(pressed, func(p Pressed) bool { return p.Artifact == id })
			}
			if told && !slices.Contains(inputs, id) {
				inputs = append(slices.Clip(inputs), id)
			}
		}
	}
	return inputs, nil
}

// unmet is the last node of a stage whose agreement no node of it was given yet, the earliest such
// stage of the route.
func (c *change) unmet(r *Run) (from Node, owed bool, err error) {
	said, err := AgreementsOf(c, r.ID)
	if err != nil || len(said) == 0 {
		return from, false, err
	}
	list, err := c.Nodes(r.ID)
	if err != nil {
		return from, false, err
	}
	first := len(r.Route.Stages)
	for _, a := range said {
		given := slices.ContainsFunc(list, func(n Node) bool { return n.Stage == a.Stage && slices.Contains(n.Inputs, a.Artifact) })
		if _, at := r.Route.Stage(a.Stage); !given && at >= 0 && at < first {
			first = at
			for _, n := range list {
				if n.Stage == a.Stage {
					from, owed = n, true
				}
			}
		}
	}
	return from, owed, nil
}

// redo runs the stage of from once more, closing whatever stands after it. A node that wrote a change
// is sent its change back with what was read of it, a document of a gate is written as after an
// answer there, and every other stage is given what it was given, in the latest versions, and what it
// wrote. newNode adds what was agreed.
func (e *Engine) redo(c *change, r *Run, from *Node) error {
	last, err := c.lastNode(r.ID)
	if err != nil {
		return err
	}
	if !last.Status.Finished() {
		if err := c.moveNode(r, &last, NodeCancelled, "run again as agreed"); err != nil {
			return err
		}
	}
	stage, _ := r.Route.Stage(from.Stage)
	var made artifacts.Envelope
	if from.Output != "" {
		if made, err = c.Artifact(from.Output); err != nil {
			return err
		}
	}
	if stage.Output == artifacts.Change && made.Kind == artifacts.Change {
		return e.sendBack(c, r, from, made)
	}
	var inputs []string
	if r.Route.Gated() && (stage.Output == artifacts.Specification || stage.Output == artifacts.Alternatives || stage.Output == artifacts.Design) {
		if inputs, err = c.again(r, stage); err != nil {
			return err
		}
	}
	if len(inputs) == 0 {
		if inputs, err = c.refreshed(r, from, made); err != nil {
			return err
		}
	}
	if err := c.newNode(r, stage, inputs, from.ID); err != nil {
		return err
	}
	return c.goOn(r)
}

// refreshed is what a node was given with each document in its latest version, and then what it wrote.
func (c *change) refreshed(r *Run, n *Node, made artifacts.Envelope) ([]string, error) {
	steps, err := c.history(r)
	if err != nil {
		return nil, err
	}
	latest := map[artifacts.Kind]string{}
	for _, s := range steps {
		latest[s.made.Kind] = s.made.ID
	}
	changes, err := c.inputsOf(*n, artifacts.Change)
	if err != nil {
		return nil, err
	}
	var inputs []string
	for _, id := range n.Inputs {
		a, err := c.Artifact(id)
		if err != nil {
			return nil, err
		}
		switch a.Kind {
		case artifacts.Findings:
			continue // told anew
		case artifacts.Change:
			// A reader of a repair is given two, and keeps them.
			if len(changes) == 1 && latest[a.Kind] != "" {
				id = latest[a.Kind]
			}
		case artifacts.Discovery, artifacts.Specification, artifacts.Alternatives, artifacts.Design, artifacts.Plan:
			if latest[a.Kind] != "" {
				id = latest[a.Kind]
			}
		}
		if !slices.Contains(inputs, id) {
			inputs = append(inputs, id)
		}
	}
	if made.ID != "" && made.Kind != artifacts.Questions && !slices.Contains(inputs, made.ID) {
		inputs = append(inputs, made.ID)
	}
	return inputs, nil
}
