package nodes

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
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

// IncomingToAsk are those and what is left of the disconnected projects: a request that only a message told of is found
// by no search again, so whoever is connected to its repository takes it over.
func IncomingToAsk(tx Tx) ([]external.KeptIncoming, error) {
	known, gone, err := incoming(tx)
	for _, left := range gone {
		if left.Mention != nil && left.State != external.Done && !slices.ContainsFunc(known, func(k external.KeptIncoming) bool { return k.Same(left.Incoming) }) {
			known = append(known, left)
		}
	}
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
// that is over when it is first seen, unless a disconnected project knows it as one that is not: it would be asked about
// for good. It lets no state go for one that could not be read. A disconnected project takes nothing.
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
			return k.Same(in) && k.State == in.State && k.Reviewed.Equal(in.Reviewed) && external.SameWhy(k.Unread, in.Unread)
		}
		was := slices.IndexFunc(known, func(k external.KeptIncoming) bool { return k.Same(in) })
		switch {
		case was >= 0 && stands(known[was]):
			return nil
		case was < 0 && in.State == external.Done && !slices.ContainsFunc(gone, func(k external.KeptIncoming) bool { return k.Same(in) && k.State != external.Done }):
			return nil
		case was >= 0 && in.State == "" && known[was].State != "" && (in.Reviewed.IsZero() || in.Reviewed.Equal(known[was].Reviewed)):
			return nil
		}
		kind := external.SourceForge
		if in.Mention != nil {
			kind = external.SourceChannel
		}
		source, err := sourceOf(c, project, kind)
		if err != nil {
			return err
		}
		first := source.First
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

// Looked is what the events say of one kind of source in a project. What was before the project was disconnected is over.
type Looked struct {
	// Event is the newest of them, "" for none, and Last its record.
	Event string
	Last  external.IncomingSource
	// Name is the one it was read by last, First since when and Seq the event that says so. Another name is another
	// source.
	Name  string
	First time.Time
	Seq   int64
	// Unread is since when it is not read, zero while it is.
	Unread time.Time
}

// sourceOf is how the last reading of a source of a project ended: the zero Looked when nothing read it yet.
func sourceOf(tx Tx, project, kind string) (out Looked, err error) {
	events, err := tx.RunEvents(EventFilter{Types: []string{projectDisconnected, external.IncomingRead, external.IncomingUnread}})
	if err != nil {
		return out, err
	}
	for _, e := range events {
		if e.Project != project {
			continue
		}
		if e.Type == projectDisconnected {
			out = Looked{}
			continue
		}
		s, err := external.ReadSource(e)
		if err != nil {
			return Looked{}, err
		}
		if s.Kind != kind {
			continue
		}
		out.Event, out.Last = e.Type, s
		switch {
		case e.Type == external.IncomingUnread:
			if out.Unread.IsZero() {
				out.Unread = e.RecordedAt
			}
			continue
		case out.First.IsZero() || s.Name != out.Name:
			out.Name, out.First, out.Seq = s.Name, e.RecordedAt, e.Seq
		}
		out.Unread = time.Time{}
	}
	return out, nil
}

// Requests are what the person was asked to review in the repository of a project, and how its sources are read.
type Requests struct {
	Known          []external.KeptIncoming
	Forge, Channel Looked
}

// IncomingHere are the requests to the account in use. One may stand under another folder of the repository, which
// found it first: its address tells. The forge has no name while nobody has read it as this account.
func IncomingHere(tx Tx, p Project) (out Requests, err error) {
	if out.Forge, err = sourceOf(tx, p.ID, external.SourceForge); err != nil {
		return out, err
	}
	if out.Channel, err = sourceOf(tx, p.ID, external.SourceChannel); err != nil {
		return out, err
	}
	known, err := IncomingOf(tx)
	if err != nil {
		return out, err
	}
	repository, looked := external.OfForge(out.Forge.Name)
	account := cmp.Or(p.Account, looked)
	if !strings.EqualFold(account, looked) {
		// What another account was asked says nothing of this one.
		out.Forge.Name = ""
	}
	for _, k := range known {
		// A repository that was renamed has another address than its origin: what this folder found since it has that
		// origin is its own all the same.
		here := k.Project == p.ID && k.Seq > out.Forge.Seq
		if _, address, _ := strings.Cut(k.Pull, "://"); repository != "" && !here {
			here = strings.HasPrefix(strings.ToLower(address), strings.ToLower(repository)+"/")
		}
		if here && (account == "" || strings.EqualFold(k.As, account)) {
			out.Known = append(out.Known, k)
		}
	}
	return out, nil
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

// IncomingLeft ends the silence of a source that nobody looks at any more.
func (e *Engine) IncomingLeft(ctx context.Context, project, kind string) error {
	return e.write(ctx, journal.Reel, func(c *change) error {
		was, err := sourceOf(c, project, kind)
		if err != nil || was.Unread.IsZero() {
			return err
		}
		reason, err := external.IncomingSource{Kind: kind, Name: was.Name}.Reason()
		if err != nil {
			return err
		}
		return c.event(journal.Scope{Project: project}, external.IncomingRead, reason)
	})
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
		was, err := sourceOf(c, project, s.Kind)
		if err != nil || was.Event == kind && was.Last.Name == s.Name && external.SameWhy(was.Last.Why, s.Why) {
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
