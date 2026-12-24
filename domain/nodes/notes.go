package nodes

import (
	"context"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/process"
)

// Lowered is the highest class of the runs a run replaced and why its work was taken for less, or
// "" when it was not.
func Lowered(tx Tx, r Run) (from process.Class, reason string, err error) {
	chain, err := chain(tx, r)
	if err != nil {
		return "", "", err
	}
	highest := r.Class
	for i, x := range chain[:len(chain)-1] {
		was := x.Class
		// A run with no class had the one its classification named: a person may have chosen lower.
		if was == "" {
			d, _, err := classOf(tx, x.ID)
			if err != nil {
				return "", "", err
			}
			if len(d.Options) > 0 {
				was = process.Class(d.Options[0])
			}
		}
		highest = max(highest, was)
		if next := chain[i+1].Class; next < was {
			said, err := tx.Decisions(x.ID)
			if err != nil {
				return "", "", err
			}
			for _, d := range said {
				if d.Kind == classDecision && d.Choice == string(next) {
					reason = d.Reason
				}
			}
		}
	}
	if r.Class == highest {
		return "", "", nil
	}
	return highest, reason, nil
}

// Notes are what a reader of the sent work should know of the route it took. They come from what
// is pinned and journalled alone, so a repeat of ship says the same.
func (e *Engine) Notes(ctx context.Context, run string) (notes []string, err error) {
	err = e.Store.Read(ctx, func(tx Tx) error {
		r, err := tx.Run(run)
		if err != nil {
			return err
		}
		if r.Route.Depth == process.Hotfix {
			notes = append(notes, "Hotfix route: no plan and no review.")
		}
		from, reason, err := Lowered(tx, r)
		if err != nil {
			return err
		}
		if from != "" {
			notes = append(notes, "The class was lowered from "+string(from)+" to "+string(r.Class)+": "+reason)
		}
		g, err := GateOf(tx, run)
		if err != nil {
			return err
		}
		// Only what this run works from is told of: a raise to a gated route leaves the plan behind.
		unchecked, checked := "", "plan"
		if r.Route.Gated() {
			unchecked, checked = g.Unread, "design"
		} else {
			chain, err := chain(tx, r)
			if err != nil {
				return err
			}
			for _, x := range chain {
				if x.Route.Gated() {
					continue
				}
				events, err := tx.RunEvents(EventFilter{Run: x.ID, Types: []string{planUnchecked}})
				if err != nil {
					return err
				}
				for _, ev := range events {
					unchecked = ev.Reason
				}
			}
		}
		if unchecked != "" {
			notes = append(notes, "The "+checked+" was not checked: "+unchecked)
		}
		if g.Last.Choice == gateApproved && g.Last.By == journal.Autopilot {
			_, why, _ := strings.Cut(g.Last.Reason, " ")
			what := "design was"
			if g.Alternatives.ID != "" {
				what = "specification, the alternatives and the design were"
			}
			notes = append(notes, "The "+what+" approved by Reel, not by a person: "+why+".")
		}
		if r.Class == process.T4 {
			same, err := reviewedOnTheModel(tx, r)
			if err != nil {
				return err
			}
			if len(same) > 0 {
				notes = append(notes, "The independent review ran on the model of the implementation: "+strings.Join(same, ", ")+".")
			}
		}
		// What the last judging of the knowledge left for a person.
		settled, err := tx.RunEvents(EventFilter{Run: run, Types: []string{knowledgeSettled}})
		if err != nil {
			return err
		}
		if len(settled) > 0 {
			notes = append(notes, strings.Split(settled[len(settled)-1].Reason, "\n")[1:]...)
		}
		proven, err := (&change{Tx: tx, ctx: ctx, content: e.Content}).evidenceNotes(&r)
		notes = append(notes, proven...)
		return err
	})
	return notes, err
}

// reviewedOnTheModel are the stages of the run whose readers ran on the runtime and the model that wrote the
// change last, as their nodes pinned them: a T4 is meant to be read by another. Each stage once, in
// the order it first read.
func reviewedOnTheModel(tx Tx, r Run) (stages []string, err error) {
	steps, err := (&change{Tx: tx}).history(&r)
	if err != nil {
		return nil, err
	}
	var author executors.Executor
	for _, s := range steps {
		if s.made.Kind == artifacts.Change {
			author = s.Executor
		}
	}
	for _, s := range steps {
		if s.Run == r.ID && s.made.Kind == artifacts.Review && s.Executor.Runtime == author.Runtime && s.Executor.Model == author.Model && !slices.Contains(stages, s.Stage) {
			stages = append(stages, s.Stage)
		}
	}
	return stages, nil
}
