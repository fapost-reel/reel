package lead

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/notices"
	"github.com/fapost-reel/reel/domain/secrets"
)

// The messages to the person have goroutines of their own, one that reads the journal and one per
// channel: a service that hangs holds no run, no merge and no other channel. A message is claimed in the
// store before it is sent, so no restart sends it twice.

// tells reports whether this leader sends messages at all.
func (l *Leader) tells() bool { return l.Telegram != nil || l.Desktop != nil }

// noticing selects what the journal asks to be said and sends it until ctx ends.
func (l *Leader) noticing(ctx context.Context) {
	// Before any send: what an earlier daemon was sending is unknown.
	for {
		err := l.Engine.SweepNotices(ctx)
		if err == nil {
			break
		}
		l.log().Error("the messages an earlier daemon was sending cannot be ended", "error", err)
		if !sleep(ctx, orElse(l.Pause, 30*time.Second)) {
			return
		}
	}
	if l.Telegram != nil {
		l.wg.Go(func() { l.sending(ctx, nodes.ChannelTelegram) })
	}
	if l.Desktop != nil {
		l.wg.Go(func() { l.sending(ctx, nodes.ChannelMac) })
	}
	for {
		more, skipped, err := l.Engine.SelectNotices(ctx)
		for _, e := range skipped {
			l.log().Warn("an event tells the person nothing", "error", e)
		}
		if err != nil && ctx.Err() == nil {
			l.log().Error("the messages cannot be selected", "error", err)
		}
		if (err != nil || !more) && !sleep(ctx, orElse(l.Poll, 250*time.Millisecond)) || ctx.Err() != nil {
			return
		}
	}
}

// sleep waits for d, false when ctx ended first.
func sleep(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// sending carries the messages of one channel, one at a time.
func (l *Leader) sending(ctx context.Context, channel nodes.Channel) {
	for {
		n, m, ok, err := l.Engine.ClaimNotice(ctx, channel)
		if err != nil && ctx.Err() == nil {
			l.log().Error("a message cannot be claimed", "channel", channel, "error", err)
		}
		if ok {
			l.endNotice(ctx, n, l.carry(ctx, n, m))
		}
		if !ok && !sleep(ctx, orElse(l.Poll, 250*time.Millisecond)) || ctx.Err() != nil {
			return
		}
	}
}

func failedNotice(why string) notices.Ended {
	return notices.Ended{Outcome: notices.Failed, Why: why}
}

// carry sends one claimed message.
func (l *Leader) carry(ctx context.Context, n nodes.Notice, m nodes.Machine) notices.Ended {
	message, err := l.Engine.NoticeMessage(ctx, n)
	if err != nil {
		l.log().Warn("a message cannot be put together", "event", n.Event, "error", err)
		return failedNotice("the message could not be put together")
	}
	if n.Channel == nodes.ChannelMac {
		return l.Desktop.Show(ctx, notices.Alert{Title: message.Head(), Body: message.Line(), URL: l.Page + n.Page()})
	}
	return l.telegram(ctx, m.Chat, message.Text())
}

// telegram reads the token right before the send and clears it after.
func (l *Leader) telegram(ctx context.Context, chat, text string) notices.Ended {
	token, err := l.Keys.Read(ctx, secrets.TelegramBot)
	defer clear(token)
	switch {
	case errors.Is(err, secrets.ErrMissing):
		return failedNotice("the bot's token is not in the Keychain")
	case err != nil:
		// What the store said is not passed on: no log may hold the token.
		l.log().Warn("the token of the Telegram bot cannot be read")
		return failedNotice("the Keychain did not give the bot's token")
	}
	return l.Telegram.Send(ctx, token, chat, text)
}

// endNotice writes how a message ended, and keeps trying while the daemon runs: a message left as
// being sent becomes unknown at the next start.
func (l *Leader) endNotice(ctx context.Context, n nodes.Notice, ended notices.Ended) {
	states := map[notices.Outcome]nodes.NoticeState{notices.Sent: nodes.NoticeSent, notices.Failed: nodes.NoticeFailed}
	state, ok := states[ended.Outcome]
	if !ok {
		state = nodes.NoticeUnknown
	}
	for {
		writing, done := context.WithTimeout(context.WithoutCancel(ctx), finishing)
		err := l.Engine.EndNotice(writing, n, state, ended.Why)
		done()
		if err == nil || errors.Is(err, nodes.ErrRefused) {
			return
		}
		l.log().Error("the end of a message cannot be written", "event", n.Event, "channel", n.Channel, "error", err)
		if !sleep(ctx, orElse(l.Pause, 30*time.Second)) {
			return
		}
	}
}

// What the page asks. Every error here is shown to the person and holds nothing they typed.

var errNoMessages = fmt.Errorf("%w: this daemon sends no messages", nodes.ErrRefused)

func (l *Leader) chat(ctx context.Context) (m nodes.Machine, err error) {
	err = l.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		m, err = tx.Machine()
		return err
	})
	return m, err
}

