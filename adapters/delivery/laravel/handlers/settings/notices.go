package settings

import (
	"context"
	"errors"
	"strings"
	"time"

	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/notices"
	"github.com/fapost-reel/reel/domain/secrets"
)

// Messages is what the page asks of the daemon about the messages to the person; lead.Leader does.
type Messages interface {
	SaveToken(ctx context.Context, value []byte) error
	RemoveToken(ctx context.Context) error
	FindChats(ctx context.Context) ([]notices.Chat, error)
	TestTelegram(ctx context.Context) error
	TestDesktop(ctx context.Context) error
}

type notifications struct {
	// Reason is why this Reel sends nothing, "" when it does.
	Reason    string `json:"reason"`
	Mac       bool   `json:"mac"`
	Autopilot bool   `json:"autopilot"`
	Manual    bool   `json:"manual"`
	Bot       bot    `json:"bot"`
	Chat      chat   `json:"chat"`
	// Telegram and Desktop are the newest message of each channel that did not certainly go out.
	Telegram *frame.Notice `json:"telegram"`
	Desktop  *frame.Notice `json:"desktop"`
}

type bot struct {
	// State is "saved", "missing", "unreadable" or "unknown".
	State  string     `json:"state"`
	Saved  *time.Time `json:"saved"`
	Reason string     `json:"reason"`
}

type chat struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// notifications are what "This Mac" shows of the messages. The Keychain is asked when the page is
// loaded and never for the value.
func (h *Handler) notifications(ctx context.Context) (notifications, error) {
	out := notifications{Bot: bot{State: "unknown"}}
	if h.Messages == nil {
		if out.Reason = h.NoMessages; out.Reason == "" {
			out.Reason = "This Reel sends no messages."
		}
		out.Bot.Reason = out.Reason
	}
	if err := h.Store.Read(ctx, func(tx nodes.Tx) error {
		m, err := tx.Machine()
		if err != nil {
			return err
		}
		out.Mac, out.Autopilot, out.Manual = m.NotifyMac, m.NotifyAutopilot, m.NotifyManual
		out.Chat = chat{ID: m.Chat, Name: m.ChatName}
		if out.Telegram, err = frame.Undelivered(tx, nodes.ChannelTelegram); err != nil {
			return err
		}
		out.Desktop, err = frame.Undelivered(tx, nodes.ChannelMac)
		return err
	}); err != nil {
		return out, err
	}
	if h.Messages == nil || h.Tokens == nil {
		return out, nil
	}
	switch saved, err := h.Tokens.SavedAt(ctx, secrets.TelegramBot); {
	case errors.Is(err, secrets.ErrMissing):
		out.Bot.State = "missing"
	case err != nil:
		out.Bot.State, out.Bot.Reason = "unreadable", "The Keychain could not be asked. It may be locked: unlock it, then open this page again."
	default:
		out.Bot.State, out.Bot.Saved = "saved", &saved
	}
	return out, nil
}

// refused answers a change that was not taken, at its field.
func refused(field string, err error) *web.Response {
	switch {
	case err == nil:
		return web.Back()
	case errors.Is(err, nodes.ErrRefused):
		return web.Invalid(field, sentence(err))
	}
	return frame.Fail(err)
}

// Notify switches what is told on or off.
func (h *Handler) Notify(r *web.Request) *web.Response {
	form, err := r.Bind[struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	if form.Value != "on" && form.Value != "off" {
		return web.Invalid("notices", "Choose on or off.")
	}
	return refused("notices", h.Engine.SetNotify(r, form.Name, form.Value == "on"))
}

// SaveToken keeps the token of the bot. Its field is named password: the framework keeps such a field
// out of the cookie that carries a refused form back.
func (h *Handler) SaveToken(r *web.Request) *web.Response {
	form, err := r.Bind[struct {
		Password string `json:"password"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	if h.Messages == nil {
		return web.Invalid("telegram_token", "Nothing was saved: this Reel sends no messages.")
	}
	value := []byte(strings.TrimSpace(form.Password))
	defer clear(value)
	// As with the node token, what the Keychain said of a failure goes nowhere: the words here are
	// Reel's own, so that no value can come through with them.
	switch err := h.Messages.SaveToken(r, value); {
	case errors.Is(err, nodes.ErrRefused):
		return web.Invalid("telegram_token", sentence(err))
	case err != nil:
		return web.Invalid("telegram_token", "Not saved: the Keychain did not take it. It may be locked: unlock it and save it again.")
	}
	return web.Back()
}

// RemoveToken stops the Telegram messages and takes the token out.
func (h *Handler) RemoveToken(r *web.Request) *web.Response {
	if h.Messages == nil {
		return web.Invalid("telegram_token", "This Reel sends no messages.")
	}
	switch err := h.Messages.RemoveToken(r); {
	case errors.Is(err, nodes.ErrRefused):
		return web.Invalid("telegram_token", sentence(err))
	case err != nil:
		return web.Invalid("telegram_token", "Nothing is sent any more, but the token may still be in the Keychain. It may be locked: unlock it and remove it again.")
	}
	return web.Back()
}

// answered is what a request outside a visit of the page gets: why it did not work, "" when it did.
type answered struct {
	Error string `json:"error"`
}

func answer(err error) answered {
	if err != nil {
		return answered{Error: sentence(err)}
	}
	return answered{}
}

var noMessages = errors.New("this Reel sends no messages")

// Chats lists who wrote to the bot.
func (h *Handler) Chats(r *web.Request) *web.Response {
	out := struct {
		Chats []chat `json:"chats"`
		answered
	}{Chats: []chat{}}
	if h.Messages == nil {
		out.answered = answer(noMessages)
		return web.JSON(out)
	}
	found, err := h.Messages.FindChats(r)
	for _, c := range found {
		out.Chats = append(out.Chats, chat(c))
	}
	out.answered = answer(err)
	return web.JSON(out)
}

// Chat chooses where the messages go.
func (h *Handler) Chat(r *web.Request) *web.Response {
	form, err := r.Bind[struct {
		Chat string `json:"chat"`
		Name string `json:"name"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	id := strings.TrimSpace(form.Chat)
	if id == "" {
		return web.Invalid("telegram_chat", "Give the id of a chat.")
	}
	return refused("telegram_chat", h.Engine.SetChat(r, id, notices.Cut(notices.Plain(form.Name), 80)))
}

// TestTelegram sends one message to the chosen chat.
func (h *Handler) TestTelegram(r *web.Request) *web.Response {
	if h.Messages == nil {
		return web.JSON(answer(noMessages))
	}
	return web.JSON(answer(h.Messages.TestTelegram(r)))
}

// TestDesktop shows one notification.
func (h *Handler) TestDesktop(r *web.Request) *web.Response {
	if h.Messages == nil {
		return web.JSON(answer(noMessages))
	}
	return web.JSON(answer(h.Messages.TestDesktop(r)))
}
