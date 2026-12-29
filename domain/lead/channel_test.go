package lead_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/secrets"
)

var (
	olena = external.ChannelPerson{Workspace: "T1", Team: "Acme", Person: "U1", As: "Olena"}
	taras = external.ChannelPerson{Workspace: "T1", Team: "Acme", Person: "U2", As: "Taras"}
	// tokens are those Slack knows.
	tokens = map[string]external.ChannelPerson{"xoxp-olena-00000": olena, "xoxp-taras-00000": taras}
	// Slack tells what lasts from what passes, as the adapter does.
	notInChannel = external.ChannelFault{Why: "you are not in this channel", Lasts: true}
	slackDown    = external.ChannelFault{Why: "Slack could not be reached"}
)

// room stands for a channel of Slack. Like the adapter it gives an emoji back by its name, the text of nobody but the
// owner of the token, and in a thread its first message too, whatever the times asked for.
type room struct {
	mu     sync.Mutex
	place  external.ChannelPlace
	skew   time.Duration
	said   []said
	number int
	// sent is what was sent, by whom, and calls counts what was asked beside.
	sent  []string
	calls int
	// reads are the channels and threads that were read.
	reads []string
	err   error
	// closed is why nothing can be written to the channel, which is still read.
	closed error
	// answer is what Send says once the text has arrived, or has not; nil when Slack confirms it.
	answer func() (arrives bool, end external.MessageEnd)
	// placing is what happens once the channel was looked at.
	placing func()
}

type said struct {
	external.ChannelMessage
	thread string
	// names is whom a message names, whose addresses its Asks are.
	names string
}

func (c *room) set(change func(*room)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	change(c)
}

// land puts a message into the channel. The caller holds the lock.
func (c *room) land(who, thread, text string) string {
	c.number++
	at := time.Now().Add(c.skew).UTC()
	id := fmt.Sprintf("%d.%06d", at.Unix(), c.number)
	c.said = append(c.said, said{ChannelMessage: external.ChannelMessage{ID: id, Person: who, Text: strings.ReplaceAll(text, "🙏", ":pray:"), Link: "https://acme.slack.com/" + id, At: at}, thread: thread})
	return id
}

func (c *room) Who(_ context.Context, token []byte) (external.ChannelPerson, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
	who, known := tokens[string(token)]
	if !known && c.err == nil {
		return who, external.ChannelFault{Why: "Slack does not know this token", Lasts: true}
	}
	return who, c.err
}

func (c *room) Place(ctx context.Context, token []byte, channel string) (external.ChannelPlace, time.Time, error) {
	who, err := c.Who(ctx, token)
	c.mu.Lock()
	placing, p := c.placing, c.place
	if err == nil {
		err = c.closed
	}
	c.mu.Unlock()
	if err != nil {
		return external.ChannelPlace{}, time.Time{}, err
	}
	if channel != p.Channel {
		p.Channel, p.Name, p.Link = channel, "other", "https://acme.slack.com/archives/"+channel
	}
	if placing != nil {
		placing()
	}
	p.ChannelPerson = who
	return p, time.Now().Add(c.skew).Truncate(time.Second), nil
}

func (c *room) Send(_ context.Context, token []byte, to external.ChannelPlace, thread, text string) external.MessageEnd {
	c.mu.Lock()
	defer c.mu.Unlock()
	who := tokens[string(token)]
	// A thread is only in the channel of its first message.
	if thread != "" && (to.Channel != c.place.Channel || !slices.ContainsFunc(c.said, func(m said) bool { return m.ID == thread })) {
		return external.MessageEnd{State: external.MessageFailed, Why: "Slack refused: thread_not_found"}
	}
	c.sent = append(c.sent, strings.TrimSpace(who.As+" "+thread)+": "+text)
	if c.answer != nil {
		arrives, end := c.answer()
		if arrives {
			c.land(who.Person, thread, text)
		}
		return end
	}
	id := c.land(who.Person, thread, text)
	return external.MessageEnd{State: external.MessageSent, ID: id, Link: "https://acme.slack.com/" + id}
}

func (c *room) Read(_ context.Context, token []byte, from external.ChannelPlace, thread string, after, before time.Time) (out []external.ChannelMessage, more bool, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
	c.reads = append(c.reads, from.Channel+thread)
	for _, m := range c.said {
		first := thread != "" && m.ID == thread
		if !first && (m.thread != thread || !after.IsZero() && m.At.Before(after) || !before.IsZero() && m.At.After(before)) {
			continue
		}
		one := m.ChannelMessage
		if one.Person != tokens[string(token)].Person {
			one.Text = ""
			if thread != "" || m.names != tokens[string(token)].Person {
				one.Link, one.Asks = "", nil
			}
		}
		out = append(out, one)
	}
	// Of a channel it gives the newest that fit a page, of a thread the first.
	if more = len(out) > 200; more && thread == "" {
		out = out[len(out)-200:]
	} else if more {
		out = out[:200]
	}
	return out, more, c.err
}