// SaveToken keeps the token of the person's bot. A chat chosen for another bot is cleared first, so that
// no message goes there from this one.
func (l *Leader) SaveToken(ctx context.Context, value []byte) error {
	if l.Keeper == nil {
		return errNoMessages
	}
	if !notices.TokenOK(value) {
		return fmt.Errorf("%w: this has not the form of a bot token, which is digits, a colon and letters", nodes.ErrRefused)
	}
	old, err := l.Keys.Read(ctx, secrets.TelegramBot)
	defer clear(old)
	if err != nil || notices.BotID(old) != notices.BotID(value) {
		if err := l.Engine.SetChat(ctx, "", ""); err != nil {
			return err
		}
	}
	return l.Keeper.Save(ctx, secrets.TelegramBot, value)
}

// RemoveToken stops the Telegram messages and takes the token out.
func (l *Leader) RemoveToken(ctx context.Context) error {
	if l.Keeper == nil {
		return errNoMessages
	}
	if err := l.Engine.SetChat(ctx, "", ""); err != nil {
		return err
	}
	if err := l.Keeper.Remove(ctx, secrets.TelegramBot); err != nil {
		return fmt.Errorf("nothing is sent any more, but the token is still in the Keychain: %w", err)
	}
	return nil
}

// withToken gives do the token.
func (l *Leader) withToken(ctx context.Context, do func(token []byte) error) error {
	if l.Telegram == nil {
		return errNoMessages
	}
	token, err := l.Keys.Read(ctx, secrets.TelegramBot)
	defer clear(token)
	switch {
	case errors.Is(err, secrets.ErrMissing):
		return fmt.Errorf("%w: save the token of the bot first", nodes.ErrRefused)
	case err != nil:
		return errors.New("the Keychain did not give the bot's token")
	}
	return do(token)
}

// FindChats lists who wrote to the bot.
func (l *Leader) FindChats(ctx context.Context) (chats []notices.Chat, err error) {
	err = l.withToken(ctx, func(token []byte) error {
		chats, err = l.Telegram.Chats(ctx, token)
		return err
	})
	return chats, err
}

// TestTelegram sends one message to the chosen chat. It is no message of the journal: nothing is kept of
// it and it takes no warning away.
func (l *Leader) TestTelegram(ctx context.Context) error {
	m, err := l.chat(ctx)
	if err != nil {
		return err
	}
	if m.Chat == "" {
		return fmt.Errorf("%w: choose a chat first", nodes.ErrRefused)
	}
	return l.withToken(ctx, func(token []byte) error {
		ended := l.Telegram.Send(ctx, token, m.Chat, "🔔 Reel · notifications work")
		if ended.Outcome != notices.Sent {
			return errors.New(ended.Why)
		}
		return nil
	})
}

// TestDesktop shows one notification. One that macOS took is noted, so that a refusal from before it is
// said no more.
func (l *Leader) TestDesktop(ctx context.Context) error {
	if l.Desktop == nil {
		return errNoMessages
	}
	ended := l.Desktop.Show(ctx, notices.Alert{Title: "Reel", Body: "Notifications work", URL: l.Page})
	if ended.Outcome != notices.Sent {
		return errors.New(ended.Why)
	}
	writing, done := context.WithTimeout(context.WithoutCancel(ctx), finishing)
	defer done()
	// macOS showed the test all the same, so it did not fail.
	if err := l.Engine.SawDesktop(writing); err != nil {
		l.log().Error("that macOS showed a test cannot be written", "error", err)
	}
	return nil
}
