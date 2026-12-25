package runs

import (
	"errors"
	"time"

	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
)

// changes is what changed around a paused run, or why nothing can be told.
type changes struct {
	Error string `json:"error"`
	// Stop is the pause it was asked of.
	Stop      int64     `json:"stop"`
	Main      mainSeen  `json:"main"`
	Same      namesSeen `json:"same"`
	Knowledge namesSeen `json:"knowledge"`
	Files     namesSeen `json:"files"`
}

type mainSeen struct {
	State string `json:"state"`
	// Commits is null where main was not compared, AsOf "" where nobody wrote down when it was fetched.
	Commits *int   `json:"commits"`
	AsOf    string `json:"asOf"`
}

type namesSeen struct {
	State string   `json:"state"`
	Names []string `json:"names"`
}

// Changes answers with what changed around a run while it is paused. It is a request of its own: the
// forge, git and the sandbox are asked, which takes seconds, and no button waits for it.
func (h *Handler) Changes(r *web.Request) *web.Response {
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
	if h.Machine == nil {
		return web.JSON(changes{Error: h.noMachine()})
	}
	seen, err := h.Machine.Changes(r, id)
	if err != nil {
		if !errors.Is(err, nodes.ErrRefused) {
			h.Log.Info("what changed around a run cannot be told", "run", id, "error", err)
		}
		return web.JSON(changes{Error: said(err)})
	}
	return web.JSON(shownChanges(seen))
}

func shownChanges(seen lead.Changes) changes {
	out := changes{Stop: seen.Stop, Main: mainSeen{State: string(seen.Main.State)}}
	if seen.Main.Compared {
		out.Main.Commits = &seen.Main.Commits
		if !seen.Main.At.IsZero() {
			out.Main.AsOf = seen.Main.At.Format(time.RFC3339)
		}
	}
	listed := func(l lead.Listed) namesSeen {
		if !l.Known {
			return namesSeen{State: "unknown", Names: []string{}}
		}
		return namesSeen{State: "known", Names: append([]string{}, l.Names...)}
	}
	out.Same, out.Knowledge = listed(seen.Same), listed(seen.Documents)
	// A run that changed no file has nothing to hold against main.
	if seen.Untouched {
		out.Same = namesSeen{State: "none", Names: []string{}}
	}
	out.Files = namesSeen{State: string(seen.Files), Names: append([]string{}, seen.Changed...)}
	return out
}