// chain is a Keychain with the token of Slack or none.
type chain struct {
	mu    sync.Mutex
	token string
}

func (k *chain) put(token string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.token = token
}

func (k *chain) Read(_ context.Context, name secrets.Name) ([]byte, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if name != secrets.Slack || k.token == "" {
		return nil, secrets.ErrMissing
	}
	return []byte(k.token), nil
}

func (k *chain) SavedAt(ctx context.Context, name secrets.Name) (time.Time, error) {
	_, err := k.Read(ctx, name)
	return time.Now(), err
}

func (k *chain) Save(_ context.Context, name secrets.Name, value []byte) error {
	if name != secrets.Slack {
		return errors.New("another secret is written")
	}
	k.put(string(value))
	return nil
}

func (k *chain) Remove(context.Context, secrets.Name) error { k.put(""); return nil }

// told is a world whose team has a channel, and whose person saved a token.
type told struct {
	*world
	room  *room
	keys  *chain
	bases *bases
	// section is what the commit base says of the channel.
	section *external.DeclaredChannel
	*lead.Leader
}

// Channel is what the default branch says of the channel.
func (d told) Channel(_ context.Context, _, commit string) (external.DeclaredChannel, bool, error) {
	if commit != base {
		return external.DeclaredChannel{}, false, nil
	}
	if d.section.ID == "broken" {
		return external.DeclaredChannel{}, false, fmt.Errorf("%w: write a text", external.ErrChannel)
	}
	return *d.section, d.section.ID != "", nil
}

func newTold(t *testing.T) told {
	d := told{world: newWorld(t), keys: &chain{token: "xoxp-olena-00000"}, bases: &bases{commit: base},
		section: &external.DeclaredChannel{ID: "C1", Opened: "Look: {title} {url}", Fixed: "Again: {url}"},
		room:    &room{place: external.ChannelPlace{Channel: "C1", Name: "backend", Link: "https://acme.slack.com/archives/C1"}}}
	d.Leader = d.world.leader(d.store)
	d.Leader.Channel, d.ChannelSource, d.Keys, d.Keeper, d.Bases = d.room, d, d.keys, d.keys, d.bases
	return d
}

// open is the message that waits, the zero value for none.
func (d told) open(r nodes.Run) (m external.Message) {
	d.t.Helper()
	if at := d.talk(r).Open(); at != nil {
		m = *at
	}
	return m
}

func (d told) talk(r nodes.Run) (t nodes.PullTalk) {
	d.t.Helper()
	d.read(func(tx nodes.Tx) (err error) { t, _, err = nodes.TalkOfRun(tx, r); return err })
	return t
}

// asked is a run whose person is asked about its request, and the daemon that asked, until stop.
func (d told) asked() (r nodes.Run, stop func()) {
	d.t.Helper()
	r = d.opened("a")
	stop = run(d.world, d.Leader)
	settle()
	if m := d.open(r); m.State != external.MessageAsks || !strings.HasPrefix(m.Text, "Look: a ") || !strings.HasSuffix(m.Text, "/pull/1") || m.Place.As != "Olena" {
		d.t.Fatalf("asked: %+v %q", m, d.talk(r).Unread)
	}
	return r, stop
}

func (d told) outbound() []string {
	d.room.mu.Lock()
	defer d.room.mu.Unlock()
	return slices.Clone(d.room.sent)
}

func (d told) sentIs(want ...string) {
	d.t.Helper()
	if got := d.outbound(); !slices.Equal(got, want) {
		d.t.Errorf("sent %q, not %q", got, want)
	}
}

func (d told) refuses(what string, err error) {
	d.t.Helper()
	if !errors.Is(err, nodes.ErrRefused) {
		d.t.Errorf("%s: %v", what, err)
	}
}

func TestAMessageGoesOutOnceOnAPersonsPress(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := newTold(t)
		r, stop := d.asked()
		defer stop()
		m, calls := d.open(r), d.room.calls
		d.refuses("an agent", d.SendMessage(nodes.As(d.ctx, journal.Who{Actor: journal.Agent, Client: "claude-code"}), r.ID, m.Seq, m.Text))
		if d.room.calls != calls {
			t.Error("Slack was asked for an agent")
		}
		d.sentIs()
		d.must(d.SendMessage(d.ctx, r.ID, m.Seq, "My own words"))
		d.refuses("a second press", d.SendMessage(d.ctx, r.ID, m.Seq, "My own words"))
		time.Sleep(72 * time.Hour)
		synctest.Wait()
		d.sentIs("Olena: My own words")
		if got := d.talk(r); len(got.All) != 1 || got.All[0].State != external.MessageSent || got.All[0].Text != "My own words" || got.Unread != "" {
			t.Errorf("%+v", got)
		}
	})
}

