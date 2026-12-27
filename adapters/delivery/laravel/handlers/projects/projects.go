// Package projects is the page of all projects, and takes the folders a person adds as projects.
package projects

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/domain/nodes"
)

type Handler struct {
	Store  nodes.Store
	Engine *nodes.Engine
	// Home is the person's home directory.
	Home string
	// Folders opens the window that chooses a folder; nil where there is none.
	Folders Folders
	// Stop ends when the daemon stops, and the window with it.
	Stop context.Context
	Log  *slog.Logger
	Now  func() time.Time

	// reading are the folders being read, by project.
	reading reading
	// choosing holds while a window is open.
	choosing sync.Mutex
	// One at a time, so that two requests cannot both find a project missing.
	adding sync.Mutex
}

type form struct {
	Path string `json:"path"`
}

// refusal says why a folder is no project of Reel's to add.
type refusal string

func (r refusal) Error() string { return string(r) }

// Add registers the repository in a folder and leads to its settings, so that they are set first.
func (h *Handler) Add(r *web.Request) *web.Response {
	in, err := r.Bind[form]()
	if err != nil {
		return web.Fail(err)
	}
	p, err := h.register(r, in.Path)
	var why refusal
	switch {
	case errors.As(err, &why):
		return web.Invalid("path", why.Error())
	case err != nil:
		return frame.Fail(err)
	}
	return web.Redirect("/projects/" + p.ID + "/settings")
}

// Disconnect takes a project out of Reel, or says what of it goes on yet. Its folder is not touched.
func (h *Handler) Disconnect(r *web.Request) *web.Response {
	err := h.Engine.DisconnectProject(r, r.PathValue("project"))
	if errors.Is(err, nodes.ErrRefused) {
		return web.Invalid("action", frame.Said(err))
	}
	if err != nil {
		return frame.Fail(err)
	}
	return web.Redirect("/")
}

// register adds the repository at path, unless it is a project already under any of its names.
func (h *Handler) register(ctx context.Context, path string) (nodes.Project, error) {
	var none nodes.Project
	refuse := func(format string, args ...any) (nodes.Project, error) {
		return none, refusal(fmt.Sprintf(format, args...))
	}
	if rest, ok := strings.CutPrefix(path, "~/"); ok && h.Home != "" {
		path = filepath.Join(h.Home, rest)
	}
	if !filepath.IsAbs(path) {
		return refuse("Give the whole path of the folder, such as /Users/you/code/app or ~/code/app.")
	}
	path = filepath.Clean(path)
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return refuse("%s is not a folder. Check the path.", path)
	}
	// A worktree has a file there, and Reel works only in a repository of its own.
	if git, err := os.Stat(filepath.Join(path, ".git")); err != nil || !git.IsDir() {
		return refuse("%s is not a git repository of its own. Give the main folder of one.", path)
	}

	h.adding.Lock()
	defer h.adding.Unlock()
	var known []nodes.Project
	if err := h.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		known, err = tx.Projects()
		return err
	}); err != nil {
		return none, err
	}
	if slices.ContainsFunc(known, func(p nodes.Project) bool {
		other, err := os.Stat(p.Path)
		return p.Path == path || err == nil && os.SameFile(info, other)
	}) {
		return refuse("%s is already a project. Choose it in the list of projects.", path)
	}
	p, err := h.Engine.AddProject(ctx, path)
	if errors.Is(err, nodes.ErrElsewhere) {
		return refuse("%s", frame.Said(err))
	}
	if errors.Is(err, nodes.ErrRefused) {
		return refuse("%s cannot be added.", path)
	}
	return p, err
}
