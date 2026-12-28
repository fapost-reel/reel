package external_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/external"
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
	})
	want := external.Heard{Reactions: []external.Reaction{{Name: "eyes", Count: 2}, {Name: "a", Count: 1}, {Name: "b", Count: 1}}, Replies: 2, Last: at}
	if !got.Equal(want) {
		t.Errorf("heard %+v", got)
	}
}
