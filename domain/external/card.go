package external

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
)

// The events of a card. They stand under a run of its issue and are all the record there is. The reason of
// each is a CardRecord.
const (
	// CardMoving comes before the call that moves the card, CardMoved once it was read where it was to go.
	CardMoving = "card.moving"
	CardMoved  = "card.moved"
	// CardFound says where the card was read when Reel did not put it there, or lets it be though an event
	// leads elsewhere.
	CardFound = "card.found"
	// CardFailed is a move after which the card was still where it was. It is a question, as CardAsks.
	CardFailed   = "card.failed"
	CardAsks     = "card.asks"
	CardAnswered = "card.answered"
	// CardUnread says that the board was not read for a day, or that it answered and gave the card no place (Unclear).
	CardUnread = "card.unread"
	// CardEvents begins each.
	CardEvents = "card."
)

// Why a person is asked.
const (
	// AskFailed: the move did nothing. AskLost: it was cut off, and the card is not where it was to go.
	AskFailed = "failed"
	AskLost   = "lost"
	// AskUnknown: the card is in a column outside the list. AskBack: somebody took it back.
	AskUnknown = "unknown"
	AskBack    = "back"
	// AskBehind: an event leads back from where Reel put it.
	AskBehind = "behind"
	// AskGone: Reel put it in a column that is in the list no more, and it is elsewhere now.
	AskGone = "gone"
)

const cardSchema = 1

// CardRecord is what an event of a card holds.
type CardRecord struct {
	Schema int    `json:"schema"`
	Issue  string `json:"issue,omitempty"`
	// Column is where the card is, or was when the person was asked.
	Column string `json:"column,omitempty"`
	// To is the column it goes to or would, For the number of the event that leads there: of a reading,
	// the one that has nothing left to do.
	To  string `json:"to,omitempty"`
	For int64  `json:"for,omitempty"`
	Why string `json:"why,omitempty"`
	// Asks numbers the question of an answer, and Leave says that the card stays.
	Asks  int64 `json:"asks,omitempty"`
	Leave bool  `json:"leave,omitempty"`
	// Back says of a move that it leads to an earlier column.
	Back bool `json:"back,omitempty"`
	// Same says of a reading that it changes nothing but that the board is read again, and of a board that is not read
	// that only the reason is another. Dropped says that a person's order is not carried out: the card is not where they
	// saw it.
	Same    bool `json:"same,omitempty"`
	Dropped bool `json:"dropped,omitempty"`
	// Unclear says of a board that is not read that it answered: Why is an Unclear then, and Board its own.
	Unclear bool `json:"unclear,omitempty"`
	Board   bool `json:"board,omitempty"`
}

// counted is a word by which a service counts and names nothing: a number, a date or an address with its port; groups of
// hex digits, as in the number of a request and in IPv6; a time; how long something took; and an id in one piece. A name
// that ends in a digit is none of them.
var counted = regexp.MustCompile(`^(?:[^\pL]*[0-9][^\pL]*|[0-9A-Fa-f\[\]<>:-]*:[0-9A-Fa-f\[\]<>:-]*|[0-9-]+T[0-9:.]+(?:Z|[+-][0-9:]+)?|` +
	`(?:[0-9.]+(?:ns|us|µs|ms|s|m|h|d))+|[0-9A-Fa-f-]{16,}|[0-9A-Z]{20,})$`)

// madeUp is what Reel puts into the name of a folder or a program that lives for one look: the number of os.MkdirTemp and
// rand.Text.
var madeUp = regexp.MustCompile(`[0-9]{6,}|[A-Z2-7]{26}|[a-z2-7]{26}`)

// SameWhy reports whether two reasons of a failure say the same: every word, but for what a service counts and what Reel
// made up. The code of an answer over HTTP is no count. Where a text was cut differs with the length of a number in it, so two that were are
// compared as far as the shorter one goes, without its last word, which may be half of one.
func SameWhy(a, b string) bool {
	x, y := wordsOf(a), wordsOf(b)
	if strings.HasSuffix(a, "…") && strings.HasSuffix(b, "…") {
		n := min(len(x), len(y)) - 1
		x, y = x[:n], y[:n]
	}
	return slices.Equal(x, y)
}

