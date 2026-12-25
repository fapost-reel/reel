// Package specs shows a project's specifications with their roadmaps. It changes nothing.
package specs

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
)

// Reader is what the leader gives of a project's specifications.
type Reader interface {
	ReadSpecs(ctx context.Context, project string) (lead.Specs, error)
}

type Handler struct {
	Store  nodes.Store
	Engine *nodes.Engine
	// Reader is nil where nothing is read, for the reason NoReader says.
	Reader   Reader
	NoReader string
	Now      func() time.Time
	Log      *slog.Logger

	// last is the latest reading of each project, so that a live message asks neither git nor the
	// forge.
	mu   sync.Mutex
	last map[string]kept
}

// kept is a reading; fetched says that its files are of a commit the forge gave.
type kept struct {
	read    lead.Specs
	fetched bool
}

// within bounds a request over all, in place of the framework's 30 s.
const within = 2 * time.Minute

type item struct {
	Handle  string   `json:"handle"`
	Title   string   `json:"title"`
	Goal    string   `json:"goal"`
	Task    string   `json:"task"`
	After   []string `json:"after"`
	Wave    int      `json:"wave"`
	Checked bool     `json:"checked"`
	Done    bool     `json:"done"`
	Fog     bool     `json:"fog"`
	Next    string   `json:"next"`
	There   bool     `json:"there"`
	// Unreadable says why the state of a task that is there cannot be read.
	Unreadable string `json:"unreadable"`
	Status     string `json:"status"`
	Started    bool   `json:"started"`
	Paused     bool   `json:"paused"`
	Autopilot  string `json:"autopilot"`
	Answered   bool   `json:"answered"`
	Run        string `json:"run"`
}

type phase struct {
	Phase int    `json:"phase"`
	Title string `json:"title"`
	Done  int    `json:"done"`
	Total int    `json:"total"`
	Filed int    `json:"filed"`
	Fog   int    `json:"fog"`
	Items []item `json:"items"`
}

type wave struct {
	Number int    `json:"number"`
	State  string `json:"state"`
}

type problem struct {
	Wave  int    `json:"wave"`
	Why   string `json:"why"`
	Entry string `json:"entry"`
}

type spec struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Summary string `json:"summary"`
	// Broken says why the specification cannot be shown, "" when it can.
	Broken   string    `json:"broken"`
	Text     string    `json:"text"`
	HasText  bool      `json:"hasText"`
	Epic     bool      `json:"epic"`
	HasWaves bool      `json:"hasWaves"`
	Waves    []wave    `json:"waves"`
	Problems []problem `json:"problems"`
	Phases   []phase   `json:"phases"`
}

type answer struct {
	// Error says why nothing could be read.
	Error  string `json:"error"`
	Stale  bool   `json:"stale"`
	Why    string `json:"why"`
	Commit string `json:"commit"`
	Specs  []spec `json:"specs"`
}

// Show is the page. The specifications come after it: reading them asks git and the forge.
func (h *Handler) Show(r *web.Request) *web.Response {
	var f frame.Frame
	if err := h.Store.Read(r, func(tx nodes.Tx) (err error) {
		f, err = frame.Load(tx, r.PathValue("project"), h.Now())
		return err
	}); err != nil {
		return frame.Fail(err)
	}
	return inertia.Render("Specs", f.Props())
}

// Documents answers with the specifications of the main branch. With "live" the latest reading of
// the branch is kept and only what the tasks' files and Reel's records say is read anew.
func (h *Handler) Documents(r *web.Request) *web.Response {
	project := r.PathValue("project")
	if err := h.Store.Read(r, func(tx nodes.Tx) error {
		_, err := tx.Project(project)
		return err
	}); err != nil {
		return frame.Fail(err)
	}
	out := answer{Specs: []spec{}}
	if h.Reader == nil {
		out.Error = cmp.Or(h.NoReader, "This Reel reads no specifications.")
		return web.JSON(out)
	}
	ctx, cancel := context.WithTimeout(r, within)
	defer cancel()
	read, specs, err := h.read(ctx, project, r.URL.Query().Get("live") != "")
	if err != nil {
		h.Log.Warn("the specifications cannot be read", "project", project, "error", err)
		out.Error = plain(err)
		return web.JSON(out)
	}
	out.Stale, out.Commit = read.Stale, read.Commit
	if read.Why != "" {
		out.Why = plain(errors.New(read.Why))
	}
	for _, s := range specs {
		out.Specs = append(out.Specs, shown(s))
	}
	return web.JSON(out)
}

