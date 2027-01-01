package lead

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/secrets"
)

// The messages to the team in its channel. A loop of its own asks the person about each and reads what the team did
// under the request; it sends nothing. Only a press sends, once: what became of a message that nobody confirmed the
// loop looks for in the channel, and where it does not find it the person says.

// A message is looked for from before the time Slack gave last, by lookBefore, to lookAfter it.
const lookBefore, lookAfter = time.Minute, 5 * time.Minute

// ChannelSource reads what a commit says of the channel of a project's team.
type ChannelSource interface {
	// Channel is the section at a commit, false when there is none. What cannot be taken wraps
	// external.ErrChannel.
	Channel(ctx context.Context, root, commit string) (external.DeclaredChannel, bool, error)
}

func (l *Leader) speaks() bool { return l.Channel != nil && l.Keys != nil }

// asPerson gives do the person's token of Slack, read once and cleared after.
func (l *Leader) asPerson(ctx context.Context, do func(token []byte) error) error {
	token, err := l.Keys.Read(ctx, secrets.Slack)
	defer clear(token)
	switch {
	case errors.Is(err, secrets.ErrMissing):
		return external.ChannelFault{Why: "no token of Slack is saved: save it on the page This Mac", Lasts: true}
	case err != nil:
		return external.ChannelFault{Why: "the Keychain did not give the token of Slack"}
	}
	return do(token)
}

func (l *Leader) tellingTheTeam(ctx context.Context) {
	ticker := time.NewTicker(orElse(l.WatchPoll, 30*time.Second))
	defer ticker.Stop()
	next := map[string]time.Time{}
	for ctx.Err() == nil {
		// A new token may do what the one before could not.
		if l.newToken.Swap(false) {
			clear(next)
		}
		var projects []nodes.Project
		if err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) { projects, err = tx.Projects(); return err }); err != nil && ctx.Err() == nil {
			l.log().Error("the projects cannot be read", "error", err)
		}
		for _, p := range projects {
			if p.Tampered == "" && p.Trust.Allows() == nil && ctx.Err() == nil {
				l.lookAtChannel(ctx, p, next)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// lookAtChannel does what is due for the messages of one project. next is when each thing is due again.
func (l *Leader) lookAtChannel(ctx context.Context, p nodes.Project, next map[string]time.Time) {
	now := l.Engine.Now()
	takes := func(what string, since time.Time) bool {
		if now.Before(next[what]) {
			return false
		}
		next[what] = now.Add(watched{shipped: since}.every(now))
		return true
	}
	var talks []nodes.PullTalk
	err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) { talks, err = nodes.PullTalks(tx, p.ID); return err })
	for _, t := range talks {
		for _, m := range t.All {
			switch {
			case m.State == external.MessageSending && now.Sub(m.At) > nodes.MessageLost:
				lost := external.MessageEnd{State: external.MessageUnknown, Why: "Reel stopped before Slack answered"}
				err = errors.Join(err, l.Engine.EndMessage(ctx, t.Run.ID, m, lost, false))
			case m.State == external.MessageUnknown && !m.Looked && now.Sub(m.Tried) > nodes.MessageLost && takes("find "+strconv.FormatInt(m.Try, 10), m.Tried):
				l.findMessage(ctx, t, m)
			}
		}
		if request := t.Request(); request != nil && !t.Ended && takes("thread "+t.Pull, request.At) {
			l.hearTeam(ctx, t, *request)
		}
	}
	due, dueErr := l.Engine.MessagesDue(ctx, p.ID)
	if err = errors.Join(err, dueErr); err != nil && ctx.Err() == nil {
		l.log().Error("the messages to the team cannot be read or written", "project", p.ID, "error", err)
	}
	for _, t := range talks {
		// An answer is due until it is asked about, or the next review comes.
		if dueErr == nil && !slices.ContainsFunc(due, func(d nodes.MessageDue) bool { return d.Pull == t.Pull && d.Moment == external.MomentFixed }) {
			l.nothingToAsk(ctx, t, external.MomentFixed)
		}
	}
	due = slices.DeleteFunc(due, func(d nodes.MessageDue) bool { return !takes(askOf(d), d.Since()) })
	if len(due) > 0 {
		l.askAboutMessages(ctx, p, due)
	}
}

