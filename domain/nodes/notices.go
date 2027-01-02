package nodes

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/notices"
	"github.com/fapost-reel/reel/domain/reach"
)

// Reel tells the person, away from the page, that it waits for them or is done. Which event of the journal
// says what is decided here; domain/lead carries the messages. One event is at most one message on a
// channel: a row per event and channel is written from the records alone, claimed before it is sent and
// never sent again.

// Channel is a way a message reaches the person.
type Channel string

const (
	ChannelTelegram Channel = "telegram"
	ChannelMac      Channel = "mac"
)

// Channels are all of them.
var Channels = []Channel{ChannelTelegram, ChannelMac}

// NoticeState is how far one message got. It only moves forward.
type NoticeState string

const (
	NoticeDue     NoticeState = "due"
	NoticeSending NoticeState = "sending"
	NoticeSent    NoticeState = "sent"
	// NoticeFailed is one that certainly did not go, NoticeUnknown one of which that cannot be told.
	NoticeFailed  NoticeState = "failed"
	NoticeUnknown NoticeState = "unknown"
	// NoticeDropped was not to be said any more when its turn came.
	NoticeDropped NoticeState = "dropped"
)

// NoticeEnded is written when a message was sent or not, so that an open page sees it. Its reason names the
// channel and the state, never the text.
const NoticeEnded = "notice.ended"

// noticeAge is how long after its event a message may still be sent.
const noticeAge = 24 * time.Hour

// noticeRead is how many events one transaction of the selection reads.
const noticeRead = 1000

// Notice is one message on one channel.
type Notice struct {
	// Event numbers the event of the journal it says.
	Event   int64
	Channel Channel
	// Task and Run are "" of what a project says of itself.
	Project, Task, Run string
	// Kind is what it says of the event.
	Kind  string
	State NoticeState
	// Note says why it did not go out, in Reel's words.
	Note string
	// At is when the event was recorded, Updated when the state last moved.
	At, Updated time.Time
}

// Page is where on Reel's own page a message leads.
func (n Notice) Page() string {
	at := "/projects/" + n.Project
	switch {
	case n.Run != "":
		at += "/runs/" + n.Run
	case n.Kind == noticeIncoming:
		at += "/requests/" + strconv.FormatInt(n.Event, 10)
	}
	return at
}

// NoticeFilter selects messages; an empty field selects all.
type NoticeFilter struct {
	Channel Channel
	States  []NoticeState
	// Newest gives the newest event first, else the oldest.
	Newest bool
	Limit  int
}

// The kinds of a message.
const (
	noticeStop          = "stop"
	noticeMergeAsk      = "merge_ask"
	noticeLeft          = "left"
	noticeMaybeMerged   = "maybe_merged"
	noticeFailed        = "failed"
	noticeClosed        = "closed"
	noticeEndedRun      = "ended"
	noticeMerged        = "merged"
	noticeDecided       = "decided"
	noticeSuspended     = "suspended"
	noticeScriptWaits   = "script_waits"
	noticeScriptFailed  = "script_failed"
	noticeScriptUnknown = "script_unknown"
	noticeOutside       = "outside"
	noticeCardAsks      = "card_asks"
	noticeCardUnread    = "card_unread"
	noticeCardUnclear   = "card_unclear"
	noticeMessageAsks   = "message_asks"
	noticeChannelUnread = "channel_unread"
	noticeIncoming      = "incoming"
)

// onMac are the kinds a person is waited for in: macOS tells of these alone.
var onMac = []string{noticeStop, noticeMergeAsk, noticeLeft, noticeMaybeMerged, noticeSuspended,
	noticeScriptWaits, noticeScriptFailed, noticeScriptUnknown, noticeOutside, noticeCardAsks, noticeCardUnread, noticeCardUnclear,
	noticeMessageAsks, noticeChannelUnread, noticeIncoming}

const suspendedEvent = "autopilot.suspended"

// telling is what one event comes to.
type telling struct {
	kind string
	// run is zero for what a project says of itself.
	run    Run
	manual bool
	// since is the event that began the stop, where another one than that may tell it, else 0.
	since int64
}

// channels are those a message goes to, by the settings of the machine as they are now. Who else asks for a review, and
// of what, does not leave the Mac.
func (s telling) channels(m Machine) (out []Channel) {
	if m.Chat != "" && s.kind != noticeIncoming && (s.manual && m.NotifyManual || !s.manual && m.NotifyAutopilot) {
		out = append(out, ChannelTelegram)
	}
	if m.NotifyMac && slices.Contains(onMac, s.kind) {
		out = append(out, ChannelMac)
	}
	return out
}

