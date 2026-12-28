package settings

import (
	"errors"
	"strings"

	"go.laravel.com/web"

	"github.com/fapost-reel/reel/domain/nodes"
)

// SaveSlack keeps the person's token of Slack. Its field is named password, as that of the bot.
func (h *Handler) SaveSlack(r *web.Request) *web.Response {
	form, err := r.Bind[struct {
		Password string `json:"password"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	if h.Messages == nil {
		return web.Invalid("slack_token", "Nothing was saved: this Reel sends no messages.")
	}
	value := []byte(strings.TrimSpace(form.Password))
	defer clear(value)
	return ofSlack(h.Messages.SaveSlack(r, value), "Not saved: the Keychain did not take it. It may be locked: unlock it and save it again.")
}

// RemoveSlack takes the token out.
func (h *Handler) RemoveSlack(r *web.Request) *web.Response {
	if h.Messages == nil {
		return web.Invalid("slack_token", "This Reel sends no messages.")
	}
	return ofSlack(h.Messages.RemoveSlack(r), "The token may still be in the Keychain. It may be locked: unlock it and remove it again.")
}

// ofSlack answers with Reel's own words where the Keychain failed: what it said may hold the value.
func ofSlack(err error, unkept string) *web.Response {
	switch {
	case errors.Is(err, nodes.ErrRefused):
		return web.Invalid("slack_token", sentence(err))
	case err != nil:
		return web.Invalid("slack_token", unkept)
	}
	return web.Back()
}
