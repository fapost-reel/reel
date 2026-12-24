package nodes

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/journal"
)

// The events of the project's scripts that run after a merge. What a person allows is the project's;
// what becomes of one merge's scripts is the run's. They are all the record there is: no table.
const (
	ScriptsAllowed = "project.scripts_allowed"
	ScriptsOff     = "project.scripts_off"
	ScriptPlanned  = "script.planned"
	ScriptAsked    = "script.asked"
	ScriptHeldBack = "script.held"
	ScriptLeft     = "script.left"
	ScriptStarted  = "script.started"
	ScriptStop     = "script.stop"
	ScriptEnded    = "script.ended"
)

// ScriptState is how far one script of one merge got.
type ScriptState string

const (
	// ScriptDue waits for its turn, ScriptHeld for a person.
	ScriptDue     ScriptState = "due"
	ScriptHeld    ScriptState = "held"
	ScriptRunning ScriptState = "running"
	ScriptDone    ScriptState = "done"
	ScriptFailed  ScriptState = "failed"
	ScriptStopped ScriptState = "stopped"
	// ScriptUnknown is a start whose end nobody saw. Reel never starts it again by itself.
	ScriptUnknown ScriptState = "unknown"
	// ScriptDropped is one a person said need not run.
	ScriptDropped ScriptState = "left"
)

// Why a script is held.
const (
	HeldChanged = "changed"
	HeldOff     = "off"
	HeldAsks    = "asks"
	HeldOld     = "old"
)

// ScriptAge is how long after Reel recorded a merge a script of it may start by itself.
const ScriptAge = 24 * time.Hour

// scriptSchema is the form of what the events of scripts hold.
const scriptSchema = 1

// ScriptEntry is one script of a plan, in the order of the list.
type ScriptEntry struct {
	Run     string        `json:"run"`
	Timeout time.Duration `json:"timeout"`
	Ask     bool          `json:"ask"`
}

// ScriptPlan is what is to run for one merge: the list as the commit holds it, and the digest of it
// and its files. Problem says why the commit's list could not be taken, and then there is none.
type ScriptPlan struct {
	Commit, Digest, Problem string
	Scripts                 []ScriptEntry
}

// Script is one script of one merge as it stands.
type Script struct {
	Path  string
	State ScriptState
	// Held is why it is held, HeldUnder what the person had allowed then.
	Held, HeldUnder string
	// Seq names the state: what a person presses, and what a start claims.
	Seq     int64
	Ask     bool
	Timeout time.Duration
	// Commit and Digest are what it runs at, or ran at.
	Commit, Digest string
	// ByPerson says that a person pressed for this start.
	ByPerson bool
	// ID is that of the last start, Try its number, Tried the ids of every start, the oldest first.
	ID             string
	Try            int
	Tried          []string
	Started, Ended time.Time
	// Stop says that a person asked the running one to stop.
	Stop bool
	// Note says how it ended, Output is the digest of what it printed.
	Note, Output string
}

// Scripts are the records of one merge's scripts.
type Scripts struct {
	// Planned says that it is decided what runs for the merge.
	Planned         bool
	Commit, Problem string
	// ProblemSeq names the state of the problem as Seq does a script's; ProblemLeft says that a person
	// has seen it and leaves the merge without its scripts.
	ProblemSeq  int64
	ProblemLeft bool
	// Merged numbers the event of the merge, the same at every start; At is when Reel recorded it.
	Merged int64
	At     time.Time
	List   []Script
}

// Of is the script at path, and whether there is one.
func (s Scripts) Of(path string) (Script, bool) {
	for _, one := range s.List {
		if one.Path == path {
			return one, true
		}
	}
	return Script{}, false
}

// MergeScripts is a merge of a run whose scripts are to be looked at.
type MergeScripts struct {
	Run, Project string
	Merged       int64
}

// ScriptEnd is how a start of a script ended.
type ScriptEnd struct {
	Outcome      ScriptState
	Note, Output string
}

