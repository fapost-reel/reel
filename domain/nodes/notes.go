package nodes

import (
	"context"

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
		highest = max(highest, x.Class)
		if next := chain[i+1].Class; next < x.Class {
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
		chain, err := chain(tx, r)
		if err != nil {
			return err
		}
		unchecked := ""
		for _, x := range chain {
			events, err := tx.RunEvents(EventFilter{Run: x.ID, Types: []string{planUnchecked}})
			if err != nil {
				return err
			}
			for _, ev := range events {
				unchecked = ev.Reason
			}
		}
		if unchecked != "" {
			notes = append(notes, "The plan was not checked: "+unchecked)
		}
		return nil
	})
	return notes, err
}
