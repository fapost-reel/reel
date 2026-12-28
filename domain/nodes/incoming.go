package nodes

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/notices"
)

// The requests for the person's review have no table: they are what the events say that stand under a project and no
// run. One pull request and one account are one request, however many folders of the repository are connected.

// incomingOld is how long before the first look at its source a request may have come for the person to be told of it.
const incomingOld = 24 * time.Hour

// IncomingOf are the requests that the connected projects know, each as its newest event has it.
func IncomingOf(tx Tx) ([]external.KeptIncoming, error) {
	known, _, err := incoming(tx)
	return known, err
}

// incoming are the requests of the connected projects and those of the disconnected ones.
func incoming(tx Tx) (known, gone []external.KeptIncoming, err error) {
	projects, err := tx.Projects()
	if err != nil {
		return nil, nil, err
	}
	events, err := tx.RunEvents(EventFilter{Types: []string{external.IncomingRequest}})
	if err != nil {
		return nil, nil, err
	}
	var here, there []journal.Event
	for _, e := range events {
		if slices.ContainsFunc(projects, func(p Project) bool { return p.ID == e.Project }) {
			here = append(here, e)
		} else {
			there = append(there, e)
		}
	}
	if known, err = external.IncomingOf(here); err != nil {
		return nil, nil, err
	}
	gone, err = external.IncomingOf(there)
	return known, gone, err
}

// IncomingAt is the request that an event of a connected project tells of.
func IncomingAt(tx Tx, project string, seq int64) (in external.Incoming, err error) {
	if _, err := tx.Project(project); err != nil {
		return in, err
	}
	events, err := tx.Events(max(seq, 1)-1, 1)
	if err != nil {
		return in, err
	}
	if len(events) != 1 || events[0].Seq != seq || events[0].Project != project || events[0].Type != external.IncomingRequest {
		return in, fmt.Errorf("%w: no request for a review", ErrNotFound)
	}
	return external.ReadIncoming(events[0])
}

// RecordIncoming keeps how a request stands, where that is another turn or the person reviewed since. It keeps none
// that is over when it is first seen, and lets no state go for one that could not be read. A disconnected project
// takes nothing.
func (e *Engine) RecordIncoming(ctx context.Context, project string, in external.Incoming) error {
	in.Title, in.Author, in.Unread = notices.OneLine(in.Title, ""), notices.OneLine(in.Author, ""), notices.OneLine(in.Unread, "")
	return e.write(ctx, journal.Reel, func(c *change) error {
		if _, err := c.Project(project); err != nil {
			return err
		}
		known, gone, err := incoming(c)
		if err != nil {
			return err
		}
		stands := func(k external.KeptIncoming) bool {
			return k.Same(in) && k.State == in.State && k.Reviewed.Equal(in.Reviewed) && k.Unread == in.Unread
		}
		was := slices.IndexFunc(known, func(k external.KeptIncoming) bool { return k.Same(in) })
		switch {
		case was < 0 && in.State == external.Done, was >= 0 && stands(known[was]):
			return nil
		case was >= 0 && in.State == "" && known[was].State != "" && (in.Reviewed.IsZero() || in.Reviewed.Equal(known[was].Reviewed)):
			return nil
		}
		kind := external.SourceForge
		if in.Mention != nil {
			kind = external.SourceChannel
		}
		_, _, first, err := sourceOf(c, project, kind)
		if err != nil {
			return err
		}
		if first.IsZero() {
			first = c.now
		}
		in.Quiet = !in.Since.IsZero() && in.Since.Before(first.Add(-incomingOld)) || slices.ContainsFunc(gone, stands)
		reason, err := in.Reason()
		if err != nil {
			return err
		}
		return c.event(journal.Scope{Project: project}, external.IncomingRequest, reason)
	})
}

// sourceOf is the last word on a kind of source in a project, and since when the one of that name is read. Another name
// is another source, and what was before the project was disconnected is over.
func sourceOf(tx Tx, project, kind string) (event string, last external.IncomingSource, first time.Time, err error) {
	events, err := tx.RunEvents(EventFilter{Types: []string{projectDisconnected, external.IncomingRead, external.IncomingUnread}})
	if err != nil {
		return "", last, first, err
	}
	var read string
	for _, e := range events {
		if e.Project != project {
			continue
		}
		if e.Type == projectDisconnected {
			event, last, first, read = "", external.IncomingSource{}, time.Time{}, ""
			continue
		}
		s, err := external.ReadSource(e)
		if err != nil {
			return "", last, first, err
		}
		if s.Kind != kind {
			continue
		}
		event, last = e.Type, s
		if e.Type == external.IncomingRead && (first.IsZero() || s.Name != read) {
			first, read = e.RecordedAt, s.Name
		}
	}
	return event, last, first, nil
}

// IncomingRead notes that a source was read, where that is news.
func (e *Engine) IncomingRead(ctx context.Context, project string, s external.IncomingSource) error {
	s.Why = ""
	return e.noteSource(ctx, project, external.IncomingRead, s)
}

// IncomingUnread notes that a source is not read, or not to its end, and why.
func (e *Engine) IncomingUnread(ctx context.Context, project string, s external.IncomingSource) error {
	s.Why = notices.OneLine(s.Why, "")
	return e.noteSource(ctx, project, external.IncomingUnread, s)
}

func (e *Engine) noteSource(ctx context.Context, project, kind string, s external.IncomingSource) error {
	reason, err := s.Reason()
	if err != nil {
		return err
	}
	return e.write(ctx, journal.Reel, func(c *change) error {
		if _, err := c.Project(project); err != nil {
			return err
		}
		event, last, _, err := sourceOf(c, project, s.Kind)
		if err != nil || event == kind && last.Name == s.Name && last.Why == s.Why {
			return err
		}
		return c.event(journal.Scope{Project: project}, kind, reason)
	})
}

// incomingKind is what an event of a request says: that the person is waited for, while no newer one says otherwise.
func incomingKind(tx Tx, e journal.Event) (string, error) {
	in, err := external.ReadIncoming(e)
	if err != nil || in.Quiet || !in.Asks() {
		return "", err
	}
	known, err := IncomingOf(tx)
	if err != nil || !slices.ContainsFunc(known, func(k external.KeptIncoming) bool { return k.Seq == e.Seq }) {
		return "", err
	}
	return noticeIncoming, nil
}