// nothingToAsk ends the reason why the person was not asked about a moment, once there is nothing to ask.
func (l *Leader) nothingToAsk(ctx context.Context, t nodes.PullTalk, moment external.Moment) {
	over := external.MessageRecord{Moment: moment}
	if t.WhySilent(over) == "" {
		return
	}
	if err := l.Engine.ChannelUnread(context.WithoutCancel(ctx), t.Run.ID, over); err != nil {
		l.log().Error("that there is nothing to tell the team could not be written", "run", t.Run.ID, "error", err)
	}
}

// notAsked forgets the failures from before a time in which the person is not asked about a message: it is no silence.
func (l *Leader) notAsked(ctx context.Context, d nodes.MessageDue) {
	if err := l.Engine.Heard(context.WithoutCancel(ctx), askOf(d)); err != nil {
		l.log().Error("whether the team's channel answers could not be written", "error", err)
	}
}

// askOf names one asking of the person.
func askOf(d nodes.MessageDue) string {
	return fmt.Sprint("ask ", d.Pull, " ", d.Moment, " ", d.Review.Unix())
}

// answered notes whether the channel answered. A failure that goes by itself is said under the run once it has
// lasted as long as patience, any other at once. silence names what was asked for: failures of another message, days
// before, are not counted with it. about names the same in the records of the run.
func (l *Leader) answered(ctx context.Context, silence string, patience time.Duration, err error, run string, about external.MessageRecord) {
	if ctx.Err() != nil {
		return
	}
	live := context.WithoutCancel(ctx)
	if err == nil {
		err = l.Engine.Heard(live, silence)
	} else {
		var fault external.ChannelFault
		says, silent := errors.Is(err, external.ErrChannel) || errors.As(err, &fault) && fault.Lasts, error(nil)
		if !says {
			says, silent = l.Engine.Silent(live, silence, patience)
		}
		about.Why = string(artifacts.Redact([]byte(err.Error())))
		if err = silent; says {
			err = errors.Join(err, l.Engine.ChannelUnread(live, run, about))
		}
	}
	if err != nil {
		l.log().Error("whether the team's channel answers could not be written", "error", err)
	}
}

// askAboutMessages asks the person about each message that is due. With no token of Slack nobody is asked, and
// nothing is said of it: most people have none.
func (l *Leader) askAboutMessages(ctx context.Context, p nodes.Project, due []nodes.MessageDue) {
	if _, err := l.Keys.SavedAt(ctx, secrets.Slack); errors.Is(err, secrets.ErrMissing) {
		for _, d := range due {
			l.notAsked(ctx, d)
		}
		return
	}
	section, found, unread := l.sectionOf(ctx, p)
	type look struct {
		place external.ChannelPlace
		err   error
	}
	looks, now := map[string]look{}, l.Engine.Now()
	for _, d := range due {
		if !found || section.ID != "" && section.Text(d.Moment) == "" {
			// A branch that was not read may say something by now.
			if unread == nil {
				l.nothingToAsk(ctx, d.PullTalk, d.Moment)
				l.notAsked(ctx, d)
			}
			continue
		}
		// An answer goes where its request stands, whatever the section names by now.
		channel := section.ID
		if d.Moment == external.MomentFixed {
			channel = d.Request().Place.Channel
		}
		at, looked := looks[channel]
		if at.err = cmp.Or(at.err, unread); at.err == nil && !looked {
			at.err = l.asPerson(ctx, func(token []byte) (err error) {
				at.place, _, err = l.Channel.Place(ctx, token, channel)
				return err
			})
			looks[channel] = at
		}
		if at.err == nil {
			text := section.Draft(d.Moment, l.Engine.MessageTitle(p, d.Run.Task), d.Pull)
			if err := l.Engine.AskMessage(context.WithoutCancel(ctx), d, at.place, text); err != nil {
				l.log().Error("the person could not be asked about a message to the team", "run", d.Run.ID, "error", err)
			}
		}
		patience := readPatience
		// Nobody looks again before it is too late to ask, so the reason is said now.
		if until := d.Until(); !until.IsZero() && now.Add(watched{shipped: d.Since()}.every(now)).After(until) {
			patience = 0
		}
		l.answered(ctx, askOf(d), patience, at.err, d.Run.ID, external.MessageRecord{Moment: d.Moment})
	}
}

