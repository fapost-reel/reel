package runs

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// Named says what an action answers: the node the run waited at and the number of the event by
// which it began to wait, as the page showed them. A later stop at the same node has another.
type Named struct {
	Node string `json:"node"`
	Stop int64  `json:"stop"`
}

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
		if list[i] = (artifacts.Answer{ID: a.ID, Choice: a.Choice}); a.Choice == "" {
			return web.Invalid("action", "Give every question an answer.")
		}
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
		if err := h.stands(ctx, run, nodes.NeedStopped, nodes.NeedUnknown); err != nil {
			return err
		}
		return h.Engine.Repeat(ctx, run)
	})
}

// Rework sends a change that did not pass back to the stage that wrote it.
func (h *Handler) Rework(r *web.Request) *web.Response { return h.onStop(r, h.Engine.Rework) }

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
	if form.Why = strings.Join(strings.Fields(form.Why), " "); utf8.RuneCountInString(form.Why) > reasonLimit {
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
	return h.act(r, nil, "", func(ctx context.Context, run string) error { return h.Engine.Pause(ctx, run, form.Why) })
}

// Resume goes on from the pause the page showed, or takes back one that was only asked for.
func (h *Handler) Resume(r *web.Request) *web.Response {
	form, refused := h.told(r)
	if refused != nil {
		return refused
	}
	at := form.at()
	return h.act(r, at, "", func(ctx context.Context, run string) error {
		if at == nil {
			return h.Engine.TakeBack(ctx, run, form.Why)
		}
		if err := h.stands(ctx, run, nodes.NeedPaused); err != nil {
			return err
		}
		return h.Engine.Resume(ctx, run, form.Why)
	})
}

// StopStage ends the attempt the page showed, and no other.
func (h *Handler) StopStage(r *web.Request) *web.Response {
	form, refused := h.told(r)
	if refused != nil {
		return refused
	}
	return h.act(r, nil, "", func(ctx context.Context, run string) error { return h.Engine.Stop(ctx, run, form.Attempt, form.Why) })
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

// stands asks, before a run that waits for one of the needs, or for anything when none is named, goes
// on, whether its checkout is still where the run began. A Reel that leads no runs has nothing to ask.
func (h *Handler) stands(ctx context.Context, run string, needs ...nodes.Need) error {
	if h.Machine == nil {
		return nil
	}
	var r nodes.Run
	if err := h.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		r, err = tx.Run(run)
		return err
	}); err != nil || r.Status != nodes.RunWaiting || len(needs) > 0 && !slices.Contains(needs, r.Need) {
		return err
	}
	return h.Machine.Stands(ctx, run)
}

// Cancel asks for a run to be closed: the one of the header, whatever it does, or the "Close" of a
// stop, which closes only a run that still waits there.
func (h *Handler) Cancel(r *web.Request) *web.Response {
	form, refused := h.told(r)
	if refused != nil {
		return refused
	}
	return h.act(r, form.at(), "", func(ctx context.Context, run string) error { return h.Engine.Cancel(ctx, run, form.Why) })
}

// act does one thing to a run of the project, after seeing that the run still stands where the page
// showed it; at is nil for what fits any state. It leads to the address to, or back to the page it
// came from when to is empty.
//
// One action at a time: nothing but an action moves a run that waits, so it stands where it was seen
// until this one is done.
func (h *Handler) act(r *web.Request, at *Named, to string, do func(context.Context, string) error) *web.Response {
	h.acting.Lock()
	defer h.acting.Unlock()
	id := r.PathValue("run")
	var now Named
	if err := h.Store.Read(r, func(tx nodes.Tx) error {
		run, err := tx.Run(id)
		if err != nil {
			return err
		}
		if run.Project != r.PathValue("project") {
			return nodes.ErrNotFound
		}
		now, err = stopOf(tx, run)
		return err
	}); err != nil {
		return frame.Fail(err)
	}
	if at != nil && *at != now {
		return web.Invalid("action", movedOn)
	}
	switch err := do(r, id); {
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

// stopOf is where a run waits, or nothing when it does not.
func stopOf(tx nodes.Tx, run nodes.Run) (Named, error) {
	if run.Status != nodes.RunWaiting {
		return Named{}, nil
	}
	made, err := tx.Nodes(run.ID)
	if err != nil || len(made) == 0 {
		return Named{}, err
	}
	events, err := tx.RunEvents(nodes.EventFilter{Run: run.ID, Types: []string{"run." + string(nodes.RunWaiting)}, Limit: 1})
	if err != nil || len(events) == 0 {
		return Named{}, err
	}
	return Named{Node: made[len(made)-1].ID, Stop: events[len(events)-1].Seq}, nil
}
