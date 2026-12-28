package external

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
)

// ChannelSection is where a project describes the channel of its team.
const ChannelSection = "the section channel of .reel/process.yaml"

// ErrChannel is a description of a channel that no message can be made by. The message says what to put right.
var ErrChannel = errors.New("the team's channel cannot be used")

// Moment is what a message to the team follows.
type Moment string

const (
	// MomentOpened asks for a review, MomentFixed answers in the thread of that request, and MomentMerged
	// tells of the merge.
	MomentOpened Moment = "opened"
	MomentFixed  Moment = "fixed"
	MomentMerged Moment = "merged"
)

// DeclaredChannel is the section as it is written: the channel by its id, and a text for each moment, "" for one
// that nothing is said at. In a text "{title}" and "{url}" stand for the task and the pull request.
type DeclaredChannel struct {
	ID     string `yaml:"-"`
	Opened string `yaml:"opened"`
	Fixed  string `yaml:"fixed"`
	Merged string `yaml:"merged"`
}

const (
	titleMark, urlMark = "{title}", "{url}"
	// maxTemplate and maxMessage are in letters: a text of the section, and a message with all that was put in.
	maxTemplate, maxMessage = 1000, 3000
)

var (
	anyMark = regexp.MustCompile(`\{[^{}]*\}`)
)

// Text is what the section says at a moment, "" for nothing.
func (d DeclaredChannel) Text(m Moment) string {
	return map[Moment]string{MomentOpened: d.Opened, MomentFixed: d.Fixed, MomentMerged: d.Merged}[m]
}

// Check says what is wrong with the section. The form of the id is known to whoever knows the service.
func (d DeclaredChannel) Check() error {
	refused := func(format string, args ...any) error {
		return fmt.Errorf("%w: %s: "+format, append([]any{ErrChannel, ChannelSection}, args...)...)
	}
	// Before anything whose message could quote a text.
	if kinds := artifacts.FindSecrets([]byte(strings.Join([]string{d.ID, d.Opened, d.Fixed, d.Merged}, "\n"))); len(kinds) > 0 {
		return refused("it holds what looks like a secret (%s): take it out; the token is saved on Reel's page This Mac", strings.Join(kinds, ", "))
	}
	if d.Opened+d.Fixed+d.Merged == "" {
		return refused("write a text for opened, fixed or merged")
	}
	if d.Fixed != "" && d.Opened == "" {
		return refused("fixed answers in the thread of the request, so write opened too")
	}
	for _, m := range []Moment{MomentOpened, MomentFixed, MomentMerged} {
		text := d.Text(m)
		if text == "" {
			continue
		}
		if err := CheckMessage(text); err != nil {
			return refused("%s: %w", m, err)
		}
		if utf8.RuneCountInString(text) > maxTemplate {
			return refused("%s: it is longer than %d letters", m, maxTemplate)
		}
		for _, mark := range anyMark.FindAllString(text, -1) {
			if mark != titleMark && mark != urlMark {
				return refused("%s: %s has no meaning; there are %s and %s", m, mark, titleMark, urlMark)
			}
		}
	}
	return nil
}

// Draft is the message of a moment with the task and the address of the pull request put in.
func (d DeclaredChannel) Draft(m Moment, title, url string) string {
	return strings.TrimSpace(strings.NewReplacer(titleMark, title, urlMark, url).Replace(d.Text(m)))
}

// CheckMessage says why a text cannot be sent to the team, nil when it can.
func CheckMessage(text string) error {
	unseen := func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' }
	switch {
	case strings.TrimSpace(text) == "":
		return errors.New("there is no text")
	case utf8.RuneCountInString(text) > maxMessage:
		return fmt.Errorf("the text is longer than %d letters", maxMessage)
	case !utf8.ValidString(text) || strings.ContainsFunc(text, unseen):
		return errors.New("the text holds a character that cannot be seen: take it out")
	}
	if kinds := artifacts.FindSecrets([]byte(text)); len(kinds) > 0 {
		return fmt.Errorf("the text holds what looks like a secret (%s): take it out", strings.Join(kinds, ", "))
	}
	return nil
}

