package nodes

import (
	"context"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/artifacts"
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

// leftOut says what the profiles asked for that the run's tree was not given, a line for each.
const leftOut = "run.left_out"

// LeftOut writes into the journal what a run's tree was not given.
func (e *Engine) LeftOut(ctx context.Context, run string, lines []string) error {
	return e.write(ctx, journal.Reel, func(c *change) error {
		r, err := c.Run(run)
		if err != nil {
			return err
		}
		return c.event(runScope(&r), leftOut, strings.Join(lines, "\n"))
	})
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
		// A run that replaced another in its tree has the last word said of that tree. One with a tree of
		// its own, continued on a newer commit or preparing a release anew, has what was said of it alone.
		past, err := chain(tx, r)
		if err != nil {
			return err
		}
		var without []string
		for _, x := range past {
			if x.Tree != r.Tree {
				continue
			}
			events, err := tx.RunEvents(EventFilter{Run: x.ID, Types: []string{leftOut}})
			if err != nil {
				return err
			}
			for _, ev := range events {
				without = strings.Split(ev.Reason, "\n")
			}
		}
		notes = append(notes, without...)
		// What the last judging of the knowledge left for a person.
		settled, err := tx.RunEvents(EventFilter{Run: run, Types: []string{knowledgeSettled}})
		if err != nil {
			return err
		}
		if len(settled) > 0 {
			notes = append(notes, strings.Split(settled[len(settled)-1].Reason, "\n")[1:]...)
		}
		c := &change{Tx: tx, ctx: ctx, content: e.Content}
		unsent, err := c.notSent(r)
		if err != nil {
			return err
		}
		if len(unsent) > 0 {
			notes = append(notes, "Left out by the person, so not in this work: "+strings.Join(unsent, ", ")+".")
		}
		open, err := OpenOf(tx, run)
		if err != nil {
			return err
		}
		for _, row := range open {
			notes = append(notes, "Not proven here: "+row.What+". By the agent's word it rests on "+row.Left+", which could not run here.")
		}
		left, err := LeftOf(tx, run)
		if err != nil {
			return err
		}
		// Names alone: what the checks wrote stays on this machine.
		if len(left) > 0 {
			// Which system CI runs on Reel does not know.
			notes = append(notes, "Left to CI, not checked here: "+strings.Join(left, "; ")+". "+artifacts.MacUnchecked)
		}
		mac, err := MacOnlyOf(tx, run)
		if err != nil {
			return err
		}
		if len(mac) > 0 {
			notes = append(notes, "Built for macOS only, not run here: "+strings.Join(mac, "; ")+". Reel does not know whether CI ran them.")
		}
		// Whoever merges it on the forge is not asked on the page. Of a run from before it was written
		// down nothing is said, so that a repeat says the same.
		own, err := OwnChecksOf(tx, run)
		if err != nil {
			return err
		}
		if own.Known && !own.All() {
			notes = append(notes, "The project's checks: "+own.Lack()+".")
		}
		proven, err := c.evidenceNotes(&r)
		notes = append(notes, proven...)
		return err
	})
	return notes, err
}

// reviewedOnTheModel are the stages of the run, and of those it continues, whose readers ran on the
// runtime and the model that wrote the change last: a T4 is meant to be read by another. The models are
// those that answered, since a typed name and a short one may lead to one; the names asked for count
// where either is not known. Each stage once, in the order it first read.
func reviewedOnTheModel(tx Tx, r Run) (stages []string, err error) {
	steps, err := (&change{Tx: tx}).history(&r)
	if err != nil {
		return nil, err
	}
	own, err := ownRuns(tx, r)
	if err != nil {
		return nil, err
	}
	var author step
	for _, s := range steps {
		if s.made.Kind == artifacts.Change {
			author = s
		}
	}
	wrote, err := modelOf(tx, author.ID)
	if err != nil {
		return nil, err
	}
	for _, s := range steps {
		if !own[s.Run] || s.made.Kind != artifacts.Review || s.Executor.Runtime != author.Executor.Runtime || slices.Contains(stages, s.Stage) {
			continue
		}
		read, err := modelOf(tx, s.ID)
		if err != nil {
			return nil, err
		}
		same := s.Executor.Model == author.Executor.Model
		if read != "" && wrote != "" {
			same = read == wrote
		}
		if same {
			stages = append(stages, s.Stage)
		}
	}
	return stages, nil
}

// modelOf is the model that answered the completed attempt of a node, "" where none is known. A node
// carried into a run that continues another has no attempt: the one it was carried from answers.
func modelOf(tx Tx, node string) (string, error) {
	for {
		attempts, err := tx.Attempts(node)
		if err != nil {
			return "", err
		}
		for _, a := range attempts {
			if a.Status == AttemptCompleted {
				return a.Model, nil
			}
		}
		n, err := tx.Node(node)
		if err != nil || len(attempts) > 0 || n.Status != NodeCompleted || n.From == "" {
			return "", err
		}
		node = n.From
	}
}
