package lead_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/notices"
	"github.com/fapost-reel/reel/domain/secrets"
)

// bot is a made up token, put together so that no scanner takes this file for holding one.
func bot(id string) string { return id + ":" + strings.Repeat("aB3_-", 7) }

// phone stands for Telegram, the desktop and what holds the token.
type phone struct {
	mu    sync.Mutex
	sent  []string
	shown []notices.Alert
	// silent makes every send wait until it is given up; end is what a send answers, sent by default.
	silent bool
	end    notices.Ended
	token  []byte
	// locked is what the Keychain answers in place of the token.
	locked, kept error
}

func (p *phone) Send(ctx context.Context, token []byte, chat, text string) notices.Ended {
	p.mu.Lock()
	p.sent = append(p.sent, chat+"|"+text)
	silent, end := p.silent, p.end
	p.mu.Unlock()
	if silent {
		<-ctx.Done()
		return notices.Ended{Outcome: notices.Unknown, Why: "the connection broke"}
	}
	if end.Outcome == "" {
		end.Outcome = notices.Sent
	}
	return end
}

func (p *phone) Chats(context.Context, []byte) ([]notices.Chat, error) {
	return []notices.Chat{{ID: "7", Name: "Ada"}}, nil
}

func (p *phone) Show(_ context.Context, a notices.Alert) notices.Ended {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.shown = append(p.shown, a)
	if p.end.Outcome != "" {
		return p.end
	}
	return notices.Ended{Outcome: notices.Sent}
}

func (p *phone) Read(context.Context, secrets.Name) ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch {
	case p.locked != nil:
		return nil, p.locked
	case p.token == nil:
		return nil, secrets.ErrMissing
	}
	return slices.Clone(p.token), nil
}

func (p *phone) SavedAt(context.Context, secrets.Name) (time.Time, error) { return time.Time{}, nil }

func (p *phone) Save(_ context.Context, _ secrets.Name, value []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.kept == nil {
		p.token = slices.Clone(value)
	}
	return p.kept
}

func (p *phone) Remove(context.Context, secrets.Name) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.kept == nil {
		p.token = nil
	}
	return p.kept
}

func (p *phone) messages() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.sent)
}

// telling is a world with a chat chosen that tells of every run.
func telling(t *testing.T) (*world, *phone) {
	w, p := newWorld(t), &phone{token: []byte(bot("111111111"))}
	e := w.engine(w.store)
	w.must(e.SetChat(w.ctx, "42", "Ada"))
	w.must(e.SetNotify(w.ctx, nodes.NotifyManual, true))
	return w, p
}

func (w *world) teller(store nodes.Store, p *phone) *lead.Leader {
	l := w.leader(store)
	l.Telegram, l.Desktop, l.Keys, l.Keeper, l.Page = p, p, p, p, "http://reel.localhost:4000"
	return l
}

func (w *world) rows(channel nodes.Channel) (list []nodes.Notice) {
	w.t.Helper()
	w.read(func(tx nodes.Tx) (err error) {
		list, err = tx.Notices(nodes.NoticeFilter{Channel: channel})
		return err
	})
	return list
}

const waits = "42|⏸ app · a\nThe work waits for your yes to send it"

// Jig: autopilot 55, autopilot-run 40, hook-run 38, session 85: a run a person started waits, and each
// channel is told once from the records, with the address of the run.
func TestAWaitingRunIsToldOnceOnEachChannel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w, p := telling(t)
		r := w.manual("a")
		stop := run(w, w.teller(w.store, p))
		settle()
		stop()
		if got := p.messages(); !slices.Equal(got, []string{waits}) {
			t.Fatalf("%q", got)
		}
		want := notices.Alert{Title: "app · a", Body: "The work waits for your yes to send it", URL: "http://reel.localhost:4000/projects/" + w.project + "/runs/" + r.ID}
		if !slices.Equal(p.shown, []notices.Alert{want}) {
			t.Fatalf("%+v", p.shown)
		}
		for _, n := range append(w.rows(nodes.ChannelTelegram), w.rows(nodes.ChannelMac)...) {
			if n.State != nodes.NoticeSent {
				t.Errorf("%+v", n)
			}
		}
		// Restarted, it says nothing again.
		stop = run(w, w.teller(w.store, p))
		settle()
		stop()
		if len(p.messages()) != 1 || len(p.shown) != 1 {
			t.Errorf("said twice: %q, %+v", p.messages(), p.shown)
		}
	})
}