// wordsOf are the words of a reason, those of an answer in JSON too, with "0" for each that counts.
func wordsOf(why string) []string {
	words := strings.FieldsFunc(why, func(r rune) bool { return unicode.IsSpace(r) || strings.ContainsRune("\"'`(){},;=", r) })
	for i, word := range words {
		word = strings.Trim(word, ".:!?")
		// Those from 520 on are of a proxy before the service, and http has no words for them.
		code, _ := strconv.Atoi(word)
		if answer := code >= 300 && http.StatusText(code) != "" || code >= 520 && code <= 530; !answer && counted.MatchString(word) {
			word = "0"
		}
		words[i] = madeUp.ReplaceAllString(word, "0")
	}
	return words
}

// Reason is the record as the journal keeps it.
func (r CardRecord) Reason() (string, error) {
	r.Schema = cardSchema
	content, err := json.Marshal(r)
	return string(content), err
}

// ReadCard is the record of an event.
func ReadCard(e journal.Event) (r CardRecord, err error) {
	if err := json.Unmarshal([]byte(e.Reason), &r); err != nil || r.Schema != cardSchema {
		return r, fmt.Errorf("the record %d of a card cannot be read", e.Seq)
	}
	return r, nil
}

// Asked is a move from Column to To for the event For: one under way, one a person is asked about, or one
// they ordered. Seq numbers the event that says so.
type Asked struct {
	Seq        int64
	Why        string
	Column, To string
	For        int64
	Back       bool
	At         time.Time
}

// asking says why a person is asked, with no name of a column: one outside the list is anybody's text, and
// these words reach messages and agents.
var asking = map[string]string{
	AskFailed:  "a move of it did not come through",
	AskLost:    "a move of it was cut off",
	AskUnknown: "it is in a column the project does not list",
	AskBack:    "somebody took it back",
	AskBehind:  "an event leads it back",
	AskGone:    "it was in a column the project does not list any more",
}

// Said is the question about the card of an issue, in words that name no column.
func (a Asked) Said(issue string) string {
	return "The card of " + issue + " waits for your word: " + asking[a.Why]
}

// CardSaid is an event of a card as the journal on a page shows it, its reason else.
func CardSaid(e journal.Event) string {
	if !strings.HasPrefix(e.Type, CardEvents) {
		return e.Reason
	}
	r, err := ReadCard(e)
	if err != nil {
		return e.Reason
	}
	said := r.Issue
	switch {
	case e.Type == CardUnread:
		return said + ": " + r.Why
	case e.Type == CardAnswered && r.Leave:
		return said + " stays in " + r.Column
	case e.Type == CardAnswered:
		return said + " is to go to " + r.To
	case e.Type == CardMoving, e.Type == CardFailed:
		return said + " from " + r.Column + " to " + r.To
	}
	said += " in " + r.Column
	if e.Type == CardFound && r.For > 0 && r.To != r.Column {
		return said + ", not in " + r.To
	}
	if why := asking[r.Why]; why != "" {
		said += ": " + why
	}
	return said
}

// Failed is the record of a move under way that did nothing.
func (a Asked) Failed() CardRecord {
	return CardRecord{Column: a.Column, To: a.To, For: a.For, Why: AskFailed}
}

// Answer is a person's answer to the question.
func (a Asked) Answer(leave bool) CardRecord {
	return CardRecord{Column: a.Column, To: a.To, For: a.For, Asks: a.Seq, Leave: leave}
}

// Card is what the events say of the card of an issue.
type Card struct {
	// Column is where it is by Reel's record, "" before the first reading, since At. ByReel says that Reel
	// put it there.
	Column string
	ByReel bool
	At     time.Time
	// Instead is the column an event led to while the card was let be where it is, "" when none did. Left
	// says that the person let it be.
	Instead string
	Left    bool
	// done are the events that have nothing left to do, tried those a move was begun for. Both begin anew
	// when Reel itself takes the card back; left, the events a person said to leave, never do.
	done, tried, left acted
	// Moving is a move with no end yet, Ask the open question, Order a move the person said to make.
	Moving, Ask, Order *Asked
	// loose is a move nobody knows the end of: a question about the card does not settle it, a person's
	// answer does, and so does a card that stands where it was to go, where the newest event wants it, or,
	// after a move forward, further on.
	loose *Asked
	// Unread is why the board is not read, since UnreadAt; "" when it is. Unclear says that it answers and gives the
	// card no place, and Board that this is so for each of its cards.
	Unread   string
	UnreadAt time.Time
	Unclear  bool
	Board    bool
}