// noticeOf is what an event says now, false when it says nothing: it is no moment of those, or what
// it told of is past. It reads the records alone, never a file, so that no damaged text stops the
// selection.
func noticeOf(tx Tx, e journal.Event) (out telling, ok bool, err error) {
	switch {
	case e.Type == suspendedEvent:
		p, err := tx.Project(e.Project)
		// It may have been disconnected since.
		if errors.Is(err, ErrNotFound) {
			return out, false, nil
		}
		if err != nil || p.Suspended == "" {
			return out, false, err
		}
		// An event of a project stands under no run. Only the newest suspension is still so.
		all, err := tx.RunEvents(EventFilter{Types: []string{suspendedEvent}, After: e.Seq})
		if err != nil || slices.ContainsFunc(all, func(later journal.Event) bool { return later.Project == e.Project }) {
			return out, false, err
		}
		if told, err := toldBefore(tx, e); err != nil || told {
			return out, false, err
		}
		return telling{kind: noticeSuspended}, true, nil
	case e.Type == external.IncomingRequest:
		kind, err := incomingKind(tx, e)
		return telling{kind: kind}, kind != "", err
	case e.Run == "":
		return out, false, nil
	}
	var kind string
	var since int64
	switch e.Type {
	case "run." + string(RunWaiting), "run." + string(RunFailed), "run." + string(RunCancelled), "run." + string(RunCompleted),
		PullReady, PullLeft, PullMerged, ScriptPlanned, ScriptHeldBack, ScriptEnded, talkEnded, sendingLeft:
	case "decision.answer", "decision." + gateDecision, "decision." + classDecision, "decision.retry":
		if e.Actor != journal.Autopilot {
			return out, false, nil
		}
	case PullReviews, PullReviewsUnread:
	case external.CardFailed, external.CardAsks, external.CardUnread, external.MessageAsks, external.ChannelUnread:
	case external.Waiting:
		// One that a person's press began is on the page they pressed on.
		if e.Actor == journal.Person {
			return out, false, nil
		}
	default:
		return out, false, nil
	}
	r, err := tx.Run(e.Run)
	if err != nil {
		return out, false, err
	}
	// A try of a suspended project repeats a run by itself: nothing of that is news.
	var try journal.Event
	if e.Type == "decision.retry" || e.Type == "run."+string(RunWaiting) && r.Need == NeedAccess {
		if try, err = lastTry(tx, r.Project, r.ID); err != nil {
			return out, false, err
		}
		if try.Seq != 0 && (e.Type != "decision.retry" || try.OccurredAt.Equal(e.OccurredAt)) {
			return out, false, nil
		}
	}
	// While Reel sends again by itself nobody is told: once it leaves that, sendingLeft speaks for the stop.
	if quiet, err := resendingNow(tx, r, e); err != nil || quiet {
		return out, false, err
	}
	switch e.Type {
	case sendingLeft:
		last, err := stoppedAt(tx, r.ID)
		if err != nil {
			return out, false, err
		}
		if r.Status == RunWaiting && last.Seq < e.Seq {
			kind, since = noticeStop, last.Seq
		}
	case "run." + string(RunWaiting):
		// A pause and a stopped stage are the person's own doing.
		if r.Status != RunWaiting || r.Need == NeedPaused || r.Need == NeedStopped {
			break
		}
		last, err := tx.RunEvents(EventFilter{Run: r.ID, Types: []string{e.Type}, Limit: 1})
		if err != nil {
			return out, false, err
		}
		if len(last) == 1 && last[0].Seq == e.Seq {
			kind = noticeStop
		}
		if kind != "" && r.Need == NeedDiscussed {
			// Nobody is told of a run that waits while they talk about it.
			talk, _, err := newestTalk(tx, r.ID)
			if err != nil || talk.Type == talkStarted || talk.Seq > e.Seq {
				return out, false, err
			}
		}
	case talkEnded:
		if kind, since, err = brokenOver(tx, r, e); err != nil {
			return out, false, err
		}
	case "run." + string(RunFailed):
		kind = noticeFailed
	case "run." + string(RunCancelled):
		// A person's cancel is theirs, whoever then wrote that the run is closed.
		asked, err := tx.RunEvents(EventFilter{Run: r.ID, Types: []string{"decision." + cancelDecision}, Limit: 1})
		if err != nil {
			return out, false, err
		}
		if len(asked) == 0 && e.Actor == journal.Reel {
			kind = noticeClosed
		}
	case "run." + string(RunCompleted):
		waits, err := waitsForMerge(tx, r, e.Seq)
		if err != nil {
			return out, false, err
		}
		if !waits {
			kind = noticeEndedRun
		}
	case PullReady:
		p, err := PullOf(tx, r.ID)
		if err != nil {
			return out, false, err
		}
		if p.Waits() && p.Commit == e.Reason {
			kind = noticeMergeAsk
		}
	case PullLeft:
		if kind, err = leftKind(tx, r, e); err != nil {
			return out, false, err
		}
	case PullMerged:
		if r.Reach != reach.Merge {
			break
		}
		// One that was left open was said then, unless Reel was to look again, and a merge by somebody else is no news to them.
		before, err := tx.RunEvents(EventFilter{Run: r.ID, Types: []string{PullLeft, PullAgain, pullLooks}, Before: e.Seq, Limit: 1})
		if err != nil {
			return out, false, err
		}
		opened, err := pullOpened(tx, r.ID)
		if err != nil {
			return out, false, err
		}
		if opened != "" && (len(before) == 0 || before[0].Type != PullLeft) {
			kind = noticeMerged
		}
	case ScriptPlanned, ScriptHeldBack, ScriptEnded:
		if kind, _, err = scriptKind(tx, e); err != nil {
			return out, false, err
		}
	case external.Waiting:
		waits, err := WaitsOf(tx, r)
		if err != nil {
			return out, false, err
		}
		at := slices.IndexFunc(waits, func(w external.Wait) bool { return w.Open() && w.Seq == e.Seq })
		if at < 0 {
			break
		}
		// Nothing is asked of a person while the approval may still come.
		mute := false
		if waits[at].Signal == external.Approved {
			if mute, err = mayBeApproved(tx, r.ID, e.Seq); err != nil {
				return out, false, err
			}
		}
		if !mute {
			kind = noticeOutside
		}
	case external.CardFailed, external.CardAsks, external.CardUnread:
		if kind, err = cardKind(tx, r, e); err != nil {
			return out, false, err
		}
	case external.MessageAsks, external.ChannelUnread:
		if kind, err = messageKind(tx, r, e); err != nil {
			return out, false, err
		}
	case PullReviews, PullReviewsUnread:
		waits, err := WaitsOf(tx, r)
		if err != nil {
			return out, false, err
		}
		at := slices.IndexFunc(waits, func(w external.Wait) bool { return w.Open() && w.Signal == external.Approved && w.Seq < e.Seq })
		if at < 0 {
			break
		}
		may, err := mayBeApproved(tx, r.ID, waits[at].Seq)
		if err != nil {
			return out, false, err
		}
		// The first is the event the wait began with. One of Reel's was told then, if no approval could come.
		events, err := tx.RunEvents(EventFilter{Run: r.ID, Types: []string{external.Waiting, PullReviews, PullReviewsUnread}, After: waits[at].Seq - 1, Before: e.Seq + 1})
		if err != nil || !may && events[0].Actor != journal.Person {
			return out, false, err
		}
		// It is told once, by the first event after which none can come though one could before.
		for _, x := range events[1:] {
			if may && lastReading(x) {
				if x.Seq == e.Seq {
					kind = noticeOutside
				}
				break
			}
			may = !lastReading(x)
		}
	default:
		if r.Mode != AutopilotFree || r.Class == "" {
			break
		}
		// Decisions taken at once are one message, the first one's.
		before, err := tx.RunEvents(EventFilter{Run: r.ID, Before: e.Seq,
			Types: []string{"decision.answer", "decision." + gateDecision, "decision." + classDecision, "decision.retry"}})
		if err != nil {
			return out, false, err
		}
		if !slices.ContainsFunc(before, func(x journal.Event) bool {
			return x.Actor == journal.Autopilot && x.Node == e.Node && x.RecordedAt.Equal(e.RecordedAt)
		}) {
			kind = noticeDecided
		}
	}
	return telling{kind: kind, run: r, manual: !r.Mode.Autopilot(), since: since}, kind != "", nil
}