// The events of the messages to the team about a pull request. They stand under a run that sent it and are all
// the record there is. The reason of each is a MessageRecord.
const (
	// MessageAsks asks the person whether to send a draft. MessageFailed is the same question again: it was
	// certainly not sent.
	MessageAsks    = "channel.asks"
	MessageSkipped = "channel.skipped"
	// MessageSending comes before the one request that sends it.
	MessageSending = "channel.sending"
	MessageSent    = "channel.sent"
	MessageFailed  = "channel.failed"
	// MessageUnknown says that nobody knows whether it arrived.
	MessageUnknown = "channel.unknown"
	// ChannelHeard is what the team did under the request. ChannelUnread is why the channel cannot be used or read for
	// what its record names, or, without a reason, that there is nothing to use it for any more.
	ChannelHeard  = "channel.heard"
	ChannelUnread = "channel.unread"
	// ChannelEvents begins each.
	ChannelEvents = "channel."
)

const messageSchema = 1

// ChannelPerson is whose a token is: the ids of the workspace and of the person, and what each is called.
type ChannelPerson struct {
	Workspace string `json:"workspace"`
	Team      string `json:"team"`
	Person    string `json:"person"`
	As        string `json:"as"`
}

// Same reports whether two are one person in one workspace, whatever they are called.
func (p ChannelPerson) Same(q ChannelPerson) bool {
	return p.Workspace == q.Workspace && p.Person == q.Person
}

// ChannelPlace is a channel as the owner of a token sees it. Shared says that people of another company read it.
type ChannelPlace struct {
	ChannelPerson
	Channel string `json:"channel"`
	Name    string `json:"name"`
	Link    string `json:"link"`
	Private bool   `json:"private,omitempty"`
	Shared  bool   `json:"shared,omitempty"`
}

// Reaction is how many put an emoji of that name under a message.
type Reaction struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// Heard is what the team did under the request. Replies are those of others, the last at Last. More says that the
// thread was longer than what was read of it: then there are more of them, and Last is not when the last one came.
type Heard struct {
	Reactions []Reaction `json:"reactions,omitempty"`
	Replies   int        `json:"replies,omitempty"`
	More      bool       `json:"more,omitempty"`
	Last      time.Time  `json:"last,omitzero"`
}

// Equal reports whether both say the same.
func (h Heard) Equal(o Heard) bool {
	return h.Replies == o.Replies && h.More == o.More && h.Last.Equal(o.Last) && slices.Equal(h.Reactions, o.Reactions)
}

// MessageRecord is what such an event holds.
type MessageRecord struct {
	Schema int `json:"schema"`
	// Pull is the address of the pull request, which gathers the events of several runs.
	Pull string `json:"pull"`
	// Asks numbers the question an event is about, and Moment and Name say again what it was.
	Asks   int64  `json:"asks,omitempty"`
	Moment Moment `json:"moment,omitempty"`
	Name   string `json:"name,omitempty"`
	// Text is the draft of a question, or what is sent.
	Text  string        `json:"text,omitempty"`
	Place *ChannelPlace `json:"place,omitempty"`
	// Review is when the last review was given that the fixes answer.
	Review time.Time `json:"review,omitzero"`
	// Try numbers the sending an end is of. Thread is the message it answers, and From the time by the clock of
	// the service before it was sent.
	Try    int64     `json:"try,omitempty"`
	Thread string    `json:"thread,omitempty"`
	From   time.Time `json:"from,omitzero"`
	// ID and Link name the message that was sent. The person's word that it arrived gives neither.
	ID   string `json:"id,omitempty"`
	Link string `json:"link,omitempty"`
	Why  string `json:"why,omitempty"`
	// Looked says that Reel looked for the message and did not find it.
	Looked bool   `json:"looked,omitempty"`
	Heard  *Heard `json:"heard,omitempty"`
}