// Jig: autopilot-run 127: a Telegram that never answers holds no run, no other channel and no stop of the
// daemon, and what was under way is unknown and not sent again.
func TestASilentTelegramHoldsNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w, p := telling(t)
		p.silent = true
		first := w.manual("a")
		stop := run(w, w.teller(w.store, p))
		settle()
		second := w.manual("b")
		settle()
		for _, id := range []string{first.ID, second.ID} {
			if got := w.run(id); got.Status != nodes.RunWaiting || got.Need != nodes.NeedSend {
				t.Errorf("held: %s %s", got.Status, got.Need)
			}
		}
		if len(p.shown) != 2 || len(p.messages()) != 1 {
			t.Errorf("%d shown, %q", len(p.shown), p.messages())
		}
		start := time.Now()
		stop()
		if time.Since(start) > time.Second {
			t.Errorf("the stop took %v", time.Since(start))
		}
		rows := w.rows(nodes.ChannelTelegram)
		if len(rows) != 2 || rows[0].State != nodes.NoticeUnknown || rows[1].State != nodes.NoticeDue {
			t.Fatalf("%+v", rows)
		}
	})
}

// A row that was being sent when Reel was killed is unknown after the next start, and is not sent.
func TestWhatAnEarlierDaemonWasSendingIsNotSentAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w, p := telling(t)
		w.manual("a")
		stop := w.daemon(w.store)
		settle()
		stop()
		e := w.engine(w.store)
		_, _, err := e.SelectNotices(w.ctx)
		w.must(err)
		if _, _, ok, err := e.ClaimNotice(w.ctx, nodes.ChannelTelegram); !ok || err != nil {
			t.Fatal(ok, err)
		}
		stop = run(w, w.teller(w.store, p))
		settle()
		stop()
		if got := p.messages(); len(got) != 0 {
			t.Errorf("sent again: %q", got)
		}
		if rows := w.rows(nodes.ChannelTelegram); rows[0].State != nodes.NoticeUnknown || rows[0].Note == "" {
			t.Errorf("%+v", rows)
		}
	})
}

// What does not go out is kept with the reason, and the next one is still sent: no token, a token of a
// Keychain that does not open, a refusal.
func TestWhatDoesNotGoOutSaysWhy(t *testing.T) {
	for name, c := range map[string]struct {
		set   func(*phone)
		state nodes.NoticeState
		note  string
		sends int
	}{
		"no token":  {func(p *phone) { p.token = nil }, nodes.NoticeFailed, "the bot's token is not in the Keychain", 0},
		"locked":    {func(p *phone) { p.locked = errors.New("locked /Users/ada") }, nodes.NoticeFailed, "the Keychain did not give the bot's token", 0},
		"refused":   {func(p *phone) { p.end = notices.Ended{Outcome: notices.Failed, Why: "Telegram refused it: x"} }, nodes.NoticeFailed, "Telegram refused it: x", 2},
		"no answer": {func(p *phone) { p.end = notices.Ended{Outcome: notices.Unknown, Why: "no answer"} }, nodes.NoticeUnknown, "no answer", 2},
	} {
		synctest.Test(t, func(t *testing.T) {
			w, p := telling(t)
			c.set(p)
			w.manual("a")
			w.manual("b")
			stop := run(w, w.teller(w.store, p))
			settle()
			stop()
			rows := w.rows(nodes.ChannelTelegram)
			if len(rows) != 2 || len(p.messages()) != c.sends {
				t.Fatalf("%s: %+v, %d sends", name, rows, len(p.messages()))
			}
			for _, n := range rows {
				if n.State != c.state || n.Note != c.note {
					t.Errorf("%s: %+v", name, n)
				}
			}
		})
	}
}

