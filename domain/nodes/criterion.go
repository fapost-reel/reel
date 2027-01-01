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

// pressesOf are those that stand, and those that do not any more, whose artifacts no stage is given.
func pressesOf(tx Tx, r Run) (out, gone []Pressed, err error) {
	return wordsOf(tx, r, criterionDecision)
}

// wordsOf are a person's words of a kind on named things, each thing by its last record.
func wordsOf(tx Tx, r Run, kind string) (out, gone []Pressed, err error) {
	runs, err := chain(tx, r)
	if err != nil {
		return nil, nil, err
	}
	for _, run := range runs {
		list, err := tx.Decisions(run.ID)
		if err != nil {
			return nil, nil, err
		}
		// What was accepted of the change before a conflict says nothing of the one that resolves it. A document
		// the person left out stays out of the same pull request.
		if kind == criterionDecision && run.ID != r.ID && slices.ContainsFunc(list, func(d Decision) bool { return d.Kind == conflictDecision }) {
			out, gone = nil, nil
			continue
		}
		for _, d := range list {
			if d.Kind != kind {
				continue
			}
			if i := slices.IndexFunc(out, func(x Pressed) bool { return x.What == d.Choice }); i >= 0 {
				gone = append(gone, out[i])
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

// takenBackPresses are those of gone whose criterion has no press that stands: one made again has the last word, in
// the very words of the former one too.
func takenBackPresses(stands, gone []Pressed) []Pressed {
	return slices.DeleteFunc(slices.Clone(gone), func(p Pressed) bool { return standing(stands, p.What) })
}

// standing says that what has a press that was not taken back.
func standing(pressed []Pressed, what string) bool {
	return slices.ContainsFunc(pressed, func(p Pressed) bool { return p.What == what })
}

// Revocable are the standing presses a conversation about the node may take back: none but where its stage
// writes the verification. The page lists them and the confirmation holds the person's answer to them.
func Revocable(tx Tx, r Run, n Node) ([]Pressed, error) {
	if s, _ := r.Route.Stage(n.Stage); s.Output != artifacts.Verification {
		return nil, nil
	}
	return AcceptedOf(tx, r)
}

// takeBack records that the person, as they confirmed an agreement, took back the presses they named. The words
// of the agreement decide nothing: they can name a criterion that is to stay, and miss one that is not. A nil
// list beside standing presses is of a page that showed none of them.
func (c *change) takeBack(r *Run, n *Node, names []string, agreement string) error {
	pressed, err := Revocable(c, *r, *n)
	if err != nil {
		return err
	}
	if names == nil && len(pressed) > 0 {
		return fmt.Errorf("%w: the confirmation does not say what becomes of what you accepted: load the page again, then confirm", ErrRefused)
	}
	for _, name := range names {
		if !standing(pressed, name) {
			return fmt.Errorf("%w: %q is not something you accepted that this conversation can take back: load the page again, then confirm", ErrRefused, name)
		}
	}
	for _, p := range pressed {
		if !slices.Contains(names, p.What) {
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
