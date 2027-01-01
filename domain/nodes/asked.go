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

// owed are presses as a verification's rows are held to them: those it has to say back, or may not.
func owed(pressed []Pressed) (out []artifacts.Accepted) {
	for _, p := range pressed {
		out = append(out, artifacts.Accepted{What: p.What, Words: p.Words})
	}
	return out
}

// askedOf is what the answer of a node's verification is held to: the documents it was given and the
// presses among them, and those taken back since that it was not given: a node that was given one and finished
// first was told to write its row. agreed says that it was given an agreement of a conversation about its stage.
func (e *Engine) askedOf(ctx context.Context, run Run, n Node, agreed bool) (out artifacts.Asked, err error) {
	out.Agreed = agreed
	var inputs []executors.Input
	var digests []string
	var pressed, taken []Pressed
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
		attempts, err := tx.Attempts(n.ID)
		if err != nil {
			return err
		}
		// The attempt that answers is among them. The last one stands as written, and a person is asked.
		out.Confirm = run.Mode == AutopilotFree && spent(attempts) < n.MaxAttempts
		all, gone, err := pressesOf(tx, run)
		given := func(p Pressed) bool { return slices.Contains(n.Inputs, p.Artifact) }
		taken = slices.DeleteFunc(takenBackPresses(all, gone), given)
		pressed = slices.DeleteFunc(all, func(p Pressed) bool { return !given(p) })
		return err
	}); err != nil {
		return out, err
	}
	for i, digest := range digests {
		if inputs[i].Content, err = e.Content.Get(ctx, digest); err != nil {
			return out, err
		}
	}
	out.Names, out.Accepted, out.TakenBack = namedIn(inputs), owed(pressed), owed(taken)
	return out, nil
}

const (
	openSection = "\n## What may stay open\n\nA row `unproven` or `ci` names one of these, by its words or its label. What no document of the task named gets no row at all, `broken` included unless a fault is shown: it goes under `## Not checked`.\n\n%s\n"
	// pressedSection gives the rows of what a person accepted on the page.
	pressedSection = "\n## Accepted by the person\n\nThe person accepted these on the page. Write for each exactly this row, or a row `broken` where a fault is shown:\n\n%s\n"
	// takenBackSection names what was accepted and is no more, since an earlier report still says it was.
	takenBackSection = "\n## No longer accepted\n\nThe person had accepted these on the page and has taken that back. Their words in an earlier report hold no more: judge each anew, by evidence or by what an agreement given to you says of it, and do not write those words.\n\n%s\n"
)

// openText is what a verification is told of its rows: what may stay open, the rows of what a person
// accepted, and what they no longer accept.
func (e *Engine) openText(ctx context.Context, run Run, named bool, inputs []executors.Input) ([]byte, error) {
	var out []byte
	if names := namedIn(inputs); named {
		out = fmt.Appendf(out, openSection, "- "+strings.Join(names, "\n- "))
	}
	var pressed, gone []Pressed
	if err := e.Store.Read(ctx, func(tx Tx) (err error) {
		pressed, gone, err = pressesOf(tx, run)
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
	var names []string
	for _, p := range takenBackPresses(pressed, gone) {
		if line := "- " + p.What; !slices.Contains(names, line) {
			names = append(names, line)
		}
	}
	if len(names) > 0 {
		out = fmt.Appendf(out, takenBackSection, strings.Join(names, "\n"))
	}
	return out, nil
}
