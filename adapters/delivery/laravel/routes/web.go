// Package routes says which address leads where.
package routes

import (
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/autopilot"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/decisions"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/runs"
)

// Handlers answer the requests of the page.
type Handlers struct {
	Runs      *runs.Handler
	Decisions *decisions.Handler
	Autopilot *autopilot.Handler
}

// Web are the pages and their actions.
func (h Handlers) Web(r *routing.Router, _ *config.Config) {
	r.Get("/", h.Runs.Home)
	r.Get("/projects/{project}", h.Runs.Show)
	r.Get("/projects/{project}/runs/{run}", h.Runs.Show)
	r.Get("/projects/{project}/decisions", h.Decisions.Index)
	r.Post("/projects/{project}/autopilot", h.Autopilot.Set)
	r.Post("/projects/{project}/autopilot/resume", h.Autopilot.Resume)
}

// Channel is the private channel of a project.
func Channel(project string) string { return "projects." + project }

// Channels lets the page listen. Who reaches the application has passed the daemon's door, and
// the person there may see every project.
func Channels(c *routing.Channels) {
	c.PrivateRequest(Channel("{project}"), func(*web.Request) (bool, error) { return true, nil })
}