// A message nobody confirmed is looked for by Slack's clock among the person's own, and is not sent again.
func TestAMessageThatWasCutOffIsLookedForAndNotSentAgain(t *testing.T) {
	const text = "Гляньте, будь ласка 🙏 https://example.invalid/pull/1 & <дякую>"
	lost := external.MessageEnd{State: external.MessageUnknown, Why: "Slack did not answer in time"}
	for name, c := range map[string]struct {
		skew                 time.Duration
		arrives, stopped, on bool
	}{
		"the answer was lost":             {arrives: true},
		"Slack's clock is ahead":          {arrives: true, skew: 3 * time.Hour},
		"Slack's clock is behind":         {arrives: true, skew: -3 * time.Hour},
		"Reel was stopped after it":       {arrives: true, stopped: true},
		"it did not arrive":               {},
		"Reel was stopped, no message":    {stopped: true},
		"it did not arrive, says so once": {on: true},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d := newTold(t)
				d.room.skew = c.skew
				d.room.set(func(c *room) { c.land("U1", "", text) })
				r, stop := d.asked()
				d.room.set(func(room *room) {
					room.land("U2", "", text)
					room.answer = func() (bool, external.MessageEnd) { return c.arrives, lost }
				})
				if c.stopped {
					stop()
					m, err := d.Engine.BeginMessage(d.ctx, r.ID, d.open(r).Seq, text, time.Now().Add(c.skew).Truncate(time.Second))
					d.must(err)
					d.room.Send(d.ctx, []byte("xoxp-olena-00000"), m.Place, "", text)
					stop = run(d.world, d.Leader)
				} else {
					d.must(d.SendMessage(d.ctx, r.ID, d.open(r).Seq, text))
				}
				defer stop()
				time.Sleep(time.Hour)
				synctest.Wait()
				got := d.talk(r).All[0]
				if last := d.room.said[len(d.room.said)-1]; c.arrives && (got.State != external.MessageSent || got.ID != last.ID || got.Link == "") {
					t.Fatalf("not found: %+v", got)
				}
				d.sentIs("Olena: " + text)
				if c.arrives {
					return
				}
				if got.State != external.MessageUnknown || !got.Looked {
					t.Fatalf("%+v", got)
				}
				d.refuses("a press while nobody knows", d.SendMessage(d.ctx, r.ID, got.Seq, text))
				d.must(d.Engine.AnswerMessage(d.ctx, r.ID, got.Seq, c.on))
				settle()
				d.sentIs("Olena: " + text)
				if c.on {
					return
				}
				d.room.set(func(c *room) { c.answer = nil })
				d.must(d.SendMessage(d.ctx, r.ID, got.Seq, "again"))
				d.sentIs("Olena: "+text, "Olena: again")
			})
		})
	}
}

// What the person saw is what they say yes to: another channel, other readers or another name are asked about anew.
func TestTheChannelIsLookedAtAgainAtThePress(t *testing.T) {
	for name, change := range map[string]func(told){
		"people of another company read it": func(d told) { d.room.set(func(c *room) { c.place.Shared = true }) },
		"the token is another person's":     func(d told) { d.keys.put("xoxp-taras-00000") },
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d := newTold(t)
				r, stop := d.asked()
				defer stop()
				old := d.open(r)
				change(d)
				d.refuses("a press on what was shown before", d.SendMessage(d.ctx, r.ID, old.Seq, "mine"))
				d.sentIs()
				again := d.open(r)
				if again.Seq == old.Seq || again.Place == old.Place || again.Text != "mine" {
					t.Fatalf("asked anew: %+v", again)
				}
				d.must(d.SendMessage(d.ctx, r.ID, again.Seq, "mine"))
				d.sentIs(again.Place.As + ": mine")
			})
		})
	}
	t.Run("the token changes between the check and the message", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			d := newTold(t)
			r, stop := d.asked()
			defer stop()
			d.room.set(func(c *room) { c.placing = func() { d.keys.put("xoxp-taras-00000") } })
			d.must(d.SendMessage(d.ctx, r.ID, d.open(r).Seq, "mine"))
			d.sentIs("Olena: mine")
		})
	})
	for _, why := range []external.ChannelFault{notInChannel, slackDown} {
		t.Run("it cannot be written to: "+why.Why, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d := newTold(t)
				r, stop := d.asked()
				defer stop()
				seq := d.open(r).Seq
				d.room.set(func(c *room) { c.err = why })
				d.must(d.SendMessage(d.ctx, r.ID, seq, "mine"))
				if m := d.open(r); m.Seq != seq || m.State != external.MessageFailed || m.Why != why.Why || m.Text != "mine" {
					t.Errorf("what is kept of the refusal: %+v", m)
				}
				d.sentIs()
				d.room.set(func(c *room) { c.err = nil })
				d.must(d.SendMessage(d.ctx, r.ID, seq, "mine"))
				d.sentIs("Olena: mine")
			})
		})
	}
}