// Reason is the record as the journal keeps it.
func (r MessageRecord) Reason() (string, error) {
	r.Schema = messageSchema
	content, err := json.Marshal(r)
	return string(content), err
}

// ReadMessage is the record of an event.
func ReadMessage(e journal.Event) (r MessageRecord, err error) {
	if err := json.Unmarshal([]byte(e.Reason), &r); err != nil || r.Schema != messageSchema {
		return r, fmt.Errorf("the record %d of a message to the team cannot be read", e.Seq)
	}
	return r, nil
}

// Message is one message to the team: the question about it, numbered Seq, and what became of it.
type Message struct {
	Seq    int64
	Moment Moment
	Place  ChannelPlace
	Text   string
	Review time.Time
	// State is the last event of it, At.
	State string
	At    time.Time
	// Try numbers the last sending, begun at Tried.
	Try    int64
	Tried  time.Time
	Thread string
	From   time.Time
	// ID and Link are "" for one that arrived by the person's word alone.
	ID, Link string
	Why      string
	Looked   bool
}

// Record is an event about the message.
func (m Message) Record() MessageRecord {
	return MessageRecord{Asks: m.Seq, Moment: m.Moment, Name: m.Place.Name, Try: m.Try}
}

// Editable reports whether the person may send or change it: it certainly was not sent.
func (m Message) Editable() bool { return m.State == MessageAsks || m.State == MessageFailed }

var momentWords = map[Moment]string{
	MomentOpened: "review request", MomentFixed: "word about the fixes", MomentMerged: "word about the merge",
}

// What names the message in a sentence.
func (m Message) What() string { return momentWords[m.Moment] + " to #" + m.Place.Name }

// PullMessages are the messages to the team about one pull request, oldest first.
type PullMessages struct {
	All   []Message
	Heard Heard
	// Read says that the thread of the request was read.
	Read bool
	// Unread is why the channel cannot be used or read, since UnreadAt; "" when it can. Of several reasons it is the
	// one said last.
	Unread   string
	UnreadAt time.Time
	silent   []silence
}

// silence is why the channel does not serve one thing, since when. The record names that thing: a message that is
// looked for, a moment that is to be asked about, or, with neither, the thread of the request.
type silence struct {
	MessageRecord
	since time.Time
}

func (s silence) about(r MessageRecord) bool { return s.Asks == r.Asks && s.Moment == r.Moment }

// WhySilent is the reason that stands for what the record names, "" for none.
func (p PullMessages) WhySilent(r MessageRecord) string {
	if i := slices.IndexFunc(p.silent, func(s silence) bool { return s.about(r) }); i >= 0 {
		return p.silent[i].Why
	}
	return ""
}

