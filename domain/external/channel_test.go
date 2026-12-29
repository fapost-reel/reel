package external_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/journal"
)

func TestTheChannelOfAProjectIsChecked(t *testing.T) {
	good := external.DeclaredChannel{ID: "C0123ABCD", Opened: "Look: {title}\n{url}", Fixed: "Again: {url}", Merged: "Done 🎉 {title}"}
	if err := good.Check(); err != nil {
		t.Fatal(err)
	}
	if got := good.Draft(external.MomentOpened, "Pay {url} & go", "https://x/1"); got != "Look: Pay {url} & go\nhttps://x/1" {
		t.Errorf("what was put in is read again: %q", got)
	}
	secret := "xox" + "b-1234567890-abcDEF123456"
	for want, change := range map[string]func(*external.DeclaredChannel){
		"write a text":          func(d *external.DeclaredChannel) { d.Opened, d.Fixed, d.Merged = "", "", "" },
		"write opened too":      func(d *external.DeclaredChannel) { d.Opened = "" },
		"{author}":              func(d *external.DeclaredChannel) { d.Merged = "by {author}" },
		"longer than 1000":      func(d *external.DeclaredChannel) { d.Fixed = strings.Repeat("a", 1001) },
		"there is no text":      func(d *external.DeclaredChannel) { d.Merged = "  " },
		"cannot be seen":        func(d *external.DeclaredChannel) { d.Merged = "a\x00" },
		"looks like a secret (": func(d *external.DeclaredChannel) { d.Merged = "use " + secret },
	} {
		d := good
		change(&d)
		err := d.Check()
		if !errors.Is(err, external.ErrChannel) || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), secret) {
			t.Errorf("%s: %v", want, err)
		}
	}
}

// A message is found by what Slack leaves of its text as it was sent, and only among those of the person.
func TestASentMessageIsFoundAgain(t *testing.T) {
	m := external.Message{Text: "🙏 Look 1️⃣ ℹ️ at a & b: https://x.example/pull/1, *now*", Place: external.ChannelPlace{ChannelPerson: external.ChannelPerson{Person: "U1"}}}
	was := "`:pray: Look :one: :information_source: at a & b: https://x.example/pull/1, *now*"
	read := func(person, text, id string) []external.ChannelMessage {
		return []external.ChannelMessage{{ID: "0", Person: "U2"}, {ID: id, Person: person, Text: text}}
	}
	m.Seq, m.Try, m.State = 1, 2, external.MessageUnknown
	known := []external.Message{{Seq: 5, Try: 6, ID: "7", Text: m.Text}, m}
	if got := m.Find(read("U1", was, "8"), known); got == nil || got.ID != "8" {
		t.Errorf("not found: %+v", got)
	}
	for name, one := range map[string][]external.ChannelMessage{
		"by somebody else": read("U2", was, "8"), "of another text": read("U1", was+" x", "8"), "an earlier one": read("U1", was, "7"),
		"about another pull request": read("U1", strings.Replace(was, "pull/1", "pull/12", 1), "8"), "about none": read("U1", strings.Replace(was, "https://x.example/pull/1", "", 1), "8"),
		"one of two": append(read("U1", was, "8"), read("U1", was, "9")...),
	} {
		if got := m.Find(one, known); got != nil {
			t.Errorf("%s: %+v", name, got)
		}
	}
	// Another of the same words may be the one that arrived, unless it certainly did not.
	for state, found := range map[string]bool{external.MessageUnknown: false, external.MessageSent: false, external.MessageFailed: true} {
		twin := external.Message{Seq: 8, Try: 9, State: state, Text: m.Text}
		if got := m.Find(read("U1", was, "8"), append(known, twin)); (got != nil) != found {
			t.Errorf("beside another that is %s: %+v", state, got)
		}
	}
	m.Text = "🙏"
	if got := m.Find(read("U1", ":tada:", "8"), nil); got != nil {
		t.Errorf("one of signs alone: %+v", got)
	}
	m.Text = "https://x.example/pull/1"
	if got := m.Find(append(read("U1", "https://x.example/pull/2", "8"), read("U1", m.Text+".", "9")...), nil); got == nil || got.ID != "9" {
		t.Errorf("an address alone: %+v", got)
	}
}

func TestWhatTheTeamDidUnderARequest(t *testing.T) {
	at := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	m := external.Message{ID: "1", Place: external.ChannelPlace{ChannelPerson: external.ChannelPerson{Person: "U1"}}}
	got := m.HeardIn([]external.ChannelMessage{
		{ID: "1", Person: "U1", Reactions: []external.Reaction{{Name: "b", Count: 1}, {Name: "a", Count: 1}, {Name: "eyes", Count: 2}}},
		{ID: "2", Person: "U1", At: at.Add(time.Hour)}, {ID: "3", Person: "U2", At: at}, {ID: "4", Person: "", At: at.Add(-time.Hour)},
	}, false)
	want := external.Heard{Reactions: []external.Reaction{{Name: "eyes", Count: 2}, {Name: "a", Count: 1}, {Name: "b", Count: 1}}, Replies: 2, Last: at}
	if !got.Equal(want) {
		t.Errorf("heard %+v", got)
	}
}