// numbered gives the pull requests sent from now on this number.
func (d told) numbered(number int) {
	d.agent.do = func(req executors.Request) (t turn) {
		if req.Output == artifacts.PullRequest {
			pull, err := artifacts.EncodePullRequest(artifacts.PullRequestContent{URL: fmt.Sprintf("https://example.invalid/pull/%d", number), Number: number,
				Branch: "b", Commit: strings.Repeat("0", 40), Version: artifacts.VersionChange{Known: true}})
			d.must(err)
			t.result = &executors.Result{Status: executors.Completed, Kind: req.Output, Artifact: pull, Usage: usage}
		}
		return t
	}
}

// Two messages of the same words are told apart by what they point at and by what is known of each, or not at all.
func TestALostMessageIsNotTakenForAnothers(t *testing.T) {
	const alike = "Please review "
	for name, c := range map[string]struct {
		first, second string
		// both are not confirmed, and only the second arrives.
		both bool
	}{
		"they point at two pull requests": {alike + "https://example.invalid/pull/1", alike + "https://example.invalid/pull/2", false},
		"nothing in them differs":         {alike, alike, false},
		"nobody knows of either":          {alike, alike, true},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d := newTold(t)
				a, stop := d.asked()
				stop()
				d.numbered(2)
				b := d.opened("b")
				stop = run(d.world, d.Leader)
				defer stop()
				settle()
				arrives, lost := false, external.MessageEnd{State: external.MessageUnknown, Why: "Slack did not answer in time"}
				d.room.set(func(c *room) { c.answer = func() (bool, external.MessageEnd) { return arrives, lost } })
				d.must(d.SendMessage(d.ctx, a.ID, d.open(a).Seq, c.first))
				time.Sleep(20 * time.Second)
				d.room.set(func(room *room) {
					if arrives = true; !c.both {
						room.answer = nil
					}
				})
				d.must(d.SendMessage(d.ctx, b.ID, d.open(b).Seq, c.second))
				time.Sleep(time.Hour)
				synctest.Wait()
				if got := d.talk(a).All[0]; got.State != external.MessageUnknown || !got.Looked || got.ID != "" {
					t.Errorf("the lost one: %+v", got)
				}
				if got := d.talk(b).All[0]; (got.State == external.MessageSent) == c.both {
					t.Errorf("the other: %+v", got)
				}
			})
		})
	}
}

// Two projects speak in one channel: the message of the one is not found for the other's of the same words.
func TestALostMessageIsNotTakenForThatOfAnotherProject(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const alike = "Please review"
		d := newTold(t)
		a := d.opened("a")
		other := d.second(nodes.Free)
		d.project = other.ID
		d.numbered(2)
		b := d.opened("b")
		if a.Project == b.Project {
			t.Fatal("one project")
		}
		defer run(d.world, d.Leader)()
		settle()
		d.room.set(func(c *room) {
			c.answer = func() (bool, external.MessageEnd) {
				return false, external.MessageEnd{State: external.MessageUnknown, Why: "Slack did not answer in time"}
			}
		})
		d.must(d.SendMessage(d.ctx, a.ID, d.open(a).Seq, alike))
		d.room.set(func(c *room) { c.answer = nil })
		d.must(d.SendMessage(d.ctx, b.ID, d.open(b).Seq, alike))
		d.waits(time.Hour)
		if got := d.talk(a).All[0]; got.State != external.MessageUnknown || !got.Looked || got.ID != "" {
			t.Errorf("the lost one: %+v", got)
		}
		if got := d.talk(b).All[0]; got.State != external.MessageSent {
			t.Errorf("the other: %+v", got)
		}
	})
}

// The word about the fixes answers the request where that stands, though the project names another channel by now.
func TestAnAnswerGoesWhereItsRequestStands(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := newTold(t)
		r, stop := d.asked()
		defer stop()
		d.must(d.SendMessage(d.ctx, r.ID, d.open(r).Seq, "mine"))
		id := d.talk(r).Request().ID
		d.section.ID = "C2"
		now := time.Now()
		d.outbox.set(func(o *outbox) {
			o.reviews = forge.Reviews{
				Reviews: []forge.Review{{Who: forge.Reviewer{Name: "ira", Kind: forge.ReviewerPerson}, Verdict: forge.VerdictChanges, At: now, Commit: "one"}},
				Pushes:  []forge.Push{{At: now.Add(time.Minute), Before: "one", After: "two"}},
			}
		})
		time.Sleep(3 * time.Hour)
		synctest.Wait()
		m := d.open(r)
		if m.Moment != external.MomentFixed || m.Place.Channel != "C1" {
			t.Fatalf("asked: %+v %q", m, d.talk(r).Unread)
		}
		d.must(d.SendMessage(d.ctx, r.ID, m.Seq, "again"))
		d.sentIs("Olena: mine", "Olena "+id+": again")
		if m = *d.talk(r).Last(external.MomentFixed); m.State != external.MessageSent {
			t.Errorf("%+v", m)
		}
		// What is told anew goes where the project says now.
		d.section.Merged = "Merged: {title}"
		d.outbox.set(byHand)
		time.Sleep(3 * time.Hour)
		synctest.Wait()
		if m := d.open(r); m.Moment != external.MomentMerged || m.Place.Channel != "C2" {
			t.Errorf("after the merge: %+v", m)
		}
	})
}

