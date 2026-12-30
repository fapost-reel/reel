package runs

import (
	"context"
	"errors"

	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/domain/executors"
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
	// Merges says that a yes is to the merge too, once the checks pass (nodes.Engine.MergesOnYes).
	Merges bool `json:"merges"`
	// Words are what a person edits of the title and the body, Own names Reel's own text, which the
	// edit is written over, and Reworded says that what is shown is a person's (forge.Preview).
	Words    words  `json:"words"`
	Own      string `json:"own"`
	Reworded bool   `json:"reworded"`
}

type words struct {
	Title string `json:"title"`
	Text  string `json:"text"`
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
	return h.preview(r, id)
}

// preview answers with what the run would send now.
func (h *Handler) preview(r *web.Request, id string) *web.Response {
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
	if out.Merges, err = h.Engine.MergesOnYes(r, id); err != nil {
		return frame.Fail(err)
	}
	p, err := h.Machine.Preview(r, id)
	if err != nil {
		h.Log.Info("what a run would send cannot be shown", "run", id, "error", err)
		out.Error = said(err)
		return web.JSON(out)
	}
	out.Repository, out.Account, out.Branch, out.Base, out.Title, out.Body, out.Digest = p.Repository, p.Account, p.Branch, p.Base, p.Title, p.Body, p.Digest
	out.Files, out.LeftOut = append(out.Files, p.Files...), append(out.LeftOut, p.LeftOut...)
	out.Words, out.Own, out.Reworded = words(p.Words), p.Own, p.Reworded
	return web.JSON(out)
}

type wordingForm struct {
	Named
	Title string `json:"title"`
	Text  string `json:"text"`
	// Over is the Own of the preview the words were written over.
	Over string `json:"over"`
	// Drop goes back to Reel's own text.
	Drop bool `json:"own"`
}

// Wording keeps a person's title and text for the stop the page showed, and answers with what would
// be sent now. It is no yes: that is given to the digest of that answer. It answers in JSON, as
// Preview does, and says there why nothing was kept.
func (h *Handler) Wording(r *web.Request) *web.Response {
	form, err := r.Bind[wordingForm]()
	if err != nil {
		return web.Fail(err)
	}
	refused := func(why string) *web.Response {
		return web.JSON(preview{Error: why, Files: []string{}, LeftOut: []string{}})
	}
	// Words name their stop: without one they would fit whatever the run does by now.
	if form.Named == (Named{}) {
		return refused(movedOn)
	}
	id := r.PathValue("run")
	// The words alone are kept under the lock of the actions: making the preview takes seconds.
	err = h.Acts.Act(r, r.PathValue("project"), id, &form.Named, func(ctx context.Context, run string) error {
		if form.Drop {
			return h.Engine.Reword(ctx, run, nil)
		}
		return h.Engine.Reword(ctx, run, &executors.Wording{Title: form.Title, Text: form.Text, Over: form.Over})
	})
	switch {
	case errors.Is(err, acts.ErrMoved):
		return refused(movedOn)
	case errors.Is(err, nodes.ErrRefused):
		return refused("Nothing was saved. " + frame.Said(err))
	case err != nil:
		return frame.Fail(err)
	}
	return h.preview(r, id)
}

type sendForm struct {
	Named
	Digest string `json:"digest"`
	// Merge is whether what was shown named the merge too.
	Merge bool `json:"merge"`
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
	return h.act(r, &form.Named, "", func(ctx context.Context, run string) error { return h.Engine.Send(ctx, run, form.Digest, form.Merge) })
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
	return h.answered(h.Acts.Merge(r, r.PathValue("project"), r.PathValue("run"), form.Commit, form.Merge), "")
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
	return h.answered(h.Acts.Pull(r, r.PathValue("project"), r.PathValue("run"),
		func(p nodes.PullStanding) bool { return p.Left && p.End == form.Left },
		func(ctx context.Context, run string) error { return h.Engine.CheckAgain(ctx, run, form.Left) }), "")
}
