package runs

import (
	"context"
	"errors"

	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/domain/nodes"
)

// preview is what a run would send, word for word, or why that cannot be said.
type preview struct {
	Error      string   `json:"error"`
	Repository string   `json:"repository"`
	Account    string   `json:"account"`
	Branch     string   `json:"branch"`
	Base       string   `json:"base"`
	Title      string   `json:"title"`
	Body       string   `json:"body"`
	Files      []string `json:"files"`
	LeftOut    []string `json:"leftOut"`
	// Digest names all of the above; the yes sends it back.
	Digest string `json:"digest"`
	// To is how far a yes would take the run now. It may be nearer than when the run stopped: a
	// level lowered to a commit sends nothing.
	To string `json:"to"`
}

// Preview answers with what a run that waits to be seen would send. It is a request of its own: git
// and GitHub are asked, which takes seconds.
func (h *Handler) Preview(r *web.Request) *web.Response {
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
	out := preview{Files: []string{}, LeftOut: []string{}}
	if h.Machine == nil {
		out.Error = h.noMachine()
		return web.JSON(out)
	}
	to, _, _, err := h.Engine.Sending(r, id)
	if err != nil {
		return frame.Fail(err)
	}
	out.To = string(to)
	p, err := h.Machine.Preview(r, id)
	if err != nil {
		h.Log.Info("what a run would send cannot be shown", "run", id, "error", err)
		out.Error = said(err)
		return web.JSON(out)
	}
	out.Repository, out.Account, out.Branch, out.Base, out.Title, out.Body, out.Digest = p.Repository, p.Account, p.Branch, p.Base, p.Title, p.Body, p.Digest
	out.Files, out.LeftOut = append(out.Files, p.Files...), append(out.LeftOut, p.LeftOut...)
	return web.JSON(out)
}

type sendForm struct {
	Named
	Digest string `json:"digest"`
}

// Send is the person's yes to what was shown.
func (h *Handler) Send(r *web.Request) *web.Response {
	form, err := r.Bind[sendForm]()
	if err != nil {
		return web.Fail(err)
	}
	// A yes names its stop: without one it would fit whatever the run does by now.
	if form.Named == (Named{}) {
		return web.Invalid("action", movedOn)
	}
	return h.act(r, &form.Named, "", func(ctx context.Context, run string) error { return h.Engine.Send(ctx, run, form.Digest) })
}

type mergeForm struct {
	// Commit is the one the page showed and asked about.
	Commit string `json:"commit"`
	Merge  bool   `json:"merge"`
}

// Merge is the person's answer to whether the pull request of a finished run is merged.
func (h *Handler) Merge(r *web.Request) *web.Response {
	form, err := r.Bind[mergeForm]()
	if err != nil {
		return web.Fail(err)
	}
	do := h.Engine.LeaveOpen
	if form.Merge {
		do = h.Engine.AllowMerge
	}
	// The commit names the question: a page that shows another one, or a question that was answered,
	// is refused like any stale page.
	return h.onPull(r, func(p nodes.PullStanding) bool { return p.Waits() && p.Commit == form.Commit },
		func(ctx context.Context, run string) error { return do(ctx, run, form.Commit) })
}

type againForm struct {
	// Left is the end of the wait the page showed.
	Left int64 `json:"left"`
}

// CheckAgain has the pull request of a finished run that was left open looked at again.
func (h *Handler) CheckAgain(r *web.Request) *web.Response {
	form, err := r.Bind[againForm]()
	if err != nil {
		return web.Fail(err)
	}
	return h.onPull(r, func(p nodes.PullStanding) bool { return p.Left && p.End == form.Left },
		func(ctx context.Context, run string) error { return h.Engine.CheckAgain(ctx, run, form.Left) })
}

// onPull does one thing to the pull request of a finished run, if it still stands as the page showed
// it. The run has ended, so no stop names what is answered.
func (h *Handler) onPull(r *web.Request, shown func(nodes.PullStanding) bool, do func(context.Context, string) error) *web.Response {
	h.acting.Lock()
	defer h.acting.Unlock()
	id := r.PathValue("run")
	var now nodes.PullStanding
	if err := h.Store.Read(r, func(tx nodes.Tx) error {
		run, err := tx.Run(id)
		if err != nil {
			return err
		}
		if run.Project != r.PathValue("project") {
			return nodes.ErrNotFound
		}
		now, err = nodes.PullOf(tx, id)
		return err
	}); err != nil {
		return frame.Fail(err)
	}
	if !shown(now) {
		return web.Invalid("action", movedOn)
	}
	switch err := do(r, id); {
	case errors.Is(err, nodes.ErrRefused):
		return web.Invalid("action", "Nothing was done. "+said(err))
	case err != nil:
		return frame.Fail(err)
	}
	return web.Back()
}
