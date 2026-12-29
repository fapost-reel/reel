package runs_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
)

// team takes what the page wants said, and refuses with err.
type team struct {
	sent []string
	err  error
}

func (s *team) SendMessage(_ context.Context, run string, seq int64, text string) error {
	s.sent = append(s.sent, fmt.Sprintf("%s %d %s", run, seq, text))
	return s.err
}

// channelled is a run that opened a pull request, with a way to record what happened to its messages.
type channelled struct {
	*reeltest.Env
	r    nodes.Run
	at   string
	seq  int64
	team *team
}

func newChannelled(t *testing.T) *channelled {
	c := &channelled{Env: reeltest.New(t), team: &team{}}
	d := c.Deps()
	d.Team = c.team
	c.Serve(d)
	c.CookiesFit()
	c.r = c.Start("a")
	c.at = "/projects/" + c.Project.ID + "/runs/" + c.r.ID
	c.event(nodes.PullOpened, "https://example.invalid/pull/1")
	return c
}

func (c *channelled) event(kind, reason string) {
	c.Helper()
	c.Must(c.Store.Write(c.Ctx, func(tx nodes.Tx) error {
		now := c.Engine.Now()
		return tx.AppendEvent(journal.Event{Scope: journal.Scope{Project: c.r.Project, Task: c.r.Task, Run: c.r.ID}, Type: kind,
			Actor: journal.Reel, Reason: reason, Version: "reel-test", OccurredAt: now, RecordedAt: now})
	}))
}

// say records an event of the message that was asked about last.
func (c *channelled) say(kind string, record external.MessageRecord) {
	c.Helper()
	record.Pull, record.Asks = "https://example.invalid/pull/1", c.seq
	if record.Name == "" {
		record.Name = "backend"
	}
	reason, err := record.Reason()
	c.Must(err)
	c.event(kind, reason)
	if kind == external.MessageAsks {
		c.Must(c.Store.Read(c.Ctx, func(tx nodes.Tx) (err error) { c.seq, err = tx.LastEvent(); return err }))
	}
}

func (c *channelled) asks(text string) {
	c.Helper()
	c.say(external.MessageAsks, external.MessageRecord{Moment: external.MomentOpened, Text: text, Place: &external.ChannelPlace{
		ChannelPerson: external.ChannelPerson{Workspace: "T1", Team: "Acme", Person: "U1", As: "Olena"},
		Channel:       "C1", Name: "backend", Link: "https://acme.slack.com/archives/C1", Shared: true}})
}

type shownMessage struct {
	Seq                                                              int64
	Moment, State, Text, Channel, Team, As, Place, Link, Why, Thread string
	Private, Shared, Looked                                          bool
}

type shownChannel struct {
	Over      bool `json:"over"`
	Ask       *shownMessage
	Sent      []shownMessage
	Replies   int
	LastReply *time.Time
	Reactions []struct {
		Name  string
		Count int
	}
	Unread   string
	UnreadAt *time.Time
}

func (c *channelled) shown() *shownChannel {
	c.Helper()
	var out struct{ Channel *shownChannel }
	c.Get(c.at).Prop(c, "run", &out)
	return out.Channel
}

func (c *channelled) press(what, text string) string {
	c.Helper()
	body, err := json.Marshal(map[string]any{"ask": c.seq, "do": what, "text": text})
	c.Must(err)
	return refusal(c.Env, c.Post(c.at, c.at+"/message", string(body)), "action")
}

// AC-02: what stood in the field is what goes out, and the page shows where to before that.
func TestTheTextOfTheFieldIsWhatIsSent(t *testing.T) {
	t.Parallel()
	c := newChannelled(t)
	if c.shown() != nil {
		t.Fatal("a channel before anything was asked")
	}
	c.asks("Look: a")
	got := c.shown()
	if got == nil || got.Ask == nil || got.Ask.Seq != c.seq || got.Ask.State != "asks" || got.Ask.Text != "Look: a" || got.Ask.Channel != "backend" ||
		got.Ask.Team != "Acme" || got.Ask.As != "Olena" || !got.Ask.Shared || got.Ask.Private || got.Ask.Place == "" || len(got.Sent) != 0 {
		t.Fatalf("asked: %+v", got)
	}
	const text = "<!channel> *Look* & see\n\n    indented 🙏\t@olena <https://example.invalid|here>"
	if why := c.press("send", strings.ReplaceAll(text, "\n", "\r\n")); why != "" {
		t.Fatal(why)
	}
	if want := []string{fmt.Sprintf("%s %d %s", c.r.ID, c.seq, text)}; !slices.Equal(c.team.sent, want) {
		t.Errorf("sent %q, not %q", c.team.sent, want)
	}
	// A refusal reaches the page however long the text is: a cookie carries it.
	c.team.err = fmt.Errorf("%w: you are not in this channel", nodes.ErrRefused)
	if why := c.press("send", strings.Repeat("Ї", 3000)); !strings.Contains(why, "are not in this channel") {
		t.Errorf("refused: %q", why)
	}
	body := fmt.Sprintf(`{"ask":%d,"do":"send","text":"x"}`, c.seq)
	if status := c.Post(c.at, "/projects/other/runs/"+c.r.ID+"/message", body).Status; status != 404 || len(c.team.sent) != 2 {
		t.Errorf("through another project: %d, %q", status, c.team.sent)
	}
	if why := c.press("other", ""); why == "" || c.shown().Ask == nil {
		t.Error("a word the page does not have was taken")
	}
}