// acted are events by their numbers, and by column the last of those that led there. By its number an event
// is known when a changed text has it lead elsewhere; by the column those before it are, that led there too.
type acted struct {
	events map[int64]bool
	last   map[string]int64
}

func newActed() acted { return acted{events: map[int64]bool{}, last: map[string]int64{}} }

func (a acted) add(r CardRecord) {
	if r.For > 0 {
		a.events[r.For], a.last[r.To] = true, max(a.last[r.To], r.For)
	}
}

func (a acted) has(w Want) bool { return a.events[w.Event] || w.Event <= a.last[w.Column] }

// Done reports whether the move an event leads to has nothing left to do.
func (c Card) Done(w Want) bool { return c.done.has(w) || c.left.has(w) }

// CardOf tells the card from its events, oldest first. Questions and orders up to the number since, after
// which the person's yes counts, are no more.
func CardOf(events []journal.Event, since int64) (Card, error) {
	c := Card{done: newActed(), tried: newActed(), left: newActed()}
	put := func(column string, reel bool, at time.Time) {
		if c.Column != column {
			c.Column, c.ByReel, c.At = column, false, at
		}
		c.ByReel = c.ByReel || reel
	}
	for _, e := range events {
		if !strings.HasPrefix(e.Type, CardEvents) {
			continue
		}
		r, err := ReadCard(e)
		if err != nil {
			return Card{}, err
		}
		one := &Asked{Seq: e.Seq, Why: r.Why, Column: r.Column, To: r.To, For: r.For, Back: r.Back, At: e.RecordedAt}
		if e.Type == CardUnread {
			if c.Unread == "" || c.Unclear != r.Unclear {
				c.UnreadAt = e.RecordedAt
			}
			c.Unread, c.Unclear, c.Board = r.Why, r.Unclear, r.Board
			continue
		}
		if e.Type != CardAnswered {
			c.Unread, c.UnreadAt, c.Unclear, c.Board = "", time.Time{}, false, false
		}
		if r.Dropped {
			c.Order = nil
		}
		if r.Same {
			continue
		}
		if e.Type == CardMoved && c.Moving != nil && c.Moving.Back {
			c.done, c.tried = newActed(), newActed()
		}
		c.Moving, c.Ask, c.Order = nil, nil, nil
		c.Instead, c.Left = "", false
		if e.Type != CardAsks {
			c.loose = nil
		}
		switch e.Type {
		case CardMoving:
			c.Moving, c.loose = one, one
			c.tried.add(r)
		case CardMoved:
			put(r.Column, true, e.RecordedAt)
			c.done.add(r)
		case CardFound:
			put(r.Column, false, e.RecordedAt)
			c.done.add(r)
			if r.To != r.Column {
				c.Instead = r.To
			}
		case CardFailed, CardAsks:
			c.Ask = one
		case CardAnswered:
			if r.Leave {
				put(r.Column, false, e.RecordedAt)
				c.left.add(r)
				c.Instead, c.Left = r.To, true
			} else {
				c.Order = one
			}
		}
	}
	if c.Ask != nil && c.Ask.Seq <= since {
		c.Ask = nil
	}
	if c.Order != nil && c.Order.Seq <= since {
		c.Order = nil
	}
	return c, nil
}

// Want is the column a card is to be in and the event that leads there. No column says that nothing is
// known to lead anywhere, so that the card is let be.
type Want struct {
	Column string
	Event  int64
}

// Decision is what follows from a reading: the event to write, "" for none. After CardMoving the card is
// moved to Record.To; Again says that the same reading has more to it.
type Decision struct {
	Event  string
	Record CardRecord
	Again  bool
}

