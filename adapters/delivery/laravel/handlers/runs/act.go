package runs

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// Named says what an action answers: the stop as the page showed it.
type Named = acts.Named

type answerForm struct {
	Named
	Answers []struct {
		ID     string `json:"id"`
		Choice string `json:"choice"`
	} `json:"answers"`
}

type classForm struct {
	Named
	Raise bool `json:"raise"`
	// Class is the one chosen for a run that has none.
	Class string `json:"class"`
}

const movedOn = "The run has moved on since this was shown, so nothing was done. This is how it stands now."

// Answer answers every question a run waits on.
func (h *Handler) Answer(r *web.Request) *web.Response {
	form, err := r.Bind[answerForm]()
	if err != nil {
		return web.Fail(err)
	}
	list := make([]artifacts.Answer, len(form.Answers))
	for i, a := range form.Answers {
		list[i] = artifacts.Answer{ID: a.ID, Choice: a.Choice}
	}
	if err := acts.Answered(list); err != nil {
		return web.Invalid("action", said(err))
	}
	return h.act(r, &form.Named, "", func(ctx context.Context, run string) error { return h.Engine.Answer(ctx, run, list) })
}

// Class is the person's word on a class: a raised one, or that of a run that has none.
func (h *Handler) Class(r *web.Request) *web.Response {
	form, err := r.Bind[classForm]()
	if err != nil {
		return web.Fail(err)
	}
	// A run started again is another run: the project's address leads to it, the newest.
	to := ""
	if form.Class != "" {
		return h.act(r, &form.Named, "/projects/"+r.PathValue("project"), func(ctx context.Context, run string) error {
			return h.Engine.ChooseClass(ctx, run, process.Class(form.Class))
		})
	}
	if form.Raise {
		to = "/projects/" + r.PathValue("project")
	}
	return h.act(r, &form.Named, to, func(ctx context.Context, run string) error { return h.Engine.ConfirmClass(ctx, run, form.Raise) })
}

// Repeat tries the stage of a waiting run again. A stopped stage, whose outcome may be unknown, is run
// again only where a manual run still stands.
func (h *Handler) Repeat(r *web.Request) *web.Response {
	return h.onStop(r, func(ctx context.Context, run string) error {
		if err := h.Acts.Stands(ctx, run, nodes.NeedStopped, nodes.NeedUnknown); err != nil {
			return err
		}
		return h.Engine.Repeat(ctx, run)
	})
}

type reworkForm struct {
	Named
	// Cause is why it is sent back, one of nodes.BackCause.
	Cause string `json:"cause"`
}

// noCause is what a send-back without a cause is told.
const noCause = "Say why it is sent back."

// Rework sends a change that did not pass back to the stage that wrote it.
func (h *Handler) Rework(r *web.Request) *web.Response {
	form, err := r.Bind[reworkForm]()
	if err != nil {
		return web.Fail(err)
	}
	if form.Cause == "" {
		return web.Invalid("action", noCause)
	}
	return h.act(r, &form.Named, "", func(ctx context.Context, run string) error {
		return h.Engine.Rework(ctx, run, nodes.BackCause(form.Cause))
	})
}

// Fresh continues a run that waits at a red check on the newest commit of the default branch, and leads
// to the run that took its place.
func (h *Handler) Fresh(r *web.Request) *web.Response {
	form, err := r.Bind[Named]()
	if err != nil {
		return web.Fail(err)
	}
	project, run := r.PathValue("project"), r.PathValue("run")
	next, err := h.Acts.Fresh(r, project, run, form)
	switch {
	case errors.Is(err, acts.ErrMoved), errors.Is(err, nodes.ErrNotFound):
		return h.answered(err, "")
	case err != nil:
		// Also what git or the forge could not do: the run waits as it did, and the person reads why.
		h.Log.Info("a run was not continued on a newer commit", "project", project, "run", run, "error", err)
		return web.Invalid("action", "Nothing was done. "+said(err))
	}
	return web.Redirect("/projects/" + project + "/runs/" + next.ID)
}

