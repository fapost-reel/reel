package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/fapost-reel/reel/domain/nodes"
)

// The commands the daemon takes from this program on its socket.

const projectsPath = "/projects"

type project struct {
	ID   string `json:"id,omitempty"`
	Path string `json:"path"`
}

// commands answers on the socket, with the engine the daemon made under its lock.
func commands(engine *atomic.Pointer[nodes.Engine]) http.Handler {
	// One at a time, so that two calls cannot both find a project missing.
	var adding sync.Mutex
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+projectsPath, func(w http.ResponseWriter, r *http.Request) {
		var in project
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
			reply(w, http.StatusBadRequest, err)
			return
		}
		adding.Lock()
		defer adding.Unlock()
		p, status, err := register(r.Context(), engine.Load(), in.Path)
		if err != nil {
			reply(w, status, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(project{p.ID, p.Path})
	})
	return mux
}

func reply(w http.ResponseWriter, status int, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

// register adds the repository at path, unless it is a project already under any of its names.
func register(ctx context.Context, engine *nodes.Engine, path string) (nodes.Project, int, error) {
	var none nodes.Project
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return none, http.StatusBadRequest, fmt.Errorf("%q is not an absolute, clean path", path)
	}
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return none, http.StatusBadRequest, fmt.Errorf("%s is not a directory", path)
	}
	// A folder, or a file in a worktree.
	if _, err := os.Stat(filepath.Join(path, ".git")); err != nil {
		return none, http.StatusBadRequest, fmt.Errorf("%s does not hold a git repository", path)
	}
	var known []nodes.Project
	err = engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		known, err = tx.Projects()
		return err
	})
	if err != nil {
		return none, http.StatusInternalServerError, err
	}
	if slices.ContainsFunc(known, func(p nodes.Project) bool {
		other, err := os.Stat(p.Path)
		return p.Path == path || err == nil && os.SameFile(info, other)
	}) {
		return none, http.StatusConflict, fmt.Errorf("%s is already a project", path)
	}
	p, err := engine.AddProject(ctx, path)
	if errors.Is(err, nodes.ErrRefused) {
		return none, http.StatusConflict, fmt.Errorf("%s cannot be added: the store refuses it", path)
	}
	if err != nil {
		return none, http.StatusInternalServerError, err
	}
	return p, http.StatusOK, nil
}
