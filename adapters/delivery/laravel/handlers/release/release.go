// Package release shows what a project's next release holds, and plans it.
package release

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
)

// Leader reads a project's next release and changes its plan.
type Leader interface {
	ReadRelease(ctx context.Context, project string, known *lead.Release, prefix *string) (lead.Release, error)
	PlanRelease(ctx context.Context, project string, chosen []string) error
	ChangeRelease(ctx context.Context, project, task string, wait bool, revision int64) error
	DropRelease(ctx context.Context, project, task string, revision int64) error
	PrepareRelease(ctx context.Context, project string, ask lead.ReleaseAsk, hold func() func()) (nodes.Run, error)
	AddToNotes(ctx context.Context, project, run string, hold func() func()) (nodes.Run, error)
	RulesToCorrect(ctx context.Context, project, run string) ([]lead.ReleaseChoice, error)
	CorrectRules(ctx context.Context, project, run string, answers map[string]string, hold func() func()) (nodes.Run, error)
	ReleaseStart(ctx context.Context, project string, prefix *string, from string) (lead.ReleaseStart, error)
}

type Handler struct {
	Store nodes.Store
	// Leader is nil where nothing is read, for the reason NoLeader says.
	Leader   Leader
	NoLeader string
	// Acts holds off starts and filings while a plan changes.
	Acts *acts.Acts
	Now  func() time.Time
	Log  *slog.Logger

	// last is what was last read of each project's branch, for a live message and for a forge that
	// stops answering.
	mu   sync.Mutex
	last map[choice]kept
}

// choice is what a reading is of: a project and, where its tags have several prefixes, the one the
// person chose.
type choice struct {
	project string
	chosen  bool
	prefix  string
}

// kept is the last reading of the branch, zero when there was none, and why the latest asking brought
// nothing newer, "" when it did.
type kept struct {
	read lead.Release
	why  string
}

// within bounds a request over all, in place of the framework's 30 s.
const within = 2 * time.Minute

type tag struct {
	Name   string    `json:"name"`
	Number string    `json:"number"`
	At     time.Time `json:"at"`
}

type change struct {
	Commit  string    `json:"commit"`
	Title   string    `json:"title"`
	Request int       `json:"request"`
	Task    string    `json:"task"`
	At      time.Time `json:"at"`
}

type task struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Priority string   `json:"priority"`
	Place    int      `json:"place"`
	Queued   bool     `json:"queued"`
	Started  bool     `json:"started"`
	Hold     string   `json:"hold"`
	Run      string   `json:"run"`
	Mode     string   `json:"mode"`
	After    []string `json:"after"`
	// State is that of the release's wait for it, "" for a task it does not wait for.
	State string `json:"state"`
}

type plan struct {
	Task   string   `json:"task"`
	Chosen int      `json:"chosen"`
	Waits  []task   `json:"waits"`
	Others []string `json:"others"`
	// Started says that the release is under way, Left that it is out of the queue and not given up.
	Started bool `json:"started"`
	Left    bool `json:"left"`
}

type answer struct {
	// Error says why nothing could be read, Why why the default branch was not.
	Error string `json:"error"`
	Why   string `json:"why"`
	// Stale says that the branch below is as it was read before.
	Stale  bool   `json:"stale"`
	Commit string `json:"commit"`
	// Released is the commit that brought the last release, "" when there is none, and Tag its tag
	// where it has one.
	Released string `json:"released"`
	Tag      *tag   `json:"tag"`
	// Recorded says that the last release is one Reel merged: Released may then be "", where nothing
	// shows which commit it is.
	Recorded bool `json:"recorded"`
	// Untagged says that the last release is merged and not tagged: Tag is then that of the one before.
	Untagged bool `json:"untagged"`
	// Described says that the branch tells what the last release's notes cover.
	Described bool     `json:"described"`
	Prefixes  []string `json:"prefixes"`
	Changes   []change `json:"changes"`
	Plan      *plan    `json:"plan"`
	Queue     []task   `json:"queue"`
	// Revision is the queue's, which a change of the plan answers with; Next the name a plan would have.
	Revision   int64  `json:"revision"`
	Next       string `json:"next"`
	QueueError string `json:"queueError"`
	// Run prepares the release or has sent it, null where none does; Held is the hold on Reel's own
	// merges, null without one.
	Run  *run  `json:"run"`
	Held *held `json:"held"`
	// Failed is the last run of the planned release, where that one failed.
	Failed *failed `json:"failed"`
}

