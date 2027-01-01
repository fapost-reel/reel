// Package autopilot takes a person's moves of a project's autopilot: its switch and its level.
package autopilot

import (
	"errors"

	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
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

// Resume lifts a suspension, or has the runs that wait for the provider try now.
func (h *Handler) Resume(r *web.Request) *web.Response {
	return answer(h.Engine.ResumeAutopilot(r, r.PathValue("project")))
}

type choice struct {
	Level reach.Level `json:"level"`
}

// Level moves how far Reel takes the work of the project's runs. Merge asks no second yes here:
// switching the autopilot on is the yes for its runs, but for one that raises the version or, with
// stops, that Reel did not check itself, and a manual run asks at every merge.
func (h *Handler) Level(r *web.Request) *web.Response {
	form, err := r.Bind[choice]()
	if err != nil {
		return web.Fail(err)
	}
	return answer(h.Engine.SetReach(r, r.PathValue("project"), form.Level))
}

// answer sends the page back where it was, with the reason when the move was refused.
func answer(err error) *web.Response {
	switch {
	case errors.Is(err, nodes.ErrElsewhere):
		return web.Invalid("autopilot", frame.Said(err))
	case errors.Is(err, nodes.ErrRefused):
		return web.Invalid("autopilot", err.Error())
	case err != nil:
		return frame.Fail(err)
	}
	return web.Back()
}