// A message on its way holds the project and the switch of builds back, and one that has not begun waits for the
// next build.
func TestAMessageOnItsWayIsWorkUnderWay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := newTold(t)
		r, stop := d.asked()
		defer stop()
		m := d.open(r)
		d.Engine.Drain(switching)
		if d.refuses("a press while Reel waits for a restart", d.SendMessage(d.ctx, r.ID, m.Seq, "mine")); d.open(r) != m {
			t.Errorf("the question moved: %+v", d.open(r))
		}
		d.Engine.Reopen()
		var gone error
		d.room.set(func(c *room) {
			c.answer = func() (bool, external.MessageEnd) {
				gone = d.Engine.DisconnectProject(d.ctx, d.project)
				return true, external.MessageEnd{State: external.MessageSent, ID: "1.1", Link: "https://acme.slack.com/1.1"}
			}
		})
		d.must(d.SendMessage(d.ctx, r.ID, m.Seq, "mine"))
		if d.refuses("the project is disconnected", gone); !strings.Contains(fmt.Sprint(gone), "message to its team") {
			t.Error(gone)
		}
		d.sentIs("Olena: mine")
	})
}

// Another person's token cannot tell whose a message is, so it looks for none.
func TestOnlyThePersonsOwnTokenLooksForTheirMessage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := newTold(t)
		r, stop := d.asked()
		defer stop()
		d.room.set(func(c *room) {
			c.answer = func() (bool, external.MessageEnd) {
				return true, external.MessageEnd{State: external.MessageUnknown, Why: "Slack did not answer in time"}
			}
		})
		d.must(d.SendMessage(d.ctx, r.ID, d.open(r).Seq, "mine"))
		d.keys.put("xoxp-taras-00000")
		settle()
		if got := d.talk(r); got.All[0].State != external.MessageUnknown || got.All[0].Looked || !strings.Contains(got.Unread, "Olena") {
			t.Fatalf("%+v", got)
		}
		d.must(d.SaveSlack(d.ctx, []byte("xoxp-olena-00000")))
		settle()
		if got := d.talk(r); got.All[0].State != external.MessageSent || got.Unread != "" {
			t.Errorf("%+v", got)
		}
		d.sentIs("Olena: mine")
	})
}

// What the team does under the request makes Reel read the reviews at once, and does nothing else. No word of a
// colleague is kept.
func TestTheTeamsAnswerOnlyHasTheReviewsRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := newTold(t)
		r, stop := d.asked()
		defer stop()
		// The reviews are read about every 20 minutes by now, and the thread of a new request every 5.
		time.Sleep(17 * time.Hour)
		d.must(d.SendMessage(d.ctx, r.ID, d.open(r).Seq, "mine"))
		before := d.reads()
		for d.reads() == before {
			time.Sleep(10 * time.Second)
			synctest.Wait()
		}
		before, run, moves := d.reads(), d.run(r.ID), len(d.events(r.ID, "node."))
		id := d.talk(r).Request().ID
		d.room.set(func(c *room) {
			c.land("U2", id, "words of a colleague")
			c.said[slices.IndexFunc(c.said, func(m said) bool { return m.ID == id })].Reactions = []external.Reaction{{Name: "eyes", Count: 2}}
		})
		time.Sleep(6 * time.Minute)
		synctest.Wait()
		if got := d.talk(r).Heard; got.Replies != 1 || len(got.Reactions) != 1 || got.Reactions[0].Count != 2 {
			t.Fatalf("heard: %+v", got)
		}
		if got := d.reads(); got != before+1 {
			t.Errorf("the reviews were read %d times more", got-before)
		}
		if now := d.run(r.ID); now.Status != run.Status || len(d.events(r.ID, "node.")) != moves || d.standing(r.ID).Over {
			t.Errorf("the run moved: %+v", now)
		}
		for _, e := range d.events(r.ID, external.ChannelEvents) {
			if strings.Contains(e.Reason, "colleague") {
				t.Errorf("a colleague's words are kept: %s", e.Reason)
			}
		}
		// Nothing is read of it once the pull request has ended.
		d.outbox.set(byHand)
		time.Sleep(time.Hour)
		synctest.Wait()
		// The channel itself is looked through for requests all the same.
		d.room.set(func(c *room) { c.reads = nil })
		time.Sleep(24 * time.Hour)
		synctest.Wait()
		if slices.ContainsFunc(d.room.reads, func(read string) bool { return strings.HasSuffix(read, id) }) {
			t.Error("the thread of an ended pull request is still read")
		}
	})
}

