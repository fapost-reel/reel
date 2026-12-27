// Package projects is the page of all projects, and takes the folders a person adds as projects.
package projects

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/domain/nodes"
)

type Handler struct {
	Store  nodes.Store
	Engine *nodes.Engine
	// Acts adds projects, under the one lock that connecting a folder takes too.
	Acts *acts.Acts
	// Home is the person's home directory.
	Home string
	// Folders opens the window that chooses a folder; nil where there is none.
	Folders Folders
	// Stop ends when the daemon stops, and the window with it.
	Stop context.Context
	Log  *slog.Logger
	Now  func() time.Time

	// reading are the folders being read, by project.
	reading reading
	// choosing holds while a window is open.
	choosing sync.Mutex
}

type form struct {
	Path string `json:"path"`
}

// Add registers the repository in a folder and leads to its settings, so that they are set first.
func (h *Handler) Add(r *web.Request) *web.Response {
	in, err := r.Bind[form]()
	if err != nil {
		return web.Fail(err)
	}
	p, err := h.Acts.AddProject(r, h.Home, in.Path)
	var why acts.Refusal
	switch {
	case errors.As(err, &why):
		return web.Invalid("path", why.Error())
	case errors.Is(err, nodes.ErrElsewhere):
		return web.Invalid("path", frame.Said(err))
	case err != nil:
		return frame.Fail(err)
	}
	return web.Redirect("/projects/" + p.ID + "/settings")
}

// Disconnect takes a project out of Reel, or says what of it goes on yet. Its folder is not touched.
func (h *Handler) Disconnect(r *web.Request) *web.Response {
	err := h.Engine.DisconnectProject(r, r.PathValue("project"))
	if errors.Is(err, nodes.ErrRefused) {
		return web.Invalid("action", frame.Said(err))
	}
	if err != nil {
		return frame.Fail(err)
	}
	return web.Redirect("/")
}
