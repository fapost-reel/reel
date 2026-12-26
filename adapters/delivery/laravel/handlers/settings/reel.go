package settings

import (
	"context"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/domain/nodes"
)

// Copy is a copy of Reel's records.
type Copy struct {
	At   time.Time
	Size int64
}

type build struct {
	Commit  string    `json:"commit"`
	At      time.Time `json:"at"`
	Changed bool      `json:"changed"`
	// Version is what the program says of itself, "0.1.0+abc1234".
	Version string `json:"version"`
}

type work struct {
	Kind string `json:"kind"`
	// Project is the id, Name what the page calls it.
	Project string    `json:"project"`
	Name    string    `json:"name"`
	Task    string    `json:"task"`
	Run     string    `json:"run"`
	Stage   string    `json:"stage"`
	What    string    `json:"what"`
	Since   time.Time `json:"since"`
}

type shownCopy struct {
	At   time.Time `json:"at"`
	Size int64     `json:"size"`
}

// Stable is the stable Reel as next sees it.
type Stable struct {
	// Runs is false where it does not answer, and then nothing more is known.
	Runs  bool   `json:"runs"`
	Build string `json:"build"`
	// Version is what its program says of itself and Release its number where it is a release; both
	// are "" for a stable of an older build.
	Version string `json:"version"`
	Release string `json:"release"`
	// Address is where its page is served.
	Address string `json:"address"`
}

// reel is the section "Reel itself": which build runs, what a stop would cut off and the last copy
// of the records.
type reel struct {
	// Build is null for a build that carries no commit.
	Build *build `json:"build"`
	// InTheWay is empty when it is safe to stop.
	InTheWay []work `json:"inTheWay"`
	// Copy is null when there is none; Unread says why it cannot be told.
	Copy    *shownCopy `json:"copy"`
	Unread  string     `json:"unread"`
	Backups string     `json:"backups"`
	// Stable is null in stable itself.
	Stable *Stable `json:"stable"`
}

func (h *Handler) reel(ctx context.Context, projects []frame.Project, underWay []nodes.Work) reel {
	names := map[string]string{}
	for _, p := range projects {
		names[p.ID] = p.Name
	}
	out := reel{InTheWay: []work{}, Backups: h.Backups}
	for _, w := range underWay {
		out.InTheWay = append(out.InTheWay, work{Kind: string(w.Kind), Project: w.Project, Name: names[w.Project], Task: w.Task,
			Run: w.Run, Stage: w.Stage, What: w.What, Since: w.Since})
	}
	if b := h.Build; b != nil {
		out.Build = &build{Commit: b.Commit, At: b.At, Changed: b.Changed, Version: b.Version()}
	}
	if h.Stable != nil {
		stable := h.Stable(ctx)
		out.Stable = &stable
	}
	if h.LastCopy == nil {
		return out
	}
	switch c, ok, err := h.LastCopy(); {
	case err != nil:
		out.Unread = "The folder of the copies cannot be read: " + frame.Said(err)
	case ok:
		out.Copy = &shownCopy{At: c.At, Size: c.Size}
	}
	return out
}