// Show is the page. What the release holds comes after it: reading it asks git and the forge.
func (h *Handler) Show(r *web.Request) *web.Response {
	var f frame.Frame
	if err := h.Store.Read(r, func(tx nodes.Tx) (err error) {
		f, err = frame.Load(tx, r.PathValue("project"), h.Now())
		return err
	}); err != nil {
		return frame.Fail(err)
	}
	return inertia.Render("Release", f.Props())
}

// Read answers with what the next release holds. With "live" the branch as it was last read is kept,
// with the tasks of its changes, and only the queue and the tasks' files are read anew. "prefix"
// chooses among tags of several prefixes.
func (h *Handler) Read(r *web.Request) *web.Response {
	project := r.PathValue("project")
	if err := h.Store.Read(r, func(tx nodes.Tx) error {
		_, err := tx.Project(project)
		return err
	}); err != nil {
		return frame.Fail(err)
	}
	out := answer{Prefixes: []string{}, Changes: []change{}, Queue: []task{}}
	if h.Leader == nil {
		out.Error = cmp.Or(h.NoLeader, "This Reel reads no releases.")
		return web.JSON(out)
	}
	ctx, cancel := context.WithTimeout(r, within)
	defer cancel()
	query := r.URL.Query()
	of := choice{project: project, chosen: query.Has("prefix"), prefix: query.Get("prefix")}
	read, stale, err := h.read(ctx, of, query.Get("live") != "")
	if err != nil {
		h.Log.Warn("the release cannot be read", "project", project, "error", err)
		out.Error = plain(err)
		return web.JSON(out)
	}
	since := read.Since
	out.Stale, out.Commit, out.Released, out.Described, out.Untagged = stale, since.Tip, since.Release, since.Through != "", since.Untagged
	out.Recorded = since.Recorded
	if read.Why != "" {
		out.Why = plain(errors.New(read.Why))
	}
	if since.Tag.Name != "" {
		out.Tag = &tag{since.Tag.Name, since.Tag.Number, since.Tagged}
	}
	out.Prefixes = append(out.Prefixes, since.Prefixes...)
	for _, c := range read.Changes {
		out.Changes = append(out.Changes, change{c.Commit, c.Title, c.Request, c.Task, c.At})
	}
	if p := read.Plan; p != nil {
		out.Plan = &plan{Task: p.Task, Chosen: p.Chosen, Waits: []task{}, Others: append([]string{}, p.Others...), Started: p.Started, Left: p.Left}
		for _, w := range p.Waits {
			out.Plan.Waits = append(out.Plan.Waits, shown(w.ReleaseTask, w.State))
		}
	}
	out.Revision, out.Next = read.Revision, read.Next
	for _, t := range read.Queue {
		out.Queue = append(out.Queue, shown(t, ""))
	}
	if read.QueueErr != nil {
		out.QueueError = "The queue cannot be read. " + plain(read.QueueErr)
	}
	if read.Held != nil {
		out.Held = &held{read.Held.Until}
	}
	if f := read.Failed; f != nil {
		out.Failed = &failed{f.ID, said(f.Reason)}
	}
	if read.Run != nil {
		var err error
		if out.Run, err = h.runShown(ctx, read.Run); err != nil {
			return frame.Fail(err)
		}
	}
	return web.JSON(out)
}

// read takes the branch from the leader, or from what was read before: for a live message, which
// asks the forge nothing whatever it said, and where the forge no longer answers. A branch that was
// read before is then stale.
func (h *Handler) read(ctx context.Context, of choice, live bool) (lead.Release, bool, error) {
	var prefix *string
	if of.chosen {
		prefix = &of.prefix
	}
	h.mu.Lock()
	last, ok := h.last[of]
	h.mu.Unlock()
	var got lead.Release
	var err error
	if !live || !ok {
		if got, err = h.Leader.ReadRelease(ctx, of.project, nil, prefix); err != nil {
			return got, false, err
		}
		if got.Why == "" {
			h.keep(of, kept{read: got}, got.Since.Prefixes)
			return got, false, nil
		}
		// The branch read before stays; with none there is only why.
		last.why = got.Why
		h.keep(of, last, last.read.Since.Prefixes)
		if last.read.Since.Tip == "" {
			return got, false, nil
		}
	}
	got, err = h.Leader.ReadRelease(ctx, of.project, &last.read, prefix)
	got.Why = last.why
	return got, last.why != "" && last.read.Since.Tip != "", err
}