// scriptRecord is what an event of a script holds.
type scriptRecord struct {
	Schema int `json:"schema"`
	// Script is the path of the one the event is about.
	Script  string        `json:"script,omitempty"`
	Commit  string        `json:"commit,omitempty"`
	Digest  string        `json:"digest,omitempty"`
	Problem string        `json:"problem,omitempty"`
	Scripts []planned     `json:"scripts,omitempty"`
	Merged  int64         `json:"merged,omitempty"`
	At      *time.Time    `json:"at,omitempty"`
	ID      string        `json:"id,omitempty"`
	Why     string        `json:"why,omitempty"`
	Under   string        `json:"under,omitempty"`
	Timeout time.Duration `json:"timeout,omitempty"`
	Ask     bool          `json:"ask,omitempty"`
	Outcome ScriptState   `json:"outcome,omitempty"`
	Note    string        `json:"note,omitempty"`
	Output  string        `json:"output,omitempty"`
}

// planned is a script of a plan with the state it began in.
type planned struct {
	ScriptEntry
	Held string `json:"held,omitempty"`
}

// ScriptsOf reads the scripts of a run's merge.
func ScriptsOf(tx Tx, run string) (out Scripts, err error) {
	events, err := tx.RunEvents(EventFilter{Run: run, Types: []string{"script."}})
	if err != nil {
		return out, err
	}
	for _, e := range events {
		r, err := readScript(e)
		if err != nil {
			return out, err
		}
		if e.Type == ScriptPlanned {
			if out.Planned {
				continue
			}
			out.Planned, out.Commit, out.Problem, out.Merged = true, r.Commit, r.Problem, r.Merged
			if r.Problem != "" {
				out.ProblemSeq = e.Seq
			}
			if r.At != nil {
				out.At = *r.At
			}
			for _, p := range r.Scripts {
				s := Script{Path: p.Run, State: ScriptDue, Seq: e.Seq, Ask: p.Ask, Timeout: p.Timeout, Commit: r.Commit, Digest: r.Digest}
				if p.Held != "" {
					s.State, s.Held, s.HeldUnder = ScriptHeld, p.Held, r.Under
				}
				out.List = append(out.List, s)
			}
			continue
		}
		if e.Type == ScriptLeft && r.Script == "" {
			out.ProblemLeft = true
			continue
		}
		i := slices.IndexFunc(out.List, func(s Script) bool { return s.Path == r.Script })
		if i < 0 {
			continue
		}
		s := &out.List[i]
		switch e.Type {
		case ScriptAsked:
			s.State, s.Held, s.HeldUnder, s.ByPerson, s.Seq = ScriptDue, "", "", true, e.Seq
			s.Commit, s.Digest, s.Timeout, s.Ask = r.Commit, r.Digest, r.Timeout, r.Ask
		case ScriptHeldBack:
			s.State, s.Held, s.HeldUnder, s.Seq = ScriptHeld, r.Why, r.Under, e.Seq
		case ScriptLeft:
			s.State, s.Seq = ScriptDropped, e.Seq
		case ScriptStarted:
			s.State, s.Seq, s.ID, s.Started, s.Ended = ScriptRunning, e.Seq, r.ID, e.OccurredAt, time.Time{}
			s.Tried = append(s.Tried, r.ID)
			s.Try, s.Stop, s.Note, s.Output = len(s.Tried), false, "", ""
		case ScriptStop:
			// The state is the same: a second press answers the same start.
			s.Stop = true
		case ScriptEnded:
			if s.State == ScriptRunning && s.ID == r.ID {
				s.State, s.Seq, s.Ended, s.Note, s.Output = r.Outcome, e.Seq, e.OccurredAt, r.Note, r.Output
			}
		}
	}
	return out, nil
}

func readScript(e journal.Event) (r scriptRecord, err error) {
	if err := json.Unmarshal([]byte(e.Reason), &r); err != nil || r.Schema != scriptSchema {
		return r, fmt.Errorf("the record %d of a script cannot be read: %q", e.Seq, e.Reason)
	}
	return r, nil
}

