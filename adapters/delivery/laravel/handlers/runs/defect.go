package runs

import (
	"context"

	"go.laravel.com/web"
)

// MarkDefect writes down what a person says a merged run broke. The text goes in `why`.
func (h *Handler) MarkDefect(r *web.Request) *web.Response {
	form, refused := h.told(r)
	if refused != nil {
		return refused
	}
	return h.act(r, nil, "", func(ctx context.Context, run string) error { return h.Engine.MarkDefect(ctx, run, form.Why) })
}

type defectBackForm struct {
	// Mark is the number of the mark the page showed.
	Mark int64 `json:"mark"`
}

// TakeDefectBack withdraws a mark made by mistake, the one the page showed and no other.
func (h *Handler) TakeDefectBack(r *web.Request) *web.Response {
	form, err := r.Bind[defectBackForm]()
	if err != nil {
		return web.Fail(err)
	}
	return h.act(r, nil, "", func(ctx context.Context, run string) error { return h.Engine.TakeDefectBack(ctx, run, form.Mark) })
}
