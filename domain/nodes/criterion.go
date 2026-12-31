package nodes

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
)

// A person who finds a criterion proven well enough says so by a press at the stop. It is their word about
// one named thing, kept as answers, and the verification that follows has to say it back. A press is no
// agreement about a stage: it runs nothing again by itself, so it never stands in unmet.

// criterionDecision is that word. Its choice is what was accepted, and its reason the artifact and the words. It
// is taken back by another record of the same kind, which asks takeBackQuestion and whose reason is the artifact of
// the agreement that did it. The words of the question are matched by resources/js/history.ts.
const (
	criterionDecision = "criterion"
	takeBackQuestion  = "Take the acceptance back?"
)

const acceptedWords = "Proven well enough for me, I accept it"

// Pressed is a criterion a person accepted on the page, with their words and the artifact that holds them.
type Pressed struct{ What, Words, Artifact string }

// AcceptedOf are the presses of the run's chain that stand: the last record of each criterion decides.
func AcceptedOf(tx Tx, r Run) ([]Pressed, error) {
	out, _, err := pressesOf(tx, r)
	return out, err
}

// pressesOf are those that stand, and the artifacts of those that do not any more, which no stage is given.
func pressesOf(tx Tx, r Run) (out []Pressed, gone []string, err error) {
	runs, err := chain(tx, r)
	if err != nil {
		return nil, nil, err
	}
	for _, run := range runs {
		list, err := tx.Decisions(run.ID)
		if err != nil {
			return nil, nil, err
		}
		for _, d := range list {
			if d.Kind != criterionDecision {
				continue
			}
			if i := slices.IndexFunc(out, func(x Pressed) bool { return x.What == d.Choice }); i >= 0 {
				gone = append(gone, out[i].Artifact)
				out = slices.Delete(out, i, i+1)
			}
			if d.Question != takeBackQuestion {
				id, words, _ := strings.Cut(d.Reason, " ")
				out = append(out, Pressed{d.Choice, words, id})
			}
		}
	}
	return out, gone, nil
}

// standing says that what has a press that was not taken back.
func standing(pressed []Pressed, what string) bool {
	return slices.ContainsFunc(pressed, func(p Pressed) bool { return p.What == what })
}

// takeBack records that a confirmed agreement about a verification takes back every press whose criterion it
// names. Nothing else does: an agreement about another criterion leaves them standing.
func (c *change) takeBack(r *Run, n *Node, text, agreement string) error {
	if s, _ := r.Route.Stage(n.Stage); s.Output != artifacts.Verification {
		return nil
	}
	pressed, err := AcceptedOf(c, *r)
	if err != nil {
		return err
	}
	for _, p := range pressed {
		if !artifacts.Mentions(text, p.What) {
			continue
		}
		if err := c.decide(Decision{Scope: nodeScope(r, n), Kind: criterionDecision, Question: takeBackQuestion,
			Options: []string{p.What, "keep"}, Choice: p.What, Reason: agreement}); err != nil {
			return err
		}
	}
	return nil
}

// AcceptCriterion is a person's word that what a verification could not prove here is proven well enough
// for them. With the last of them the stage is taken again.
func (e *Engine) AcceptCriterion(ctx context.Context, run, what, remark string) error {
	// It goes into the document and the pull request.
	if kinds := artifacts.FindSecrets([]byte(remark)); len(kinds) > 0 {
		return fmt.Errorf("%w: the reason holds what looks like a secret (%s): take it out, then try again", ErrRefused, strings.Join(kinds, ", "))
	}
	words := acceptedWords + "."
	if remark = oneLine(remark); remark != "" {
		words = acceptedWords + ": " + remark
	}
	if what == "" {
		return fmt.Errorf("%w: name what you accept", ErrRefused)
	}
	a, err := e.keepAnswers(ctx, []artifacts.Answer{{ID: criterionDecision, Choice: what, Reason: words}})
	if err != nil {
		return err
	}
	return e.write(ctx, journal.Person, func(c *change) error {
		r, n, err := c.waiting(run, NeedVerification)
		if err != nil {
			return err
		}
		held, err := e.talkHolds(c, r.ID)
		if err != nil {
			return err
		}
		if held {
			return fmt.Errorf("%w: a conversation about the run is open, or what it agreed waits: decide that first", ErrRefused)
		}
		if n.Output == "" {
			return fmt.Errorf("%w: this stop holds nothing that was not proven", ErrRefused)
		}
		out, err := c.Artifact(n.Output)
		if err != nil {
			return err
		}
		content, err := c.content.Get(c.ctx, out.Digest)
		if err != nil {
			return err
		}
		open := artifacts.UnprovenOf(content)
		if !slices.ContainsFunc(open, func(u artifacts.Unproven) bool { return u.What == what }) {
			return fmt.Errorf("%w: this run does not wait on %q", ErrRefused, what)
		}
		pressed, err := AcceptedOf(c, r)
		if err != nil {
			return err
		}
		if standing(pressed, what) {
			return fmt.Errorf("%w: you accepted %q already", ErrRefused, what)
		}
		id, err := c.publish(nodeScope(&r, &n), artifacts.Answers, artifacts.Producer{Actor: c.by}, []string{n.Output}, a.digest, a.size)
		if err != nil {
			return err
		}
		if err := c.decide(Decision{Scope: nodeScope(&r, &n), Kind: criterionDecision, Question: "Accept it as proven?",
			Options: []string{what, "keep"}, Choice: what, Reason: id + " " + words}); err != nil {
			return err
		}
		if pressed, err = AcceptedOf(c, r); err != nil {
			return err
		}
		if slices.ContainsFunc(open, func(u artifacts.Unproven) bool { return !standing(pressed, u.What) }) {
			return nil
		}
		stage, _ := r.Route.Stage(n.Stage)
		if err := c.newNode(&r, stage, n.Inputs, n.ID); err != nil {
			return err
		}
		return c.goOn(&r)
	})
}
