// Package runs is the page of a project's runs: the list, the route of one run, a node and the
// journal.
package runs

import (
	"context"
	"log/slog"
	"net/url"
	"strconv"
	"sync"
	"time"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/nodes"
)

// afterHeader carries the cursor of a page that asks what came since.
const afterHeader = "X-Reel-After"

type Handler struct {
	Store   nodes.Store
	Content nodes.Content
	Log     *slog.Logger
	Now     func() time.Time
	Engine  *nodes.Engine
	// Machine starts runs; nil when this Reel starts none, and NoRuns says why.
	NoRuns  string
	Machine Machine

	// One start at a time, so that of two presses the second is told of the run the first made,
	// and one action on a run at a time.
	starting, acting sync.Mutex
}

// Home leads to the first project, or says how to add one.
func (h *Handler) Home(r *web.Request) *web.Response {
	var projects []frame.Project
	if err := h.Store.Read(r, func(tx nodes.Tx) (err error) {
		projects, err = frame.Projects(tx)
		return err
	}); err != nil {
		return frame.Fail(err)
	}
	if len(projects) == 0 {
		return inertia.Render("Empty")
	}
	r.Session().Reflash()
	return web.Redirect("/projects/" + projects[0].ID)
}

// Show is a project's page with the run of the address. A project's address without one leads to
// its newest run, and shows the page without a run while there is none.
func (h *Handler) Show(r *web.Request) *web.Response {
	after, _ := strconv.ParseInt(r.Header.Get(afterHeader), 10, 64)
	query := r.URL.Query()
	before, _ := strconv.ParseInt(query.Get("before"), 10, 64)
	ask := ask{
		project: r.PathValue("project"), run: r.PathValue("run"), node: query.Get("node"),
		after: max(after, 0), before: max(before, 0),
	}
	// One read, so that the data of the page and its cursor are of one moment: an event is either
	// in the data or after the cursor.
	var s snapshot
	if err := h.Store.Read(r, func(tx nodes.Tx) (err error) {
		s, err = h.load(tx, ask)
		return err
	}); err != nil {
		return frame.Fail(err)
	}
	// A project's address leads to the newest run's own, so that the page goes on asking for the
	// run it shows when a newer one starts.
	if s.newest != "" {
		to := "/projects/" + url.PathEscape(ask.project) + "/runs/" + url.PathEscape(s.newest)
		if r.URL.RawQuery != "" {
			to += "?" + r.URL.RawQuery
		}
		// A refusal on its way back passes through here, and must reach the page it leads to.
		r.Session().Reflash()
		return web.Redirect(to)
	}
	// Asked after the snapshot: a request recorded in between is in the journal after the cursor,
	// so the page asks again and hears of it from there too.
	if s.run != nil && !nodes.RunStatus(s.run.Status).Finished() {
		requested, err := h.Engine.CancelRequested(r, s.run.ID)
		if err != nil {
			return frame.Fail(err)
		}
		s.run.Cancelling = requested
	}
	// The address of the pull request and what it does to the version are in what the run sent, a file
	// read after the snapshot. A question without it still says which commit it is about, and leaves
	// the version as not known.
	if s.run != nil && s.run.Asked != nil && s.sent != "" {
		content, err := h.Content.Get(r, s.sent)
		var pull artifacts.PullRequestContent
		if err == nil {
			pull, err = artifacts.ParsePullRequest(content)
		}
		if err != nil {
			h.Log.Warn("what a run sent cannot be read", "run", s.run.ID, "error", err)
		}
		s.run.Asked.Number, s.run.Asked.URL, s.run.Asked.Version = pull.Number, pull.URL, Version(pull.Version)
		// What was sent says nothing of a later commit: a raise that only that one may make is not known.
		if s.run.Asked.held && !pull.Version.Holds() {
			s.run.Asked.Version = Version{}
		}
	}
	props := s.frame.Props()
	props["run"], props["journal"] = s.run, s.journal
	// The files are read only when the answer carries what is made of them.
	props["node"] = inertia.Lazy(func(ctx context.Context) (*Node, error) { return h.withTexts(ctx, s.node), nil })
	props["waiting"] = inertia.Lazy(func(ctx context.Context) (*Waiting, error) { return h.withContent(ctx, s.waiting), nil })
	return inertia.Render("Project", props)
}
