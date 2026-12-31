package nodes

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
)

// What a verification is held to is read in one place, for the stage that is told and for the check of
// what it answers.

// namedIn are the names the brief and the other documents of a task let a verification leave open.
func namedIn(inputs []executors.Input) []string {
	var brief []byte
	var others [][]byte
	for _, in := range inputs {
		switch in.Kind {
		case artifacts.Brief:
			brief = in.Content
		case artifacts.Specification, artifacts.Plan, artifacts.Design:
			others = append(others, in.Content)
		}
	}
	return artifacts.Names(brief, others...)
}

// owed are the presses a verification has to say back.
func owed(pressed []Pressed) (out []artifacts.Accepted) {
	for _, p := range pressed {
		out = append(out, artifacts.Accepted{What: p.What, Words: p.Words})
	}
	return out
}

// askedOf is what the answer of a node's verification is held to: the documents it was given and the
// presses among them. agreed says that it was given an agreement of a conversation about its stage.
func (e *Engine) askedOf(ctx context.Context, run Run, n Node, agreed bool) (out artifacts.Asked, err error) {
	out.Agreed = agreed
	var inputs []executors.Input
	var digests []string
	var pressed []Pressed
	if err := e.Store.Read(ctx, func(tx Tx) error {
		for _, id := range n.Inputs {
			a, err := tx.Artifact(id)
			if err != nil {
				return err
			}
			switch a.Kind {
			case artifacts.Brief, artifacts.Specification, artifacts.Plan, artifacts.Design:
				inputs, digests = append(inputs, executors.Input{Kind: a.Kind}), append(digests, a.Digest)
			}
		}
		all, err := AcceptedOf(tx, run)
		pressed = slices.DeleteFunc(all, func(p Pressed) bool { return !slices.Contains(n.Inputs, p.Artifact) })
		return err
	}); err != nil {
		return out, err
	}
	for i, digest := range digests {
		if inputs[i].Content, err = e.Content.Get(ctx, digest); err != nil {
			return out, err
		}
	}
	out.Names, out.Accepted = namedIn(inputs), owed(pressed)
	return out, nil
}

const (
	openSection = "\n## What may stay open\n\nA row `unproven` or `ci` names one of these, by its words or its label. What no document of the task named gets no row at all, `broken` included unless a fault is shown: it goes under `## Not checked`.\n\n%s\n"
	// pressedSection gives the rows of what a person accepted on the page.
	pressedSection = "\n## Accepted by the person\n\nThe person accepted these on the page. Write for each exactly this row, or a row `broken` where a fault is shown:\n\n%s\n"
)

// openText is what a verification is told of its rows: what may stay open, and the rows of what a person
// accepted.
func (e *Engine) openText(ctx context.Context, run Run, named bool, inputs []executors.Input) ([]byte, error) {
	var out []byte
	if names := namedIn(inputs); named {
		out = fmt.Appendf(out, openSection, "- "+strings.Join(names, "\n- "))
	}
	var pressed []Pressed
	if err := e.Store.Read(ctx, func(tx Tx) (err error) {
		pressed, err = AcceptedOf(tx, run)
		return err
	}); err != nil {
		return nil, err
	}
	var rows []string
	for _, p := range owed(pressed) {
		rows = append(rows, artifacts.AcceptedRow(p.What, p.Words))
	}
	if len(rows) > 0 {
		out = fmt.Appendf(out, pressedSection, strings.Join(rows, "\n"))
	}
	return out, nil
}
