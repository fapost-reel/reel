package runs

import (
	"context"
	"slices"
	"strings"
	"unicode/utf8"

	"go.laravel.com/web"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/nodes"
)

// Hook is a script of the project that refused at a gate.
type Hook struct {
	Gate string `json:"gate"`
	Path string `json:"path"`
}

// withRefused reads which scripts the stop is about, those set aside already left out. A document
// that cannot be read says so where the stop is at a script's refusal; at a verification it only offers
// nothing to set aside, as before.
func (h *Handler) withRefused(ctx context.Context, w *Waiting) *Waiting {
	content, err := h.Content.Get(ctx, w.refused)
	if err != nil {
		h.Log.Warn("what a script of a run refused cannot be read", "digest", w.refused, "error", err)
		if w.Need == string(nodes.NeedHooks) {
			w.Error = "What refused cannot be read: its file was changed on disk or cannot be opened."
		}
		return w
	}
	if w.Need == string(nodes.NeedVerification) {
		w.Fresh = string(nodes.FreshAt(w.run, content))
		// Of work that goes on, the stop is for something else, which the rows would hide.
		var rows []artifacts.Unproven
		if !nodes.GoesOn(w.run.Mode, content) || nodes.StoppedUnproven(w.run) {
			rows = artifacts.UnprovenOf(content)
		}
		for _, u := range rows {
			open := Unproven{What: u.What, Why: u.Why}
			if i := slices.IndexFunc(w.accepted, func(p nodes.Pressed) bool { return p.What == u.What }); i >= 0 {
				open.Accepted, open.Words = true, w.accepted[i].Words
			}
			w.Unproven = append(w.Unproven, open)
		}
		if len(w.Unproven) > 0 {
			w.Advice, w.Ports = artifacts.Advice(content), artifacts.PortAdvice(content) != ""
		}
	}
	for _, r := range artifacts.RefusedHooks(content) {
		if !slices.ContainsFunc(w.waived, func(x nodes.Waiver) bool { return x.Gate == r.Gate && x.Path == r.Path }) {
			w.Hooks = append(w.Hooks, Hook{r.Gate, r.Path})
		}
	}
	return w
}

type waiveForm struct {
	Named
	Gate   string `json:"gate"`
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// Waive is a person's word that a script's refusal does not hold for this task.
func (h *Handler) Waive(r *web.Request) *web.Response {
	form, err := r.Bind[waiveForm]()
	if err != nil {
		return web.Fail(err)
	}
	switch reason := strings.TrimSpace(form.Reason); {
	case reason == "":
		return web.Invalid("action", "Give a reason: it goes with the script into the "+h.request(r)+".")
	case utf8.RuneCountInString(reason) > reasonLimit:
		return web.Invalid("action", "Shorten the reason to 1000 characters.")
	}
	return h.act(r, &form.Named, "", func(ctx context.Context, run string) error {
		return h.Engine.Waive(ctx, run, form.Gate, form.Path, form.Reason)
	})
}

type criterionForm struct {
	Named
	What   string `json:"what"`
	Remark string `json:"remark"`
}

// Criterion is a person's word that what could not be proven here is proven well enough for them.
func (h *Handler) Criterion(r *web.Request) *web.Response {
	form, err := r.Bind[criterionForm]()
	if err != nil {
		return web.Fail(err)
	}
	if utf8.RuneCountInString(strings.TrimSpace(form.Remark)) > reasonLimit {
		return web.Invalid("action", "Shorten the reason to 1000 characters.")
	}
	return h.act(r, &form.Named, "", func(ctx context.Context, run string) error {
		return h.Engine.AcceptCriterion(ctx, run, form.What, form.Remark)
	})
}