// tampered holds the project back until its person has looked at what a check changed.
func tampered(d told) {
	d.must(d.store.Write(d.ctx, func(tx nodes.Tx) error {
		p, err := tx.Project(d.project)
		p.Tampered = "a.go"
		return errors.Join(err, tx.UpdateProject(p))
	}))
}

func TestWhyNobodyIsAskedIsSaid(t *testing.T) {
	for name, c := range map[string]struct {
		change      func(told)
		after, says string
	}{
		"a reason that lasts, at once":           {func(d told) { d.room.err = notInChannel }, "10m", notInChannel.Why},
		"one that passes, not yet":               {func(d told) { d.room.err = slackDown }, "10h", ""},
		"one that passes, before it is too late": {func(d told) { d.room.err = slackDown }, "30h", slackDown.Why},
		"the forge does not answer, not yet":     {func(d told) { d.bases.err = noNetwork }, "10h", ""},
		"the forge does not answer for a day":    {func(d told) { d.bases.err = noNetwork }, "30h", noNetwork.Error()},
		"a project that has no channel":          {func(d told) { d.bases.commit = head }, "30h", ""},
		"nor is known to have one": {func(d told) {
			d.bases.err, d.Leader.Base = noNetwork, func(context.Context, string) (string, error) { return head, nil }
		}, "30h", ""},
		"the forge does not answer, and only Reel's copy names the channel": {func(d told) {
			d.bases.err, d.bases.fetched, d.Leader.Base = noNetwork, base, func(context.Context, string) (string, error) { return head, nil }
		}, "30h", noNetwork.Error()},
		"the forge does not answer, and only the person's clone names the channel": {func(d told) { d.bases.err, d.bases.fetched = noNetwork, head }, "30h", noNetwork.Error()},
		"nothing is said of this moment":                                           {func(d told) { d.bases.err, d.section.Opened = noNetwork, "" }, "30h", ""},
		"no token is no failure":                                                   {func(d told) { d.keys.put("") }, "30h", ""},
		"nothing of a project held back is asked":                                  {tampered, "30h", ""},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d := newTold(t)
				r := d.opened("a")
				c.change(d)
				stop := run(d.world, d.Leader)
				defer stop()
				wait, err := time.ParseDuration(c.after)
				d.must(err)
				time.Sleep(wait)
				synctest.Wait()
				if got := d.talk(r); got.Unread != c.says || len(got.All) != 0 {
					t.Errorf("says %q: %+v", got.Unread, got.All)
				}
				if n := len(d.events(r.ID, external.ChannelUnread)); c.says != "" && n != 1 {
					t.Errorf("said %d times", n)
				}
				// The channel is looked through for requests whatever is said there: it is placed and read each time.
				looks := 0
				if d.section.Opened == "" {
					looks = 2 * len(d.room.reads)
				}
				if c.says == "" && c.after == "30h" && d.room.calls != looks {
					t.Error("Slack was asked")
				}
				d.sentIs()
			})
		})
	}
}

// Failures of days before are not counted with those of another message.
func TestAFailureIsCountedForItsOwnMessage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := newTold(t)
		a := d.opened("a")
		d.room.err = slackDown
		stop := run(d.world, d.Leader)
		time.Sleep(72 * time.Hour)
		synctest.Wait()
		stop()
		d.numbered(2)
		b := d.opened("b")
		stop = run(d.world, d.Leader)
		defer stop()
		time.Sleep(6 * time.Hour)
		synctest.Wait()
		if was, now := d.talk(a).Unread, d.talk(b).Unread; was != slackDown.Why || now != "" {
			t.Errorf("of the first %q, of the second %q", was, now)
		}
	})
}

// A message that is sent again after it was lost has a count of its own, though it is the same question.
func TestAFailureIsCountedForEachSending(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := newTold(t)
		r, stop := d.asked()
		defer stop()
		d.room.set(func(c *room) {
			c.answer = func() (bool, external.MessageEnd) {
				return false, external.MessageEnd{State: external.MessageUnknown, Why: "Slack did not answer in time"}
			}
		})
		for i := range 2 {
			d.room.set(func(c *room) { c.err = nil })
			d.must(d.SendMessage(d.ctx, r.ID, d.open(r).Seq, "mine"))
			d.room.set(func(c *room) { c.err = slackDown })
			d.waits(20 * time.Hour)
			if m := d.open(r); m.State != external.MessageUnknown || m.Looked || d.talk(r).Unread != "" {
				t.Fatalf("%d: %q, %+v", i, d.talk(r).Unread, m)
			}
			d.must(d.Engine.AnswerMessage(d.ctx, r.ID, d.open(r).Seq, false))
		}
		d.sentIs("Olena: mine", "Olena: mine")
	})
}

