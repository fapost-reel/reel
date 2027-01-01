package settings

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	rules "github.com/fapost-reel/reel/domain/settings"
	"github.com/fapost-reel/reel/internal/foldergit"
)

// own are a person's settings of one project but for its level, which the frame has.
type own struct {
	Parallel   int    `json:"parallel"`
	ChecksWait int    `json:"checksWait"`
	Account    string `json:"account"`
	Depth      string `json:"depth"`
	Access     string `json:"access"`
	// AccessClosedBy is why the checks are closed whatever Access says, "" where it holds.
	AccessClosedBy string `json:"accessClosedBy"`
	// Jig says that the folder still has Jig in it, so that it can be connected.
	Jig bool `json:"jig,omitempty"`
	// Conversations is "one" or "new": what the agent the person talks with remembers.
	Conversations string `json:"conversations"`
}

// Show is the page "Settings" of a project.
func (h *Handler) Show(r *web.Request) *web.Response {
	var f frame.Frame
	var p nodes.Project
	var changes, boards []nodes.FileChange
	if err := h.Store.Read(r, func(tx nodes.Tx) (err error) {
		if f, err = frame.Load(tx, r.PathValue("project"), h.Now()); err != nil {
			return err
		}
		if p, err = tx.Project(f.Project.ID); err != nil {
			return err
		}
		if changes, err = tx.FileChanges(p.ID, nodes.TeamSettings); err != nil {
			return err
		}
		boards, err = tx.FileChanges(p.ID, nodes.BoardText)
		return err
	}); err != nil {
		return frame.Fail(err)
	}
	props := f.Props()
	_, noJig := os.Stat(filepath.Join(p.Path, jigformat.ManifestPath))
	props["own"] = own{Jig: noJig == nil, Parallel: p.Parallel, ChecksWait: p.ChecksWait, Account: p.Account, Depth: string(p.Depth), Access: string(p.Access), AccessClosedBy: h.ChecksClosed,
		Conversations: string(p.Conversations)}
	// The address of the repository stands beside the question about trust, read as text: nil where it
	// could not be read. Lazy, so that it is read when the page is opened and not at each live refresh.
	props["origin"] = inertia.Lazy(func(ctx context.Context) (*string, error) {
		address, err := foldergit.Origin(ctx, "git", p.Path)
		if err != nil {
			return nil, nil
		}
		return &address, nil
	})
	// Read from the database alone, so that a live refresh can ask for it.
	props["teamChange"], props["boardChange"] = shown(changes), shown(boards)
	// Lazy, so that a live refresh of the frame asks git nothing.
	props["team"] = inertia.Lazy(func(ctx context.Context) (team, error) { return h.team(ctx, p), nil })
	return inertia.Render("Settings", props)
}

// number is a field as it was typed: what is no whole number is refused at the field, not by the
// request.
type number struct {
	Value string `json:"value"`
}

// set reads the number of a field and hands it to the engine. A refusal comes back under the
// field's name, which also says which field it is.
func set(r *web.Request, field string, highest int, to func(int) error) *web.Response {
	form, err := r.Bind[number]()
	if err != nil {
		return web.Fail(err)
	}
	n, err := strconv.Atoi(strings.TrimSpace(form.Value))
	if err != nil {
		return web.Invalid(field, fmt.Sprintf("Give a whole number from 1 to %d.", highest))
	}
	switch err := to(n); {
	case errors.Is(err, nodes.ErrRefused):
		return web.Invalid(field, sentence(err))
	case err != nil:
		return frame.Fail(err)
	}
	return web.Back()
}

// Parallel moves how many autopilot runs of the project run at a time.
func (h *Handler) Parallel(r *web.Request) *web.Response {
	return set(r, "parallel", rules.MaxParallel, func(n int) error { return h.Engine.SetParallel(r, r.PathValue("project"), n) })
}

// ChecksWait moves how many minutes a pull request's checks are waited on.
func (h *Handler) ChecksWait(r *web.Request) *web.Response {
	return set(r, "checks_wait", rules.MaxChecksWait, func(n int) error { return h.Engine.SetChecksWait(r, r.PathValue("project"), n) })
}

// Depth moves how much of its routes the project's tasks take unless one says so itself.
func (h *Handler) Depth(r *web.Request) *web.Response {
	form, err := r.Bind[struct {
		Value string `json:"value"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	switch err := h.Engine.SetDepth(r, r.PathValue("project"), process.Depth(form.Value)); {
	case errors.Is(err, nodes.ErrRefused):
		return web.Invalid("route_depth", sentence(err))
	case err != nil:
		return frame.Fail(err)
	}
	return web.Back()
}

// Access moves what the project's checks reach on this machine.
func (h *Handler) Access(r *web.Request) *web.Response {
	form, err := r.Bind[struct {
		Value string `json:"value"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	switch err := h.Engine.SetCheckAccess(r, r.PathValue("project"), nodes.Access(form.Value)); {
	case errors.Is(err, nodes.ErrRefused):
		return web.Invalid("check_access", sentence(err))
	case err != nil:
		return frame.Fail(err)
	}
	return web.Back()
}

// Conversations moves what the agent a person talks with remembers.
func (h *Handler) Conversations(r *web.Request) *web.Response {
	form, err := r.Bind[struct {
		Value string `json:"value"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	switch err := h.Engine.SetConversations(r, r.PathValue("project"), nodes.Conversations(form.Value)); {
	case errors.Is(err, nodes.ErrRefused):
		return web.Invalid("conversations", sentence(err))
	case err != nil:
		return frame.Fail(err)
	}
	return web.Back()
}

// SpokenLanguage and DocumentsLanguage choose the languages of the agents on this machine.
func (h *Handler) SpokenLanguage(r *web.Request) *web.Response {
	return h.language(r, "spoken_language", h.Engine.SetSpokenLanguage)
}

func (h *Handler) DocumentsLanguage(r *web.Request) *web.Response {
	return h.language(r, "documents_language", h.Engine.SetDocumentsLanguage)
}

func (h *Handler) language(r *web.Request, field string, to func(context.Context, string) error) *web.Response {
	form, err := r.Bind[struct {
		Value string `json:"value"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	switch err := to(r, form.Value); {
	case errors.Is(err, nodes.ErrRefused):
		return web.Invalid(field, sentence(err))
	case err != nil:
		return frame.Fail(err)
	}
	return web.Back()
}

// MachineParallel moves how many autopilot runs run at a time on this machine.
func (h *Handler) MachineParallel(r *web.Request) *web.Response {
	return set(r, "machine_parallel", rules.MaxMachineParallel, func(n int) error { return h.Engine.SetMachineParallel(r, n) })
}
