package runs

import (
	"errors"

	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/domain/nodes"
)

// outcome is what can be told of an attempt nobody knows the end of, or why nothing can.
type outcome struct {
	Error   string    `json:"error"`
	Process string    `json:"process"`
	Files   string    `json:"files"`
	Sent    *sentSeen `json:"sent"`
}

// sentSeen is what is out there of a sending.
type sentSeen struct {
	Branch string `json:"branch"`
	Local  string `json:"local"`
	Remote string `json:"remote"`
	Pull   string `json:"pull"`
	Number int    `json:"number"`
	URL    string `json:"url"`
}

// Outcome answers with what is known of a run whose last attempt nobody knows the end of. It is a
// request of its own: the sandbox, git and the forge are asked, which takes seconds.
func (h *Handler) Outcome(r *web.Request) *web.Response {
	id := r.PathValue("run")
	if err := h.Store.Read(r, func(tx nodes.Tx) error {
		run, err := tx.Run(id)
		if err == nil && run.Project != r.PathValue("project") {
			err = nodes.ErrNotFound
		}
		return err
	}); err != nil {
		return frame.Fail(err)
	}
	var out outcome
	if h.Machine == nil {
		out.Error = h.noMachine()
		return web.JSON(out)
	}
	seen, err := h.Machine.Outcome(r, id)
	if err != nil {
		if !errors.Is(err, nodes.ErrRefused) {
			h.Log.Info("what is known of a run cannot be told", "run", id, "error", err)
		}
		out.Error = said(err)
		return web.JSON(out)
	}
	out.Process, out.Files = string(seen.Process), string(seen.Files)
	if s := seen.Sent; s != nil {
		out.Sent = &sentSeen{
			Branch: s.Branch, Local: string(s.Local), Remote: string(s.Remote), Pull: string(s.Pull),
			Number: s.PullRequest.Number, URL: s.PullRequest.URL,
		}
	}
	return web.JSON(out)
}