// waitsForMerge reports whether the end of a run that completed is still to come: it was to be merged,
// sent a pull request, and nothing had ended that wait when it completed.
func waitsForMerge(tx Tx, r Run, completed int64) (bool, error) {
	if r.Reach != reach.Merge {
		return false, nil
	}
	opened, err := pullOpened(tx, r.ID)
	if err != nil || opened == "" {
		return false, err
	}
	ended, err := tx.RunEvents(EventFilter{Run: r.ID, Types: []string{PullMerged, PullLeft}, Before: completed, Limit: 1})
	return len(ended) == 0, err
}

// pullOpened is the address of the pull request a run sent, "" when it sent none.
func pullOpened(tx Tx, run string) (string, error) {
	e, _, err := eventOf(tx, run, PullOpened)
	return e.Reason, err
}

// leftKind says whether an end of a merge is told. A person's own word, to hold it, to leave it open, to
// lower the level or to close the pull request, is not told back to them.
func leftKind(tx Tx, r Run, e journal.Event) (string, error) {
	p, err := PullOf(tx, r.ID)
	// Reel has taken the conflict up: nothing is left for a person.
	if err != nil || !p.Ended || p.End != e.Seq || strings.HasSuffix(e.Reason, conflictTaken) {
		return "", err
	}
	opened, err := pullOpened(tx, r.ID)
	if err != nil || opened == "" {
		return "", err
	}
	own, talk, err := personsWord(tx, r, e)
	// A conversation that broke off after the end tells of it itself (brokenOver).
	if err != nil || own || talk.Seq > e.Seq || strings.HasSuffix(e.Reason, leftClosed) {
		return "", err
	}
	// Reel looks again by itself before anybody is told.
	if left, _, err := LeftPullOf(tx, r, p); err != nil || !left.Looks.IsZero() {
		return "", err
	}
	if MayBeMerged(e.Reason) {
		return noticeMaybeMerged, nil
	}
	return noticeLeft, nil
}