// sectionOf is what the default branch says of the team's channel, false for nothing. Why it cannot be read is given
// only where a section is known to be: with the forge silent, by what this Mac holds of the branch. Most projects have
// none, and are told nothing of a channel.
func (l *Leader) sectionOf(ctx context.Context, p nodes.Project) (section external.DeclaredChannel, found bool, err error) {
	tip, unread := l.Bases.Fresh(ctx, p.Path, p.Account)
	if unread != nil {
		section, found, err = l.sectionHere(ctx, p)
		return section, found, cmp.Or(unread, err)
	}
	section, found, err = l.ChannelSource.Channel(ctx, p.Path, tip)
	if found = found || errors.Is(err, external.ErrChannel); !found && err != nil && ctx.Err() == nil {
		l.log().Warn("whether the team has a channel cannot be read", "project", p.ID, "error", err)
	}
	return section, found, err
}

// sectionHere is the same by what this Mac holds of the branch: Reel's copy, then the person's clone, for either may be
// the older one. Nothing is fetched.
func (l *Leader) sectionHere(ctx context.Context, p nodes.Project) (section external.DeclaredChannel, found bool, err error) {
	var unread error
	for _, branch := range []func(context.Context, string) (string, error){l.Bases.Fetched, l.Base} {
		tip, err := branch(ctx, p.Path)
		if err == nil && tip != "" {
			section, found, err = l.ChannelSource.Channel(ctx, p.Path, tip)
		}
		if found || errors.Is(err, external.ErrChannel) {
			return section, true, err
		}
		unread = errors.Join(unread, err)
	}
	if unread != nil && ctx.Err() == nil {
		l.log().Warn("whether the team has a channel cannot be read", "project", p.ID, "error", unread)
	}
	return section, false, unread
}

// readAs reads the channel of a message by the token of the person it goes out as, and by no other: another may see
// another channel, and cannot tell their messages. more says that there was more than fits a page.
func (l *Leader) readAs(ctx context.Context, m external.Message, thread string, after, before time.Time) (read []external.ChannelMessage, more bool, err error) {
	err = l.asPerson(ctx, func(token []byte) error {
		who, err := l.Channel.Who(ctx, token)
		if err != nil {
			return err
		}
		if !who.Same(m.Place.ChannelPerson) {
			return external.ChannelFault{Why: "the saved token of Slack is not of " + m.Place.As + " in " + m.Place.Team + ", who the message goes out as", Lasts: true}
		}
		read, more, err = l.Channel.Read(ctx, token, m.Place, thread, after, before)
		return err
	})
	return read, more, err
}

// findMessage looks in the channel for a message nobody confirmed. One that is not there may have arrived all the
// same, so it stays unknown until the person says.
func (l *Leader) findMessage(ctx context.Context, t nodes.PullTalk, m external.Message) {
	read, _, err := l.readAs(ctx, m, m.Thread, m.From.Add(-lookBefore), m.From.Add(lookAfter))
	if l.answered(ctx, "message "+strconv.FormatInt(m.Try, 10), readPatience, err, t.Run.ID, external.MessageRecord{Asks: m.Seq}); err != nil {
		return
	}
	end := external.MessageEnd{State: external.MessageUnknown, Why: m.Why}
	var known []external.Message
	err = l.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		// Several projects may speak in one channel.
		talks, err := nodes.PullTalks(tx, "")
		for _, t := range talks {
			known = append(known, t.All...)
		}
		return err
	})
	if err == nil {
		// One that nobody found may be what was read only where the two were looked for at one time and in one place.
		known = slices.DeleteFunc(known, func(o external.Message) bool {
			return o.ID == "" && (o.Place.Channel != m.Place.Channel || o.From.Sub(m.From).Abs() > lookBefore+lookAfter)
		})
		if found := m.Find(read, known); found != nil {
			end = external.MessageEnd{State: external.MessageSent, ID: found.ID, Link: found.Link}
		}
		err = l.Engine.EndMessage(context.WithoutCancel(ctx), t.Run.ID, m, end, true)
	}
	if err != nil {
		l.log().Error("what became of a message to the team could not be written", "run", t.Run.ID, "error", err)
	}
}