// Named is the name of a column as Reel keeps it: one outside the list is anybody's text.
func (s Setup) Named(column string) string {
	if slices.Contains(s.Columns, column) {
		return column
	}
	return Shown(column)
}

// Shown is a text of the tracker's made fit to be kept and shown: cut, and without what cannot be seen.
func Shown(text string) string {
	clean := strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return ' '
		}
		return r
	}, string(artifacts.Redact([]byte(strings.ToValidUTF8(text, " ")))))
	if letters := []rune(clean); len(letters) > maxColumn {
		clean = string(letters[:maxColumn])
	}
	return clean
}

// Decide says what follows from the card having been read in column. Reel never takes a card further than
// w, never forward once somebody took it back, and never twice for one event unless a person says so or it
// took the card back itself in between.
func Decide(s Setup, c Card, column string, w Want) Decision {
	column = s.Named(column)
	place := func(name string) int { return slices.Index(s.Columns, name) }
	at, to := place(column), place(w.Column)
	// found says where the card is; done, that the event has nothing left to do.
	found := func(done, again bool) Decision {
		r := CardRecord{Column: column}
		if done {
			r.To, r.For = w.Column, w.Event
		}
		return Decision{Event: CardFound, Record: r, Again: again}
	}
	ask := func(why string) Decision {
		return Decision{Event: CardAsks, Record: CardRecord{Column: column, To: w.Column, For: w.Event, Why: why}}
	}
	move := func(to string, event int64) Decision {
		return Decision{Event: CardMoving, Record: CardRecord{Column: column, To: to, For: event, Back: place(to) < at}}
	}
	// lead moves the card where the event says, unless a move was begun for it: only a person repeats one.
	lead := func() Decision {
		if c.tried.has(w) {
			return ask(AskFailed)
		}
		return move(w.Column, w.Event)
	}
	// rest lets the card be, and closes a question the events have passed by.
	rest := func() Decision {
		if c.Ask != nil {
			return found(false, false)
		}
		return Decision{}
	}
	if c.Unread != "" {
		return Decision{Event: CardFound, Record: CardRecord{Column: column, Same: true}, Again: true}
	}
	if m := c.Moving; m != nil && column == m.To {
		return Decision{Event: CardMoved, Record: CardRecord{Column: column, To: m.To, For: m.For}, Again: true}
	}
	if o := c.Order; o != nil {
		if column == o.Column && place(o.To) >= 0 {
			return move(o.To, o.For)
		}
		return Decision{Event: CardFound, Record: CardRecord{Column: column, Same: true, Dropped: true}, Again: true}
	}
	if to < 0 {
		m := c.Moving
		if m == nil {
			return Decision{}
		}
		// What became of a move is to be settled also when nothing leads the card any more.
		w = Want{Column: m.To, Event: m.For}
		to = place(m.To)
	}
	if to >= 0 && at == to {
		if c.Column == column && c.Done(w) && c.Ask == nil && c.Moving == nil {
			return Decision{}
		}
		return found(true, false)
	}
	if q := c.Ask; q != nil && q.Column == column && q.To == w.Column && q.For == w.Event && (q.Why != AskBehind || s.Policy == Ask) {
		return Decision{}
	}
	// It may have come there and been taken away since, so no other event moves it either.
	if m := c.loose; m != nil && column != m.To && (m.Back || at < place(m.To) || place(m.To) < 0) {
		return ask(AskLost)
	} else if m != nil {
		return found(at > to, true)
	}
	if at < 0 {
		if c.Left && c.Column == column && c.Done(w) {
			return Decision{}
		}
		return ask(AskUnknown)
	}
	was := place(c.Column)
	switch {
	case was >= 0 && at < was:
		return ask(AskBack)
	case was < 0 && c.ByReel:
		return ask(AskGone)
	case was != at:
		return found(at > to, true)
	case c.Done(w):
		return rest()
	case at < to:
		return lead()
	case !c.ByReel || s.Policy == Forward:
		return found(true, false)
	case s.Policy == Ask:
		return ask(AskBehind)
	}
	return lead()
}