// Two events may speak for one stop that a conversation has to do with: the one that began it, and the
// end of the conversation that broke off over it. The newer one does, and only where the stop was not
// told yet.

// newestTalk is the last event of the conversations about a run, zero for none.
func newestTalk(tx Tx, run string) (e journal.Event, broke bool, err error) {
	list, err := tx.RunEvents(EventFilter{Run: run, Types: []string{talkStarted, talkEnded}, Limit: 1})
	if err != nil || len(list) == 0 {
		return e, false, err
	}
	e = list[0]
	return e, e.Type == talkEnded && strings.HasSuffix(e.Reason, " "+string(TalkBroke)), nil
}

// heldLeft reports whether an end of a merge is the word of a conversation that held it.
func heldLeft(tx Tx, r Run, e journal.Event) (bool, error) {
	if e.Reason != LeftHeld {
		return false, nil
	}
	return HeldByTalk(tx, r.ID)
}

// brokenOver is what the end of a conversation says, with the event that began the stop: where it broke
// off, what is held waits for the person. Any other end is one they were there for.
func brokenOver(tx Tx, r Run, e journal.Event) (kind string, since int64, err error) {
	newest, broke, err := newestTalk(tx, r.ID)
	if err != nil || !broke || newest.Seq != e.Seq {
		return "", 0, err
	}
	of := PullLeft
	switch {
	case r.Status == RunWaiting && r.Need == NeedDiscussed:
		kind, of = noticeStop, "run."+string(RunWaiting)
	case r.Status == RunCompleted:
		kind = noticeLeft
	default:
		return "", 0, nil
	}
	began, err := tx.RunEvents(EventFilter{Run: r.ID, Types: []string{of}, Limit: 1})
	if err != nil || len(began) == 0 || began[0].Seq > e.Seq {
		return "", 0, err
	}
	if r.Status == RunCompleted {
		p, err := PullOf(tx, r.ID)
		if err != nil || !p.Ended || p.End != began[0].Seq {
			return "", 0, err
		}
		ours, err := heldLeft(tx, r, began[0])
		if err != nil {
			return "", 0, err
		}
		// Nor was anybody told where Reel was to look again, which the break ends.
		if means, err := looksSince(tx, r.ID, p.End); err != nil || !ours && !means {
			return "", 0, err
		}
		if MayBeMerged(began[0].Reason) {
			kind = noticeMaybeMerged
		}
		if opened, err := pullOpened(tx, r.ID); err != nil || opened == "" {
			return "", 0, err
		}
	}
	return kind, began[0].Seq, nil
}

// told reports whether the stop a message is about was told on the channel by an earlier event. One that
// was dropped told nothing, one that failed or may have gone out is not said again.
func (s telling) told(tx Tx, channel Channel, event int64) (bool, error) {
	if s.since == 0 {
		return false, nil
	}
	list, err := tx.Notices(NoticeFilter{Channel: channel, Newest: true, Limit: noticeRead,
		States: []NoticeState{NoticeSending, NoticeSent, NoticeFailed, NoticeUnknown}})
	return slices.ContainsFunc(list, func(n Notice) bool {
		return n.Run == s.run.ID && n.Kind == s.kind && n.Event >= s.since && n.Event < event
	}), err
}

// scriptKind is what an event of a script says, with the moment it is of.
func scriptKind(tx Tx, e journal.Event) (kind, moment string, err error) {
	record, err := readScript(e)
	if err != nil {
		return "", "", err
	}
	moment = momentOf(record)
	s, err := ScriptsOf(tx, e.Run, moment)
	if err != nil {
		return "", "", err
	}
	if e.Type == ScriptPlanned && s.Problem != "" && s.ProblemSeq == e.Seq && !s.ProblemLeft {
		return noticeScriptWaits, moment, nil
	}
	for _, one := range s.List {
		if one.Seq != e.Seq {
			continue
		}
		switch {
		case one.State == ScriptHeld && one.Held != HeldOff:
			return noticeScriptWaits, moment, nil
		case one.State == ScriptFailed:
			return noticeScriptFailed, moment, nil
		case one.State == ScriptUnknown:
			return noticeScriptUnknown, moment, nil
		}
	}
	return "", moment, nil
}