// Why the channel is silent goes with what it is about: the thread of the request, a message that is looked for or a
// moment to ask about. No other takes it back but a question or a message that went through.
func TestAReasonGoesWithWhatItIsAbout(t *testing.T) {
	type said struct {
		kind   string
		record external.MessageRecord
	}
	unread := func(why string, about external.MessageRecord) said {
		about.Why = why
		return said{external.ChannelUnread, about}
	}
	thread, moved := external.MessageRecord{}, external.MessageRecord{Moment: external.MomentFixed}
	asks, heard := said{external.MessageAsks, external.MessageRecord{Moment: external.MomentOpened}}, said{external.ChannelHeard, external.MessageRecord{}}
	of := func(kind string) said {
		return said{kind, external.MessageRecord{Asks: 1, Moment: external.MomentOpened}}
	}
	// The first question is the event 1.
	lost := external.MessageRecord{Asks: 1, Moment: external.MomentOpened}
	for name, c := range map[string]struct {
		events []said
		why    string
		since  int
		ended  bool
	}{
		"the thread is read again":                       {[]said{asks, unread("a", thread), heard}, "", 0, false},
		"a reading of the thread, for a moment":          {[]said{asks, unread("a", moved), heard}, "a", 2, false},
		"a reading of the thread, for a message":         {[]said{asks, unread("a", lost), heard}, "a", 2, false},
		"the message did not arrive":                     {[]said{asks, of(external.MessageUnknown), unread("a", lost), of(external.MessageFailed)}, "", 0, false},
		"the message was skipped":                        {[]said{asks, of(external.MessageUnknown), unread("a", lost), of(external.MessageFailed), of(external.MessageSkipped)}, "", 0, false},
		"the message was not found, for the thread":      {[]said{asks, unread("a", thread), of(external.MessageUnknown)}, "a", 2, false},
		"the message was not found, for a moment":        {[]said{asks, unread("a", moved), of(external.MessageUnknown)}, "a", 2, false},
		"two, and the thread is read":                    {[]said{asks, unread("a", moved), unread("b", thread), heard}, "a", 2, false},
		"two, and the last is shown":                     {[]said{asks, unread("a", thread), unread("b", moved)}, "b", 3, false},
		"another reason for the same":                    {[]said{asks, unread("a", thread), unread("b", thread)}, "b", 2, false},
		"there is nothing to ask about any more":         {[]said{asks, unread("a", thread), unread("b", moved), unread("", moved)}, "a", 2, false},
		"a new question takes all back":                  {[]said{asks, unread("a", thread), unread("b", moved), asks}, "", 0, false},
		"a message that went through takes all back":     {[]said{asks, unread("a", thread), unread("b", moved), of(external.MessageSent)}, "", 0, false},
		"one of before, which does not say, is a thread": {[]said{unread("a", external.MessageRecord{})}, "a", 1, false},
		"the pull request ended, for the thread":         {[]said{asks, unread("a", thread)}, "", 0, true},
		"the pull request ended, for the answer":         {[]said{asks, unread("a", moved)}, "", 0, true},
		"the pull request ended, for a message":          {[]said{asks, unread("a", lost)}, "a", 2, true},
		"the pull request ended, for the word about it":  {[]said{asks, unread("a", external.MessageRecord{Moment: external.MomentMerged})}, "a", 2, true},
	} {
		at, events := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC), []journal.Event{}
		for i, one := range c.events {
			reason, err := one.record.Reason()
			if err != nil {
				t.Fatal(err)
			}
			events = append(events, journal.Event{Seq: int64(i + 1), Type: one.kind, Reason: reason, RecordedAt: at.Add(time.Duration(i+1) * time.Minute)})
		}
		got, err := external.MessagesOf(events, c.ended)
		var since time.Time
		if c.since > 0 {
			since = at.Add(time.Duration(c.since) * time.Minute)
		}
		if err != nil || got.Unread != c.why || !got.UnreadAt.Equal(since) {
			t.Errorf("%s: %q since %v, %v", name, got.Unread, got.UnreadAt, err)
		}
	}
}

// Of a thread longer than was read nobody knows how many answered, and the record says so.
func TestAThreadThatWasNotReadToItsEnd(t *testing.T) {
	at := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	m := external.Message{ID: "1", Place: external.ChannelPlace{ChannelPerson: external.ChannelPerson{Person: "U1"}}}
	read := []external.ChannelMessage{{ID: "1", Person: "U1"}, {ID: "2", Person: "U2", At: at}}
	long := m.HeardIn(read, true)
	if reason, err := (external.MessageRecord{Heard: &long}).Reason(); err != nil || external.MessageSaid(journal.Event{Type: external.ChannelHeard, Reason: reason}) != "replies: 1+, reactions: 0" {
		t.Errorf("the journal says %q, %v", external.MessageSaid(journal.Event{Type: external.ChannelHeard, Reason: reason}), err)
	}
	// The last of what was read is kept: a build that does not know More shows it.
	if got := m.HeardIn(read, true); got.Replies != 1 || !got.More || !got.Last.Equal(at) {
		t.Errorf("cut short: %+v", got)
	}
	if got := m.HeardIn(read, false); got.More || got.Equal(m.HeardIn(read, true)) {
		t.Errorf("whole: %+v", got)
	}
}