// ScriptSaid is an event of a script as the journal on a page shows it, its reason else.
func ScriptSaid(e journal.Event) string {
	if !strings.HasPrefix(e.Type, "script.") {
		return e.Reason
	}
	r, err := readScript(e)
	if err != nil {
		return e.Reason
	}
	words := []string{r.Script, string(r.Outcome), r.Why, r.Note, r.Problem}
	for _, p := range r.Scripts {
		words = append(words, p.Run)
	}
	return strings.Join(slices.DeleteFunc(words, func(w string) bool { return w == "" }), ", ")
}

func (c *change) script(r *Run, kind string, record scriptRecord) error {
	record.Schema = scriptSchema
	reason, err := json.Marshal(record)
	if err != nil {
		return err
	}
	return c.event(runScope(r), kind, string(reason))
}

func refusedScript(why string) error { return fmt.Errorf("%w: %s", ErrRefused, why) }

// AllowScripts records that a person allows the list and the files the digest names. Merges count from
// the first yes; a yes to a changed text keeps that.
func (e *Engine) AllowScripts(ctx context.Context, project, digest string) error {
	if digest == "" {
		return refusedScript("there is nothing to allow")
	}
	return e.write(ctx, journal.Person, func(c *change) error {
		p, err := c.Project(project)
		if err != nil || p.ScriptsDigest == digest {
			return err
		}
		if err := c.event(journal.Scope{Project: project}, ScriptsAllowed, digest); err != nil {
			return err
		}
		if p.ScriptsDigest == "" {
			if p.ScriptsSince, err = c.LastEvent(); err != nil {
				return err
			}
		}
		p.ScriptsDigest = digest
		return c.UpdateProject(p)
	})
}

// TurnScriptsOff takes the allowance back.
func (e *Engine) TurnScriptsOff(ctx context.Context, project string) error {
	return e.write(ctx, journal.Person, func(c *change) error {
		p, err := c.Project(project)
		if err != nil || p.ScriptsDigest == "" {
			return err
		}
		p.ScriptsDigest, p.ScriptsSince = "", 0
		if err := c.UpdateProject(p); err != nil {
			return err
		}
		return c.event(journal.Scope{Project: project}, ScriptsOff, "")
	})
}

// ScriptsAllowedAt is when the person last allowed the project's scripts, zero when never.
func (e *Engine) ScriptsAllowedAt(ctx context.Context, project string) (at time.Time, err error) {
	err = e.Store.Read(ctx, func(tx Tx) error {
		// An event of a project stands under no run.
		events, err := tx.RunEvents(EventFilter{Types: []string{ScriptsAllowed}})
		for _, event := range events {
			if event.Project == project {
				at = event.RecordedAt
			}
		}
		return err
	})
	return at, err
}

// mergedOf is the event of the merge of a run, false when Reel merged nothing of it.
func mergedOf(tx Tx, run string) (journal.Event, bool, error) {
	events, err := tx.RunEvents(EventFilter{Run: run, Types: []string{PullMerged}, Limit: 1})
	if err != nil || len(events) == 0 {
		return journal.Event{}, false, err
	}
	return events[0], true, nil
}

// UnplannedScripts are the merges that count and have no plan yet, the oldest first. None counts in a
// project whose scripts nobody allows.
func (e *Engine) UnplannedScripts(ctx context.Context) (out []MergeScripts, err error) {
	err = e.Store.Read(ctx, func(tx Tx) error {
		projects, err := tx.Projects()
		if err != nil {
			return err
		}
		for _, p := range projects {
			if p.ScriptsDigest == "" {
				continue
			}
			runs, err := tx.Runs(RunFilter{Project: p.ID, Status: RunCompleted})
			if err != nil {
				return err
			}
			for _, r := range runs {
				said, err := tx.RunEvents(EventFilter{Run: r.ID, Types: []string{PullMerged, ScriptPlanned}})
				if err != nil {
					return err
				}
				if len(said) == 1 && said[0].Type == PullMerged && said[0].Seq > p.ScriptsSince {
					out = append(out, MergeScripts{Run: r.ID, Project: p.ID, Merged: said[0].Seq})
				}
			}
		}
		return nil
	})
	slices.SortFunc(out, byMerge)
	return out, err
}

func byMerge(a, b MergeScripts) int { return int(a.Merged - b.Merged) }