// cardKind is what an event of a card says. A board that is not read, or gives no card a place, is said once a day for
// the whole project, not for each of its cards. A card that alone has no place is said for itself.
func cardKind(tx Tx, r Run, e journal.Event) (string, error) {
	p, err := tx.Project(r.Project)
	if err != nil || p.BoardDigest == "" {
		return "", err
	}
	card, _, err := CardOfRun(tx, p, r)
	if err != nil {
		return "", err
	}
	if e.Type != external.CardUnread {
		if card.Ask != nil && card.Ask.Seq == e.Seq {
			return noticeCardAsks, nil
		}
		return "", nil
	}
	// Another reason for what was told is on the page alone.
	said, err := external.ReadCard(e)
	if err != nil || card.Unread == "" || card.Unclear != said.Unclear || said.Same {
		return "", err
	}
	kind := noticeCardUnread
	if said.Unclear {
		kind = noticeCardUnclear
	}
	if said.Unclear && !said.Board {
		return kind, nil
	}
	before, err := tx.RunEvents(EventFilter{Every: true, Types: []string{external.CardUnread}, Before: e.Seq})
	if err != nil || slices.ContainsFunc(before, func(x journal.Event) bool {
		was, _ := external.ReadCard(x)
		return x.Project == e.Project && e.RecordedAt.Sub(x.RecordedAt) < 24*time.Hour && !was.Same && was.Unclear == said.Unclear && was.Board == said.Board
	}) {
		return "", err
	}
	return kind, nil
}

// SelectNotices reads a part of the journal after the cursor, writes the messages it asks for and moves
// the cursor past it, all in one transaction. more says that the journal was not read to its end.
// skipped are the events that could not be read: they are passed over, or one record would stop every
// later message.
func (e *Engine) SelectNotices(ctx context.Context) (more bool, skipped []error, err error) {
	var waiting bool
	if err := e.Store.Read(ctx, func(tx Tx) error {
		m, err := tx.Machine()
		if err != nil {
			return err
		}
		next, err := tx.Events(m.NoticesAfter, 1)
		waiting = len(next) > 0
		return err
	}); err != nil || !waiting {
		return false, nil, err
	}
	err = e.write(ctx, journal.Reel, func(c *change) error {
		skipped = nil
		m, err := c.Machine()
		if err != nil {
			return err
		}
		events, err := c.Events(m.NoticesAfter, noticeRead)
		if err != nil {
			return err
		}
		for _, event := range events {
			m.NoticesAfter = event.Seq
			s, ok, err := noticeOf(c, event)
			if err != nil {
				skipped = append(skipped, fmt.Errorf("event %d: %w", event.Seq, err))
				continue
			}
			if !ok {
				continue
			}
			for _, channel := range s.channels(m) {
				if told, err := s.told(c, channel, event.Seq); err != nil {
					return err
				} else if told {
					continue
				}
				if err := c.InsertNotice(Notice{Event: event.Seq, Channel: channel, Project: event.Project, Task: event.Task,
					Run: event.Run, Kind: s.kind, State: NoticeDue, At: event.RecordedAt, Updated: c.now}); err != nil {
					return err
				}
			}
		}
		more = len(events) == noticeRead
		return c.UpdateMachine(m)
	})
	return more, skipped, err
}

// ClaimNotice gives the oldest message of a channel that is still to be said, which is then this caller's
// to send, with the settings as they are. What is past, switched off or older than a day is dropped.
func (e *Engine) ClaimNotice(ctx context.Context, channel Channel) (claimed Notice, m Machine, ok bool, err error) {
	filter := NoticeFilter{Channel: channel, States: []NoticeState{NoticeDue}, Limit: noticeRead}
	var due bool
	if err := e.Store.Read(ctx, func(tx Tx) error {
		list, err := tx.Notices(filter)
		due = len(list) > 0
		return err
	}); err != nil || !due {
		return claimed, m, false, err
	}
	err = e.write(ctx, journal.Reel, func(c *change) error {
		claimed, ok = Notice{}, false
		if m, err = c.Machine(); err != nil {
			return err
		}
		list, err := c.Notices(filter)
		if err != nil {
			return err
		}
		for _, n := range list {
			events, err := c.Events(n.Event-1, 1)
			if err != nil {
				return err
			}
			stands := false
			if len(events) == 1 && events[0].Seq == n.Event && c.now.Sub(n.At) < noticeAge {
				s, is, err := noticeOf(c, events[0])
				stands = err == nil && is && s.kind == n.Kind && slices.Contains(s.channels(m), channel)
				if stands {
					told, err := s.told(c, channel, n.Event)
					if err != nil {
						return err
					}
					stands = !told
				}
			}
			n.Updated = c.now
			if n.State = NoticeDropped; stands {
				n.State = NoticeSending
			}
			if err := c.UpdateNotice(n); err != nil {
				return err
			}
			if stands {
				claimed, ok = n, true
				return nil
			}
		}
		return nil
	})
	if err != nil {
		return Notice{}, m, false, err
	}
	return claimed, m, ok, nil
}

