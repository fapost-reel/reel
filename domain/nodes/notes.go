package nodes

import (
	"context"
	"strings"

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
			notes = append(notes, "The design was approved by Reel, not by a person: "+why+".")
		}
		// What the last judging of the knowledge left for a person.
		settled, err := tx.RunEvents(EventFilter{Run: run, Types: []string{knowledgeSettled}})
		if err != nil {
			return err
		}
		if len(settled) > 0 {
			notes = append(notes, strings.Split(settled[len(settled)-1].Reason, "\n")[1:]...)
		}
		left, err := LeftOf(tx, run)
		if err != nil {
			return err
		}
		// Names alone: what the checks wrote stays on this machine.
		if len(left) > 0 {
			notes = append(notes, "Left to CI, not checked here: "+strings.Join(left, "; ")+".")
		}
		proven, err := (&change{Tx: tx, ctx: ctx, content: e.Content}).evidenceNotes(&r)
		notes = append(notes, proven...)
		return err
	})
	return notes, err
}