// A time in which the person is not asked, since there is no token or no text, is no silence of the channel.
func TestATimeInWhichNobodyIsAskedIsNoSilence(t *testing.T) {
	for name, change := range map[string]struct{ leave, back func(told) }{
		"the person took the token away": {func(d told) { d.keys.put("") }, func(d told) { d.keys.put("xoxp-olena-00000") }},
		"the team took its text out":     {func(d told) { d.section.Fixed = "" }, func(d told) { d.section.Fixed = "Again: {url}" }},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d := newTold(t)
				r, stop := d.asked()
				defer stop()
				d.must(d.SendMessage(d.ctx, r.ID, d.open(r).Seq, "mine"))
				d.reviews(1)
				d.room.set(func(c *room) { c.err = slackDown })
				says := func(when, want string) {
					if got := d.talk(r).WhySilent(external.MessageRecord{Moment: external.MomentFixed}); got != want {
						t.Errorf("%s: %q, not %q", when, got, want)
					}
				}
				d.waits(4 * time.Hour)
				change.leave(d)
				d.waits(30 * time.Hour)
				change.back(d)
				d.waits(20 * time.Hour)
				says("less than a day after it", "")
				d.waits(10 * time.Hour)
				says("a day after it", slackDown.Why)
			})
		})
	}
}

// A token is kept only once Slack has said whose it is.
func TestATokenOfSlackIsCheckedBeforeItIsKept(t *testing.T) {
	d := newTold(t)
	d.keys.put("")
	for what, value := range map[string]string{"a bot's": "xoxb-0000000000", "one that runs out": "xoxe.xoxp-0000000000", "another thing": "secret", "one Slack does not know": "xoxp-nobody-00000"} {
		err := d.SaveSlack(d.ctx, []byte(value))
		if d.refuses(what, err); strings.Contains(fmt.Sprint(err), value) {
			t.Errorf("%s: the error quotes it", what)
		}
	}
	if d.keys.token != "" {
		t.Fatal("a refused token is kept")
	}
	if d.must(d.SaveSlack(d.ctx, []byte("xoxp-olena-00000"))); d.keys.token == "" {
		t.Error("the token is not kept")
	}
	d.must(d.RemoveSlack(d.ctx))
	if d.keys.token != "" {
		t.Error("the token stays")
	}
}

// reviews has somebody ask for changes in the pull request n times, each answered by a push a minute later.
func (d told) reviews(n int) {
	var out forge.Reviews
	for i := range n {
		at := time.Now().Add(time.Duration(i-n+1) * time.Hour)
		out.Reviews = append(out.Reviews, forge.Review{Who: forge.Reviewer{Name: "ira", Kind: forge.ReviewerPerson}, Verdict: forge.VerdictChanges, At: at, Commit: fmt.Sprint(i)})
		out.Pushes = append(out.Pushes, forge.Push{At: at.Add(time.Minute), Before: fmt.Sprint(i), After: fmt.Sprint(i + 1)})
	}
	d.outbox.set(func(o *outbox) { o.reviews = out })
}

func (d told) waits(long time.Duration) {
	time.Sleep(long)
	synctest.Wait()
}

// A channel that is read and cannot be written to is said once for the answer that is due: a reading of the thread
// takes that back no more than it says that the team answered.
func TestAReadingOfTheThreadTakesBackItsOwnReasonAlone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := newTold(t)
		r, stop := d.asked()
		defer stop()
		d.must(d.SendMessage(d.ctx, r.ID, d.open(r).Seq, "mine"))
		d.room.set(func(c *room) { c.closed = notInChannel })
		d.reviews(1)
		d.waits(25 * time.Hour)
		count := func(kind string) int { return len(d.events(r.ID, kind)) }
		if got := d.talk(r).Unread; got != notInChannel.Why || count(external.ChannelUnread) != 1 || count(external.ChannelHeard) != 1 {
			t.Errorf("%q, said %d times, heard %d times", got, count(external.ChannelUnread), count(external.ChannelHeard))
		}
		// The first reading is said once, with nothing new. The thread is silent too, and is read again: one word for each.
		d.room.set(func(c *room) { c.err = external.ChannelFault{Why: "it is archived", Lasts: true} })
		d.waits(5 * time.Hour)
		d.room.set(func(c *room) { c.err = nil })
		d.waits(5 * time.Hour)
		if got := d.talk(r).Unread; got != notInChannel.Why || count(external.ChannelHeard) != 2 {
			t.Errorf("%q, heard %d times", got, count(external.ChannelHeard))
		}
		d.room.set(func(c *room) { c.closed = nil })
		d.waits(5 * time.Hour)
		if m := d.open(r); m.Moment != external.MomentFixed || d.talk(r).Unread != "" {
			t.Errorf("asked: %+v, %q", m, d.talk(r).Unread)
		}
	})
}

