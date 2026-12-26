package settings

import (
	"cmp"
	"context"

	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
)

// HomeTools finds the versions of tools in the person's home folder and takes their choice for a
// project; lead.Leader does.
type HomeTools interface {
	FoundHomeTools(ctx context.Context, project string) ([]lead.HomeManager, error)
	ChooseHomeTool(ctx context.Context, project, manager, version string) error
}

type homeManager struct {
	Name     string   `json:"name"`
	Program  string   `json:"program"`
	Folder   string   `json:"folder"`
	Versions []string `json:"versions"`
	Chosen   string   `json:"chosen"`
	Problem  string   `json:"problem"`
}

type homeToolsAnswer struct {
	Managers []homeManager `json:"managers"`
	Error    string        `json:"error"`
}

func (h *Handler) noHomeTools() string {
	return cmp.Or(h.NoPlaces, "This Reel opens no tool of the home folder.")
}

// ReadHomeTools answers which versions lie in the home folder now. It reads the disk, so the page asks
// for it on its own.
func (h *Handler) ReadHomeTools(r *web.Request) *web.Response {
	id := r.PathValue("project")
	if err := h.Store.Read(r, func(tx nodes.Tx) error { _, err := tx.Project(id); return err }); err != nil {
		return frame.Fail(err)
	}
	out := homeToolsAnswer{Managers: []homeManager{}}
	if h.HomeTools == nil {
		out.Error = h.noHomeTools()
		return web.JSON(out)
	}
	found, err := h.HomeTools.FoundHomeTools(r, id)
	if err != nil {
		out.Error = plain(err)
	}
	for _, m := range found {
		// A manager that is not there and gave nothing is no row.
		if len(m.Versions) == 0 && m.Chosen == "" && m.Problem == "" {
			continue
		}
		out.Managers = append(out.Managers, homeManager{
			Name: m.Name, Program: m.Program, Folder: "~/" + m.Place, Versions: append([]string{}, m.Versions...), Chosen: m.Chosen, Problem: m.Problem,
		})
	}
	return web.JSON(out)
}

type homeToolForm struct {
	Manager string `json:"manager"`
	// Version is "" to allow none.
	Version string `json:"version"`
}

// ChooseHomeTool lets the project's runs read one version, or none, of a manager.
func (h *Handler) ChooseHomeTool(r *web.Request) *web.Response {
	form, err := r.Bind[homeToolForm]()
	if err != nil {
		return web.Fail(err)
	}
	if h.HomeTools == nil {
		return web.Invalid("action", h.noHomeTools())
	}
	return scriptsDone(h.HomeTools.ChooseHomeTool(r, r.PathValue("project"), form.Manager, form.Version))
}
