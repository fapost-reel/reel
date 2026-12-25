package settings

import (
	"context"
	"errors"
	"strings"
	"time"

	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
)

// Places finds where a project's checks can run and takes a person's yes to a container;
// lead.Leader does.
type Places interface {
	LookPlace(ctx context.Context, project string) (lead.PlaceView, error)
	AllowPlace(ctx context.Context, project, digest string) error
}

// placeShown is where the checks run, as the page shows it. Paths of the home folder begin with "~".
type placeShown struct {
	Choice string `json:"choice"`
	// Found is "none", "container", "other" for one Reel cannot run checks in yet, or "silent".
	Found     string     `json:"found"`
	Signs     string     `json:"signs"`
	Error     string     `json:"error"`
	Container *container `json:"container"`
	Shared    string     `json:"shared"`
	Trees     string     `json:"trees"`
	AllowedAt *time.Time `json:"allowedAt"`
	Changed   bool       `json:"changed"`
	Known     bool       `json:"known"`
	Closed    string     `json:"closed"`
	Tampered  []string   `json:"tampered"`
}

type container struct {
	Name    string  `json:"name"`
	User    string  `json:"user"`
	Folder  string  `json:"folder"`
	Running bool    `json:"running"`
	Socket  bool    `json:"socket"`
	Start   string  `json:"start"`
	Digest  string  `json:"digest"`
	Mounts  []mount `json:"mounts"`
}

type mount struct {
	Source string `json:"source"`
	Target string `json:"target"`
	Write  bool   `json:"write"`
	New    bool   `json:"new"`
}

// Place answers where the project's checks run. It asks Docker, so the page asks for it on its own.
func (h *Handler) Place(r *web.Request) *web.Response {
	id := r.PathValue("project")
	var project nodes.Project
	if err := h.Store.Read(r, func(tx nodes.Tx) (err error) {
		project, err = tx.Project(id)
		return err
	}); err != nil {
		return frame.Fail(err)
	}
	// What the database knows is told also where nothing can be looked for.
	read := lead.PlaceView{Choice: project.CheckPlace, Tampered: project.TamperedFiles()}
	if h.Places == nil {
		read.Problem = h.noPlaces()
	} else if looked, err := h.Places.LookPlace(r, id); err != nil {
		read.Problem = "Where the checks run could not be read: " + plain(err)
	} else {
		read = looked
	}
	out := placeShown{
		Choice: string(read.Choice), Found: "none", Signs: read.Signs, Error: h.homeless(read.Problem),
		Trees: h.homeless(read.Trees), Changed: read.Changed, Known: read.Known, Closed: read.Closed, Tampered: append([]string{}, read.Tampered...),
	}
	if !read.AllowedAt.IsZero() {
		out.AllowedAt = &read.AllowedAt
	}
	if c := read.Container; c != nil {
		out.Shared = h.homeless(c.Shares())
		start := "docker start " + c.Name
		if c.StackDir != "" {
			start = "docker compose up -d in " + h.homeless(c.StackDir)
		}
		shown := &container{Name: c.Name, User: c.User, Folder: c.Dir, Running: c.Running, Socket: c.Socket, Start: start, Digest: c.Digest(), Mounts: []mount{}}
		for _, m := range c.Mounts {
			shown.Mounts = append(shown.Mounts, mount{Source: h.homeless(m.Source), Target: m.Target, Write: m.Write, New: read.New[m.Target]})
		}
		out.Container, out.Found = shown, "container"
	}
	switch {
	case read.Signs != "":
		out.Found = "other"
	case read.Silent:
		out.Found = "silent"
	}
	return web.JSON(out)
}

// homeless writes the person's home folder as "~".
func (h *Handler) homeless(text string) string {
	if h.Home == "" || h.Home == "/" {
		return text
	}
	if rest, ok := strings.CutPrefix(text, h.Home); ok && (rest == "" || rest[0] == '/') {
		return "~" + rest
	}
	return text
}

func (h *Handler) noPlaces() string {
	if h.NoPlaces != "" {
		return h.NoPlaces
	}
	return "This Reel runs no checks in a container."
}

// AllowPlace is the yes to the container that was shown.
func (h *Handler) AllowPlace(r *web.Request) *web.Response {
	form, err := r.Bind[allowForm]()
	if err != nil {
		return web.Fail(err)
	}
	if h.Places == nil {
		return web.Invalid("action", h.noPlaces())
	}
	return scriptsDone(h.Places.AllowPlace(r, r.PathValue("project"), form.Digest))
}

type placeForm struct {
	// Value is "mac" for this Mac, "" to take every choice back.
	Value string `json:"value"`
}

// SetPlace moves the checks to this Mac or takes every choice back.
func (h *Handler) SetPlace(r *web.Request) *web.Response {
	form, err := r.Bind[placeForm]()
	if err != nil {
		return web.Fail(err)
	}
	return scriptsDone(h.Engine.SetCheckPlace(r, r.PathValue("project"), nodes.CheckPlace(form.Value)))
}

// Looked is the person's word that they have looked at the files that changed during a check.
func (h *Handler) Looked(r *web.Request) *web.Response {
	err := h.Engine.Looked(r, r.PathValue("project"))
	if errors.Is(err, nodes.ErrNotFound) {
		return frame.Fail(err)
	}
	return scriptsDone(err)
}
