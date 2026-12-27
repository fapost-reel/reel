// Package waiting takes the person's press on what an agent proposed. What a press does is acts'.
package waiting

import (
	"errors"
	"log/slog"
	"net/url"
	"path"
	"strconv"

	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/nodes"
)

type Handler struct {
	Acts *acts.Acts
	Log  *slog.Logger
}

// standing is how a draft of a specification compares with the default branch. Error says why that
// could not be asked, Stale why it was not compared.
type standing struct {
	Moved   []string `json:"moved"`
	Already bool     `json:"already"`
	Blocked string   `json:"blocked"`
	Stale   string   `json:"stale"`
	Error   string   `json:"error"`
}

// Moved leads to the runs, where most of what waits is decided: an address of the page this list once
// had is still in the person's messages and in what an agent said.
func (h *Handler) Moved(r *web.Request) *web.Response {
	return web.Redirect("/projects/" + url.PathEscape(r.PathValue("project")))
}

type takeForm struct {
	// Answers are the draft as the person sends it, for an answer alone.
	Answers []artifacts.Answer `json:"answers"`
	// Digest names what the person was shown would be sent, for a send alone.
	Digest string `json:"digest"`
	// Merge is whether that named the merge too.
	Merge bool `json:"merge"`
}

// Take is the person's press on a proposal.
func (h *Handler) Take(r *web.Request) *web.Response {
	form, err := r.Bind[takeForm]()
	if err != nil {
		return web.Fail(err)
	}
	return h.press(r, func(project string, id int64) error {
		return h.Acts.Take(r, project, id, acts.TakeInput{Answers: form.Answers, Digest: form.Digest, Merge: form.Merge})
	})
}

// Decline is the person's dismissal of a proposal.
func (h *Handler) Decline(r *web.Request) *web.Response {
	return h.press(r, func(project string, id int64) error { return h.Acts.Decline(r, project, id) })
}

// press does what was pressed and leads back to the page, with why it was refused.
func (h *Handler) press(r *web.Request, do func(project string, id int64) error) *web.Response {
	id, err := strconv.ParseInt(r.PathValue("proposal"), 10, 64)
	if err != nil {
		return web.Abort(404)
	}
	switch err := do(r.PathValue("project"), id); {
	case errors.Is(err, nodes.ErrRefused):
		return web.Invalid("action", "Nothing was done. "+frame.Said(err))
	case err != nil:
		return frame.Fail(err)
	}
	return web.Back()
}

// Standing says how the draft of a specification compares with the default branch now. It is asked
// when the row is shown, and changes nothing.
func (h *Handler) Standing(r *web.Request) *web.Response {
	id, err := strconv.ParseInt(r.PathValue("proposal"), 10, 64)
	if err != nil {
		return web.Abort(404)
	}
	out := standing{Moved: []string{}}
	found, err := h.Acts.SpecStanding(r, r.PathValue("project"), id)
	switch {
	case errors.Is(err, nodes.ErrNotFound):
		return web.Abort(404)
	case errors.Is(err, nodes.ErrRefused):
		out.Error = frame.Said(err)
	case err != nil:
		h.Log.Warn("a draft of a specification cannot be compared", "proposal", id, "error", err)
		out.Error = "Reel could not read the default branch."
	default:
		for _, f := range found.Moved {
			out.Moved = append(out.Moved, path.Base(f))
		}
		out.Already, out.Blocked, out.Stale = found.Already, found.Blocked, found.Stale
	}
	return web.JSON(out)
}