func (h *Handler) onStop(r *web.Request, do func(context.Context, string) error) *web.Response {
	form, err := r.Bind[Named]()
	if err != nil {
		return web.Fail(err)
	}
	return h.act(r, &form, "", do)
}

// control is what holds a run or lets it go: the stop it answers where the run waits, the attempt a
// stop is of, and the reason, which a person may leave out.
type control struct {
	Named
	Attempt string `json:"attempt"`
	Why     string `json:"why"`
}

// told reads a control, its reason on one line.
func (h *Handler) told(r *web.Request) (form control, refused *web.Response) {
	form, err := r.Bind[control]()
	if err != nil {
		return form, web.Fail(err)
	}
	if form.Why = strings.Join(strings.Fields(form.Why), " "); utf8.RuneCountInString(form.Why) > acts.ReasonLimit {
		return form, web.Invalid("action", "Shorten the reason to 1000 characters.")
	}
	return form, nil
}

// at is the stop an action names, nil for one that fits any state.
func (c control) at() *Named {
	if c.Named == (Named{}) {
		return nil
	}
	return &c.Named
}

// Pause asks a run to begin nothing more.
func (h *Handler) Pause(r *web.Request) *web.Response {
	form, refused := h.told(r)
	if refused != nil {
		return refused
	}
	return h.answered(h.Acts.Pause(r, r.PathValue("project"), r.PathValue("run"), form.Why), "")
}

// Resume goes on from the pause the page showed, or takes back one that was only asked for.
func (h *Handler) Resume(r *web.Request) *web.Response {
	form, refused := h.told(r)
	if refused != nil {
		return refused
	}
	return h.answered(h.Acts.Resume(r, r.PathValue("project"), r.PathValue("run"), form.Why, form.at()), "")
}

// StopStage ends the attempt the page showed, and no other.
func (h *Handler) StopStage(r *web.Request) *web.Response {
	form, refused := h.told(r)
	if refused != nil {
		return refused
	}
	return h.answered(h.Acts.Stop(r, r.PathValue("project"), r.PathValue("run"), form.Attempt, form.Why), "")
}

// HoldMerge asks for the pull request of a finished run not to be merged.
func (h *Handler) HoldMerge(r *web.Request) *web.Response {
	form, refused := h.told(r)
	if refused != nil {
		return refused
	}
	return h.act(r, nil, "", func(ctx context.Context, run string) error { return h.Engine.HoldMerge(ctx, run, form.Why) })
}

type endForm struct {
	// Wait is the wait outside Reel the page showed.
	Wait int64 `json:"wait"`
}

// EndExternal ends the wait of a stage outside Reel, which the page showed, and no other.
func (h *Handler) EndExternal(r *web.Request) *web.Response {
	form, err := r.Bind[endForm]()
	if err != nil {
		return web.Fail(err)
	}
	return h.act(r, nil, "", func(ctx context.Context, run string) error { return h.Engine.EndExternal(ctx, run, form.Wait) })
}

// Cancel asks for a run to be closed: the one of the header, whatever it does, or the one of a
// stop, which closes only a run that still waits there.
func (h *Handler) Cancel(r *web.Request) *web.Response {
	form, refused := h.told(r)
	if refused != nil {
		return refused
	}
	return h.act(r, form.at(), "", func(ctx context.Context, run string) error { return h.Engine.Cancel(ctx, run, form.Why) })
}

// act does one thing to a run of the project, after seeing that the run still stands where the page
// showed it (acts.Acts.Act), and answers the page.
func (h *Handler) act(r *web.Request, at *Named, to string, do func(context.Context, string) error) *web.Response {
	return h.answered(h.Acts.Act(r, r.PathValue("project"), r.PathValue("run"), at, do), to)
}

// answered leads to the address to, or back to the page the action came from when to is empty, and
// says in place why nothing was done.
func (h *Handler) answered(err error, to string) *web.Response {
	switch {
	case errors.Is(err, acts.ErrMoved):
		return web.Invalid("action", movedOn)
	case errors.Is(err, nodes.ErrRefused):
		return web.Invalid("action", "Nothing was done. "+said(err))
	case err != nil:
		return frame.Fail(err)
	}
	if to != "" {
		return web.Redirect(to)
	}
	return web.Back()
}