// keep holds a reading for the next live message. A chosen prefix comes from the address: it is held
// only when some tag has it.
func (h *Handler) keep(of choice, last kept, prefixes []string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if of.chosen && !slices.Contains(prefixes, of.prefix) && !slices.Contains(h.last[choice{project: of.project}].read.Since.Prefixes, of.prefix) {
		return
	}
	if h.last == nil {
		h.last = map[choice]kept{}
	}
	h.last[of] = last
}

func shown(t lead.ReleaseTask, state string) task {
	return task{ID: t.ID, Title: t.Title, Priority: t.Priority, Place: t.Place, Queued: t.Queued, Started: t.Started,
		Hold: string(t.Hold), Run: t.Run, Mode: string(t.Mode), After: append([]string{}, t.After...), State: state}
}

type planForm struct {
	Tasks []string `json:"tasks"`
}

type changeForm struct {
	Task string `json:"task"`
	Wait bool   `json:"wait"`
	// Revision is the one the page read; a change without it is refused.
	Revision *int64 `json:"revision"`
}

const noRevision = "Nothing was changed: the page did not say which queue it read. Reload the page."

// Plan files the task of the next release, which waits for what was chosen.
func (h *Handler) Plan(r *web.Request) *web.Response {
	form, err := r.Bind[planForm]()
	if err != nil {
		return web.Fail(err)
	}
	return h.write(r, func(project string) error { return h.Leader.PlanRelease(r, project, form.Tasks) })
}

// Wait has the planned release wait for a task, or no longer.
func (h *Handler) Wait(r *web.Request) *web.Response {
	return h.change(r, func(project string, form changeForm) error {
		return h.Leader.ChangeRelease(r, project, form.Task, form.Wait, *form.Revision)
	})
}

// Drop gives up the planned release.
func (h *Handler) Drop(r *web.Request) *web.Response {
	return h.change(r, func(project string, form changeForm) error {
		return h.Leader.DropRelease(r, project, form.Task, *form.Revision)
	})
}

func (h *Handler) change(r *web.Request, do func(project string, form changeForm) error) *web.Response {
	form, err := r.Bind[changeForm]()
	if err != nil {
		return web.Fail(err)
	}
	if form.Revision == nil {
		return web.Invalid("action", noRevision)
	}
	return h.write(r, func(project string) error { return do(project, form) })
}

// write makes a change of a release in a project that is there, with no start or filing beside it,
// and sends the page back with why it was refused.
func (h *Handler) write(r *web.Request, do func(project string) error) *web.Response {
	project, refused := h.there(r)
	if refused != nil {
		return refused
	}
	defer h.Acts.Starting()()
	err := do(project)
	switch {
	case err == nil:
		return web.Back()
	case errors.Is(err, nodes.ErrFileChanged):
		return web.Invalid("action", "Nothing was changed: the queue moved since it was read. This is how it is now.")
	case errors.Is(err, jigformat.ErrCycle):
		return web.Invalid("action", "They would wait for each other. Choose another task.")
	}
	h.Log.Warn("the release cannot be changed", "project", project, "error", err)
	return web.Invalid("action", plain(err))
}

// there is the project of the address, with a Reel that plans releases.
func (h *Handler) there(r *web.Request) (string, *web.Response) {
	project := r.PathValue("project")
	if err := h.Store.Read(r, func(tx nodes.Tx) error {
		_, err := tx.Project(project)
		return err
	}); err != nil {
		return "", frame.Fail(err)
	}
	if h.Leader == nil {
		return "", web.Invalid("action", cmp.Or(h.NoLeader, "This Reel plans no releases."))
	}
	return project, nil
}

// plain is an error as a person reads it, with no known kind of key in it.
func plain(err error) string {
	words := strings.ReplaceAll(err.Error(), "ship: ", "")
	// Before the words are cut: half a key would not be known for one.
	return frame.Said(errors.New(string(artifacts.Redact([]byte(words)))))
}
