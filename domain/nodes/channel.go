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

const (
	// messageFresh is how long after Reel recorded it a pull request or a merge is still told of, so that the
	// first token does not bring a question about every old one.
	messageFresh = 24 * time.Hour
	// MessageLost is how long a sending may take. One that is older was cut off.
	MessageLost = time.Minute
	// messageTitle is how much of a task's title goes into a draft, in letters.
	messageTitle = 300
)

func refusedMessage(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrRefused}, args...)...)
}

var errMessageOver = refusedMessage("that question about a message to the team is over")

// PullTalk is a pull request of a project and the messages to the team about it.
type PullTalk struct {
	external.PullMessages
	// Pull is its address, and Run the newest run that sent it: the events stand under that.
	Pull string
	Run  Run
	// Opened and Merged are when Reel recorded that, zero for never. Ended says that it is merged or closed.
	Opened, Merged time.Time
	Ended          bool
}

// Open is the message nobody has decided about yet, nil for none.
func (t PullTalk) Open() *external.Message { return t.PullMessages.Open(t.Ended) }

// PullTalks are the pull requests that the runs of a project sent, or of every project for "", in the order they
// first came.
func PullTalks(tx Tx, project string) ([]PullTalk, error) {
	all, err := tx.RunEvents(EventFilter{Every: true, Types: []string{PullOpened, PullMerged, PullUnwatched, PullAgain, external.ChannelEvents}})
	if err != nil {
		return nil, err
	}
	all = slices.DeleteFunc(all, func(e journal.Event) bool { return project != "" && e.Project != project })
	var out []PullTalk
	at, events := map[string]int{}, map[string][]journal.Event{}
	for _, e := range all {
		if e.Type != PullOpened || e.Reason == "" {
			continue
		}
		i := slices.IndexFunc(out, func(t PullTalk) bool { return t.Pull == e.Reason })
		if i < 0 {
			i, out = len(out), append(out, PullTalk{Pull: e.Reason})
		}
		at[e.Run], out[i].Opened, out[i].Run = i, e.RecordedAt, Run{ID: e.Run}
	}
	for _, e := range all {
		i, sent := at[e.Run]
		switch {
		case !sent:
		case e.Type == PullOpened, e.Type == PullAgain:
			// One that was closed may be open again. One that was merged is not.
			out[i].Ended = !out[i].Merged.IsZero()
		case e.Type == PullMerged:
			out[i].Ended = true
			if out[i].Merged.IsZero() {
				out[i].Merged = e.RecordedAt
			}
		case e.Type == PullUnwatched:
			out[i].Ended = true
		default:
			events[out[i].Pull] = append(events[out[i].Pull], e)
		}
	}
	// All at once: a query for each would be paid for every run that ever ended, at each refresh of a page.
	runs, err := tx.Runs(RunFilter{Project: project})
	if err != nil {
		return nil, err
	}
	of := map[string]Run{}
	for _, r := range runs {
		of[r.ID] = r
	}
	for i := range out {
		out[i].Run = of[out[i].Run.ID]
		if out[i].PullMessages, err = external.MessagesOf(events[out[i].Pull], out[i].Ended); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// TalkOfRun is the pull request a run sent, false when it sent none.
func TalkOfRun(tx Tx, r Run) (PullTalk, bool, error) {
	pull, err := pullOpened(tx, r.ID)
	if err != nil || pull == "" {
		return PullTalk{}, false, err
	}
	all, err := PullTalks(tx, r.Project)
	i := slices.IndexFunc(all, func(t PullTalk) bool { return t.Pull == pull })
	if err != nil || i < 0 {
		return PullTalk{}, false, err
	}
	return all[i], true, nil
}

// AskedMessage is a message to the team that waits for a person, and the run it stands under.
type AskedMessage struct {
	Run     Run
	Message external.Message
}

// AskedMessages are those of a project.
func AskedMessages(tx Tx, project string) (out []AskedMessage, err error) {
	any, err := tx.RunEvents(EventFilter{Every: true, Types: []string{external.MessageAsks}, Limit: 1})
	if err != nil || len(any) == 0 {
		return nil, err
	}
	all, err := PullTalks(tx, project)
	for _, t := range all {
		if m := t.Open(); m != nil && m.State != external.MessageSending {
			out = append(out, AskedMessage{Run: t.Run, Message: *m})
		}
	}
	return out, err
}

// MessageDue is a moment of a pull request that the team may be told of.
type MessageDue struct {
	PullTalk
	Moment external.Moment
	// Review is the last review the fixes answer.
	Review time.Time
}

// Since is when that came about, as far as the records say.
func (d MessageDue) Since() time.Time {
	switch d.Moment {
	case external.MomentMerged:
		return d.Merged
	case external.MomentFixed:
		return d.Review
	}
	return d.Opened
}

// Until is when it is too late to ask about it, zero for never.
func (d MessageDue) Until() time.Time {
	if d.Moment == external.MomentFixed {
		return time.Time{}
	}
	return d.Since().Add(messageFresh)
}

// due is the moment to ask about, "" for none. Each is asked about once, and a newer one takes the place of a
// question that is still open, though not of a message on its way.
func (t PullTalk) due(now, review time.Time) external.Moment {
	fresh := func(at time.Time) bool { return !at.IsZero() && now.Sub(at) <= messageFresh }
	if m := t.Open(); m != nil && m.State == external.MessageSending {
		return ""
	}
	switch fixed := t.Last(external.MomentFixed); {
	case t.Ended:
		if fresh(t.Merged) && t.Last(external.MomentMerged) == nil {
			return external.MomentMerged
		}
	case t.Request() != nil:
		if !review.IsZero() && (fixed == nil || review.After(fixed.Review)) {
			return external.MomentFixed
		}
	case fresh(t.Opened) && t.Last(external.MomentOpened) == nil:
		return external.MomentOpened
	}
	return ""
}

// MessagesDue are the pull requests of a project with something to ask the person about.
func (e *Engine) MessagesDue(ctx context.Context, project string) (out []MessageDue, err error) {
	var all []PullTalk
	digests, updates := map[string]string{}, map[string][]string{}
	if err := e.Store.Read(ctx, func(tx Tx) (err error) {
		if all, err = PullTalks(tx, project); err != nil {
			return err
		}
		for _, t := range all {
			if t.Ended || t.Request() == nil {
				continue
			}
			read, err := ReviewsOf(tx, t.Run.ID)
			if err != nil {
				return err
			}
			pull, err := PullOf(tx, t.Run.ID)
			if err != nil {
				return err
			}
			digests[t.Pull] = read.Digest
			for _, u := range pull.Updates {
				updates[t.Pull] = append(updates[t.Pull], u.Commit)
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	for _, t := range all {
		d := MessageDue{PullTalk: t}
		if digest := digests[t.Pull]; digest != "" {
			read, err := e.Reviews(ctx, digest)
			if err != nil {
				return nil, err
			}
			d.Review = external.RoundsOf(read, updates[t.Pull]).Fixed()
		}
		if d.Moment = t.due(e.Now(), d.Review); d.Moment != "" {
			out = append(out, d)
		}
	}
	return out, nil
}

// MessageTitle is what a task is called in a message to the team: what may leave the machine of its title, or its
// id.
func (e *Engine) MessageTitle(project Project, task string) string {
	title := ""
	if files, err := e.Tasks.Read(project.Path, task); err == nil {
		title = notices.Title(task, files.Brief)
	}
	return notices.Cut(notices.Plain(notices.Clean(cmp.Or(title, task))), messageTitle)
}

// messageEvent records what happened to the messages about a pull request.
func (c *change) messageEvent(t PullTalk, kind string, record external.MessageRecord) error {
	record.Pull = t.Pull
	reason, err := record.Reason()
	if err != nil {
		return err
	}
	return c.event(runScope(&t.Run), kind, reason)
}

// AskMessage asks the person whether to send the text, unless the moment has passed or was asked about since.
func (e *Engine) AskMessage(ctx context.Context, d MessageDue, place external.ChannelPlace, text string) error {
	return e.write(ctx, journal.Reel, func(c *change) error {
		r, err := c.Run(d.Run.ID)
		if err != nil {
			return err
		}
		t, found, err := TalkOfRun(c, r)
		if err != nil || !found || t.due(c.now, d.Review) != d.Moment {
			return err
		}
		return c.messageEvent(t, external.MessageAsks, external.MessageRecord{Moment: d.Moment, Name: place.Name, Text: text, Place: &place, Review: d.Review})
	})
}

// openMessage is the message a person answers about, by the number of its question: an old page answers no later one.
func openMessage(tx Tx, run string, seq int64) (PullTalk, external.Message, error) {
	r, err := tx.Run(run)
	if err != nil {
		return PullTalk{}, external.Message{}, err
	}
	t, _, err := TalkOfRun(tx, r)
	if err != nil {
		return t, external.Message{}, err
	}
	m := t.Open()
	if m == nil || m.Seq != seq {
		return t, external.Message{}, errMessageOver
	}
	return t, *m, nil
}

// onlyAPerson refuses an agent: what is said to the team in a person's name is that person's to say.
func onlyAPerson(ctx context.Context) error {
	if byAgent(ctx) {
		return refusedMessage("only a person decides about a message to the team, on Reel's page")
	}
	return nil
}

func sendable(tx Tx, run string, seq int64, text string) (PullTalk, external.Message, error) {
	if err := external.CheckMessage(text); err != nil {
		return PullTalk{}, external.Message{}, refusedMessage("%w", err)
	}
	t, m, err := openMessage(tx, run, seq)
	if err == nil && !m.Editable() {
		err = refusedMessage("the message is on its way, or nobody knows whether it arrived")
	}
	return t, m, err
}

// MessageToSend is the message a person wants to send with this text, checked before anything is asked of the
// service.
func (e *Engine) MessageToSend(ctx context.Context, run string, seq int64, text string) (m external.Message, err error) {
	if err := onlyAPerson(ctx); err != nil {
		return m, err
	}
	err = e.Store.Read(ctx, func(tx Tx) (err error) {
		_, m, err = sendable(tx, run, seq, text)
		return err
	})
	return m, err
}

// AskAgain puts the question anew for a channel that is not what the person saw, with the text they left.
func (e *Engine) AskAgain(ctx context.Context, run string, seq int64, place external.ChannelPlace, text string) error {
	return e.write(ctx, journal.Reel, func(c *change) error {
		t, m, err := sendable(c, run, seq, text)
		if err != nil {
			return err
		}
		return c.messageEvent(t, external.MessageAsks, external.MessageRecord{Moment: m.Moment, Name: place.Name, Text: text, Place: &place, Review: m.Review})
	})
}

// FailMessage records why the message was not sent though nothing was begun. The question stays, with the text the
// person left.
func (e *Engine) FailMessage(ctx context.Context, run string, seq int64, text, why string) error {
	return e.write(ctx, journal.Reel, func(c *change) error {
		t, m, err := sendable(c, run, seq, text)
		if err != nil {
			return err
		}
		return c.messageEvent(t, external.MessageFailed, external.MessageRecord{Asks: m.Seq, Moment: m.Moment, Name: m.Place.Name, Text: text, Why: why})
	})
}

// BeginMessage records that the message is sent now, on a person's word: the caller sends it once. from is the
// time by the clock of the service, before which it cannot have arrived.
func (e *Engine) BeginMessage(ctx context.Context, run string, seq int64, text string, from time.Time) (m external.Message, err error) {
	if err := onlyAPerson(ctx); err != nil {
		return m, err
	}
	err = e.write(ctx, journal.Person, func(c *change) error {
		t, found, err := sendable(c, run, seq, text)
		if err != nil {
			return err
		}
		m = found
		m.Text, m.From, m.Thread = text, from, ""
		if m.Moment == external.MomentFixed {
			request := t.Request()
			// Its thread is in the channel of the request and in no other.
			if request == nil || request.Place.Channel != m.Place.Channel {
				return errMessageOver
			}
			m.Thread = request.ID
		}
		record := m.Record()
		record.Try, record.Text, record.Thread, record.From = 0, m.Text, m.Thread, m.From
		if err := c.messageEvent(t, external.MessageSending, record); err != nil {
			return err
		}
		m.State = external.MessageSending
		m.Try, err = c.LastEvent()
		return err
	})
	return m, err
}

// EndMessage records how a sending ended, or what a look for it found. One that is known to have arrived is
// recorded whatever was said meanwhile, unless it was sent again since; anything else only while nobody has
// decided. looked says that Reel looked for it in the channel.
func (e *Engine) EndMessage(ctx context.Context, run string, m external.Message, end external.MessageEnd, looked bool) error {
	return e.write(ctx, journal.Reel, func(c *change) error {
		r, err := c.Run(run)
		if err != nil {
			return err
		}
		t, _, err := TalkOfRun(c, r)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(t.All, func(now external.Message) bool { return now.Seq == m.Seq && now.Try == m.Try })
		if i < 0 {
			return nil
		}
		now := t.All[i]
		waits := now.State == external.MessageSending || now.State == external.MessageUnknown && looked && !now.Looked
		if !waits && (end.State != external.MessageSent || now.State == external.MessageSent) {
			return nil
		}
		record := now.Record()
		record.ID, record.Link, record.Why, record.Looked = end.ID, end.Link, end.Why, looked && end.State == external.MessageUnknown
		return c.messageEvent(t, end.State, record)
	})
}

// SkipMessage is a person's word that nothing is said to the team this time.
func (e *Engine) SkipMessage(ctx context.Context, run string, seq int64) error {
	return e.decideMessage(ctx, run, seq, external.MessageSkipped, "")
}

// AnswerMessage is a person's word on a message of which nobody knows whether it arrived. One that did not may be
// sent again, by another press.
func (e *Engine) AnswerMessage(ctx context.Context, run string, seq int64, arrived bool) error {
	if arrived {
		return e.decideMessage(ctx, run, seq, external.MessageSent, "you saw it there")
	}
	return e.decideMessage(ctx, run, seq, external.MessageFailed, "you said that it did not arrive")
}

func (e *Engine) decideMessage(ctx context.Context, run string, seq int64, state, why string) error {
	if err := onlyAPerson(ctx); err != nil {
		return err
	}
	return e.write(ctx, journal.Person, func(c *change) error {
		t, m, err := openMessage(c, run, seq)
		if err != nil {
			return err
		}
		if m.State == external.MessageSending || state != external.MessageSkipped && m.State != external.MessageUnknown {
			return refusedMessage("the message is not in the state this page shows: look again")
		}
		record := m.Record()
		record.Why = why
		return c.messageEvent(t, state, record)
	})
}

// HearTeam records what the team did under a request, and reports whether that says anything new. A reading with
// nothing new is written where it is the first, and where the one before failed.
func (e *Engine) HearTeam(ctx context.Context, run string, heard external.Heard) (news bool, err error) {
	err = e.write(ctx, journal.Reel, func(c *change) error {
		news = false
		r, err := c.Run(run)
		if err != nil {
			return err
		}
		t, found, err := TalkOfRun(c, r)
		if err != nil || !found {
			return err
		}
		var record external.MessageRecord
		if news = !t.Heard.Equal(heard); news {
			record.Heard = &heard
		} else if t.Read && t.WhySilent(record) == "" {
			return nil
		}
		return c.messageEvent(t, external.ChannelHeard, record)
	})
	return news, err
}

// ChannelUnread records why the channel of a pull request cannot be used or read for what the record names, once
// until that changes. A record without a reason ends the one that stands.
func (e *Engine) ChannelUnread(ctx context.Context, run string, record external.MessageRecord) error {
	return e.write(ctx, journal.Reel, func(c *change) error {
		r, err := c.Run(run)
		if err != nil {
			return err
		}
		t, found, err := TalkOfRun(c, r)
		if err != nil || !found || external.SameWhy(t.WhySilent(record), record.Why) {
			return err
		}
		return c.messageEvent(t, external.ChannelUnread, record)
	})
}

// messageKind is what an event of a message to the team says. A channel that is not read is said once a day for
// the whole project.
func messageKind(tx Tx, r Run, e journal.Event) (string, error) {
	t, _, err := TalkOfRun(tx, r)
	if err != nil {
		return "", err
	}
	if e.Type == external.MessageAsks {
		if m := t.Open(); m != nil && m.Seq == e.Seq && m.Editable() {
			return noticeMessageAsks, nil
		}
		return "", nil
	}
	if t.Unread == "" || external.MessageSaid(e) == "" {
		return "", nil
	}
	before, err := tx.RunEvents(EventFilter{Every: true, Types: []string{external.ChannelUnread}, Before: e.Seq})
	if err != nil || slices.ContainsFunc(before, func(x journal.Event) bool {
		return x.Project == e.Project && e.RecordedAt.Sub(x.RecordedAt) < 24*time.Hour && external.MessageSaid(x) != ""
	}) {
		return "", err
	}
	return noticeChannelUnread, nil
}

// aside reports an event that does not say that its run moved: a reading of the reviews or of the checks, and what
// happens to the card of its issue or to a message about it.
func aside(kind string) bool {
	return kind == PullReviews || kind == PullReviewsUnread || kind == PullChecks || strings.HasPrefix(kind, external.CardEvents) || strings.HasPrefix(kind, external.ChannelEvents)
}
