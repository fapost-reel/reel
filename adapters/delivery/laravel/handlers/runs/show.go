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
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/queue"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/tracker"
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
	// Issues reads an issue of the project's tracker into the form of a new task; nil leaves that
	// out. Stop ends when the daemon stops, and a reading with it.
	Issues tracker.Reader
	// Scripts runs a script of a merge when a person presses for it; nil where Reel runs none.
	Scripts Scripts
	Stop    context.Context
	// Talks are the conversations about steps; nil where this Reel holds none, and NoRuns says why.
	// Full says why no further terminal can be opened, "" when one can.
	Talks Talks
	Full  func() string
	// Words are those of the forge of a checkout's origin; nil where there is none.
	Words func(ctx context.Context, root string) forge.Words

	// One reading of an issue at a time.
	reading sync.Mutex
	// One start at a time, so that of two presses the second is told of the run the first made,
	// and one action on a run at a time.
	starting, acting sync.Mutex
}

// Close waits for the reading of an issue in flight to write its end, and lets no further one start:
// the store is closed next.
func (h *Handler) Close() { h.reading.Lock() }

// request is what the forge of the project's origin calls a pull request, for a sentence a person reads.
func (h *Handler) request(r *web.Request) string {
	const unknown = "pull request"
	if h.Words == nil {
		return unknown
	}
	var p nodes.Project
	if err := h.Store.Read(r, func(tx nodes.Tx) (err error) {
		p, err = tx.Project(r.PathValue("project"))
		return err
	}); err != nil {
		return unknown
	}
	return frame.Words(r, h.Words, p.Path).Request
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
		// With no attempt at work nothing is being stopped: the outcome of the last one is unknown.
		s.run.Cancelling = requested && s.run.working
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
	props["journal"] = inertia.Lazy(func(ctx context.Context) (Journal, error) { return h.withFailed(ctx, s.journal), nil })
	if s.run == nil {
		// Jig's files, so read after the snapshot like every file.
		props["first"] = inertia.Lazy(func(ctx context.Context) (firstRun, error) { return h.firstRun(ctx, s.frame.Project), nil })
	}
	// The files are read only when the answer carries what is made of them.
	props["run"] = inertia.Lazy(func(ctx context.Context) (*Run, error) {
		return h.withOutputs(ctx, h.withCriteria(ctx, s.run, s.criteria)), nil
	})
	props["node"] = inertia.Lazy(func(ctx context.Context) (*Node, error) {
		return h.withDiscuss(ctx, ask.project, ask.run, s.task, h.withTexts(ctx, s.node)), nil
	})
	props["talk"] = inertia.Lazy(func(ctx context.Context) (*Talk, error) { return h.withTalk(ctx, ask.run, s.talk), nil })
	props["waiting"] = inertia.Lazy(func(ctx context.Context) (*Waiting, error) { return h.withContent(ctx, s.waiting), nil })
	props["issue"] = inertia.Lazy(func(ctx context.Context) (*issueProp, error) { return h.issueOf(ctx, s.issue, s.card), nil })
	// The block that asks for the yes, only when a check of the issue says it is missing.
	props["tracker"] = inertia.Optional(func(ctx context.Context) (trackerProp, error) {
		project, _, err := h.projectOf(ctx, ask.project)
		if err != nil {
			return trackerProp{}, err
		}
		return h.trackerOf(ctx, project).trackerProp, nil
	})
	return inertia.Render("Project", props)
}

// firstRun is what a project without runs shows in their place.
type firstRun struct {
	Queue queue.View `json:"queue"`
	// Why says why the next task of the queue cannot be started by hand now, "" when it can.
	Why string `json:"why"`
}

func (h *Handler) firstRun(ctx context.Context, project frame.Project) firstRun {
	out := firstRun{Queue: queue.Read(ctx, h.Engine, h.Log, project)}
	switch {
	case out.Queue.Next == "":
	case h.Machine == nil:
		out.Why = h.noMachine()
	default:
		why := h.whyNot(ctx, nodes.Project{ID: project.ID, Path: project.Path}, nil)
		for _, i := range out.Queue.Items {
			if i.ID == out.Queue.Next {
				out.Why = why(i.ID, process.Class(i.Class))
			}
		}
	}
	return out
}

// withCriteria reads the criteria of the run. A file that cannot be read says so in their place.
func (h *Handler) withCriteria(ctx context.Context, run *Run, digest string) *Run {
	if run == nil || digest == "" {
		return run
	}
	content, err := h.Content.Get(ctx, digest)
	if err != nil {
		h.Log.Warn("the criteria of a run cannot be read", "run", run.ID, "digest", digest, "error", err)
		run.Criteria.Error = "The criteria cannot be read: their file was changed or removed outside Reel. Put Reel's data folder back as it was, then load the page again."
		return run
	}
	run.Criteria.Items = append(run.Criteria.Items, artifacts.Criteria(content)...)
	// A brief that states none is no source of any.
	if run.Criteria.Source == "brief" && len(run.Criteria.Items) == 0 {
		run.Criteria.Source = ""
	}
	return run
}
