package nodes

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
)

// FindingStatus is where a finding of a review stands.
type FindingStatus string

const (
	FindingOpen      FindingStatus = "open"
	FindingFixed     FindingStatus = "fixed"
	FindingClosed    FindingStatus = "closed"
	FindingDeferred  FindingStatus = "deferred"
	FindingDismissed FindingStatus = "dismissed"
)

// Finding is one state of a finding of a task: rows are only added, and the last one of an id is how
// the finding stands.
type Finding struct {
	Seq int64
	journal.Scope
	ID, Severity           string
	Status                 FindingStatus
	Where, Summary, Reason string
	// FoundBy is the stage that reported it first, Round the round of review it did so in.
	FoundBy string
	Round   int
	By      journal.Actor
	At      time.Time
}

// Minor reports whether it is a P2 or a P3.
func (f Finding) Minor() bool { return f.Severity == "P2" || f.Severity == "P3" }

// Blocks reports whether the work cannot go on to be sent while it stands so.
func (f Finding) Blocks() bool {
	return (f.Severity == "P0" || f.Severity == "P1") && (f.Status == FindingOpen || f.Status == FindingFixed)
}

// Validate refuses what every store refuses.
func (f Finding) Validate() error {
	switch {
	case !slices.Contains([]string{"P0", "P1", "P2", "P3"}, f.Severity):
		return fmt.Errorf("%w: a finding of the severity %q", ErrRefused, f.Severity)
	case !slices.Contains([]FindingStatus{FindingOpen, FindingFixed, FindingClosed, FindingDeferred, FindingDismissed}, f.Status):
		return fmt.Errorf("%w: a finding of the status %q", ErrRefused, f.Status)
	case f.Status == FindingDeferred && !f.Minor():
		return fmt.Errorf("%w: a %s is not deferred", ErrRefused, f.Severity)
	case f.ID == "" || f.Summary == "":
		return fmt.Errorf("%w: a finding without an id or a summary", ErrRefused)
	}
	return nil
}

const (
	// RepairLimit is how often Reel sends a change back by itself before a person is asked.
	RepairLimit = 2
	// minorLimit is how many P2 and P3 of one report, or of the first one's Noticed, are recorded.
	minorLimit = 5
)

// number is the count in an id F<n>.
func number(id string) int {
	n, _ := strconv.Atoi(strings.TrimPrefix(id, "F"))
	return n
}

// ledger is each finding of the run's chain as it stands, the runs of a chain having their code in
// common. Rows that skip holds for are left out.
func ledger(tx Tx, r Run, skip func(Finding) bool) ([]Finding, error) {
	runs, err := chain(tx, r)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Findings(r.Project, r.Task)
	if err != nil {
		return nil, err
	}
	last := map[string]Finding{}
	for _, f := range rows {
		if slices.ContainsFunc(runs, func(x Run) bool { return x.ID == f.Run }) && (skip == nil || !skip(f)) {
			last[f.ID] = f
		}
	}
	return slices.SortedFunc(maps.Values(last), func(a, b Finding) int { return number(a.ID) - number(b.ID) }), nil
}

// CurrentFindings is each finding of the run's chain as it stands, in order of number.
func CurrentFindings(tx Tx, r Run) ([]Finding, error) { return ledger(tx, r, nil) }

func blocking(list []Finding) bool { return slices.ContainsFunc(list, Finding.Blocks) }

// keep adds one state of a finding; a new one gets the next number of the task.
func (c *change) keep(scope journal.Scope, by journal.Actor, f Finding) (Finding, error) {
	if f.ID == "" {
		rows, err := c.Findings(scope.Project, scope.Task)
		if err != nil {
			return f, err
		}
		next := c.taken
		for _, x := range rows {
			next = max(next, number(x.ID))
		}
		f.ID = "F" + strconv.Itoa(next+1)
	}
	f.Seq, f.Scope, f.By, f.At = 0, scope, by, c.now
	c.touch(scope.Run)
	return f, c.AppendFinding(f)
}

// ReviewNotes are the findings of review that the run's work leaves unmended, one line each, for a
// reader of the sent work.
func (e *Engine) ReviewNotes(ctx context.Context, run string) (deferred, dismissed []string, err error) {
	err = e.Store.Read(ctx, func(tx Tx) error {
		r, err := tx.Run(run)
		if err != nil {
			return err
		}
		list, err := ledger(tx, r, nil)
		for _, f := range list {
			line := fmt.Sprintf("%s %s %s — %s", f.ID, f.Severity, f.Where, f.Summary)
			switch f.Status {
			case FindingDeferred:
				deferred = append(deferred, line)
			case FindingDismissed:
				dismissed = append(dismissed, line+": "+f.Reason)
			}
		}
		return err
	})
	return deferred, dismissed, err
}

// Dismiss is a person's word that a P0 or a P1 a run waits on is none. When nothing blocks any
// more, the run goes on.
func (e *Engine) Dismiss(ctx context.Context, run, finding, reason string) error {
	reason = oneLine(reason)
	if reason == "" {
		return fmt.Errorf("%w: a finding is dismissed with a reason", ErrRefused)
	}
	// It goes into an artifact and the pull request.
	if kinds := artifacts.FindSecrets([]byte(reason)); len(kinds) > 0 {
		return fmt.Errorf("%w: the reason holds what looks like a secret (%s): take it out, then try again", ErrRefused, strings.Join(kinds, ", "))
	}
	return e.write(ctx, journal.Person, func(c *change) error {
		r, n, err := c.waiting(run, NeedReview)
		if err != nil {
			return err
		}
		list, err := ledger(c, r, nil)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(list, func(f Finding) bool { return f.ID == finding && f.Blocks() })
		if i < 0 {
			return fmt.Errorf("%w: %s is no P0 or P1 this run waits on", ErrRefused, finding)
		}
		f := list[i]
		f.Status, f.Reason = FindingDismissed, reason
		if list[i], err = c.keep(nodeScope(&r, &n), journal.Person, f); err != nil {
			return err
		}
		d := Decision{Scope: nodeScope(&r, &n), Kind: "dismiss", Question: "Dismiss " + f.ID + " at " + f.Where + "?", Options: []string{"dismiss", "keep"}, Choice: "dismiss", Reason: reason}
		if err := c.decide(d); err != nil || blocking(list) {
			return err
		}
		return e.advance(c, &r, &n)
	})
}