// PlanScripts writes once what runs for a run's merge, and how each script begins: due, or held for a
// person.
func (e *Engine) PlanScripts(ctx context.Context, run string, plan ScriptPlan) error {
	return e.write(ctx, journal.Reel, func(c *change) error {
		r, err := c.Run(run)
		if err != nil {
			return err
		}
		p, err := c.Project(r.Project)
		if err != nil {
			return err
		}
		merged, ok, err := mergedOf(c, run)
		if err != nil || !ok || p.ScriptsDigest == "" || merged.Seq <= p.ScriptsSince {
			return err
		}
		if s, err := ScriptsOf(c, run); err != nil || s.Planned {
			return err
		}
		record := scriptRecord{Commit: plan.Commit, Digest: plan.Digest, Problem: plan.Problem, Under: p.ScriptsDigest,
			Merged: merged.Seq, At: &merged.RecordedAt}
		for _, entry := range plan.Scripts {
			one := planned{ScriptEntry: entry}
			switch {
			case plan.Digest != p.ScriptsDigest:
				one.Held = HeldChanged
			case entry.Ask:
				one.Held = HeldAsks
			case c.now.Sub(merged.RecordedAt) > ScriptAge:
				one.Held = HeldOld
			}
			record.Scripts = append(record.Scripts, one)
		}
		return c.script(&r, ScriptPlanned, record)
	})
}

// OpenScripts are the merges with a script that is due or runs, the oldest first.
func (e *Engine) OpenScripts(ctx context.Context) (out []MergeScripts, err error) {
	err = e.Store.Read(ctx, func(tx Tx) error {
		runs, err := tx.Runs(RunFilter{Status: RunCompleted})
		if err != nil {
			return err
		}
		for _, r := range runs {
			s, err := ScriptsOf(tx, r.ID)
			if err != nil {
				return err
			}
			if slices.ContainsFunc(s.List, func(one Script) bool { return one.State == ScriptDue || one.State == ScriptRunning }) {
				out = append(out, MergeScripts{Run: r.ID, Project: r.Project, Merged: s.Merged})
			}
		}
		return nil
	})
	slices.SortFunc(out, byMerge)
	return out, err
}

// onScript reads a script of a run in a transaction that may move it.
func (e *Engine) onScript(ctx context.Context, by journal.Actor, run, path string, do func(*change, *Run, Scripts, Script) error) error {
	return e.write(ctx, by, func(c *change) error {
		r, err := c.Run(run)
		if err != nil {
			return err
		}
		all, err := ScriptsOf(c, run)
		if err != nil {
			return err
		}
		one, ok := all.Of(path)
		if !ok {
			return refusedScript("the run has no script " + path)
		}
		return do(c, &r, all, one)
	})
}

// StartScript claims a due script for the start named id, and asks in the same transaction whether it
// still may start: the person allows this very text, and, unless they pressed for it, the merge is
// fresh. What may not is held, and false is returned.
func (e *Engine) StartScript(ctx context.Context, run, path string, seq int64, id string) (started Script, ok bool, err error) {
	err = e.onScript(ctx, journal.Reel, run, path, func(c *change, r *Run, all Scripts, one Script) error {
		if one.State != ScriptDue || one.Seq != seq {
			return nil
		}
		p, err := c.Project(r.Project)
		if err != nil {
			return err
		}
		why := ""
		switch {
		case p.ScriptsDigest == "":
			why = HeldOff
		case p.ScriptsDigest != one.Digest:
			why = HeldChanged
		case !one.ByPerson && c.now.Sub(all.At) > ScriptAge:
			why = HeldOld
		}
		if why != "" {
			return c.script(r, ScriptHeldBack, scriptRecord{Script: path, Why: why, Under: p.ScriptsDigest})
		}
		if err := c.script(r, ScriptStarted, scriptRecord{Script: path, ID: id, Commit: one.Commit, Digest: one.Digest}); err != nil {
			return err
		}
		now, err := ScriptsOf(c, run)
		started, ok = now.Of(path)
		return err
	})
	if err != nil {
		return Script{}, false, err
	}
	return started, ok, nil
}

