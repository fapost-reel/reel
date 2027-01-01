package nodes

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/fapost-reel/reel/domain/journal"
)

// MergeUnchecked is written before the autopilot without stops merges work that did not all run here.
// Its reason is a record, UncheckedMerge.
const MergeUnchecked = "merge.unchecked"

// PullUnasked takes back an open question about a merge that is not asked any more. Its reason is the
// commit the question named.
const PullUnasked = "pull.unasked"

// checksMacOnly is written with a verification that names tests built for macOS alone which did not run.
const checksMacOnly = "checks.mac_only"

// MacOnlyOf are the tests built for macOS alone that the last verification of a run did not run, a line
// for each package.
func MacOnlyOf(tx Tx, run string) ([]string, error) {
	said, err := tx.RunEvents(EventFilter{Run: run, Types: []string{checksMacOnly}, Limit: 1})
	if err != nil || len(said) == 0 || said[0].Reason == "" {
		return nil, err
	}
	return strings.Split(said[0].Reason, "\n"), nil
}

// keepMacOnly writes down the tests of macOS alone, and that there are none where a verification before
// named some.
func (c *change) keepMacOnly(r *Run, lines []string) error {
	before, err := MacOnlyOf(c, r.ID)
	if err != nil || len(lines) == 0 && len(before) == 0 {
		return err
	}
	return c.event(runScope(r), checksMacOnly, strings.Join(lines, "\n"))
}

// uncheckedSchema is the form of what merge.unchecked holds.
const uncheckedSchema = 1

// UncheckedMerge is the record of merge.unchecked: who decided on the merge, of which commit, and each
// thing that did not run here with its reason.
type UncheckedMerge struct {
	Schema int     `json:"schema"`
	By     string  `json:"by"`
	Mode   Mode    `json:"mode"`
	Commit string  `json:"commit"`
	Unrun  []Unrun `json:"unrun"`
}

// Unrun is one thing that did not run here.
type Unrun struct {
	What string   `json:"what"`
	Why  UnrunWhy `json:"why"`
}

// UnrunWhy is why something did not run here. A word is only added to the list, never renamed.
type UnrunWhy string

const (
	// UnrunHere is what was left to CI because it could not run in the sandbox, UnrunByReel checks that Reel did not
	// run, UnrunUnknown those of which that is not known, UnrunMacOnly tests built for macOS alone in a
	// package that was left.
	UnrunHere    UnrunWhy = "cannot_run_here"
	UnrunByReel  UnrunWhy = "not_run"
	UnrunUnknown UnrunWhy = "not_known"
	UnrunMacOnly UnrunWhy = "mac_only"
	// UnrunCriterion is a criterion that by the agent's word rests on what could not run here, which is named after it.
	UnrunCriterion UnrunWhy = "criterion_unproven"
)

func (u Unrun) String() string {
	why := map[UnrunWhy]string{
		UnrunHere:    "it could not run here",
		UnrunByReel:  "Reel ran none of them",
		UnrunUnknown: "Reel cannot tell whether it ran them",
		UnrunMacOnly: "built for macOS only, in a package that could not run here",

		UnrunCriterion: "a criterion the agent could not prove here",
	}[u.Why]
	if why == "" {
		why = string(u.Why)
	}
	return u.What + " — " + why
}

// unrunOf gathers what did not run here of a run's work.
func unrunOf(tx Tx, run string) (out []Unrun, err error) {
	open, err := OpenOf(tx, run)
	if err != nil {
		return nil, err
	}
	for _, row := range open {
		out = append(out, Unrun{row.What + " (" + row.Left + ")", UnrunCriterion})
	}
	left, err := LeftOf(tx, run)
	if err != nil {
		return nil, err
	}
	for _, what := range left {
		out = append(out, Unrun{what, UnrunHere})
	}
	own, err := OwnChecksOf(tx, run)
	if err != nil {
		return nil, err
	}
	switch {
	case !own.Known:
		out = append(out, Unrun{"the checks of the project", UnrunUnknown})
	case !own.Ran:
		out = append(out, Unrun{"the checks of the project", UnrunByReel})
	}
	for _, profile := range own.Without {
		out = append(out, Unrun{"the checks of the profile " + profile, UnrunByReel})
	}
	mac, err := MacOnlyOf(tx, run)
	for _, what := range mac {
		out = append(out, Unrun{what, UnrunMacOnly})
	}
	return out, err
}

