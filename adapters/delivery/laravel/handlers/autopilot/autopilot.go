// Package autopilot takes a person's moves of a project's autopilot switch.
package autopilot

import (
	"errors"

	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/domain/nodes"
)

type Handler struct{ Engine *nodes.Engine }

type position struct {
	To string `json:"to"`
}

// Set moves the switch.
func (h *Handler) Set(r *web.Request) *web.Response {
	form, err := r.Bind[position]()
	if err != nil {
		return web.Fail(err)
	}
	return answer(h.Engine.SetAutopilot(r, r.PathValue("project"), nodes.Switch(form.To)))
}

// Resume lifts a suspension.
func (h *Handler) Resume(r *web.Request) *web.Response {
	return answer(h.Engine.ResumeAutopilot(r, r.PathValue("project")))
}

// answer sends the page back where it was, with the reason when the move was refused.
func answer(err error) *web.Response {
	switch {
	case errors.Is(err, nodes.ErrRefused):
		return web.Invalid("autopilot", err.Error())
	case err != nil:
		return frame.Fail(err)
	}
	return web.Back()
}