// MessagesOf tells them from the events about one pull request, oldest first. ended says that it is merged or closed:
// then nobody reads its thread or asks for a review any more, and why that failed is over.
func MessagesOf(events []journal.Event, ended bool) (p PullMessages, err error) {
	for _, e := range events {
		r, err := ReadMessage(e)
		if err != nil {
			return PullMessages{}, err
		}
		switch e.Type {
		case ChannelUnread:
			now := silence{r, e.RecordedAt}
			if i := slices.IndexFunc(p.silent, func(s silence) bool { return s.about(r) }); i >= 0 {
				now.since = p.silent[i].since
				p.silent = slices.Delete(p.silent, i, i+1)
			}
			if r.Why != "" {
				p.silent = append(p.silent, now)
			}
		case ChannelHeard:
			if p.Read = true; r.Heard != nil {
				p.Heard = *r.Heard
			}
			p.silent = slices.DeleteFunc(p.silent, func(s silence) bool { return s.about(MessageRecord{}) })
		case MessageAsks:
			m := Message{Seq: e.Seq, Moment: r.Moment, Text: r.Text, Review: r.Review, State: e.Type, At: e.RecordedAt}
			if r.Place != nil {
				m.Place = *r.Place
			}
			p.All, p.silent = append(p.All, m), nil
		default:
			at := slices.IndexFunc(p.All, func(m Message) bool { return m.Seq == r.Asks })
			if at < 0 {
				return PullMessages{}, fmt.Errorf("the record %d is of a message to the team nobody asked about", e.Seq)
			}
			m := &p.All[at]
			m.State, m.At, m.Why, m.Looked = e.Type, e.RecordedAt, r.Why, r.Looked
			switch e.Type {
			case MessageSending:
				m.Try, m.Tried, m.Text, m.Thread, m.From = e.Seq, e.RecordedAt, r.Text, r.Thread, r.From
			case MessageSent:
				m.ID, m.Link, p.silent = r.ID, r.Link, nil
			case MessageFailed:
				m.Text = cmp.Or(r.Text, m.Text)
			}
			p.silent = slices.DeleteFunc(p.silent, func(s silence) bool { return s.Asks == m.Seq })
		}
	}
	if ended {
		p.silent = slices.DeleteFunc(p.silent, func(s silence) bool { return s.Asks == 0 && s.Moment != MomentMerged })
	}
	if n := len(p.silent); n > 0 {
		p.Unread, p.UnreadAt = p.silent[n-1].Why, p.silent[n-1].since
	}
	return p, nil
}

// Last is the newest message of a moment, nil for none.
func (p PullMessages) Last(m Moment) *Message {
	for i := range slices.Backward(p.All) {
		if p.All[i].Moment == m {
			return &p.All[i]
		}
	}
	return nil
}

// Open is the message that is neither sent nor skipped, nil for none. ended says that the pull request is merged
// or closed: then nobody has to be asked for a review any more.
func (p PullMessages) Open(ended bool) *Message {
	if len(p.All) == 0 {
		return nil
	}
	m := &p.All[len(p.All)-1]
	if m.State == MessageSent || m.State == MessageSkipped || ended && m.Moment != MomentMerged {
		return nil
	}
	return m
}

// Request is the request for a review whose thread is known, nil for none.
func (p PullMessages) Request() *Message {
	if m := p.Last(MomentOpened); m != nil && m.State == MessageSent && m.ID != "" {
		return m
	}
	return nil
}

// ChannelMessage is a message as it was read. The text of one by anybody but the owner of the token is left out.
type ChannelMessage struct {
	ID, Person, Text, Link string
	At                     time.Time
	Reactions              []Reaction
	// Asks are the addresses in a message by somebody else that names the owner of the token, nil in any other.
	Asks []string
}

// Find is the message among those read, nil when it is not there or cannot be told from others. known are the
// messages Reel has records of, about every pull request: one of those is not this one, and one of the same words
// that nobody found yet may be what was read.
func (m Message) Find(read []ChannelMessage, known []Message) (found *ChannelMessage) {
	words, points := essence(m.Text), addresses(m.Text)
	same := func(text string) bool { return essence(text) == words && slices.Equal(addresses(text), points) }
	if words == "" && len(points) == 0 || slices.ContainsFunc(known, func(o Message) bool {
		return o.Seq != m.Seq && o.Try != 0 && o.ID == "" && o.State != MessageFailed && same(o.Text)
	}) {
		return nil
	}
	for i, one := range read {
		if one.Person != m.Place.Person || !same(one.Text) || slices.ContainsFunc(known, func(o Message) bool { return o.ID == one.ID }) {
			continue
		}
		if found != nil {
			return nil
		}
		found = &read[i]
	}
	return found
}

var (
	webAddress = regexp.MustCompile(`https?://[^\s<>|]+`)
	// An emoji may come back as its name between colons, and some of them hold a digit or a letter.
	emojiName = regexp.MustCompile(`:[a-z0-9_+'-]+:`)
	emojiSign = regexp.MustCompile(`.\x{FE0F}?\x{20E3}|.\x{FE0F}`)
)