// SawDesktop keeps when macOS last took a test notification.
func (e *Engine) SawDesktop(ctx context.Context) error {
	return e.write(ctx, journal.Reel, func(c *change) error {
		m, err := c.Machine()
		if err != nil {
			return err
		}
		m.DesktopShown = c.now
		return c.UpdateMachine(m)
	})
}

// EndNotice writes how a claimed message ended.
func (e *Engine) EndNotice(ctx context.Context, n Notice, state NoticeState, note string) error {
	return e.write(ctx, journal.Reel, func(c *change) error {
		return c.endNotice(n, state, note)
	})
}

func (c *change) endNotice(n Notice, state NoticeState, note string) error {
	n.State, n.Note, n.Updated = state, note, c.now
	if err := c.UpdateNotice(n); err != nil {
		return err
	}
	kind := NoticeEnded
	if n.Kind == noticeIncoming {
		kind = external.IncomingTold
	}
	return c.event(journal.Scope{Project: n.Project, Task: n.Task, Run: n.Run}, kind, string(n.Channel)+" "+string(state))
}

// SweepNotices ends what an earlier daemon was sending: whether it went out cannot be told, and it is
// not sent again.
func (e *Engine) SweepNotices(ctx context.Context) error {
	return e.write(ctx, journal.Reel, func(c *change) error {
		list, err := c.Notices(NoticeFilter{States: []NoticeState{NoticeSending}})
		if err != nil {
			return err
		}
		for _, n := range list {
			if err := c.endNotice(n, NoticeUnknown, "Reel stopped while it was being sent"); err != nil {
				return err
			}
		}
		return nil
	})
}

// The settings of the machine that say what is told.
const (
	NotifyMac       = "mac"
	NotifyAutopilot = "autopilot"
	NotifyManual    = "manual"
)

const machineNotices = "machine.notices"

// SetNotify switches one of what is told on or off. Only a person does.
func (e *Engine) SetNotify(ctx context.Context, what string, on bool) error {
	return e.write(ctx, journal.Person, func(c *change) error {
		m, err := c.Machine()
		if err != nil {
			return err
		}
		var field *bool
		switch what {
		case NotifyMac:
			field = &m.NotifyMac
		case NotifyAutopilot:
			field = &m.NotifyAutopilot
		case NotifyManual:
			field = &m.NotifyManual
		default:
			return fmt.Errorf("%w: there is no such setting of notifications", ErrRefused)
		}
		if *field == on {
			return nil
		}
		*field = on
		if err := c.UpdateMachine(m); err != nil {
			return err
		}
		if !on {
			if err := c.dropSwitchedOff(what); err != nil {
				return err
			}
		}
		word := what + " off"
		if on {
			word = what + " on"
		}
		return c.event(journal.Scope{}, machineNotices, word)
	})
}

// SetChat chooses where Telegram messages go, "" for nowhere. With no chat what waits is dropped: it must
// not go to a chat chosen later.
func (e *Engine) SetChat(ctx context.Context, chat, name string) error {
	if chat != "" && !notices.ChatOK(chat) {
		return fmt.Errorf("%w: a chat id is digits, or @ and a name", ErrRefused)
	}
	return e.write(ctx, journal.Person, func(c *change) error {
		m, err := c.Machine()
		if err != nil {
			return err
		}
		if chat == "" {
			if err := c.dropDue(ChannelTelegram, nil); err != nil {
				return err
			}
		}
		if m.Chat == chat && m.ChatName == name {
			return nil
		}
		m.Chat, m.ChatName = chat, name
		if err := c.UpdateMachine(m); err != nil {
			return err
		}
		word := "chat chosen"
		if chat == "" {
			word = "chat cleared"
		}
		return c.event(journal.Scope{}, machineNotices, word)
	})
}

// dropSwitchedOff drops what waits to be said of what a person switched off: the Mac's messages, or
// those on Telegram about the runs of one kind. What a project says of itself is the autopilot's.
func (c *change) dropSwitchedOff(what string) error {
	if what == NotifyMac {
		return c.dropDue(ChannelMac, nil)
	}
	return c.dropDue(ChannelTelegram, func(n Notice) (bool, error) {
		if n.Run == "" {
			return what == NotifyAutopilot, nil
		}
		r, err := c.Run(n.Run)
		return r.Mode.Autopilot() == (what == NotifyAutopilot), err
	})
}

// dropDue drops what waits on a channel: all of it, or what of says.
func (c *change) dropDue(channel Channel, of func(Notice) (bool, error)) error {
	list, err := c.Notices(NoticeFilter{Channel: channel, States: []NoticeState{NoticeDue}})
	if err != nil {
		return err
	}
	for _, n := range list {
		if of != nil {
			drop, err := of(n)
			if err != nil {
				return err
			}
			if !drop {
				continue
			}
		}
		n.State, n.Updated = NoticeDropped, c.now
		if err := c.UpdateNotice(n); err != nil {
			return err
		}
	}
	return nil
}