// EndScript writes how the start named id ended. The end of another start says nothing.
func (e *Engine) EndScript(ctx context.Context, run, path, id string, end ScriptEnd) error {
	return e.onScript(ctx, journal.Reel, run, path, func(c *change, r *Run, _ Scripts, one Script) error {
		if one.State != ScriptRunning || one.ID != id {
			return nil
		}
		return c.script(r, ScriptEnded, scriptRecord{Script: path, ID: id, Outcome: end.Outcome, Note: end.Note, Output: end.Output})
	})
}

const movedScript = "the script has moved on since this was shown, so nothing was done"

// resting reports whether a script waits for a person or ended without doing its work for sure.
func resting(s ScriptState) bool {
	return s == ScriptHeld || s == ScriptFailed || s == ScriptStopped || s == ScriptUnknown
}

// AskScript is a person's Run or Run again, with the text that was just fetched.
func (e *Engine) AskScript(ctx context.Context, run, path string, seq int64, plan ScriptPlan) error {
	return e.onScript(ctx, journal.Person, run, path, func(c *change, r *Run, _ Scripts, one Script) error {
		if one.Seq != seq || !resting(one.State) {
			return refusedScript(movedScript)
		}
		p, err := c.Project(r.Project)
		if err != nil {
			return err
		}
		if plan.Digest == "" || p.ScriptsDigest != plan.Digest {
			return refusedScript("the scripts are not the ones you allowed; look at them in the settings")
		}
		i := slices.IndexFunc(plan.Scripts, func(s ScriptEntry) bool { return s.Run == path })
		if i < 0 {
			return refusedScript(path + " is not in the list any more")
		}
		return c.script(r, ScriptAsked, scriptRecord{Script: path, Commit: plan.Commit, Digest: plan.Digest,
			Timeout: plan.Scripts[i].Timeout, Ask: plan.Scripts[i].Ask})
	})
}

// LeaveScript is a person's word that a script need not run. With no path it is said of a merge whose
// list could not be taken.
func (e *Engine) LeaveScript(ctx context.Context, run, path string, seq int64) error {
	if path == "" {
		return e.leaveProblem(ctx, run, seq)
	}
	return e.onScript(ctx, journal.Person, run, path, func(c *change, r *Run, _ Scripts, one Script) error {
		if one.Seq != seq || !resting(one.State) {
			return refusedScript(movedScript)
		}
		return c.script(r, ScriptLeft, scriptRecord{Script: path})
	})
}

func (e *Engine) leaveProblem(ctx context.Context, run string, seq int64) error {
	return e.write(ctx, journal.Person, func(c *change) error {
		r, err := c.Run(run)
		if err != nil {
			return err
		}
		s, err := ScriptsOf(c, run)
		if err != nil {
			return err
		}
		if s.Problem == "" || s.ProblemLeft || s.ProblemSeq != seq {
			return refusedScript(movedScript)
		}
		return c.script(&r, ScriptLeft, scriptRecord{})
	})
}

// StopScript is a person's word to stop a script that runs.
func (e *Engine) StopScript(ctx context.Context, run, path string, seq int64) error {
	return e.onScript(ctx, journal.Person, run, path, func(c *change, r *Run, _ Scripts, one Script) error {
		if one.Seq != seq || one.State != ScriptRunning {
			return refusedScript(movedScript)
		}
		if one.Stop {
			return nil
		}
		return c.script(r, ScriptStop, scriptRecord{Script: path})
	})
}

// ScriptMark is the word the list of runs has for a merge's scripts: "failed" or "unknown" for a start
// that did not do its work for sure, "waits" for one that waits for a person or a list that could not
// be taken, "" for none of that.
func ScriptMark(s Scripts) string {
	has := func(state ScriptState) bool {
		return slices.ContainsFunc(s.List, func(one Script) bool { return one.State == state })
	}
	switch {
	case has(ScriptFailed):
		return "failed"
	case has(ScriptUnknown):
		return "unknown"
	case has(ScriptHeld), s.Problem != "" && !s.ProblemLeft:
		return "waits"
	}
	return ""
}