// essence is what of a text comes back from the service as it was sent: its letters and digits, without the
// addresses and the emoji.
func essence(text string) string {
	for _, cut := range []*regexp.Regexp{webAddress, emojiSign, emojiName} {
		text = cut.ReplaceAllString(text, " ")
	}
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return r
		}
		return -1
	}, text)
}

// addresses are those a text points at, each once. A sign after one ends the sentence and is not of it.
func addresses(text string) []string {
	all := webAddress.FindAllString(text, -1)
	for i := range all {
		all[i] = strings.TrimRight(all[i], ".,;:!?)]}'\"*_~`")
	}
	slices.Sort(all)
	return slices.Compact(all)
}

// HeardIn is what the team did under the message, by what was read of its thread. more says that this was not all.
func (m Message) HeardIn(read []ChannelMessage, more bool) (h Heard) {
	for _, one := range read {
		switch {
		case one.ID == m.ID:
			h.Reactions = slices.SortedFunc(slices.Values(one.Reactions), func(a, b Reaction) int {
				return cmp.Or(b.Count-a.Count, strings.Compare(a.Name, b.Name))
			})
		case one.Person != m.Place.Person:
			h.Replies++
			if one.At.After(h.Last) {
				h.Last = one.At.UTC()
			}
		}
	}
	h.More = more
	return h
}

// MessageSaid is an event of a message as the journal on a page shows it: without the text.
func MessageSaid(e journal.Event) string {
	r, err := ReadMessage(e)
	if err != nil {
		return "a record Reel cannot read"
	}
	said := momentWords[r.Moment] + " to #" + r.Name
	switch e.Type {
	case ChannelHeard:
		if r.Heard == nil {
			return ""
		}
		put, more := 0, ""
		for _, one := range r.Heard.Reactions {
			put += one.Count
		}
		if r.Heard.More {
			more = "+"
		}
		return fmt.Sprintf("replies: %d%s, reactions: %d", r.Heard.Replies, more, put)
	case ChannelUnread:
		return r.Why
	case MessageUnknown:
		if r.Looked {
			said += ", not found in the channel"
		}
	}
	if r.Why != "" {
		said += ": " + r.Why
	}
	return said
}

// ChannelFault is why the channel did not answer, in words that may be kept and shown. Lasts says that asking
// again helps only once a person has changed something.
type ChannelFault struct {
	Why   string
	Lasts bool
}

func (f ChannelFault) Error() string { return f.Why }

// MessageEnd is how one sending ended: MessageSent, MessageFailed for one that certainly did not arrive, or
// MessageUnknown.
type MessageEnd struct{ State, ID, Link, Why string }

// Channel speaks to the channel of a team as the owner of the token.
//
// It MAY ask several times to read, and wait up to 10 seconds for each answer. Send makes one request and says
// MessageUnknown as soon as that may have arrived and no certain refusal came back. It sends the text letter for
// letter, with no markup, no preview and nobody told by name. What it says of a failure is its own words or the
// name the service gives the error, as a ChannelFault. It MUST NOT send again, put the token or a text of a
// colleague into an error or a log, follow a redirection, read another channel than it was given, or change or
// delete a message. A message in a person's name cannot be called back, and the token may do more than Reel needs.
// The token is the caller's to clear.
type Channel interface {
	// Who is whose the token is.
	Who(ctx context.Context, token []byte) (ChannelPerson, error)
	// Place is the channel of that id as the owner sees it, and the time by the clock of the service. It refuses
	// one they cannot write to.
	Place(ctx context.Context, token []byte, channel string) (ChannelPlace, time.Time, error)
	// Send sends a message, into a thread where that is not "".
	Send(ctx context.Context, token []byte, to ChannelPlace, thread, text string) MessageEnd
	// Read reads the messages between two times, each zero for none: those of the thread, its first message
	// before all, or those of the channel for "". more says that there are others, older than those it gives of a channel.
	Read(ctx context.Context, token []byte, from ChannelPlace, thread string, after, before time.Time) (read []ChannelMessage, more bool, err error)
}