// The end of a message that cannot be written is written when the store takes writes again, and the
// message is not sent twice meanwhile.
func TestAnEndThatCannotBeWrittenIsTriedAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w, p := telling(t)
		w.manual("a")
		store := &noEnd{Store: w.store, until: time.Now().Add(5 * time.Minute)}
		stop := run(w, w.teller(store, p))
		settle()
		stop()
		if rows := w.rows(nodes.ChannelTelegram); len(p.messages()) != 1 || rows[0].State != nodes.NoticeSent {
			t.Errorf("%q, %+v", p.messages(), rows)
		}
	})
}

// noEnd refuses the end of a message until a time.
type noEnd struct {
	nodes.Store
	until time.Time
}

func (s *noEnd) Write(ctx context.Context, fn func(nodes.Tx) error) error {
	return s.Store.Write(ctx, func(tx nodes.Tx) error { return fn(noEndTx{tx, s.until}) })
}

type noEndTx struct {
	nodes.Tx
	until time.Time
}

func (tx noEndTx) UpdateNotice(n nodes.Notice) error {
	if n.State == nodes.NoticeSent && time.Now().Before(tx.until) {
		return errors.New("the disk is full")
	}
	return tx.Tx.UpdateNotice(n)
}

// What the page does: the token is kept only if it has the form, another bot starts with no chat, and
// after a removal nothing is sent.
func TestTheTokenAndTheChat(t *testing.T) {
	w, p := telling(t)
	l := w.teller(w.store, p)
	chat := func() string {
		var m nodes.Machine
		w.read(func(tx nodes.Tx) (err error) { m, err = tx.Machine(); return err })
		return m.Chat
	}
	ctx := w.ctx
	if err := l.TestTelegram(ctx); err != nil || !slices.Equal(p.messages(), []string{"42|🔔 Reel · notifications work"}) || len(w.rows("")) != 0 {
		t.Errorf("the test: %v, %q", err, p.messages())
	}
	if err := l.TestDesktop(ctx); err != nil || len(p.shown) != 1 || p.shown[0].URL != l.Page {
		t.Errorf("the desktop: %v, %+v", err, p.shown)
	}
	if got, err := l.FindChats(ctx); err != nil || len(got) != 1 {
		t.Errorf("chats: %+v, %v", got, err)
	}
	if err := l.SaveToken(ctx, []byte("nonsense")); !errors.Is(err, nodes.ErrRefused) || strings.Contains(err.Error(), "nonsense") {
		t.Errorf("no token: %v", err)
	}
	// The same bot with a new token keeps the chat, another one does not.
	w.must(l.SaveToken(ctx, []byte("111111111:"+strings.Repeat("Zy9-_", 7))))
	if chat() != "42" {
		t.Error("the same bot lost its chat")
	}
	w.must(l.SaveToken(ctx, []byte(bot("222222222"))))
	if chat() != "" || string(p.token) != bot("222222222") {
		t.Errorf("another bot kept the chat %q", chat())
	}
	if err := l.TestTelegram(ctx); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("with no chat: %v", err)
	}
	w.must(w.engine(w.store).SetChat(ctx, "42", "Ada"))
	p.kept = errors.New("locked")
	if err := l.RemoveToken(ctx); err == nil || chat() != "" || !strings.Contains(err.Error(), "still in the Keychain") {
		t.Errorf("a removal that failed: %v, chat %q", err, chat())
	}
	if err := l.SaveToken(ctx, []byte(bot("333333333"))); err == nil || strings.Contains(err.Error(), "333333333") {
		t.Errorf("a save that failed: %v", err)
	}
	p.kept = nil
	w.must(l.RemoveToken(ctx))
	if p.token != nil {
		t.Error("still there")
	}
}
