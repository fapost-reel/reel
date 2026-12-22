// Package decisions shows what the autopilot decided without the person.
package decisions

import (
	"time"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/domain/nodes"
)

// listed is how many decisions the page of them has.
const listed = 50

type Handler struct {
	Store nodes.Store
	Now   func() time.Time
}

// Index is the page of a project's last decisions.
func (h *Handler) Index(r *web.Request) *web.Response {
	var f frame.Frame
	var all []nodes.Decision
	if err := h.Store.Read(r, func(tx nodes.Tx) (err error) {
		if f, err = frame.Load(tx, r.PathValue("project"), h.Now()); err != nil {
			return err
		}
		all, err = tx.AutopilotDecisions(f.Project.ID, listed)
		return err
	}); err != nil {
		return frame.Fail(err)
	}
	props := f.Props()
	props["decisions"] = frame.Decisions(all)
	return inertia.Render("Decisions", props)
}