// stopLine is what a run waits for, in Reel's words: the reason itself may hold paths and the output of
// commands. marked holds the signs Reel wrote since the run last ran.
func stopLine(r Run, stage string, marked []journal.Event) string {
	is := func(kind string) bool {
		return slices.ContainsFunc(marked, func(e journal.Event) bool { return e.Type == kind })
	}
	switch r.Need {
	case NeedGate:
		return "The design waits for your yes"
	case NeedAnswer:
		return askedUnread
	case NeedCircling:
		return stage + " asks for the third time"
	case NeedUnknown:
		if r.Reason == StillRuns {
			return "A lost process may still run"
		}
		return "Nobody knows how " + stage + " ended"
	case NeedClass:
		return "The class waits for your word"
	case NeedAttempts:
		if is("run.stuck") {
			return stage + " goes round in circles"
		}
		return stage + " did not succeed"
	case NeedAccess:
		return "The agent cannot be reached"
	case NeedVerification:
		if is(runNotReady) {
			return "The work is not ready to send"
		}
		if strings.HasPrefix(r.Reason, unprovenHere) || strings.HasPrefix(r.Reason, levelLowered) {
			return "The work could not be proven here"
		}
		return "The verification did not pass"
	case NeedReview:
		return "The review found a P0 or a P1"
	case NeedSend:
		return "The work waits for your yes to send it"
	case NeedHooks:
		return "A script of the project refused"
	case NeedDiscussed:
		return "The conversation about the run is over, and it waits for you"
	}
	return "The run waits for you"
}

// askedUnread stands for a question that cannot be read.
const askedUnread = "A stage asks you a question"

var marks = map[string]string{
	noticeStop: "⏸", noticeMergeAsk: "⏸", noticeLeft: "⏸", noticeMaybeMerged: "⏸", noticeSuspended: "⏸",
	noticeScriptWaits: "⏸", noticeScriptFailed: "⏸", noticeScriptUnknown: "⏸", noticeOutside: "⏸",
	noticeCardAsks: "⏸", noticeCardUnread: "⏸", noticeCardUnclear: "⏸", noticeMessageAsks: "⏸", noticeChannelUnread: "⏸", noticeIncoming: "⏸",
	noticeFailed: "⛔", noticeClosed: "⛔", noticeEndedRun: "✅", noticeMerged: "✅", noticeDecided: "🤖",
}

