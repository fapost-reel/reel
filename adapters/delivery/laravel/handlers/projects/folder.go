package projects

import (
	"context"
	"errors"

	"go.laravel.com/web"
)

// Folders asks the person for a folder, in a window of this computer's own.
type Folders interface {
	// Choose returns the folder exactly as the computer names it, and "" when the person cancels.
	// The window closes when ctx ends. An error for which nobody answered in time wraps
	// context.DeadlineExceeded.
	Choose(ctx context.Context) (string, error)
}

const (
	noWindow      = "The folder window cannot be opened. Type the path instead."
	alreadyOpen   = "A window to choose a folder is already open. Choose there or close it first."
	notChosenSoon = "No folder was chosen in time, so the window was closed. Press Choose… again or type the path."
)

// Choose opens the window and answers with the folder, or with why there is none. It stays open
// while the request and the daemon live.
func (h *Handler) Choose(r *web.Request) *web.Response {
	var out struct {
		Path  string `json:"path"`
		Error string `json:"error"`
	}
	if h.Folders == nil {
		out.Error = noWindow
		return web.JSON(out)
	}
	// Another tab or a second press gets no second window.
	if !h.choosing.TryLock() {
		out.Error = alreadyOpen
		return web.JSON(out)
	}
	defer h.choosing.Unlock()
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	if h.Stop != nil {
		defer context.AfterFunc(h.Stop, cancel)()
	}
	path, err := h.Folders.Choose(ctx)
	switch {
	case ctx.Err() != nil:
		// The page is gone or the daemon stops: there is nothing to say.
	case errors.Is(err, context.DeadlineExceeded):
		out.Error = notChosenSoon
	case err != nil:
		h.Log.Warn("no folder window", "error", err)
		out.Error = noWindow
	default:
		out.Path = path
	}
	return web.JSON(out)
}