// Why nobody was asked about an answer is over once there is no answer to give: another review came, or the team
// gives none in its channel any more.
func TestAReasonEndsOnceThereIsNothingToAskAbout(t *testing.T) {
	for name, over := range map[string]func(told){
		"the reviewer looked again": func(d told) {
			d.outbox.set(func(o *outbox) {
				o.reviews.Reviews = append(o.reviews.Reviews, forge.Review{Who: o.reviews.Reviews[0].Who, Verdict: forge.VerdictChanges, At: time.Now(), Commit: "1"})
			})
		},
		"the team took the text out":    func(d told) { d.section.Fixed = "" },
		"the team took the channel out": func(d told) { *d.section = external.DeclaredChannel{} },
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d := newTold(t)
				r, stop := d.asked()
				defer stop()
				d.must(d.SendMessage(d.ctx, r.ID, d.open(r).Seq, "mine"))
				d.room.set(func(c *room) { c.closed = notInChannel })
				d.reviews(1)
				d.waits(5 * time.Hour)
				if got := d.talk(r).Unread; got != notInChannel.Why {
					t.Fatalf("%q", got)
				}
				over(d)
				d.waits(25 * time.Hour)
				if got, n := d.talk(r).Unread, len(d.events(r.ID, external.ChannelUnread)); got != "" || n != 2 {
					t.Errorf("%q, said %d times", got, n)
				}
			})
		})
	}
}

func TestALongThreadIsNotCountedToItsEnd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := newTold(t)
		r, stop := d.asked()
		defer stop()
		d.must(d.SendMessage(d.ctx, r.ID, d.open(r).Seq, "mine"))
		id := d.talk(r).Request().ID
		d.room.set(func(c *room) {
			for range 300 {
				c.land("U2", id, "a word")
			}
		})
		d.waits(time.Hour)
		if got := d.talk(r).Heard; got.Replies != 199 || !got.More {
			t.Errorf("%+v", got)
		}
	})
}

// A message of the same words that nobody found long ago is not what is looked for now.
func TestALostMessageIsFoundThoughOneLikeItWasLostBefore(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := newTold(t)
		r, stop := d.asked()
		defer stop()
		d.must(d.SendMessage(d.ctx, r.ID, d.open(r).Seq, "mine"))
		arrives := false
		d.room.set(func(c *room) {
			c.answer = func() (bool, external.MessageEnd) {
				return arrives, external.MessageEnd{State: external.MessageUnknown, Why: "Slack did not answer in time"}
			}
		})
		lost := func(n int) external.Message {
			t.Helper()
			d.reviews(n)
			d.waits(3 * time.Hour)
			m := d.open(r)
			if m.Moment != external.MomentFixed {
				t.Fatalf("not asked: %+v", m)
			}
			d.must(d.SendMessage(d.ctx, r.ID, m.Seq, "Again"))
			d.waits(time.Hour)
			return *d.talk(r).Last(external.MomentFixed)
		}
		first := lost(1)
		if !first.Looked {
			t.Fatalf("%+v", first)
		}
		d.must(d.Engine.AnswerMessage(d.ctx, r.ID, first.Seq, true))
		d.room.set(func(*room) { arrives = true })
		if got := lost(2); got.State != external.MessageSent || got.ID == "" {
			t.Errorf("not found: %+v", got)
		}
	})
}

// One that arrived late, a minute before another of the same words was sent, is not taken for that.
func TestALateMessageIsNotTakenForTheNextOne(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const alike = "Please review "
		d := newTold(t)
		a, stop := d.asked()
		stop()
		d.numbered(2)
		b := d.opened("b")
		defer run(d.world, d.Leader)()
		settle()
		d.room.set(func(c *room) {
			c.answer = func() (bool, external.MessageEnd) {
				return false, external.MessageEnd{State: external.MessageUnknown, Why: "Slack did not answer in time"}
			}
		})
		d.must(d.SendMessage(d.ctx, a.ID, d.open(a).Seq, alike))
		d.waits(9 * time.Second)
		d.room.set(func(c *room) { c.land("U1", "", alike) })
		d.waits(56 * time.Second)
		d.must(d.SendMessage(d.ctx, b.ID, d.open(b).Seq, alike))
		d.waits(time.Hour)
		if got := d.talk(b).All[0]; got.State != external.MessageUnknown || !got.Looked {
			t.Errorf("found: %+v", got)
		}
	})
}
