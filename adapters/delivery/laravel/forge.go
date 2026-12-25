package laravel

import (
	"context"
	"strings"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/domain/nodes"
)

// forgeProp is what a project's forge calls itself and its things, and the program that signs in.
type forgeProp struct {
	Service string `json:"service"`
	Request string `json:"request"`
	Tool    string `json:"tool"`
}

// forgeWords shares those words with every page of a project. They are asked for only when a page
// is rendered with them: a partial reload, such as a live refresh, starts no program.
func forgeWords(d Deps) func(*web.Request) (inertia.Props, error) {
	return func(r *web.Request) (inertia.Props, error) {
		id := r.PathValue("project")
		if d.Words == nil || id == "" {
			return nil, nil
		}
		var p nodes.Project
		// The words are no reason for a page to fail: what is wrong with the project the page says itself.
		if err := d.Store.Read(r, func(tx nodes.Tx) (err error) {
			p, err = tx.Project(id)
			return err
		}); err != nil {
			return nil, nil
		}
		return inertia.Props{"forge": inertia.Lazy(func(ctx context.Context) (forgeProp, error) {
			w := frame.Words(ctx, d.Words, p.Path)
			tool, _, _ := strings.Cut(w.SignIn, " ")
			return forgeProp{Service: w.Service, Request: w.Request, Tool: tool}, nil
		})}, nil
	}
}