func TestThePageShowsWhatBecameOfAMessage(t *testing.T) {
	t.Parallel()
	c := newChannelled(t)
	c.asks("Look: a")
	c.say(external.MessageSending, external.MessageRecord{Moment: external.MomentOpened, Text: "mine"})
	if got := c.shown().Ask; got.State != "sending" || got.Text != "mine" {
		t.Errorf("on its way: %+v", got)
	}
	c.say(external.MessageUnknown, external.MessageRecord{Moment: external.MomentOpened, Why: "Slack did not answer", Looked: true})
	if got := c.shown().Ask; got.State != "unknown" || !got.Looked || got.Text != "mine" {
		t.Errorf("not known: %+v", got)
	}
	if why := c.press("skip", ""); why != "" {
		t.Fatal(why)
	}
	if got := c.shown(); got != nil {
		t.Errorf("skipped, with nothing left to say: %+v", got)
	}
	if c.press("skip", "") == "" {
		t.Error("a second press answered")
	}

	c.asks("Look again")
	c.say(external.MessageSending, external.MessageRecord{Moment: external.MomentOpened, Text: "mine"})
	c.say(external.MessageUnknown, external.MessageRecord{Moment: external.MomentOpened, Why: "Slack did not answer"})
	if why := c.press("lost", ""); why != "" {
		t.Fatal(why)
	}
	if got := c.shown().Ask; got == nil || got.State != "failed" || got.Why == "" {
		t.Errorf("not arrived: %+v", got)
	}
	c.say(external.MessageSending, external.MessageRecord{Moment: external.MomentOpened, Text: "mine"})
	c.say(external.MessageSent, external.MessageRecord{Moment: external.MomentOpened, ID: "1.000001", Link: "https://acme.slack.com/archives/C1/p1000001"})
	c.say(external.ChannelHeard, external.MessageRecord{Heard: &external.Heard{Reactions: []external.Reaction{{Name: "eyes", Count: 2}}, Replies: 3, Last: time.Now()}})
	got := c.shown()
	if got.Ask != nil || len(got.Sent) != 1 || got.Sent[0].Link == "" || got.Replies != 3 || got.LastReply == nil || len(got.Reactions) != 1 || got.Reactions[0].Count != 2 {
		t.Errorf("sent: %+v", got)
	}
	c.say(external.ChannelHeard, external.MessageRecord{Heard: &external.Heard{Replies: 199, More: true, Last: time.Now()}})
	if got := c.shown(); got.Replies != 199 || got.LastReply != nil {
		t.Errorf("a long thread: %+v", got)
	}
	c.say(external.ChannelUnread, external.MessageRecord{Why: "you are not in this channel"})
	if got := c.shown(); got.Unread == "" || got.UnreadAt == nil || got.Over {
		t.Errorf("not read: %+v", got)
	}
	c.event(nodes.PullUnwatched, "closed")
	if got := c.shown(); !got.Over {
		t.Errorf("closed: %+v", got)
	}
}

// An answer takes the lock of every action of a page. The sending takes none: Slack may take its time.
func TestOnlyTheSendingTakesNoLock(t *testing.T) {
	t.Parallel()
	c := newChannelled(t)
	d := c.Deps()
	d.Team, d.Acts = c.team, acts.New(c.Engine, nil, "")
	c.Serve(d)
	c.asks("Look: a")
	unlock := d.Acts.Acting()
	if why := c.press("send", "mine"); why != "" || len(c.team.sent) != 1 {
		t.Errorf("%q, %q", why, c.team.sent)
	}
	skipped := make(chan string, 1)
	go func() { skipped <- c.press("skip", "") }()
	select {
	case why := <-skipped:
		t.Errorf("skipped beside another action: %q", why)
		skipped <- why
	case <-time.After(300 * time.Millisecond):
	}
	unlock()
	if why := <-skipped; why != "" || c.shown() != nil {
		t.Errorf("%q, %+v", why, c.shown())
	}
}

// What the person said arrived is sent, and a Reel that sends nothing says so.
func TestAPersonsWordOnAMessage(t *testing.T) {
	t.Parallel()
	c := newChannelled(t)
	c.asks("Look: a")
	c.say(external.MessageSending, external.MessageRecord{Moment: external.MomentOpened, Text: "mine"})
	c.say(external.MessageUnknown, external.MessageRecord{Moment: external.MomentOpened, Why: "Slack did not answer"})
	if why := c.press("arrived", ""); why != "" {
		t.Fatal(why)
	}
	if got := c.shown(); got.Ask != nil || len(got.Sent) != 1 || got.Sent[0].Link != "" {
		t.Errorf("%+v", got)
	}
	c.Serve(c.Deps())
	c.asks("Look: a")
	if why := c.press("send", "mine"); !strings.Contains(why, "sends no messages") {
		t.Errorf("%q", why)
	}
}
