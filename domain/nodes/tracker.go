package nodes

import (
	"context"
	"strings"

	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/tracker"
)

// issueOf is the issue of a task's state when the task's id begins with it, as Jig writes it: any
// other was put there by hand and names somebody else's work.
func issueOf(task, issue string) string {
	rest, ok := strings.CutPrefix(task, issue)
	if issue == "" || !ok || rest != "" && !strings.ContainsRune("-_.", rune(rest[0])) {
		return ""
	}
	return issue
}

// AllowTracker records that a person allows what the digest names of the project's tracker.File.
func (e *Engine) AllowTracker(ctx context.Context, project, digest string) error {
	return e.write(ctx, journal.Person, func(c *change) error {
		p, err := c.Project(project)
		if err != nil || p.TrackerConsent == digest {
			return err
		}
		p.TrackerConsent = digest
		if err := c.UpdateProject(p); err != nil {
			return err
		}
		return c.event(journal.Scope{Project: project}, "project.tracker_allowed", digest)
	})
}

// ReadingStarted writes down that an issue is about to be read, before anything is spent, and names
// the reading. One with no end says that Reel stopped meanwhile and what was spent is not known.
func (e *Engine) ReadingStarted(ctx context.Context, project, number string) (string, error) {
	id := newID()
	return id, e.write(ctx, journal.Person, func(c *change) error {
		if _, err := c.Project(project); err != nil {
			return err
		}
		return c.event(journal.Scope{Project: project, Attempt: id}, "issue.reading", number)
	})
}

// ReadingEnded writes down how the reading ended and what it spent. What was spent stands, also when
// the request that asked for the issue has ended.
func (e *Engine) ReadingEnded(ctx context.Context, project, id string, outcome tracker.Outcome, usage []journal.Measurement) error {
	scope := journal.Scope{Project: project, Attempt: id}
	return e.write(context.WithoutCancel(ctx), journal.Executor, func(c *change) error {
		if err := c.event(scope, "issue.read", string(outcome)); err != nil {
			return err
		}
		for _, m := range usage {
			// As Finish does: a fault of the adapter is not a fault of the reading.
			if err := m.Validate(); err != nil {
				if err := c.event(scope, "observation.invalid", err.Error()); err != nil {
					return err
				}
				m = m.Discarded()
			}
			o := journal.Observation{Scope: scope, Measurement: m, OccurredAt: c.now, RecordedAt: c.now}
			if err := c.AppendObservation(o); err != nil {
				return err
			}
		}
		return nil
	})
}