// readUnchecked reads the record of an event, and reports false for one it cannot read.
func readUnchecked(e journal.Event) (m UncheckedMerge, ok bool) {
	return m, e.Type == MergeUnchecked && json.Unmarshal([]byte(e.Reason), &m) == nil && m.Schema == uncheckedSchema
}

// uncheckedUnread stands for a record that cannot be read, such as one of a newer Reel.
const uncheckedUnread = "what did not run here is not known: the record cannot be read"

// UncheckedSaid is what an event of such a merge says in words; every other one says its reason.
func UncheckedSaid(e journal.Event) string {
	if e.Type != MergeUnchecked {
		return e.Reason
	}
	m, ok := readUnchecked(e)
	if !ok {
		return uncheckedUnread
	}
	return strings.Join(m.said(), "; ")
}

func (m UncheckedMerge) said() (out []string) {
	for _, u := range m.Unrun {
		out = append(out, u.String())
	}
	return out
}

// UncheckedOf is, in words, what did not run here of the work of a run without stops that was, or is about
// to be, merged.
func UncheckedOf(tx Tx, run string) ([]string, error) {
	said, err := tx.RunEvents(EventFilter{Run: run, Types: []string{MergeUnchecked}, Limit: 1})
	if err != nil || len(said) == 0 {
		return nil, err
	}
	m, ok := readUnchecked(said[0])
	if !ok {
		return []string{uncheckedUnread}, nil
	}
	return m.said(), nil
}

// RecordUnchecked records what did not run here of the commit that is about to be merged. It
// comes before the merge, and the same commit again writes nothing.
func (e *Engine) RecordUnchecked(ctx context.Context, run, commit string) error {
	return e.write(ctx, journal.Reel, func(c *change) error {
		r, err := c.Run(run)
		if err != nil {
			return err
		}
		p, err := PullOf(c, run)
		if err != nil {
			return err
		}
		if p.Ended || p.Held {
			return fmt.Errorf("%w: the merge is held or its wait has ended", ErrRefused)
		}
		said, err := c.RunEvents(EventFilter{Run: run, Types: []string{MergeUnchecked}})
		if err != nil {
			return err
		}
		for _, ev := range said {
			if m, ok := readUnchecked(ev); ok && m.Commit == commit {
				return nil
			}
		}
		unrun, err := unrunOf(c, run)
		if err != nil {
			return err
		}
		// A raised version is merged on the yes of a person, who was shown what did not run.
		by := "autopilot"
		if p.Commit == commit && !p.Yes.IsZero() {
			by = "person"
		}
		record, err := json.Marshal(UncheckedMerge{Schema: uncheckedSchema, By: by, Mode: r.Mode, Commit: commit, Unrun: unrun})
		if err != nil {
			return err
		}
		return c.event(runScope(&r), MergeUnchecked, string(record))
	})
}

// Unask takes back the open question about merging commit: there is nothing to ask any more. The wait
// for the merge begins anew.
func (e *Engine) Unask(ctx context.Context, run, commit string) error {
	return e.write(ctx, journal.Reel, func(c *change) error {
		r, err := c.Run(run)
		if err != nil {
			return err
		}
		p, err := PullOf(c, run)
		if err != nil || !p.Waits() || p.Commit != commit {
			return err
		}
		return c.event(runScope(&r), PullUnasked, commit)
	})
}
