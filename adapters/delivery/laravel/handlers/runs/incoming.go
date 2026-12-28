package runs

import (
	"strconv"

	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/nodes"
)

// Request leads to the pull request that a notification told of. The notification itself opens nothing but an address of
// this Mac; where this one leads stands in the records, as the forge gave it.
func (h *Handler) Request(r *web.Request) *web.Response {
	event, err := strconv.ParseInt(r.PathValue("event"), 10, 64)
	if err != nil {
		return web.Abort(404)
	}
	var in external.Incoming
	if err := h.Store.Read(r, func(tx nodes.Tx) (err error) {
		in, err = nodes.IncomingAt(tx, r.PathValue("project"), event)
		return err
	}); err != nil {
		return frame.Fail(err)
	}
	return web.Redirect(in.Pull)
}