// hearTeam reads what the team did under the request. It is a hint to read the reviews now, and changes nothing by
// itself.
func (l *Leader) hearTeam(ctx context.Context, t nodes.PullTalk, request external.Message) {
	read, more, err := l.readAs(ctx, request, request.ID, time.Time{}, time.Time{})
	if l.answered(ctx, "thread "+t.Pull, readPatience, err, t.Run.ID, external.MessageRecord{}); err != nil {
		return
	}
	news, err := l.Engine.HearTeam(context.WithoutCancel(ctx), t.Run.ID, request.HeardIn(read, more))
	if err != nil || !news {
		if err != nil {
			l.log().Error("what the team did under a request could not be written", "run", t.Run.ID, "error", err)
		}
		return
	}
	those, err := l.senders(ctx, func(_ nodes.Tx, w *watched) (bool, error) { return w.run.ID == t.Run.ID, nil })
	if err != nil {
		l.log().Error("the run of a request cannot be read", "run", t.Run.ID, "error", err)
	}
	for _, w := range those {
		l.readReviews(ctx, w)
	}
}

// What the page asks. Every error is shown to the person and holds nothing they typed.

var errNoChannel = fmt.Errorf("%w: this Reel sends no messages to a team", nodes.ErrRefused)

func refusedBy(err error) error { return fmt.Errorf("%w: %w", nodes.ErrRefused, err) }

// SendMessage sends the message of the question seq with this text, on a person's press, once. It goes on though the
// page is closed. How it ended is in the records; the error says why nothing was sent.
func (l *Leader) SendMessage(ctx context.Context, run string, seq int64, text string) error {
	if !l.speaks() {
		return errNoChannel
	}
	ctx = context.WithoutCancel(ctx)
	m, err := l.Engine.MessageToSend(ctx, run, seq, text)
	if err != nil {
		return err
	}
	var project string
	if err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) error { r, err := tx.Run(run); project = r.Project; return err }); err != nil {
		return err
	}
	leave, err := l.Engine.Enter(ctx, nodes.Work{Kind: nodes.WorkMessage, Project: project, Run: run})
	if err != nil {
		return err
	}
	defer leave()
	// One reading of the token for all: the message goes out as the person who was checked.
	err = l.asPerson(ctx, func(token []byte) error {
		place, at, err := l.Channel.Place(ctx, token, m.Place.Channel)
		if fault := (external.ChannelFault{}); errors.As(err, &fault) {
			return l.Engine.FailMessage(ctx, run, seq, text, fault.Why)
		} else if err != nil {
			return err
		}
		if place != m.Place {
			if err := l.Engine.AskAgain(ctx, run, seq, place, text); err != nil {
				return err
			}
			return fmt.Errorf("%w: the channel, or who you are in it, is not what this page showed; look at it and send again", nodes.ErrRefused)
		}
		if m, err = l.Engine.BeginMessage(ctx, run, seq, text, at); err != nil {
			return err
		}
		return l.Engine.EndMessage(ctx, run, m, l.Channel.Send(ctx, token, m.Place, m.Thread, m.Text), false)
	})
	if fault := (external.ChannelFault{}); errors.As(err, &fault) {
		return refusedBy(err)
	}
	return err
}

// SaveSlack keeps the person's token of Slack once Slack has said whose it is.
func (l *Leader) SaveSlack(ctx context.Context, value []byte) error {
	if !l.speaks() || l.Keeper == nil {
		return errNoChannel
	}
	if err := secrets.CheckSlack(value); err != nil {
		return refusedBy(err)
	}
	if _, err := l.Channel.Who(ctx, value); err != nil {
		return refusedBy(err)
	}
	if err := l.Keeper.Save(ctx, secrets.Slack, value); err != nil {
		return err
	}
	l.newToken.Store(true)
	return nil
}

// RemoveSlack takes the token out of the Keychain. In Slack it stays good until the person takes it back there.
func (l *Leader) RemoveSlack(ctx context.Context) error {
	if !l.speaks() || l.Keeper == nil {
		return errNoChannel
	}
	return l.Keeper.Remove(ctx, secrets.Slack)
}