// NoticeMessage puts the text of a claimed message together. The records give what it is about; the
// title and a question come from files, and what of those cannot be read is left out or said in
// Reel's words.
func (e *Engine) NoticeMessage(ctx context.Context, n Notice) (notices.Message, error) {
	m := notices.Message{Mark: marks[n.Kind], Task: n.Task}
	var root, questions string
	err := e.Store.Read(ctx, func(tx Tx) error {
		p, err := tx.Project(n.Project)
		if err != nil {
			return err
		}
		root, m.Project = p.Path, filepath.Base(p.Path)
		if n.Kind == noticeSuspended {
			m.Body = "The autopilot is suspended and takes no task"
			return nil
		}
		if n.Kind == noticeIncoming {
			in, err := IncomingAt(tx, n.Project, n.Event)
			m.Body = in.Said()
			return err
		}
		r, err := tx.Run(n.Run)
		if err != nil {
			return err
		}
		events, err := tx.Events(n.Event-1, 1)
		if err != nil || len(events) != 1 {
			return errors.Join(err, ErrNotFound)
		}
		made, err := tx.Nodes(r.ID)
		if err != nil {
			return err
		}
		var last Node
		if len(made) > 0 {
			last = made[len(made)-1]
		}
		switch n.Kind {
		case noticeStop:
			marked, err := tx.RunEvents(EventFilter{Run: r.ID, Types: []string{"run." + string(RunRunning), runNotReady, "run.stuck"}})
			if err != nil {
				return err
			}
			for i, mark := range slices.Backward(marked) {
				if mark.Type == "run."+string(RunRunning) {
					marked = marked[i+1:]
					break
				}
			}
			m.Body = stopLine(r, last.Stage, marked)
			if r.Need == NeedAnswer && last.Output != "" {
				a, err := tx.Artifact(last.Output)
				if err != nil {
					return err
				}
				if a.Kind == artifacts.Questions {
					questions = a.Digest
				}
			}
		case noticeMergeAsk:
			own, err := OwnChecksOf(tx, r.ID)
			if err != nil {
				return err
			}
			resolved, err := Resolves(tx, r)
			if err != nil {
				return err
			}
			after := ""
			if resolved {
				after = " after a conflict with the default branch was resolved"
			}
			m.Body = "The checks passed" + after + ". Merge?"
			if lack := own.Lack(); lack != "" {
				m.Body = "The checks of the pull request passed" + after + ", but " + lack + ". Merge?"
			}
		case noticeLeft:
			m.Body = "The pull request was left open"
		case noticeMaybeMerged:
			m.Body = "It is not known whether the pull request was merged"
		case noticeOutside:
			name := events[0].Reason
			// An event about the reviews names no stage: it speaks for the one that waits for them.
			if events[0].Type != external.Waiting {
				name = ""
				for _, s := range r.Route.External {
					if s.Signal == external.Approved {
						name = s.Name
					}
				}
			}
			m.Body = "The work waits outside: " + name + ". Tell Reel when it is over"
		case noticeCardAsks:
			record, err := external.ReadCard(events[0])
			if err != nil {
				return err
			}
			m.Body = external.Asked{Why: record.Why}.Said(r.Issue)
		case noticeCardUnread:
			m.Body = "The team's board has not been read for a day, the card of " + r.Issue + " on it"
		case noticeCardUnclear:
			// The reason holds names of columns, so it stays on the page.
			m.Body = "The team's board answers, but Reel cannot tell from it where the card of " + r.Issue + " is. The page of the run says why"
		case noticeMessageAsks:
			m.Body = "A message to the team waits for your yes"
		case noticeChannelUnread:
			m.Body = "The team's channel cannot be used or read. The page of the run says why"
		case noticeFailed:
			m.Body = "Failed at " + last.Stage
		case noticeClosed:
			m.Body = "Reel closed the run"
		case noticeEndedRun:
			m.Body = "Run ended"
		case noticeMerged:
			m.Body = "Merged"
		case noticeDecided:
			if m.Body, err = decidedLine(tx, events[0]); err != nil {
				return err
			}
		case noticeScriptWaits, noticeScriptFailed, noticeScriptUnknown:
			record, err := readScript(events[0])
			if err != nil {
				return err
			}
			after := "after the merge"
			if momentOf(record) != ScriptMoments[len(ScriptMoments)-1] {
				after = "after the pull request opened"
			}
			switch n.Kind {
			case noticeScriptWaits:
				m.Body = "A script " + after + " waits for you"
			case noticeScriptFailed:
				m.Body = "A script " + after + " failed"
			default:
				m.Body = "Nobody knows how a script " + after + " ended"
			}
		}
		switch n.Kind {
		case noticeEndedRun, noticeMerged:
			findings, err := CurrentFindings(tx, r)
			if err != nil {
				return err
			}
			for _, f := range findings {
				if f.Severity != "P2" && f.Severity != "P3" {
					continue
				}
				switch f.Status {
				case "open":
					m.Open++
				case "deferred":
					m.Deferred++
				}
			}
			m.URL, err = pullOpened(tx, r.ID)
			return err
		case noticeLeft, noticeMaybeMerged, noticeOutside:
			m.URL, err = pullOpened(tx, r.ID)
			return err
		}
		return nil
	})
	if err != nil {
		return m, err
	}
	if n.Task != "" {
		if files, err := e.Tasks.Read(root, n.Task); err == nil {
			m.Title = notices.Plain(notices.Clean(notices.Title(n.Task, files.Brief)))
		}
	}
	// The names of a project, a task and a stage leave the machine as the texts of a task do.
	m.Project, m.Task, m.Body = notices.Clean(m.Project), notices.Clean(m.Task), notices.Clean(m.Body)
	if questions != "" {
		if content, err := e.Content.Get(ctx, questions); err == nil {
			if asked, err := artifacts.ParseQuestions(content); err == nil {
				// Cut here, so that a long question does not cut the count off.
				m.Body = notices.Cut(notices.Plain(notices.Clean(asked[0].Text)), 260)
				m.Body += more(len(asked)-1, "question")
			}
		}
	}
	return m, nil
}

func more(n int, what string) string {
	switch {
	case n == 1:
		return "\nand 1 more " + what
	case n > 1:
		return fmt.Sprintf("\nand %d more %ss", n, what)
	}
	return ""
}

// decidedLine is what the autopilot took by itself at once: the question and its choice, or that it
// approved the design.
func decidedLine(tx Tx, first journal.Event) (string, error) {
	all, err := tx.Decisions(first.Run)
	if err != nil {
		return "", err
	}
	var line string
	count := 0
	for _, d := range all {
		if d.By != journal.Autopilot || d.Node != first.Node || !d.At.Equal(first.RecordedAt) {
			continue
		}
		switch d.Kind {
		case gateDecision:
			return "The design was approved without you", nil
		case "answer", classDecision, "retry":
			if count++; count == 1 {
				line = notices.Cut(notices.Plain(notices.Clean(d.Question+" "+d.Choice)), 260)
			}
		}
	}
	return line + more(count-1, "decision"), nil
}
