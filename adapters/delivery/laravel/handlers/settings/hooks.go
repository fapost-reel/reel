package settings

import (
	"context"
	"errors"
	"time"

	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
)

// Scripts reads a project's scripts that run at a moment of a run and takes a person's yes to them;
// lead.Leader does.
type Scripts interface {
	ReadScripts(ctx context.Context, project string) (lead.ProjectScripts, error)
	AllowScripts(ctx context.Context, project, digest string) error
}

type scriptsShown struct {
	Found   bool   `json:"found"`
	Problem string `json:"problem"`
	Digest  string `json:"digest"`
	// Allowed says that this very text is the one the person allowed, last at AllowedAt.
	Allowed   bool           `json:"allowed"`
	AllowedAt *time.Time     `json:"allowedAt"`
	Scripts   []listedScript `json:"scripts"`
	Files     []scriptFile   `json:"files"`
}

type listedScript struct {
	Moment    string `json:"moment"`
	Path      string `json:"path"`
	TimeoutMs int64  `json:"timeoutMs"`
	Ask       bool   `json:"ask"`
}

type scriptFile struct {
	Path string `json:"path"`
	Text string `json:"text"`
}

type scriptsAnswer struct {
	Scripts *scriptsShown `json:"scripts"`
	// Standing says that a yes stands, to whatever text: it can be taken back also when the branch
	// holds another one or cannot be read.
	Standing bool   `json:"standing"`
	Error    string `json:"error"`
}

func (h *Handler) noScripts() string {
	if h.NoScripts != "" {
		return h.NoScripts
	}
	return "This Reel runs no script of a project."
}

// ReadScripts answers what the default branch declares. It asks the forge, so the page asks for it on
// its own.
func (h *Handler) ReadScripts(r *web.Request) *web.Response {
	if h.Scripts == nil {
		return web.JSON(scriptsAnswer{Error: h.noScripts()})
	}
	id := r.PathValue("project")
	var project nodes.Project
	if err := h.Store.Read(r, func(tx nodes.Tx) (err error) {
		project, err = tx.Project(id)
		return err
	}); err != nil {
		return frame.Fail(err)
	}
	standing := project.ScriptsDigest != ""
	read, err := h.Scripts.ReadScripts(r, id)
	if err != nil {
		return web.JSON(scriptsAnswer{Standing: standing, Error: plain(err)})
	}
	out := &scriptsShown{Found: read.Found, Problem: read.Problem, Digest: read.Set.Digest, Scripts: []listedScript{}, Files: []scriptFile{}}
	for _, s := range read.Set.Hooks {
		out.Scripts = append(out.Scripts, listedScript{Moment: s.Moment, Path: s.Run, TimeoutMs: s.Timeout.Milliseconds(), Ask: s.Ask})
	}
	for _, f := range read.Set.Files {
		out.Files = append(out.Files, scriptFile{Path: f.Path, Text: string(f.Content)})
	}
	if out.Allowed = read.Found && read.Problem == "" && project.ScriptsDigest == read.Set.Digest; out.Allowed {
		at, err := h.Engine.ScriptsAllowedAt(r, id)
		if err != nil {
			return frame.Fail(err)
		}
		out.AllowedAt = &at
	}
	return web.JSON(scriptsAnswer{Scripts: out, Standing: standing})
}

type allowForm struct {
	// Digest names the text the page showed.
	Digest string `json:"digest"`
}

// AllowScripts is the yes to the text that was shown.
func (h *Handler) AllowScripts(r *web.Request) *web.Response {
	form, err := r.Bind[allowForm]()
	if err != nil {
		return web.Fail(err)
	}
	if h.Scripts == nil {
		return web.Invalid("action", h.noScripts())
	}
	return scriptsDone(h.Scripts.AllowScripts(r, r.PathValue("project"), form.Digest))
}

// ScriptsOff takes the yes back.
func (h *Handler) ScriptsOff(r *web.Request) *web.Response {
	return scriptsDone(h.Engine.TurnScriptsOff(r, r.PathValue("project")))
}

func scriptsDone(err error) *web.Response {
	switch {
	case errors.Is(err, nodes.ErrNotFound):
		return frame.Fail(err)
	case err != nil:
		return web.Invalid("action", "Nothing was done. "+plain(err))
	}
	return web.Back()
}