func (h *Handler) read(ctx context.Context, project string, live bool) (lead.Specs, []nodes.Spec, error) {
	h.mu.Lock()
	last, ok := h.last[project]
	h.mu.Unlock()
	read := last.read
	if !live || !ok {
		got, err := h.Reader.ReadSpecs(ctx, project)
		if err != nil {
			return got, nil, err
		}
		read = h.keep(project, got)
	}
	specs, err := h.Engine.Specs(ctx, project, read.Files)
	return read, specs, err
}

// keep keeps a reading for the live messages and returns what the page is given: a silent forge
// leaves what it gave last, which is newer than what the checkout knows.
func (h *Handler) keep(project string, got lead.Specs) lead.Specs {
	h.mu.Lock()
	defer h.mu.Unlock()
	fetched := !got.Stale
	if last := h.last[project]; got.Stale && last.fetched {
		got.Commit, got.Files, fetched = last.read.Commit, last.read.Files, true
	}
	if h.last == nil {
		h.last = map[string]kept{}
	}
	h.last[project] = kept{got, fetched}
	return got
}

// text is what the answer can hold: bytes that are no text are replaced.
func text(s string) string { return strings.ToValidUTF8(s, "\uFFFD") }

func shown(s nodes.Spec) spec {
	out := spec{ID: s.ID, Title: cmp.Or(text(s.Title), s.ID), Summary: text(s.Summary), Broken: s.Broken,
		Text: text(string(s.Spec)), HasText: s.Spec != nil, Epic: s.Epic, HasWaves: s.HasWaves,
		Waves: []wave{}, Problems: []problem{}, Phases: []phase{}}
	switch {
	case out.Broken != "":
		out.Broken = text(out.Broken)
	case s.Spec == nil && s.Roadmap == nil:
		out.Broken = "No spec.md and no roadmap.md."
	case s.Spec == nil:
		out.Broken = "No spec.md."
	case s.Roadmap == nil:
		out.Broken = "No roadmap.md."
	}
	for _, w := range s.Waves {
		out.Waves = append(out.Waves, wave{w.Number, w.State})
	}
	for _, p := range s.Problems {
		out.Problems = append(out.Problems, problem{p.Wave, p.Why, text(p.Entry)})
	}
	for _, p := range s.Phases {
		shownPhase := phase{Phase: p.Phase, Title: text(strings.TrimSpace(p.Title)), Done: p.Done, Total: p.Total, Filed: p.Filed, Fog: p.Fog, Items: []item{}}
		for _, i := range p.Items {
			after := []string{}
			for _, name := range i.After {
				after = append(after, text(name))
			}
			shownPhase.Items = append(shownPhase.Items, item{Handle: i.Handle, Title: text(i.Title), Goal: text(i.Goal), Task: i.Task, After: after,
				Wave: i.Wave, Checked: i.Checked, Done: i.Done, Fog: i.Fog, Next: i.Next, There: i.Standing.There, Unreadable: text(i.Standing.Unreadable), Status: i.Standing.Status,
				Started: i.Standing.Started, Paused: i.Standing.Paused, Autopilot: i.Standing.Autopilot, Answered: i.Standing.Answered, Run: string(i.Run)})
		}
		out.Phases = append(out.Phases, shownPhase)
	}
	return out
}

// plain is an error as a person reads it, with no known kind of key in it.
func plain(err error) string {
	words := strings.ReplaceAll(err.Error(), "ship: ", "")
	// Before the words are cut: half a key would not be known for one.
	return frame.Said(errors.New(string(artifacts.Redact([]byte(words)))))
}
