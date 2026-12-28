package keychain

import (
	"context"
	"flag"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/channel/slack"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/secrets"
)

// TestTheKeptTokenWritesToSlack is the one test that reaches Slack. It writes two messages as the person whose token
// is in the Keychain, into the channel a person names, and is skipped unless they ask for it. What the channel looks
// like then is for whoever runs it to see.
func TestTheKeptTokenWritesToSlack(t *testing.T) {
	channel := os.Getenv("REEL_SLACK_CHANNEL")
	if !asksToWrite(channel, flag.Lookup("test.run").Value.String(), testing.Verbose()) {
		t.Skip("it writes to a team: name the channel by its id in REEL_SLACK_CHANNEL, and run this test alone with -v -run TestTheKeptTokenWritesToSlack")
	}
	ctx := context.Background()
	token, err := Store{}.Read(ctx, secrets.Slack)
	if err != nil {
		t.Fatal("the Keychain gives no token of Slack; save one on the page This Mac")
	}
	defer clear(token)
	var c slack.Client
	to, at, err := c.Place(ctx, token, channel)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("#%s of %s, as %s; private %t, shared %t; %s", to.Name, to.Team, to.As, to.Private, to.Shared, to.Link)
	send := func(thread, text string) external.MessageEnd {
		t.Helper()
		t.Logf("sending:\n%s", text)
		end := c.Send(ctx, token, to, thread, text)
		if end.State != external.MessageSent || end.ID == "" || end.Link == "" {
			t.Fatalf("%+v", end)
		}
		t.Logf("sent: %s", end.Link)
		return end
	}
	const text = "Reel tries itself, nobody has to answer: <!channel> <!here> @here *bold* _it_ `code` & <https://example.com|link> https://example.com 🙏🏽 1️⃣ ❤️\n> second line"
	request := send("", text)
	send(request.ID, "Reel tries itself: an answer in the thread")
	for _, thread := range []string{"", request.ID} {
		read, _, err := c.Read(ctx, token, to, thread, at.Add(-time.Minute), time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		for _, one := range read {
			if one.Person == to.Person {
				t.Logf("thread %q gave %q", thread, one.Text)
			}
		}
		found := external.Message{Text: text, Place: to}.Find(read, nil)
		if found == nil || found.ID != request.ID || found.Link != request.Link {
			t.Errorf("thread %q: the message was not found again: %+v", thread, found)
		}
	}
	t.Log("now look at the channel: the text stands letter for letter, with no preview, and nobody was called; then delete both messages there")
}

// asksToWrite reports whether a person asked for the test that writes to Slack: a channel left in the environment is
// not enough, or a check of everything would write to the team.
func asksToWrite(channel, run string, verbose bool) bool {
	return channel != "" && verbose && strings.Contains(run, "TestTheKeptTokenWritesToSlack")
}

func TestOnlyWhoeverNamesTheProbeWritesToSlack(t *testing.T) {
	const probe = "TestTheKeptTokenWritesToSlack"
	if !asksToWrite("C1", "^"+probe+"$", true) {
		t.Error("asked for, and it is skipped")
	}
	for what, asked := range map[string]bool{
		"every test, loudly": asksToWrite("C1", "", true), "another test": asksToWrite("C1", "TestTheKept", true),
		"without the text shown": asksToWrite("C1", probe, false), "no channel": asksToWrite("", probe, true),
	} {
		if asked {
			t.Errorf("%s: it writes", what)
		}
	}
}
